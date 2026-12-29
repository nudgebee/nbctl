package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nudgebee/nbctl/pkg/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type sentRequest struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

// runRecorded runs nbctl against a server that answers each action with the
// given data (an action's answers are used in turn, the last one repeating) and
// returns what was sent. These tests pin the request, not only the output: the
// server ignores or rejects a wrongly shaped one, which mocked output hides.
func runRecorded(t *testing.T, answers map[string][]any, args ...string) (string, []sentRequest, error) {
	t.Helper()
	var sent []sentRequest
	handler := func(w http.ResponseWriter, r *http.Request) {
		var req sentRequest
		if !assert.NoError(t, json.NewDecoder(r.Body).Decode(&req)) {
			return
		}
		sent = append(sent, req)
		for action, queue := range answers {
			if strings.Contains(req.Query, action+"(") {
				if err, ok := queue[0].(error); ok {
					_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"message": err.Error()}}})
				} else {
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{action: queue[0]}})
				}
				if len(queue) > 1 {
					answers[action] = queue[1:]
				}
				return
			}
		}
		t.Errorf("unexpected request: %s", req.Query)
	}
	out, err := testutil.RunWithMockServer(handler, map[string]any{"api-key": "k", "username": "u", "account-id": "acc-1"}, rootCmd, args)
	return out, sent, err
}

type obj = map[string]any

func one(answer any) []any { return []any{answer} }

func TestKgNodes_Request(t *testing.T) {
	out, sent, err := runRecorded(t, map[string][]any{"kg_list_nodes": one(obj{"data": obj{
		"total_count": 9, "nodes": []obj{{"id": "n1", "name": "my_api", "node_type": "Service", "cloud_account_id": "acc-1"}}}})},
		"kg", "nodes", "--query", "my_api", "--type", "Service", "--limit", "1")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{"limit": 1.0, "name_pattern": `%my\_api%`, "node_types": []any{"Service"}}}, sent[0].Variables)
	assert.Contains(t, out, "n1")
	assert.Contains(t, out, "Service")
}

func TestKgGraph_Request(t *testing.T) {
	out, sent, err := runRecorded(t, map[string][]any{"kg_get_complete_graph": one(obj{"data": obj{
		"nodes": []obj{{"id": "n1", "kind": "Service", "name": "api"}, {"id": "n2", "kind": "Database", "name": "pg"}},
		"edges": []obj{{"source_node_id": "n1", "dest_node_id": "n2", "relationship_type": "CALLS"}}}})},
		"kg", "graph", "n1", "--depth", "3")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{"node_ids": []any{"n1"}, "levels": 3.0}}, sent[0].Variables)
	assert.Contains(t, out, "Service/api")
	assert.Contains(t, out, "CALLS")
	assert.Contains(t, out, "Database/pg")
}

func TestKgDependencies_Requests(t *testing.T) {
	dep := obj{"id": 65, "source_name": "llm-server", "dest_name": "hasura", "relationship_type": "CALLS", "resolution_status": "source_unmatched"}
	out, sent, err := runRecorded(t, map[string][]any{"kg_list_manual_dependencies": one(obj{"data": []obj{dep}})}, "kg", "dependencies", "list")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{}}, sent[0].Variables)
	assert.Contains(t, out, "llm-server")

	_, sent, err = runRecorded(t, map[string][]any{"kg_resolve_manual_dependency": one(obj{"data": dep})}, "kg", "dependencies", "resolve", "65", "--source-node", "n1")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{"id": 65.0, "source_node_id": "n1"}}, sent[0].Variables)
}

func TestTicketsComments_Requests(t *testing.T) {
	ticket := obj{"ticket_id": "12", "platform": "github", "integration_id": "int-1", "account_id": "acc-9", "project_key": "org/repo"}
	where := obj{"ticket_id": "12", "source": "github", "integration_id": "int-1", "account_id": "acc-9", "project_key": "org/repo"}
	found := one(obj{"rows": []obj{ticket}})

	out, sent, err := runRecorded(t, map[string][]any{"tickets_list": found,
		"ticket_get_comments": one(obj{"comments": []obj{{"author": "dana", "comment": "raised the limit"}}})}, "tickets", "comments", "list", "12")
	require.NoError(t, err)
	assert.Equal(t, obj{"object": where}, sent[1].Variables)
	assert.Contains(t, out, "raised the limit")

	add := obj{"comment": "done"}
	for k, v := range where {
		add[k] = v
	}
	out, sent, err = runRecorded(t, map[string][]any{"tickets_list": found, "ticket_add_comment": one(obj{"ticket_id": "12"})}, "tickets", "comments", "add", "12", "done")
	require.NoError(t, err)
	assert.Equal(t, obj{"object": add}, sent[1].Variables)
	assert.Contains(t, out, "Comment added")

	_, _, err = runRecorded(t, map[string][]any{"tickets_list": found, "ticket_add_comment": one(obj{"error": "unsupported platform: x"})}, "tickets", "comments", "add", "12", "done")
	assert.ErrorContains(t, err, "unsupported platform")
}

func TestTicketsComments_AmbiguousTicketIsRefused(t *testing.T) {
	_, sent, err := runRecorded(t, map[string][]any{"tickets_list": one(obj{"rows": []obj{
		{"ticket_id": "12", "platform": "github", "integration_id": "int-1", "project_key": "org/a"},
		{"ticket_id": "12", "platform": "github", "integration_id": "int-1", "project_key": "org/b"}}})}, "tickets", "comments", "add", "12", "done")
	assert.ErrorContains(t, err, "--project-key")
	assert.Len(t, sent, 1, "must not post a comment")
}

func TestTicketRef_Scope(t *testing.T) {
	env, err := ticketRef{ScopeMode: "environment", EnvironmentID: "e1"}.object()
	require.NoError(t, err)
	assert.Equal(t, obj{"mode": "environment", "environment_id": "e1"}, env["scope"])
	assert.NotContains(t, env, "account_id")

	org, err := ticketRef{ScopeMode: "tenant"}.object()
	require.NoError(t, err)
	assert.Equal(t, obj{"mode": "tenant"}, org["scope"])
}

func TestWorkflowMcpToolsReplayApprove_Requests(t *testing.T) {
	_, sent, err := runRecorded(t, map[string][]any{"workflow_list_mcp_tools": one(obj{"tools": []obj{{"name": "fetch"}}})}, "workflow", "mcp-tools", "int-1")
	require.NoError(t, err)
	assert.Equal(t, obj{"account_id": "acc-1", "params": obj{"integration_id": "int-1"}}, sent[0].Variables)

	out, sent, err := runRecorded(t, map[string][]any{"workflow_replay_execution": one(obj{"id": "wf-1", "execution_id": "ex-2"})}, "workflow", "replay", "wf-1", "ex-1")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{"account_id": "acc-1", "workflow_id": "wf-1", "execution_id": "ex-1"}}, sent[0].Variables)
	assert.Contains(t, out, "ex-2")

	_, sent, err = runRecorded(t, map[string][]any{"workflow_complete_approval": one(obj{"message": "approval recorded"})}, "workflow", "approve", "wf-1", "ex-1", "--task", "t1")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{"account_id": "acc-1", "workflow_id": "wf-1", "execution_id": "ex-1", "task_id": "t1", "status": "approved"}}, sent[0].Variables)
}

func TestWorkflowDryRun(t *testing.T) {
	interval := dryRunPollInterval
	dryRunPollInterval = time.Millisecond
	t.Cleanup(func() { dryRunPollInterval = interval })
	file := filepath.Join(t.TempDir(), "wf.yaml")
	require.NoError(t, os.WriteFile(file, []byte("name: demo\ndefinition:\n  tasks:\n    - id: t1\n      type: core.print\n"), 0o600))
	started := one(obj{"status": "RUNNING", "dryrun_id": "dry-1", "execution_id": "ex-1"})

	out, sent, err := runRecorded(t, map[string][]any{"workflow_dryrun_execute": started, "workflow_get_execution": {
		assert.AnError, obj{"status": "RUNNING"}, obj{"status": "COMPLETED", "tasks": []obj{{"id": "t1", "type": "core.print", "status": "COMPLETED"}}}}},
		"workflow", "dry-run", file, "-i", "q=a,b=c")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{"account_id": "acc-1", "name": "demo", "inputs": obj{"q": "a,b=c"},
		"definition": obj{"tasks": []any{obj{"id": "t1", "type": "core.print"}}}}}, sent[0].Variables)
	assert.Equal(t, obj{"request": obj{"account_id": "acc-1", "workflow_id": "dry-1", "id": "ex-1"}}, sent[1].Variables)
	assert.Contains(t, out, "t1")

	for _, status := range []string{"FAILED", "COMPLETE_WITH_ERROR", "TIMED_OUT"} {
		_, _, err = runRecorded(t, map[string][]any{"workflow_dryrun_execute": started, "workflow_get_execution": one(obj{"status": status})}, "workflow", "dry-run", file)
		assert.ErrorContains(t, err, status)
	}

	// The server reports a refused dry run as a successful response.
	_, _, err = runRecorded(t, map[string][]any{"workflow_dryrun_execute": one(obj{"status": "FAILED", "error": "unknown task type"})}, "workflow", "dry-run", file)
	assert.ErrorContains(t, err, "FAILED")
}

func TestSloCreate_Request(t *testing.T) {
	out, sent, err := runRecorded(t, map[string][]any{
		"k8s_workloads_v2":  one(obj{"rows": []obj{{"resource_id": "w-1", "kind": "Deployment"}}}),
		"slo_config_create": one(obj{"data": obj{"success": true}})},
		"slo", "create", "latency", "--workload", "checkout", "--namespace", "shop", "--target", "99", "--threshold", "500")
	require.NoError(t, err)
	assert.Equal(t, obj{"request": obj{"cloud_account_id": "acc-1", "workload_id": "w-1", "workload_name": "checkout", "namespace": "shop",
		"config": []any{obj{"name": "latency", "goal": 0.99, "threshold": 500.0, "enabled": true}}}}, sent[1].Variables)
	assert.Contains(t, out, "Saved the latency SLO")

	_, sent, err = runRecorded(t, nil, "slo", "create", "latency", "--workload", "checkout", "--namespace", "shop", "--threshold", "0")
	assert.ErrorContains(t, err, "--threshold")
	assert.Empty(t, sent)
}

func TestSecurityScanImage_Request(t *testing.T) {
	out, sent, err := runRecorded(t, map[string][]any{"security_scan_image": one(obj{"data": []any{"repo/app:1"}})}, "security", "scan-image", "checkout", "--namespace", "shop")
	require.NoError(t, err)
	assert.Equal(t, obj{"object": obj{"account_id": "acc-1", "namespace": "shop", "workload": "checkout"}}, sent[0].Variables)
	assert.Contains(t, out, "repo/app:1")
}

func TestOptimizationsSummary_Request(t *testing.T) {
	answer := map[string][]any{"recommendation_groupings_v2": one(obj{"rows": []obj{{"category": "RightSizing", "status": "Open", "count": 3}}})}
	out, sent, err := runRecorded(t, answer, "optimizations", "summary")
	require.NoError(t, err)
	assert.Equal(t, obj{"where": obj{}}, sent[0].Variables)
	assert.Contains(t, out, "RightSizing")

	_, sent, err = runRecorded(t, answer, "optimizations", "summary", "--account-id", "acc-2")
	require.NoError(t, err)
	assert.Equal(t, obj{"where": obj{"account_id": obj{"_eq": "acc-2"}}}, sent[0].Variables)
}

func TestExplainAPIKeyRefusal(t *testing.T) {
	assert.NoError(t, explainAPIKeyRefusal(nil))
	assert.Equal(t, assert.AnError, explainAPIKeyRefusal(assert.AnError))
	// Servers have worded this both ways.
	for _, noun := range []string{"token", "key"} {
		err := explainAPIKeyRefusal(fmt.Errorf("graphql: This API %s's scopes do not allow 'roles_list'", noun))
		assert.ErrorContains(t, err, "web app")
	}
}
