package cmd

import (
	"fmt"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

type kgGraphNode struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	AccountID string `json:"account_id,omitempty"`
}

type kgGraphEdge struct {
	SourceNodeID     string `json:"source_node_id"`
	DestNodeID       string `json:"dest_node_id"`
	RelationshipType string `json:"relationship_type"`
}

var kgGraphCmd = &cobra.Command{
	Use:   "graph <node-id>",
	Short: "Traverse dependency graph starting from a target node",
	Long:  "Show the relationships around a node. Find node ids with `nbctl kg nodes`.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		depth, _ := cmd.Flags().GetInt("depth")
		if depth < 1 {
			return fmt.Errorf("--depth must be at least 1")
		}

		req := client.NewRequest(`
			query GetKgGraph($request: kg_get_complete_graph_input!) {
				kg_get_complete_graph(request: $request) {
					data {
						nodes
						edges
					}
					hidden_nodes
				}
			}
		`)
		req.Var("request", map[string]any{
			"node_ids": []string{args[0]},
			"levels":   depth,
		})

		var respData struct {
			Graph struct {
				Data struct {
					Nodes []kgGraphNode `json:"nodes"`
					Edges []kgGraphEdge `json:"edges"`
				} `json:"data"`
				HiddenNodes int `json:"hidden_nodes"`
			} `json:"kg_get_complete_graph"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			return err
		}
		graph := respData.Graph

		if graph.HiddenNodes > 0 {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Note: %d node(s) are hidden because you do not have access to them.\n", graph.HiddenNodes)
		}

		if format.GetFormat().Get() == "json" {
			format.GetFormat().Print(graph.Data)
			return nil
		}

		names := make(map[string]string, len(graph.Data.Nodes))
		for _, n := range graph.Data.Nodes {
			names[n.ID] = n.Kind + "/" + n.Name
		}
		label := func(id string) string {
			if name, ok := names[id]; ok {
				return name
			}
			return id
		}

		type row struct{ Source, Relation, Target, TargetID string }
		rows := make([]row, 0, len(graph.Data.Edges))
		for _, e := range graph.Data.Edges {
			rows = append(rows, row{label(e.SourceNodeID), e.RelationshipType, label(e.DestNodeID), e.DestNodeID})
		}
		format.GetFormat().Print(format.TabularData{
			Data: rows,
			Fields: []format.TableField{
				{Header: "Source", Field: "Source"},
				{Header: "Relation", Field: "Relation"},
				{Header: "Target", Field: "Target"},
				{Header: "Target Node ID", Field: "TargetID"},
			},
		})
		return nil
	},
}

func init() {
	kgCmd.AddCommand(kgGraphCmd)
	kgGraphCmd.Flags().Int("depth", 2, "Traversal depth limit")
}
