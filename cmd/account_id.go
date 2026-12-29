package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// resolveAccountID returns the account-id for the current invocation. It
// prefers an explicit --account-id flag, falls back to the configured
// profile via viper, and returns an error if neither is set.
func resolveAccountID(cmd *cobra.Command) (string, error) {
	accountID, err := cmd.Flags().GetString("account-id")
	if err != nil {
		accountID = ""
	}
	if accountID == "" {
		accountID = profileAccount().ID
		if accountID != "" {
			noteKeptAccount(cmd)
		}
	}
	if accountID == "" {
		return "", errNoAccount
	}
	return accountID, nil
}

var errNoAccount = fmt.Errorf("this command works on one account; pass --account-id or run `nbctl config use account <name or id>`")

// resolveAccountIDWithPositional returns the account-id prioritizing an explicit
// --account-id flag (if set), followed by a positional argument, and falling
// back to profile config via viper.
func resolveAccountIDWithPositional(cmd *cobra.Command, args []string) (string, error) {
	if cmd.Flags().Changed("account-id") {
		flagVal, err := cmd.Flags().GetString("account-id")
		if err == nil && strings.TrimSpace(flagVal) != "" {
			return strings.TrimSpace(flagVal), nil
		}
	}
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		return strings.TrimSpace(args[0]), nil
	}
	accountID, err := resolveAccountID(cmd)
	if err != nil {
		return "", fmt.Errorf("resolving account ID: %w", err)
	}
	return accountID, nil
}
