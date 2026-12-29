package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var configureUseCmd = &cobra.Command{
	Use:   "use org | env <name or id> | account <name or id>",
	Short: "Set the scope commands work on: the organisation, an environment or an account",
	Long: `Set the active profile's scope: what nbctl works on when a command is not
told otherwise.

  nbctl config use org               the whole organisation
  nbctl config use env prod          one environment, by name or id
  nbctl config use account k8s-dev   one account, by name or id

Nubi chats follow the scope. Commands about one account (logs, metrics, k8s
...) use the profile's account: with an organisation or environment scope that
is the account last set, and they say so on stderr. --scope (or --account-id)
overrides the scope for one command.`,
	Example: `  nbctl config use env prod
  nbctl config use account:k8s-dev
  nbctl config use org`,
	Args: cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		value := strings.Join(args, ":")
		mode, ref, err := parseScope(value)
		if err != nil {
			return err
		}
		profile := activeProfileName()
		if profile == "" {
			return fmt.Errorf("no profile set; run `nbctl configure add` first")
		}
		if viper.GetString("endpoint") == "" || viper.GetString("api-key") == "" {
			return fmt.Errorf("profile %q has no endpoint or API key; run `nbctl configure add %s`", profile, profile)
		}
		scope, err := lookupScope(cmd.Context(), client.NewClient(), mode, ref)
		if err != nil {
			return err
		}

		settings := viper.GetStringMapString("profiles." + profile)
		switch scope.Mode {
		case scopeTenant:
			settings[profileKeyScope] = "org"
		case scopeEnvironment:
			settings[profileKeyScope] = "env"
			settings[profileKeyEnvironmentID] = scope.ID
			settings[profileKeyEnvironmentName] = scope.Name
		case scopeAccount:
			settings[profileKeyScope] = "account"
			settings[profileKeyAccountID] = scope.ID
			settings[profileKeyAccountName] = scope.Name
		}
		if err := saveProfile(profile, settings); err != nil {
			return err
		}
		for k, v := range settings {
			viper.Set(k, v)
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Profile %q now works on %s.\n", profile, scope.Label())
		if !scope.IsAccount() {
			if account := profileAccount(); account.ID != "" {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Commands about one account use %s.\n", account.Label())
			}
		}
		return nil
	},
}

var configureCurrentCmd = &cobra.Command{
	Use:   "current",
	Short: "Show the active profile and the scope commands work on",
	RunE: func(cmd *cobra.Command, args []string) error {
		profile := activeProfileName()
		if profile == "" {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No current profile set. Use 'nbctl configure set-current <profile-name>' or 'nbctl configure add' to create/set one.")
			return nil
		}
		scope, hasScope := profileScope()
		account := profileAccount()
		if format.GetFormat().Get() == "json" {
			result := map[string]any{"profile": profile, "endpoint": viper.GetString("endpoint")}
			if hasScope {
				result["scope"] = scope.Label()
				result["scope_mode"] = scope.Mode
				result["scope_id"] = scope.ID
			}
			if account.ID != "" {
				result["account_id"] = account.ID
				result["account"] = account.Label()
			}
			format.GetFormat().Print(result)
			return nil
		}
		out := cmd.OutOrStdout()
		_, _ = fmt.Fprintf(out, "Profile:  %s\n", profile)
		_, _ = fmt.Fprintf(out, "Endpoint: %s\n", viper.GetString("endpoint"))
		if hasScope {
			_, _ = fmt.Fprintf(out, "Scope:    %s\n", scope.Label())
		} else {
			_, _ = fmt.Fprintln(out, "Scope:    none (run 'nbctl config use org|env <name>|account <name>')")
		}
		if !scope.IsAccount() {
			if account.ID != "" {
				_, _ = fmt.Fprintf(out, "Account:  %s (for commands about one account)\n", account.Label())
			} else {
				_, _ = fmt.Fprintln(out, "Account:  none (commands about one account need --account-id)")
			}
		}
		return nil
	},
}

// activeProfileName is the profile this run uses: --profile, else the current one.
func activeProfileName() string {
	if p := viper.GetString("profile"); p != "" {
		return p
	}
	return viper.GetString("current-profile")
}

// saveProfile writes one profile's settings, keeping the others.
func saveProfile(name string, settings map[string]string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("finding home directory: %w", err)
	}
	configPath := filepath.Join(home, ".nudgebee")
	configFile := filepath.Join(configPath, "config.yaml")
	if err := os.MkdirAll(configPath, 0o700); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}

	profiles := viper.GetStringMap("profiles")
	if profiles == nil {
		profiles = map[string]any{}
	}
	cleaned := map[string]string{}
	for k, v := range settings {
		if v != "" {
			cleaned[k] = v
		}
	}
	profiles[name] = cleaned
	viper.Set("profiles", profiles)

	writer := viper.New()
	writer.Set("profiles", profiles)
	writer.Set("current-profile", viper.GetString("current-profile"))
	if err := writer.WriteConfigAs(configFile); err != nil {
		return fmt.Errorf("writing config file: %w", err)
	}
	// Config stores plaintext API keys; restrict to the owner.
	if err := os.Chmod(configFile, 0o600); err != nil {
		return fmt.Errorf("restricting config file permissions: %w", err)
	}
	return nil
}
