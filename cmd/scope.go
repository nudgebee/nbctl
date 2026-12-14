package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/nubi"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// A scope is what a command works on: one account, the whole organisation, or
// one environment. These are the backend's names for the three.
const (
	scopeAccount     = "account"
	scopeTenant      = nubi.ScopeTenant
	scopeEnvironment = nubi.ScopeEnvironment
)

// Profile keys. "scope" is "org", "env" or "account"; unset means account, so
// a profile written before scopes existed keeps working. account-id is kept
// when the scope moves to the organisation or an environment: it is the
// account that commands about one account (logs, metrics, k8s ...) use.
const (
	profileKeyScope           = "scope"
	profileKeyAccountID       = "account-id"
	profileKeyAccountName     = "account-name"
	profileKeyEnvironmentID   = "environment-id"
	profileKeyEnvironmentName = "environment-name"
)

const scopeFlagHelp = "Work on the organisation (org), one environment (env:<name or id>) or one account (account:<name or id>) instead of the profile's scope"

type nbScope struct {
	Mode string
	ID   string // the account's or environment's id; empty for the organisation
	Name string // for display only; may be empty
}

// Label names the scope as --scope takes it: org, env:<name>, account:<name>.
func (s nbScope) Label() string {
	ref := s.Name
	if ref == "" {
		ref = s.ID
	}
	switch s.Mode {
	case scopeTenant:
		return "org"
	case scopeEnvironment:
		return "env:" + ref
	}
	return "account:" + ref
}

// IsAccount reports whether the scope is one account.
func (s nbScope) IsAccount() bool { return s.Mode == scopeAccount }

// nubiScope is the scope a Nubi request carries; an account travels as
// account_id instead, so it has none.
func (s nbScope) nubiScope() *nubi.Scope {
	switch s.Mode {
	case scopeTenant:
		return &nubi.Scope{Mode: nubi.ScopeTenant}
	case scopeEnvironment:
		return &nubi.Scope{Mode: nubi.ScopeEnvironment, EnvironmentID: s.ID}
	}
	return nil
}

// profileScope is the scope the profile names. ok is false when it names none:
// no scope and no account.
func profileScope() (s nbScope, ok bool) {
	switch strings.ToLower(strings.TrimSpace(viper.GetString(profileKeyScope))) {
	case "org":
		return nbScope{Mode: scopeTenant}, true
	case "env":
		if id := viper.GetString(profileKeyEnvironmentID); id != "" {
			return nbScope{Mode: scopeEnvironment, ID: id, Name: viper.GetString(profileKeyEnvironmentName)}, true
		}
		return nbScope{}, false
	}
	account := profileAccount()
	return account, account.ID != ""
}

// profileAccount is the profile's account: its scope when that is an account,
// otherwise the one kept for commands about one account. Its name is shown
// only when the id is the profile's own, not one set by NUDGEBEE_ACCOUNT_ID.
func profileAccount() nbScope {
	id := viper.GetString(profileKeyAccountID)
	if id == "" {
		return nbScope{}
	}
	s := nbScope{Mode: scopeAccount, ID: id}
	if os.Getenv("NUDGEBEE_ACCOUNT_ID") == "" {
		s.Name = viper.GetString(profileKeyAccountName)
	}
	return s
}

// parseScope reads a --scope or `config use` value: "org" (or organisation,
// organization, tenant), "env:<name or id>" or "account:<name or id>".
func parseScope(value string) (mode, ref string, err error) {
	value = strings.TrimSpace(value)
	switch strings.ToLower(value) {
	case "org", "organisation", "organization", "tenant":
		return scopeTenant, "", nil
	}
	if prefix, rest, found := strings.Cut(value, ":"); found {
		rest = strings.TrimSpace(rest)
		switch strings.ToLower(strings.TrimSpace(prefix)) {
		case "env", "environment":
			if rest != "" {
				return scopeEnvironment, rest, nil
			}
		case "account":
			if rest != "" {
				return scopeAccount, rest, nil
			}
		}
	}
	return "", "", fmt.Errorf("scope must be org, env:<name or id> or account:<name or id>, not %q", value)
}

// lookupScope turns a parsed scope into ids, finding an environment or account
// by name (ignoring case) or by id among those the user can see. An id the
// user cannot list is still used as given: the server decides.
func lookupScope(ctx context.Context, c *client.Client, mode, ref string) (nbScope, error) {
	switch mode {
	case scopeTenant:
		return nbScope{Mode: scopeTenant}, nil
	case scopeEnvironment:
		id, name, err := findByNameOrID(ctx, c, "environment", ref,
			`query EnvironmentsList($where: EnvironmentsWhere, $limit: Int) {
			  environments_list(where: $where, limit: $limit) { rows { id name } }
			}`, "environments_list", "name")
		return nbScope{Mode: scopeEnvironment, ID: id, Name: name}, err
	case scopeAccount:
		id, name, err := findByNameOrID(ctx, c, "account", ref,
			`query AccountsList($where: CloudAccountWhereRequest, $limit: Int) {
			  accounts_list(where: $where, limit: $limit) { rows { id account_name } }
			}`, "accounts_list", "account_name")
		return nbScope{Mode: scopeAccount, ID: id, Name: name}, err
	}
	return nbScope{}, fmt.Errorf("unknown scope %q", mode)
}

func findByNameOrID(ctx context.Context, c *client.Client, kind, ref, query, field, nameColumn string) (id, name string, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	isID := uuid.Validate(ref) == nil
	where := map[string]any{"id": map[string]any{"_eq": ref}}
	if !isID {
		// Names are unique per organisation ignoring case: an _ilike with no
		// wildcards is a case-insensitive equality.
		where = map[string]any{nameColumn: map[string]any{"_ilike": escapeLike(ref)}}
	}
	req := client.NewRequest(query)
	req.Var("where", where)
	req.Var("limit", 2)
	var resp map[string]struct {
		Rows []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			AccountName string `json:"account_name"`
		} `json:"rows"`
	}
	if err := c.Run(ctx, req, &resp); err != nil {
		return "", "", fmt.Errorf("looking up %s %q: %w", kind, ref, err)
	}
	rows := resp[field].Rows
	switch {
	case len(rows) == 1:
		name := rows[0].Name
		if name == "" {
			name = rows[0].AccountName
		}
		return rows[0].ID, name, nil
	case isID:
		return ref, "", nil
	case len(rows) == 0:
		return "", "", fmt.Errorf("no %s named %q that you can see", kind, ref)
	}
	return "", "", fmt.Errorf("more than one %s named %q; pass its id", kind, ref)
}

// escapeLike makes s match itself literally in a LIKE pattern.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// resolveScope is the scope a scope-aware command works on: --scope, else an
// explicit --account-id, else the profile's.
func resolveScope(cmd *cobra.Command, c *client.Client) (nbScope, error) {
	value := ""
	if f := cmd.Flags().Lookup("scope"); f != nil {
		value = strings.TrimSpace(f.Value.String())
	}
	accountFlag := cmd.Flags().Changed("account-id")
	if value != "" {
		if accountFlag {
			return nbScope{}, fmt.Errorf("--scope and --account-id can't be used together; use --scope account:<name or id>")
		}
		mode, ref, err := parseScope(value)
		if err != nil {
			return nbScope{}, fmt.Errorf("--%w", err)
		}
		return lookupScope(cmd.Context(), c, mode, ref)
	}
	if accountFlag {
		id, err := resolveAccountID(cmd)
		if err != nil {
			return nbScope{}, err
		}
		return nbScope{Mode: scopeAccount, ID: id}, nil
	}
	if s, ok := profileScope(); ok {
		return s, nil
	}
	return nbScope{}, errNoScope
}

var errNoScope = fmt.Errorf("no scope set; run `nbctl config use org|env <name>|account <name>` or pass --scope")

var noteAccountOnce sync.Once

// noteKeptAccount tells, once per run and on stderr so output stays clean,
// that a command about one account is using the kept account because the
// profile's scope is the organisation or an environment.
func noteKeptAccount(cmd *cobra.Command) {
	s, ok := profileScope()
	if !ok || s.IsAccount() {
		return
	}
	account := profileAccount()
	if account.ID == "" {
		return
	}
	noteAccountOnce.Do(func() {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Using %s (current scope is %s)\n", account.Label(), s.Label())
	})
}

// keptAccountID is the profile's account for a command about one account,
// noting on stderr when the profile's scope is not that account.
func keptAccountID(cmd *cobra.Command) string {
	id := profileAccount().ID
	if id != "" {
		noteKeptAccount(cmd)
	}
	return id
}
