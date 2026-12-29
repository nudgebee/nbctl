package cmd

import (
	"fmt"
	"strconv"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

type kgDependency struct {
	ID               int64  `json:"id"`
	SourceName       string `json:"source_name"`
	SourceNamespace  string `json:"source_namespace,omitempty"`
	SourceNodeType   string `json:"source_node_type"`
	DestName         string `json:"dest_name"`
	DestNamespace    string `json:"dest_namespace,omitempty"`
	DestNodeType     string `json:"dest_node_type"`
	RelationshipType string `json:"relationship_type"`
	ResolutionStatus string `json:"resolution_status"`
}

const kgDependencyFields = `
	id
	source_name
	source_namespace
	source_node_type
	dest_name
	dest_namespace
	dest_node_type
	relationship_type
	resolution_status
`

var kgDependenciesCmd = &cobra.Command{
	Use:   "dependencies",
	Short: "Inspect and manage manual dependency overrides",
}

var kgDependenciesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List manual dependency override rules",
	RunE: func(cmd *cobra.Command, args []string) error {
		request := map[string]any{}
		if status, _ := cmd.Flags().GetStringSlice("status"); len(status) > 0 {
			request["status_filter"] = status
		}

		req := client.NewRequest(`
			query ListManualDependencies($request: jsonb!) {
				kg_list_manual_dependencies(request: $request) {
					data {` + kgDependencyFields + `}
				}
			}
		`)
		req.Var("request", request)

		var respData struct {
			KgListManualDependencies struct {
				Data []kgDependency `json:"data"`
			} `json:"kg_list_manual_dependencies"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			return err
		}

		format.GetFormat().Print(format.TabularData{
			Data: respData.KgListManualDependencies.Data,
			Fields: []format.TableField{
				{Header: "ID", Field: "ID"},
				{Header: "Source", Field: "SourceName"},
				{Header: "Source Namespace", Field: "SourceNamespace"},
				{Header: "Relation", Field: "RelationshipType"},
				{Header: "Target", Field: "DestName"},
				{Header: "Target Namespace", Field: "DestNamespace"},
				{Header: "Status", Field: "ResolutionStatus"},
			},
		})
		return nil
	},
}

var kgDependenciesResolveCmd = &cobra.Command{
	Use:   "resolve <dependency-id>",
	Short: "Pin an existing manual dependency to exact graph nodes",
	Long: "Pin a manual dependency whose source or target matched no node, or several, to exact nodes.\n" +
		"Find dependency ids with `nbctl kg dependencies list` and node ids with `nbctl kg nodes`.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return fmt.Errorf("dependency id must be a positive number, got %q", args[0])
		}
		sourceNode, _ := cmd.Flags().GetString("source-node")
		targetNode, _ := cmd.Flags().GetString("target-node")
		if sourceNode == "" && targetNode == "" {
			return fmt.Errorf("pass --source-node, --target-node or both")
		}

		request := map[string]any{"id": id}
		if sourceNode != "" {
			request["source_node_id"] = sourceNode
		}
		if targetNode != "" {
			request["destination_node_id"] = targetNode
		}

		req := client.NewRequest(`
			mutation ResolveManualDependency($request: jsonb!) {
				kg_resolve_manual_dependency(request: $request) {
					data {` + kgDependencyFields + `}
				}
			}
		`)
		req.Var("request", request)

		var respData struct {
			KgResolveManualDependency struct {
				Data kgDependency `json:"data"`
			} `json:"kg_resolve_manual_dependency"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			return err
		}

		format.GetFormat().Print(respData.KgResolveManualDependency.Data)
		return nil
	},
}

func init() {
	kgCmd.AddCommand(kgDependenciesCmd)
	kgDependenciesCmd.AddCommand(kgDependenciesListCmd)
	kgDependenciesCmd.AddCommand(kgDependenciesResolveCmd)

	kgDependenciesListCmd.Flags().StringSlice("status", nil, "Only show these resolution statuses (e.g. source_unmatched)")
	kgDependenciesResolveCmd.Flags().String("source-node", "", "Node ID to use as the source")
	kgDependenciesResolveCmd.Flags().String("target-node", "", "Node ID to use as the target")
}
