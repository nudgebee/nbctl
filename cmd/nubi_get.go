package cmd

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
	"github.com/google/uuid"
	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/nudgebee/nbctl/pkg/nubi"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var nubiGetCmd = &cobra.Command{
	Use:   "get [conversation-id]",
	Short: "Get details of a specific conversation",
	Long:  `Retrieve all messages, sub-agent steps, tool calls, and details for a specific conversation ID or session ID.`,
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		var conversationID string
		if len(args) > 0 {
			conversationID = args[0]
		}

		sessionIDFlag, _ := cmd.Flags().GetString("session-id")
		if conversationID == "" && sessionIDFlag == "" {
			return fmt.Errorf("either conversation-id argument or --session-id flag must be provided")
		}

		// With no account configured, only a chat with no account (an
		// organisation or environment chat) can be read.
		accountID, _ := resolveAccountID(cmd)

		username := viper.GetString("username")
		if username == "" {
			return fmt.Errorf("username is required, please set it in your config file")
		}

		endpoint := viper.GetString("endpoint")
		sessionID := sessionIDFlag
		if sessionID == "" {
			sessionID = uuid.New().String()
		}

		nubiClient := nubi.New(client.NewClient(), accountID, username, sessionID, endpoint)
		nubiClient.ConversationID = conversationID

		ctx := cmd.Context()

		var details *nubi.ConversationDetails
		profileAccountID := accountID
		if accountID != "" {
			// A conversation not on the account may be a chat with no account:
			// read it with none, which matches only such a chat.
			found, err := nubiClient.GetConversationDetails(ctx)
			if err != nil {
				return fmt.Errorf("failed to get conversation details: %w", err)
			}
			if found != nil && found.Conversation.ID != "" {
				details = found
			} else {
				nubiClient.AccountID = ""
				accountID = ""
			}
		}
		targetID := conversationID
		if targetID == "" {
			var err error
			details, err = nubiClient.GetConversationDetails(ctx)
			if err != nil {
				return fmt.Errorf("failed to get conversation details: %w", err)
			}
			if details != nil && details.Conversation.ID != "" {
				targetID = details.Conversation.ID
			} else {
				return conversationNotFound(profileAccountID)
			}
		}

		if format.GetFormat().Get() == "json" {
			if details == nil {
				var err error
				details, err = nubiClient.GetConversationDetails(ctx)
				if err != nil {
					return fmt.Errorf("failed to get conversation details: %w", err)
				}
			}
			if details == nil || details.Conversation.ID == "" {
				return conversationNotFound(profileAccountID)
			}
			resolvedID := conversationID
			if details.Conversation.ID != "" {
				resolvedID = details.Conversation.ID
			}
			stats, _ := nubiClient.GetConversationStats(ctx, resolvedID)
			result := map[string]interface{}{
				"account_id":      accountID,
				"conversation_id": resolvedID,
				"session_id":      sessionID,
				"details":         details,
			}
			if stats != nil {
				result["stats"] = stats
			}
			format.GetFormat().Print(result)
			return nil
		}

		messages, err := nubiClient.SwitchToConversation(targetID)
		if err != nil {
			return fmt.Errorf("failed to retrieve conversation: %w", err)
		}

		out := format.GetFormat().GetOutput()
		borderStyle := lipgloss.NewStyle().BorderStyle(lipgloss.RoundedBorder()).Padding(0, 1)

		for _, msg := range messages {
			if msg.Role == "human" {
				_, _ = fmt.Fprintf(out, "\n>>> %s\n", msg.Message)
			} else {
				rendered, err := renderMarkdown(msg.Response)
				if err != nil {
					_, _ = fmt.Fprintln(out, msg.Response)
				} else {
					_, _ = fmt.Fprintln(out, borderStyle.Render(rendered))
				}
			}
		}

		if details == nil {
			var err error
			details, err = nubiClient.GetConversationDetails(ctx)
			if err != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "\nWarning: failed to retrieve tool executions: %v\n", err)
			}
		}

		if details != nil && len(details.ToolCalls) > 0 {
			_, _ = fmt.Fprintf(out, "\nTool Executions (%d):\n", len(details.ToolCalls))
			type toolRow struct {
				ToolName  string
				Status    string
				StartedAt string
				EndedAt   string
				Duration  string
			}
			var rows []toolRow
			for _, t := range details.ToolCalls {
				toolName, _ := t["tool_name"].(string)
				status, _ := t["status"].(string)
				if status == "" {
					status = "SUCCESS"
				}
				startedAt, _ := t["created_at"].(string)
				if startedAt == "" {
					startedAt = "-"
				}
				endedAt, _ := t["updated_at"].(string)
				if endedAt == "" {
					endedAt = "-"
				}
				duration, _ := t["duration"].(string)
				if duration == "" {
					duration = "-"
				}
				rows = append(rows, toolRow{
					ToolName:  toolName,
					Status:    status,
					StartedAt: startedAt,
					EndedAt:   endedAt,
					Duration:  duration,
				})
			}
			format.GetFormat().Print(format.TabularData{
				Data: rows,
				Fields: []format.TableField{
					{Header: "Tool Name", Field: "ToolName"},
					{Header: "Status", Field: "Status"},
					{Header: "Started At", Field: "StartedAt"},
					{Header: "Ended At", Field: "EndedAt"},
					{Header: "Duration", Field: "Duration"},
				},
			})
		}

		return nil
	},
}

func init() {
	nubiGetCmd.Flags().String("session-id", "", "Optional session ID if conversation details lookup by session is explicitly needed")
	nubiGetCmd.Flags().String("account-id", "", "Account ID to fetch the conversation from (overrides default profile)")
	nubiCmd.AddCommand(nubiGetCmd)
}

// conversationNotFound names where nubi get looked: the account, then the
// chats with no account (organisation and environment chats).
func conversationNotFound(accountID string) error {
	if accountID == "" {
		return fmt.Errorf("conversation not found among organisation and environment chats")
	}
	return fmt.Errorf("conversation not found for account %s or among organisation and environment chats", accountID)
}
