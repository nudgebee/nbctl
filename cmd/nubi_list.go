package cmd

import (
	"fmt"
	"strings"
	"time"

	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var nubiListLimit int

var nubiListCmd = &cobra.Command{
	Use:     "list [account-id]",
	Aliases: []string{"history"},
	Short:   "List conversation history",
	Long:    `Display recent conversation history with IDs, titles, and update timestamps.`,
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		noAccount, _ := cmd.Flags().GetBool("no-account")
		scopeValue, _ := cmd.Flags().GetString("scope")
		hasScope := strings.TrimSpace(scopeValue) != ""
		if (noAccount || hasScope) && len(args) > 0 {
			return fmt.Errorf("--no-account and --scope list chats with no account; don't name an account")
		}
		noAccount = noAccount || hasScope
		nubiClient, err := initNubiClientWithAccountRequirement(args, !noAccount)
		if err != nil {
			return err
		}
		if noAccount {
			nubiClient.AccountID = ""
			scope, err := resolveNubiScope(cmd, nubiClient.Client)
			if err != nil {
				return err
			}
			nubiClient.Scope = scope
		}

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

		if !noAccount {
			format.GetFormat().Print(format.TabularData{
				Data: history,
				Fields: []format.TableField{
					{Header: "ID", Field: "ID"},
					{Header: "UPDATED AT", Field: "UpdatedAt"},
					{Header: "TITLE", Field: "Title"},
				},
			})
			return nil
		}
		type scopedRow struct {
			ID        string
			UpdatedAt time.Time
			Scope     string
			Title     string
		}
		rows := make([]scopedRow, 0, len(history))
		for _, h := range history {
			rows = append(rows, scopedRow{ID: h.ID, UpdatedAt: h.UpdatedAt, Scope: h.ScopeLabel(), Title: h.Title})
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
	nubiListCmd.Flags().Bool("no-account", false, "List organisation and environment chats, which have no account")
	nubiListCmd.Flags().String("scope", "", "List only the organisation's chats (org) or one environment's (env:<name or id>); implies --no-account")
	nubiCmd.AddCommand(nubiListCmd)
}
