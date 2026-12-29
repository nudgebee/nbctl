package cmd

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type dryRunTask struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type dryRunResult struct {
	Status      string       `json:"status"`
	Error       string       `json:"error,omitempty"`
	DryRunID    string       `json:"dryrun_id,omitempty"`
	ExecutionID string       `json:"execution_id,omitempty"`
	Tasks       []dryRunTask `json:"tasks,omitempty"`
}

var (
	dryRunPollInterval = 2 * time.Second
	dryRunFinished     = []string{"COMPLETED", "COMPLETE", "FAILED", "COMPLETE_WITH_ERROR", "CANCELED", "TERMINATED", "TIMED_OUT"}
)

var workflowDryRunCmd = &cobra.Command{
	Use:   "dry-run <workflow-file>",
	Short: "Run a workflow file as a dry run, without saving it",
	Long: `Run a workflow file as a dry run, without saving it, and report each step's result.

A dry run executes the workflow. Steps that create tickets or pull requests, send
messages or resize workloads are simulated, but other steps, such as scripts, HTTP
calls and queries, really run. Use "nbctl workflow validate" to check a file
without running anything.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		content, err := os.ReadFile(args[0])
		if err != nil {
			return fmt.Errorf("reading workflow file: %w", err)
		}
		var workflow map[string]any
		if err := yaml.Unmarshal(content, &workflow); err != nil {
			return fmt.Errorf("failed to parse YAML: %w", err)
		}
		definition, ok := workflow["definition"].(map[string]any)
		if !ok {
			return fmt.Errorf("workflow file %q has no definition", args[0])
		}

		accountID, _ := workflow["account_id"].(string)
		if accountID == "" || cmd.Flags().Changed("account-id") {
			if accountID, err = resolveAccountID(cmd); err != nil {
				return err
			}
		}

		rawInputs, _ := cmd.Flags().GetStringArray("input")
		inputs := make(map[string]any, len(rawInputs))
		for _, raw := range rawInputs {
			key, value, found := strings.Cut(raw, "=")
			if !found {
				return fmt.Errorf("invalid input format: %s. Expected key=value", raw)
			}
			inputs[key] = value
		}

		request := map[string]any{
			"account_id": accountID,
			"definition": definition,
			"inputs":     inputs,
		}
		if name, _ := workflow["name"].(string); name != "" {
			request["name"] = name
		}

		c := client.NewClient()
		req := client.NewRequest(`
			mutation WorkflowDryRunExecute($request: WorkflowDryrunRequest!) {
				workflow_dryrun_execute(request: $request) {
					status
					error
					dryrun_id
					execution_id
				}
			}
		`)
		req.Var("request", request)

		var respData struct {
			Result dryRunResult `json:"workflow_dryrun_execute"`
		}
		if err := c.Run(cmd.Context(), req, &respData); err != nil {
			return err
		}
		result := respData.Result

		noWait, _ := cmd.Flags().GetBool("no-wait")
		if !noWait && result.DryRunID != "" && !slices.Contains(dryRunFinished, result.Status) {
			timeout, _ := cmd.Flags().GetDuration("timeout")
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			if result, err = waitForDryRun(ctx, c, accountID, result); err != nil {
				return err
			}
		}

		printDryRun(result)
		if result.Error != "" || (slices.Contains(dryRunFinished, result.Status) && !strings.HasPrefix(result.Status, "COMPLETE")) || result.Status == "COMPLETE_WITH_ERROR" {
			return fmt.Errorf("workflow dry-run failed for %s (status: %s)", args[0], result.Status)
		}
		return nil
	},
}

// waitForDryRun polls until the dry run ends. A dry run is read as an execution
// of the throwaway workflow the server names in dryrun_id.
func waitForDryRun(ctx context.Context, c *client.Client, accountID string, started dryRunResult) (dryRunResult, error) {
	stillRunning := func(cause error) error {
		return fmt.Errorf("stopped waiting for the dry run (%w); follow it with `nbctl workflow get-execution %s %s`", cause, started.DryRunID, started.ExecutionID)
	}
	for failures := 0; ; {
		select {
		case <-ctx.Done():
			return started, stillRunning(ctx.Err())
		case <-time.After(dryRunPollInterval):
		}

		req := client.NewRequest(`
			query GetDryRun($request: WorkflowExecutionGetRequest!) {
				workflow_get_execution(request: $request) {
					status
					error
					tasks {
						id
						type
						status
						error
					}
				}
			}
		`)
		req.Var("request", map[string]any{
			"account_id":  accountID,
			"workflow_id": started.DryRunID,
			"id":          started.ExecutionID,
		})
		var respData struct {
			Execution dryRunResult `json:"workflow_get_execution"`
		}
		if err := c.Run(ctx, req, &respData); err != nil {
			// The run may not be readable for a moment after it starts.
			if failures++; failures >= 3 || ctx.Err() != nil {
				return started, stillRunning(err)
			}
			continue
		}
		failures = 0

		if slices.Contains(dryRunFinished, respData.Execution.Status) {
			result := respData.Execution
			result.DryRunID, result.ExecutionID = started.DryRunID, started.ExecutionID
			return result, nil
		}
	}
}

func printDryRun(result dryRunResult) {
	if format.GetFormat().Get() == "json" {
		format.GetFormat().Print(result)
		return
	}
	out := format.GetFormat().GetOutput()
	_, _ = fmt.Fprintf(out, "Status: %s\n", result.Status)
	if result.Error != "" {
		_, _ = fmt.Fprintf(out, "Error: %s\n", result.Error)
	}
	if result.ExecutionID != "" {
		_, _ = fmt.Fprintf(out, "Dry run ID: %s\nExecution ID: %s\n", result.DryRunID, result.ExecutionID)
	}
	if len(result.Tasks) > 0 {
		format.GetFormat().Print(format.TabularData{
			Data: result.Tasks,
			Fields: []format.TableField{
				{Header: "Task", Field: "ID"},
				{Header: "Type", Field: "Type"},
				{Header: "Status", Field: "Status"},
				{Header: "Error", Field: "Error"},
			},
		})
	}
}

func init() {
	workflowCmd.AddCommand(workflowDryRunCmd)
	workflowDryRunCmd.Flags().String("account-id", "", "Account ID (overrides the file and profile)")
	workflowDryRunCmd.Flags().StringArrayP("input", "i", nil, "Workflow input in key=value format; repeat for more")
	workflowDryRunCmd.Flags().Bool("no-wait", false, "Start the dry run and return without waiting for the result")
	workflowDryRunCmd.Flags().Duration("timeout", 10*time.Minute, "How long to wait for the result")
}
