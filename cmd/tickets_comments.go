package cmd

import (
	"context"
	"fmt"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/nudgebee/nbctl/pkg/format"
	"github.com/spf13/cobra"
)

type ticketRef struct {
	TicketID      string `json:"ticket_id"`
	Platform      string `json:"platform"`
	IntegrationID string `json:"integration_id"`
	AccountID     string `json:"account_id"`
	ScopeMode     string `json:"scope_mode"`
	EnvironmentID string `json:"environment_id"`
	ProjectKey    string `json:"project_key"`
}

type ticketComment struct {
	Author    string `json:"author"`
	Comment   string `json:"comment"`
	CreatedAt string `json:"created_at"`
}

// object is what the comment actions need to reach the ticket: the tracker it
// lives in and the account or scope it belongs to.
func (t ticketRef) object() (map[string]any, error) {
	object := map[string]any{
		"ticket_id":      t.TicketID,
		"source":         t.Platform,
		"integration_id": t.IntegrationID,
	}
	if t.ProjectKey != "" {
		object["project_key"] = t.ProjectKey
	}
	switch {
	case t.AccountID != "":
		object["account_id"] = t.AccountID
	case t.ScopeMode == "environment" && t.EnvironmentID != "":
		object["scope"] = map[string]any{"mode": "environment", "environment_id": t.EnvironmentID}
	case t.ScopeMode == "tenant":
		object["scope"] = map[string]any{"mode": "tenant"}
	default:
		// Tickets raised before scopes existed name neither.
		account := profileAccount().ID
		if account == "" {
			return nil, errNoAccount
		}
		object["account_id"] = account
	}
	return object, nil
}

// findTicket looks a ticket up by the id its tracker shows. Trackers reuse ids
// (GitHub issue 12 exists in every repo), so more than one match is refused
// rather than guessed.
func findTicket(ctx context.Context, c *client.Client, ticketID, integrationID, projectKey string) (ticketRef, error) {
	where := map[string]any{"ticket_id": map[string]any{"_eq": ticketID}}
	if integrationID != "" {
		where["integration_id"] = map[string]any{"_eq": integrationID}
	}
	if projectKey != "" {
		where["project_key"] = map[string]any{"_eq": projectKey}
	}

	req := client.NewRequest(`
		query FindTicket($where: TicketsWhereRequest!) {
			tickets_list(where: $where, limit: 50) {
				rows {
					ticket_id
					platform
					integration_id
					account_id
					scope_mode
					environment_id
					project_key
				}
			}
		}
	`)
	req.Var("where", where)

	var respData struct {
		TicketsList struct {
			Rows []ticketRef `json:"rows"`
		} `json:"tickets_list"`
	}
	if err := c.Run(ctx, req, &respData); err != nil {
		return ticketRef{}, fmt.Errorf("failed to look up ticket %s: %w", ticketID, err)
	}

	rows := respData.TicketsList.Rows
	if len(rows) == 0 {
		return ticketRef{}, fmt.Errorf("ticket %s not found", ticketID)
	}
	first := rows[0]
	for _, row := range rows[1:] {
		if row.IntegrationID != first.IntegrationID || row.ProjectKey != first.ProjectKey {
			return ticketRef{}, fmt.Errorf(
				"ticket %s exists in more than one place (%s %q, integration %s; %s %q, integration %s); pass --integration-id or --project-key",
				ticketID, first.Platform, first.ProjectKey, first.IntegrationID, row.Platform, row.ProjectKey, row.IntegrationID)
		}
	}
	return first, nil
}

func ticketFromFlags(cmd *cobra.Command, c *client.Client, ticketID string) (map[string]any, error) {
	integrationID, _ := cmd.Flags().GetString("integration-id")
	projectKey, _ := cmd.Flags().GetString("project-key")
	ticket, err := findTicket(cmd.Context(), c, ticketID, integrationID, projectKey)
	if err != nil {
		return nil, err
	}
	return ticket.object()
}

var ticketsCommentsCmd = &cobra.Command{
	Use:   "comments",
	Short: "Inspect and add comments to tickets",
}

var ticketsCommentsListCmd = &cobra.Command{
	Use:   "list <ticket-id>",
	Short: "List comments for a ticket",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c := client.NewClient()
		object, err := ticketFromFlags(cmd, c, args[0])
		if err != nil {
			return err
		}

		req := client.NewRequest(`
			query GetTicketComments($object: TicketGetCommentsObjectInput!) {
				ticket_get_comments(object: $object) {
					error
					comments {
						author
						comment
						created_at
					}
				}
			}
		`)
		req.Var("object", object)

		var respData struct {
			TicketGetComments struct {
				Error    string          `json:"error"`
				Comments []ticketComment `json:"comments"`
			} `json:"ticket_get_comments"`
		}
		if err := c.Run(cmd.Context(), req, &respData); err != nil {
			return err
		}
		if msg := respData.TicketGetComments.Error; msg != "" {
			return fmt.Errorf("failed to list comments: %s", msg)
		}

		format.GetFormat().Print(format.TabularData{
			Data: respData.TicketGetComments.Comments,
			Fields: []format.TableField{
				{Header: "Author", Field: "Author"},
				{Header: "Comment", Field: "Comment"},
				{Header: "Created At", Field: "CreatedAt"},
			},
		})
		return nil
	},
}

var ticketsCommentsAddCmd = &cobra.Command{
	Use:   "add <ticket-id> <comment-body>",
	Short: "Add a comment to a ticket",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		c := client.NewClient()
		object, err := ticketFromFlags(cmd, c, args[0])
		if err != nil {
			return err
		}
		object["comment"] = args[1]

		req := client.NewRequest(`
			mutation AddTicketComment($object: TicketAddCommentObjectInput!) {
				ticket_add_comment(object: $object) {
					ticket_id
					error
				}
			}
		`)
		req.Var("object", object)

		var respData struct {
			TicketAddComment struct {
				TicketID string `json:"ticket_id"`
				Error    string `json:"error"`
			} `json:"ticket_add_comment"`
		}
		if err := c.Run(cmd.Context(), req, &respData); err != nil {
			return err
		}
		// Some failures come back as a successful response that carries an error.
		if msg := respData.TicketAddComment.Error; msg != "" {
			return fmt.Errorf("failed to add comment: %s", msg)
		}

		if format.GetFormat().Get() == "json" {
			format.GetFormat().Print(map[string]any{"ticket_id": args[0], "added": true})
			return nil
		}
		_, _ = fmt.Fprintf(format.GetFormat().GetOutput(), "Comment added to ticket %s\n", args[0])
		return nil
	},
}

func init() {
	ticketsCmd.AddCommand(ticketsCommentsCmd)
	ticketsCommentsCmd.AddCommand(ticketsCommentsListCmd)
	ticketsCommentsCmd.AddCommand(ticketsCommentsAddCmd)
	for _, c := range []*cobra.Command{ticketsCommentsListCmd, ticketsCommentsAddCmd} {
		c.Flags().String("integration-id", "", "Ticket integration, when the same ticket id exists in several")
		c.Flags().String("project-key", "", "Project or repository, when the same ticket id exists in several")
	}
}
