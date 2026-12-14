package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nudgebee/nbctl/pkg/testutil"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScopeLabel(t *testing.T) {
	assert.Equal(t, "org", nbScope{Mode: scopeTenant}.Label())
	assert.Equal(t, "env:prod", nbScope{Mode: scopeEnvironment, ID: "e1", Name: "prod"}.Label())
	assert.Equal(t, "env:e1", nbScope{Mode: scopeEnvironment, ID: "e1"}.Label())
	assert.Equal(t, "account:k8s-dev", nbScope{Mode: scopeAccount, ID: "a1", Name: "k8s-dev"}.Label())
}

func TestProfileScope(t *testing.T) {
	defer testutil.WithViper(map[string]any{"scope": "", "account-id": "a1", "account-name": "dev",
		"environment-id": "e1", "environment-name": "prod"})()

	s, ok := profileScope()
	require.True(t, ok)
	assert.Equal(t, "account:dev", s.Label(), "no scope means the account, as before scopes")

	viper.Set("scope", "env")
	s, _ = profileScope()
	assert.Equal(t, nbScope{Mode: scopeEnvironment, ID: "e1", Name: "prod"}, s)

	viper.Set("scope", "org")
	s, _ = profileScope()
	assert.Equal(t, scopeTenant, s.Mode)
	assert.Equal(t, "a1", profileAccount().ID, "the account is kept for commands about one account")
}

// Names are found ignoring case, with LIKE wildcards in them matched literally.
func TestLookupScope_ByName(t *testing.T) {
	var seen []map[string]any
	handler := graphQLRecorder(t, map[string]any{
		"accounts_list": map[string]any{"rows": []map[string]any{{"id": "a-uuid", "account_name": "K8s_Dev"}}},
	}, &seen)
	defaults := map[string]any{"api-key": "dummy", "username": "u", "account-id": "x"}
	resetNubiFlags()
	t.Cleanup(resetNubiFlags)
	_, err := testutil.RunWithMockServer(handler, defaults, nubiCmd,
		[]string{"nubi", "query", "hi", "--async", "--scope", "account:k8s_dev"})
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(seen), 2)
	assert.Equal(t, map[string]any{"account_name": map[string]any{"_ilike": `k8s\_dev`}}, seen[0]["where"])
	request := seen[1]["request"].(map[string]any)
	assert.Equal(t, "a-uuid", request["account_id"])
	assert.NotContains(t, request, "config")
}

func TestLookupScope_UnknownName(t *testing.T) {
	var seen []map[string]any
	handler := graphQLRecorder(t, map[string]any{"environments_list": map[string]any{"rows": []map[string]any{}}}, &seen)
	defaults := map[string]any{"api-key": "dummy", "username": "u", "account-id": "x"}
	resetNubiFlags()
	t.Cleanup(resetNubiFlags)
	_, err := testutil.RunWithMockServer(handler, defaults, nubiCmd,
		[]string{"nubi", "query", "hi", "--async", "--scope", "env:nope"})
	require.ErrorContains(t, err, `no environment named "nope" that you can see`)
	assert.Len(t, seen, 1, "nothing is asked of Nubi")
}

// With an environment scope in the profile, nubi query starts an environment
// chat and says so in its JSON.
func TestNubiQuery_ProfileEnvironmentScope(t *testing.T) {
	var seen []map[string]any
	handler := graphQLRecorder(t, map[string]any{"ai_execute_investigation": map[string]any{"data": map[string]any{}}}, &seen)
	defaults := map[string]any{"api-key": "dummy", "username": "u", "account-id": "kept",
		"scope": "env", "environment-id": "e1", "environment-name": "prod"}
	resetNubiFlags()
	t.Cleanup(resetNubiFlags)
	output, err := testutil.RunWithMockServer(handler, defaults, nubiCmd,
		[]string{"nubi", "query", "hi", "--async", "-o", "json"})
	require.NoError(t, err)
	require.Len(t, seen, 1)
	request := seen[0]["request"].(map[string]any)
	assert.NotContains(t, request, "account_id")
	assert.Equal(t, map[string]any{"scope": map[string]any{"mode": "environment", "environment_id": "e1"}}, request["config"])
	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(output), &result))
	assert.Equal(t, "env:prod", result["scope"])
}

// With an organisation scope, nubi get reads chats with no account first, then
// the kept account.
func TestNubiGet_ProfileOrgScope_TriesNoAccountThenKeptAccount(t *testing.T) {
	var accounts []any
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		req, _ := body.Variables["request"].(map[string]any)
		accounts = append(accounts, req["account_id"])
		answer := map[string]any{"conversation": map[string]any{"id": ""}}
		if req["account_id"] == "kept" {
			answer = map[string]any{
				"conversation": map[string]any{"id": "c1", "status": "COMPLETED"},
				"messages":     []map[string]any{{"id": "m", "role": "human", "message": "q", "response": "a"}},
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"ai_get_conversation_v3": answer}})
	})
	defaults := map[string]any{"api-key": "dummy", "username": "u", "account-id": "kept", "scope": "org"}
	resetNubiFlags()
	t.Cleanup(resetNubiFlags)
	output, err := testutil.RunWithMockServer(handler, defaults, nubiCmd, []string{"nubi", "get", "c1", "-o", "json"})
	require.NoError(t, err)
	require.NotEmpty(t, accounts)
	assert.Nil(t, accounts[0], "chats with no account are tried first")
	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(output), &result))
	assert.Equal(t, "kept", result["account_id"])
}

// A command about one account, run with an environment scope, uses the kept
// account and says so on stderr.
func TestResolveAccountID_NotesKeptAccount(t *testing.T) {
	defer testutil.WithViper(map[string]any{"scope": "env", "environment-id": "e1", "environment-name": "prod",
		"account-id": "a1", "account-name": "k8s-dev"})()
	noteAccountOnce = sync.Once{}
	cmd := &cobra.Command{}
	cmd.Flags().String("account-id", "", "")
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)

	id, err := resolveAccountID(cmd)
	require.NoError(t, err)
	assert.Equal(t, "a1", id)
	assert.Equal(t, "Using account:k8s-dev (current scope is env:prod)\n", stderr.String())
}

func TestResolveAccountID_NoAccount(t *testing.T) {
	defer testutil.WithViper(map[string]any{"scope": "org", "account-id": ""})()
	cmd := &cobra.Command{}
	cmd.Flags().String("account-id", "", "")
	_, err := resolveAccountID(cmd)
	require.ErrorIs(t, err, errNoAccount)
}

func TestConfigUse_WritesProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var seen []map[string]any
	handler := graphQLRecorder(t, map[string]any{
		"environments_list": map[string]any{"rows": []map[string]any{{"id": "e-uuid", "name": "prod"}}},
	}, &seen)
	defaults := map[string]any{
		"api-key": "dummy", "username": "u", "account-id": "a1", "current-profile": "dev", "profile": "",
		"profiles": map[string]any{"dev": map[string]any{"api-key": "dummy", "account-id": "a1", "endpoint": "x"}},
	}
	output, err := testutil.RunWithMockServer(handler, defaults, configureCmd, []string{"config", "use", "env", "Prod"})
	require.NoError(t, err)
	assert.Contains(t, output, `Profile "dev" now works on env:prod.`)
	t.Cleanup(func() {
		for _, k := range []string{"scope", "environment-id", "environment-name", "profiles"} {
			viper.Set(k, "")
		}
	})

	written, err := os.ReadFile(filepath.Join(home, ".nudgebee", "config.yaml"))
	require.NoError(t, err)
	text := string(written)
	for _, want := range []string{"scope: env", "environment-id: e-uuid", "environment-name: prod", "account-id: a1", "current-profile: dev"} {
		assert.True(t, strings.Contains(text, want), "config file should have %q:\n%s", want, text)
	}
	info, err := os.Stat(filepath.Join(home, ".nudgebee", "config.yaml"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	output, err = testutil.RunWithMockServer(handler, map[string]any{"current-profile": "dev", "profile": "", "account-id": "a1"}, configureCmd, []string{"config", "current"})
	require.NoError(t, err)
	assert.Contains(t, output, "Scope:    env:prod")
	assert.Contains(t, output, "Account:  account:a1 (for commands about one account)")
}
