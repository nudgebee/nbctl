package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/nubi"
	"github.com/spf13/cobra"
)

const nubiScopeFlagHelp = "Ask about the whole organisation (org) or one environment (env:<name or id>) instead of one account"

// parseNubiScope reads a --scope value: "org" (or "tenant") for an
// organisation chat, "env:<name or id>" for one environment. It returns the
// mode and, for an environment, what names it.
func parseNubiScope(value string) (mode, environment string, err error) {
	value = strings.TrimSpace(value)
	switch strings.ToLower(value) {
	case "org", "organisation", "organization", "tenant":
		return nubi.ScopeTenant, "", nil
	}
	if prefix, name, found := strings.Cut(value, ":"); found {
		switch strings.ToLower(prefix) {
		case "env", "environment":
			if name = strings.TrimSpace(name); name != "" {
				return nubi.ScopeEnvironment, name, nil
			}
		}
	}
	return "", "", fmt.Errorf("--scope must be org or env:<name or id>, not %q", value)
}

// resolveNubiScope returns the chat scope --scope asks for, or nil when it is
// not given. An environment named by name is looked up among those the user
// can see. The server checks the scope again when the chat starts.
func resolveNubiScope(cmd *cobra.Command, c *client.Client) (*nubi.Scope, error) {
	value, _ := cmd.Flags().GetString("scope")
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	if cmd.Flags().Changed("account-id") {
		return nil, fmt.Errorf("--scope and --account-id can't be used together: a chat is on one account, or on the organisation or an environment")
	}
	mode, environment, err := parseNubiScope(value)
	if err != nil {
		return nil, err
	}
	if mode == nubi.ScopeTenant {
		return &nubi.Scope{Mode: mode}, nil
	}
	if uuid.Validate(environment) == nil {
		return &nubi.Scope{Mode: mode, EnvironmentID: environment}, nil
	}
	id, err := environmentIDByName(cmd.Context(), c, environment)
	if err != nil {
		return nil, err
	}
	return &nubi.Scope{Mode: mode, EnvironmentID: id}, nil
}

func environmentIDByName(ctx context.Context, c *client.Client, name string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	req := client.NewRequest(`
		query EnvironmentsList($where: EnvironmentsWhere, $limit: Int) {
		  environments_list(where: $where, limit: $limit) {
			rows { id name }
		  }
		}
	`)
	req.Var("where", map[string]any{"name": map[string]any{"_eq": name}})
	req.Var("limit", 2)
	var resp struct {
		EnvironmentsList struct {
			Rows []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"rows"`
		} `json:"environments_list"`
	}
	if err := c.Run(ctx, req, &resp); err != nil {
		return "", fmt.Errorf("looking up environment %q: %w", name, err)
	}
	if len(resp.EnvironmentsList.Rows) != 1 {
		return "", fmt.Errorf("no single environment named %q that you can see; pass its id with --scope env:<id>", name)
	}
	return resp.EnvironmentsList.Rows[0].ID, nil
}
