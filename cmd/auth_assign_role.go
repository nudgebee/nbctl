package cmd

import (
	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

var authAssignRoleCmd = &cobra.Command{
	Use:   "assign-role",
	Short: "Assign an organisation-wide role to a user group",
	Long: `Assign an organisation-wide role to a user group. Roles on a single account have been
retired; grant access to the integration in the web app instead.

` + noAPIKeyNote,
	RunE: func(cmd *cobra.Command, args []string) error {
		groupID, _ := cmd.Flags().GetString("group-id")
		role, _ := cmd.Flags().GetString("role")

		req := client.NewRequest(`
			mutation AssignGroupRole($role: auth_tenant_group_roles_upsert_one_input!) {
				userroles_upsert_group(role: $role) {
					status
					message
				}
			}
		`)
		req.Var("role", map[string]any{
			"group_id": groupID,
			"role":     role,
		})

		var respData struct {
			UserrolesUpsertGroup struct {
				Status  string `json:"status"`
				Message string `json:"message"`
			} `json:"userroles_upsert_group"`
		}
		if err := client.NewClient().Run(cmd.Context(), req, &respData); err != nil {
			return explainAPIKeyRefusal(err)
		}
		format.GetFormat().Print(struct {
			GroupID string `json:"group_id"`
			Role    string `json:"role"`
			Status  string `json:"status"`
			Message string `json:"message,omitempty"`
		}{groupID, role, respData.UserrolesUpsertGroup.Status, respData.UserrolesUpsertGroup.Message})
		return nil
	},
}

func init() {
	authCmd.AddCommand(authAssignRoleCmd)
	authAssignRoleCmd.Flags().String("group-id", "", "User Group ID (required)")
	authAssignRoleCmd.Flags().String("role", "", "Role name (e.g. tenant_admin) (required)")
	_ = authAssignRoleCmd.MarkFlagRequired("group-id")
	_ = authAssignRoleCmd.MarkFlagRequired("role")
}
