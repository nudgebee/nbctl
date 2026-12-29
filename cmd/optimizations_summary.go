package cmd

import (
	"fmt"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var optimizationsSummaryCmd = &cobra.Command{
	Use:   "summary",
	Short: "Show summary of optimization recommendations grouped by category and status",
	Long: `Show how many recommendations there are, and what they would save, by category and
status. Covers every account you can read; pass --account-id for one.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		where := map[string]any{}
		accountID, _ := cmd.Flags().GetString("account-id")
		if accountID != "" {
			where["account_id"] = map[string]any{"_eq": accountID}
		}

		req := client.NewRequest(`
			query RecommendationGroupings($where: jsonb!) {
				recommendation_groupings_v2(where: $where) {
					rows {
						category
						status
						count
						sum_estimated_savings
					}
				}
			}
		`)
		req.Var("where", where)

		var respData struct {
			RecommendationGroupingsV2 struct {
				Rows []struct {
					Category            string  `json:"category"`
					Status              string  `json:"status"`
					Count               int     `json:"count"`
					SumEstimatedSavings float64 `json:"sum_estimated_savings"`
				} `json:"rows"`
			} `json:"recommendation_groupings_v2"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			if accountID == "" {
				return fmt.Errorf("%w (if this timed out, pass --account-id to summarise one account, or raise --http-timeout)", err)
			}
			return err
		}

		format.GetFormat().Print(format.TabularData{
			Data: respData.RecommendationGroupingsV2.Rows,
			Fields: []format.TableField{
				{Header: "Category", Field: "Category"},
				{Header: "Status", Field: "Status"},
				{Header: "Count", Field: "Count"},
				{Header: "Estimated Savings ($/mo)", Field: "SumEstimatedSavings"},
			},
		})
		return nil
	},
}

func init() {
	optimizationsCmd.AddCommand(optimizationsSummaryCmd)
	optimizationsSummaryCmd.Flags().String("account-id", "", "Only summarise this account")
}
