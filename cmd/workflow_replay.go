package cmd

import (
	"fmt"
	"strings"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var workflowReplayCmd = &cobra.Command{
	Use:   "replay <workflow-id> <execution-id>",
	Short: "Replay a previous or failed workflow execution",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		workflowID, executionID := strings.TrimSpace(args[0]), strings.TrimSpace(args[1])
		if workflowID == "" || executionID == "" {
			return fmt.Errorf("workflow-id and execution-id cannot be empty")
		}
		accountID, err := resolveAccountID(cmd)
		if err != nil {
			return err
		}
		req := client.NewRequest(`
			mutation ReplayWorkflowExecution($request: WorkflowRetriggerRequest!) {
				workflow_replay_execution(request: $request) {
					id
					execution_id
				}
			}
		`)
		req.Var("request", map[string]any{
			"account_id":   accountID,
			"workflow_id":  workflowID,
			"execution_id": executionID,
		})

		var respData struct {
			WorkflowReplayExecution struct {
				WorkflowID  string `json:"id"`
				ExecutionID string `json:"execution_id"`
			} `json:"workflow_replay_execution"`
		}

		if err := client.Run(cmd.Context(), req, &respData); err != nil {
			return err
		}

		format.GetFormat().Print(respData.WorkflowReplayExecution)
		return nil
	},
}

func init() {
	workflowCmd.AddCommand(workflowReplayCmd)
	workflowReplayCmd.Flags().String("account-id", "", "Account ID (overrides profile)")
}
