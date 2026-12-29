package cmd

import (
	"fmt"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var kgNodesCmd = &cobra.Command{
	Use:   "nodes",
	Short: "List and search Knowledge Graph service and resource nodes",
	RunE: func(cmd *cobra.Command, args []string) error {
		query, _ := cmd.Flags().GetString("query")
		nodeType, _ := cmd.Flags().GetString("type")
		namespace, _ := cmd.Flags().GetString("namespace")
		limit, _ := cmd.Flags().GetInt("limit")

		request := map[string]any{"limit": limit}
		if query != "" {
			request["name_pattern"] = "%" + escapeLike(query) + "%"
		}
		if nodeType != "" {
			request["node_types"] = []string{nodeType}
		}
		if namespace != "" {
			request["namespace"] = namespace
		}

		req := client.NewRequest(`
			query ListKgNodes($request: kg_search_nodes_input!) {
				kg_list_nodes(request: $request) {
					data {
						total_count
						nodes {
							id
							name
							node_type
							namespace
							cloud_account_id
						}
					}
				}
			}
		`)
		req.Var("request", request)

		var respData struct {
			KgListNodes struct {
				Data struct {
					TotalCount int `json:"total_count"`
					Nodes      []struct {
						ID        string `json:"id"`
						Name      string `json:"name"`
						Type      string `json:"node_type"`
						Namespace string `json:"namespace"`
						AccountID string `json:"cloud_account_id"`
					} `json:"nodes"`
				} `json:"data"`
			} `json:"kg_list_nodes"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			return err
		}
		result := respData.KgListNodes.Data

		format.GetFormat().Print(format.TabularData{
			Data: result.Nodes,
			Fields: []format.TableField{
				{Header: "Node ID", Field: "ID"},
				{Header: "Name", Field: "Name"},
				{Header: "Type", Field: "Type"},
				{Header: "Namespace", Field: "Namespace"},
				{Header: "Account ID", Field: "AccountID"},
			},
		})
		if result.TotalCount > len(result.Nodes) {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Showing %d of %d nodes; raise --limit or narrow with --query, --type or --namespace.\n", len(result.Nodes), result.TotalCount)
		}
		return nil
	},
}

func init() {
	kgCmd.AddCommand(kgNodesCmd)
	kgNodesCmd.Flags().String("query", "", "Filter nodes by name substring")
	kgNodesCmd.Flags().String("type", "", "Filter nodes by type, case-sensitive (e.g. Service, Pod, Database)")
	kgNodesCmd.Flags().String("namespace", "", "Filter nodes by namespace")
	kgNodesCmd.Flags().Int("limit", 50, "Maximum number of nodes to return")
}
