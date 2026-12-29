package cmd

import (
	"context"
	"fmt"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var sloCreateCmd = &cobra.Command{
	Use:   "create <availability|latency>",
	Short: "Create or update a workload's availability or latency SLO",
	Long: `Create or update a workload's availability or latency SLO. A workload has at most
one SLO of each kind, so this replaces the existing one.`,
	Example: `  nbctl slo create availability --workload checkout --namespace shop --target 99.9
  nbctl slo create latency --workload checkout --namespace shop --target 99 --threshold 500`,
	Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
	ValidArgs: []string{"availability", "latency"},
	RunE: func(cmd *cobra.Command, args []string) error {
		kind := args[0]
		target, _ := cmd.Flags().GetFloat64("target")
		threshold, _ := cmd.Flags().GetFloat64("threshold")
		workload, _ := cmd.Flags().GetString("workload")
		namespace, _ := cmd.Flags().GetString("namespace")

		if target <= 0 || target > 100 {
			return fmt.Errorf("--target is a percentage above 0 and up to 100, got %v", target)
		}
		if kind == "latency" && threshold <= 0 {
			return fmt.Errorf("a latency SLO needs --threshold, in milliseconds")
		}
		accountID, err := resolveAccountID(cmd)
		if err != nil {
			return err
		}

		c := client.NewClient()
		workloadID, err := findWorkloadID(cmd.Context(), c, accountID, namespace, workload)
		if err != nil {
			return err
		}

		config := map[string]any{
			"name":    kind,
			"goal":    target / 100, // the server keeps the goal as a fraction
			"enabled": true,
		}
		if kind == "latency" {
			config["threshold"] = threshold
		}

		req := client.NewRequest(`
			mutation CreateSloConfig($request: SLOCreateRequest!) {
				slo_config_create(request: $request) {
					data {
						success
					}
				}
			}
		`)
		req.Var("request", map[string]any{
			"cloud_account_id": accountID,
			"workload_id":      workloadID,
			"workload_name":    workload,
			"namespace":        namespace,
			"config":           []map[string]any{config},
		})

		var respData struct {
			SloConfigCreate struct {
				Data struct {
					Success bool `json:"success"`
				} `json:"data"`
			} `json:"slo_config_create"`
		}
		if err := c.Run(cmd.Context(), req, &respData); err != nil {
			return err
		}
		if !respData.SloConfigCreate.Data.Success {
			return fmt.Errorf("the server did not save the %s SLO for %s/%s", kind, namespace, workload)
		}

		if format.GetFormat().Get() == "json" {
			format.GetFormat().Print(respData.SloConfigCreate.Data)
			return nil
		}
		_, _ = fmt.Fprintf(format.GetFormat().GetOutput(), "Saved the %s SLO for %s/%s (target %v%%)\n", kind, namespace, workload, target)
		return nil
	},
}

func findWorkloadID(ctx context.Context, c *client.Client, accountID, namespace, name string) (string, error) {
	req := client.NewRequest(`
		query FindWorkload($where: jsonb!) {
			k8s_workloads_v2(where: $where, limit: 2) {
				rows {
					resource_id
					kind
				}
			}
		}
	`)
	req.Var("where", map[string]any{
		"account_id": map[string]any{"_eq": accountID},
		"namespace":  map[string]any{"_eq": namespace},
		"name":       map[string]any{"_eq": name},
		"is_active":  map[string]any{"_eq": true},
	})
	var respData struct {
		Workloads struct {
			Rows []struct {
				ResourceID string `json:"resource_id"`
				Kind       string `json:"kind"`
			} `json:"rows"`
		} `json:"k8s_workloads_v2"`
	}
	if err := c.Run(ctx, req, &respData); err != nil {
		return "", fmt.Errorf("failed to look up workload %s/%s: %w", namespace, name, err)
	}
	rows := respData.Workloads.Rows
	switch len(rows) {
	case 0:
		return "", fmt.Errorf("no running workload %s/%s in account %s", namespace, name, accountID)
	case 1:
		return rows[0].ResourceID, nil
	default:
		return "", fmt.Errorf("%s/%s is both a %s and a %s; the SLO cannot tell them apart by name", namespace, name, rows[0].Kind, rows[1].Kind)
	}
}

func init() {
	sloCmd.AddCommand(sloCreateCmd)
	sloCreateCmd.Flags().Float64("target", 99.9, "SLO target percentage (e.g. 99.9)")
	sloCreateCmd.Flags().Float64("threshold", 0, "Latency threshold in milliseconds (latency SLO only)")
	sloCreateCmd.Flags().String("workload", "", "Workload name (required)")
	sloCreateCmd.Flags().String("namespace", "", "Workload namespace (required)")
	sloCreateCmd.Flags().String("account-id", "", "Account ID (overrides profile)")
	_ = sloCreateCmd.MarkFlagRequired("workload")
	_ = sloCreateCmd.MarkFlagRequired("namespace")
}
