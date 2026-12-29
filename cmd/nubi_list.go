package cmd

import (
	"fmt"
	"time"

	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var nubiListLimit int

var nubiListCmd = &cobra.Command{
	Use:     "list [account-id]",
	Aliases: []string{"history"},
	Short:   "List conversation history",
	Long: `Display recent conversations in the current scope (see 'nbctl config current'):
an account's chats, the organisation's, or one environment's. --scope lists
another scope's chats instead.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 && cmd.Flags().Changed("scope") {
			return fmt.Errorf("name the account with --scope account:<name or id> or as an argument, not both")
		}
		nubiClient, err := initNubiClientWithAccountRequirement(args, false)
		if err != nil {
			return err
		}
		scope := nbScope{Mode: scopeAccount, ID: nubiClient.AccountID}
		if len(args) == 0 {
			if scope, err = resolveScope(cmd, nubiClient.Client); err != nil {
				return err
			}
		}
		nubiClient.AccountID = ""
		if scope.IsAccount() {
			nubiClient.AccountID = scope.ID
		}
		nubiClient.Scope = scope.nubiScope()

		limit, _ := cmd.Flags().GetInt("limit")
		if limit <= 0 {
			limit = 10
		}

		history, err := nubiClient.ShowHistory(limit)
		if err != nil {
			return err
		}

		if format.GetFormat().Get() == "json" {
			format.GetFormat().Print(history)
			return nil
		}

		type row struct {
			ID        string
			UpdatedAt time.Time
			Scope     string
			Title     string
		}
		rows := make([]row, 0, len(history))
		for _, h := range history {
			label := h.ScopeLabel()
			if label == "" {
				label = scope.Label()
			}
			rows = append(rows, row{ID: h.ID, UpdatedAt: h.UpdatedAt, Scope: label, Title: h.Title})
		}
		format.GetFormat().Print(format.TabularData{
			Data: rows,
			Fields: []format.TableField{
				{Header: "ID", Field: "ID"},
				{Header: "UPDATED AT", Field: "UpdatedAt"},
				{Header: "SCOPE", Field: "Scope"},
				{Header: "TITLE", Field: "Title"},
			},
		})
		return nil
	},
}

func init() {
	nubiListCmd.Flags().IntVarP(&nubiListLimit, "limit", "l", 10, "Maximum number of conversations to return")
	nubiListCmd.Flags().String("scope", "", scopeFlagHelp)
	nubiCmd.AddCommand(nubiListCmd)
}
