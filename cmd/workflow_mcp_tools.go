package cmd

import (
	"fmt"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var workflowMcpToolsCmd = &cobra.Command{
	Use:   "mcp-tools <integration-id>",
	Short: "List the tools an MCP integration offers to workflow steps",
	Long:  "List the tools an MCP integration offers to workflow steps. Find the id with `nbctl integrations list`.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		accountID, err := resolveAccountID(cmd)
		if err != nil {
			return err
		}

		req := client.NewRequest(`
			query ListWorkflowMcpTools($account_id: String!, $params: jsonb!) {
				workflow_list_mcp_tools(account_id: $account_id, params: $params) {
					tools {
						name
						description
					}
				}
			}
		`)
		req.Var("account_id", accountID)
		req.Var("params", map[string]any{"integration_id": args[0]})

		var respData struct {
			WorkflowListMcpTools struct {
				Tools []struct {
					Name        string `json:"name"`
					Description string `json:"description"`
				} `json:"tools"`
			} `json:"workflow_list_mcp_tools"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			return fmt.Errorf("%w (check that the MCP integration is linked to account %s and its server is reachable)", err, accountID)
		}

		format.GetFormat().Print(format.TabularData{
			Data: respData.WorkflowListMcpTools.Tools,
			Fields: []format.TableField{
				{Header: "Tool Name", Field: "Name"},
				{Header: "Description", Field: "Description"},
			},
		})
		return nil
	},
}

func init() {
	workflowCmd.AddCommand(workflowMcpToolsCmd)
	workflowMcpToolsCmd.Flags().String("account-id", "", "Account ID (overrides profile)")
}
