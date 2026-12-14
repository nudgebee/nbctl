package nubi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/nudgebee/nbctl/pkg/client"
)

type NubiClient struct {
	Client         *client.Client
	AccountID      string
	Username       string
	SessionID      string
	ConversationID string
	Endpoint       string
	// Scope is set, and AccountID empty, for a chat with no account: an
	// organisation or environment chat.
	Scope *Scope
}

// Scope is what a chat with no account covers: the organisation (mode
// "tenant") or one environment (mode "environment").
type Scope struct {
	Mode          string `json:"mode"`
	EnvironmentID string `json:"environment_id,omitempty"`
}

const (
	ScopeTenant      = "tenant"
	ScopeEnvironment = "environment"
)

// ConversationURL is the app page of a conversation: by its account, or, for a
// chat with no account, by its scope, as the app's own links name it.
func (c *NubiClient) ConversationURL(conversationID string) string {
	link := fmt.Sprintf("%s/ask-nudgebee?conversation_id=%s", strings.TrimSuffix(c.Endpoint, "/"), url.QueryEscape(conversationID))
	switch {
	case c.AccountID != "":
		link += "&accountId=" + url.QueryEscape(c.AccountID)
	case c.Scope != nil && c.Scope.Mode == ScopeTenant:
		link += "&scope=tenant"
	case c.Scope != nil && c.Scope.Mode == ScopeEnvironment:
		link += "&scope=environment&environmentId=" + url.QueryEscape(c.Scope.EnvironmentID)
	}
	return link
}

// conversationRequest is an ai_get_conversation_v3 request. A chat with no
// account is read with no account_id: the server then matches only such a chat.
func (c *NubiClient) conversationRequest(conversationID, sessionID string) map[string]any {
	request := map[string]any{}
	if c.AccountID != "" {
		request["account_id"] = c.AccountID
	}
	if conversationID != "" {
		request["conversation_id"] = conversationID
	}
	if sessionID != "" {
		request["session_id"] = sessionID
	}
	return request
}

func New(client *client.Client, accountID, username, sessionID, endpoint string) *NubiClient {
	return &NubiClient{
		Client:    client,
		AccountID: accountID,
		Username:  username,
		SessionID: sessionID,
		Endpoint:  endpoint,
	}
}

type ConversationMessage struct {
	Role        string `json:"role"`
	Response    string `json:"response"`
	Message     string `json:"message"`
	MessageType string `json:"message_type"`
}

func (c *NubiClient) GetConversationMessages(conversationID string) ([]ConversationMessage, error) {
	req := client.NewRequest(`
		query GetLlmConversationMessages($request: AiGetConversationV3Request!) {
		  ai_get_conversation_v3(request: $request) {
			messages {
			  role
			  response
			  message
			  message_type
			}
		  }
		}
	`)
	req.Var("request", c.conversationRequest(conversationID, ""))

	var respData struct {
		AiGetConversationV3 struct {
			Messages []ConversationMessage `json:"messages"`
		} `json:"ai_get_conversation_v3"`
	}

	if err := c.Client.Run(context.Background(), req, &respData); err != nil {
		return nil, err
	}

	return respData.AiGetConversationV3.Messages, nil
}

func (c *NubiClient) SwitchToConversation(conversationID string) ([]ConversationMessage, error) {
	req := client.NewRequest(`
		query GetLlmConversationDetails($request: AiGetConversationV3Request!) {
		  ai_get_conversation_v3(request: $request) {
			conversation {
			  id
			  session_id
			}
			messages {
			  role
			  response
			  message
			  message_type
			}
		  }
		}
	`)
	req.Var("request", c.conversationRequest(conversationID, ""))

	var respData struct {
		AiGetConversationV3 struct {
			Conversation struct {
				ID        string `json:"id"`
				SessionID string `json:"session_id"`
			} `json:"conversation"`
			Messages []ConversationMessage `json:"messages"`
		} `json:"ai_get_conversation_v3"`
	}

	if err := c.Client.Run(context.Background(), req, &respData); err != nil {
		return nil, err
	}

	if respData.AiGetConversationV3.Conversation.ID == "" {
		return nil, fmt.Errorf("conversation not found")
	}

	c.ConversationID = respData.AiGetConversationV3.Conversation.ID
	c.SessionID = respData.AiGetConversationV3.Conversation.SessionID

	return respData.AiGetConversationV3.Messages, nil
}

type ConversationHistoryItem struct {
	ID        string
	Title     string
	UpdatedAt time.Time
	// ScopeMode is "tenant" or "environment" for a chat with no account.
	ScopeMode       string `json:",omitempty"`
	EnvironmentID   string `json:",omitempty"`
	EnvironmentName string `json:",omitempty"`
}

// ScopeLabel names where a chat with no account was asked: the organisation
// or an environment. It is empty for an account chat.
func (h ConversationHistoryItem) ScopeLabel() string {
	switch h.ScopeMode {
	case ScopeTenant:
		return "organisation"
	case ScopeEnvironment:
		name := h.EnvironmentName
		if name == "" {
			name = h.EnvironmentID
		}
		return "env:" + name
	}
	return ""
}

func (c *NubiClient) ShowHistory(limit int) ([]ConversationHistoryItem, error) {
	req := client.NewRequest(`
		query LlmConversationHistory($limit: Int!, $where: LlmConversationListWhereRequest!) {
		  llm_conversations: ai_list_conversations(where: $where, limit: $limit, offset: 0, order_by: [{column: "updated_at", order: desc}]) {
			rows {
			  id
			  title
			  updated_at
			  scope_mode
			  environment_id
			  environment_name
			}
		  }
		}
	`)
	req.Var("limit", limit)
	accountWhere := map[string]any{"_eq": c.AccountID}
	if c.AccountID == "" {
		// Organisation and environment chats: the ones with no account.
		accountWhere = map[string]any{"_is_null": true}
	}
	where := map[string]any{
		"account_id":    accountWhere,
		"source":        map[string]any{"_eq": "UserInvestigation"},
		"user_username": map[string]any{"_eq": c.Username},
	}
	if c.AccountID == "" && c.Scope != nil {
		// Only the organisation's chats, or only one environment's.
		where["scope_mode"] = map[string]any{"_eq": c.Scope.Mode}
		if c.Scope.Mode == ScopeEnvironment {
			where["environment_id"] = map[string]any{"_eq": c.Scope.EnvironmentID}
		}
	}
	req.Var("where", where)

	var respData struct {
		LlmConversations struct {
			Rows []struct {
				ID              string `json:"id"`
				Title           string `json:"title"`
				UpdatedAt       string `json:"updated_at"`
				ScopeMode       string `json:"scope_mode"`
				EnvironmentID   string `json:"environment_id"`
				EnvironmentName string `json:"environment_name"`
			} `json:"rows"`
		} `json:"llm_conversations"`
	}

	if err := c.Client.Run(context.Background(), req, &respData); err != nil {
		return nil, err
	}

	var history []ConversationHistoryItem
	for _, conv := range respData.LlmConversations.Rows {
		updatedAt, err := time.Parse(time.RFC3339, conv.UpdatedAt)
		if err != nil {
			updatedAt, _ = time.Parse("2006-01-02T15:04:05.999999", conv.UpdatedAt)
		}
		history = append(history, ConversationHistoryItem{
			ID:              conv.ID,
			Title:           conv.Title,
			UpdatedAt:       updatedAt,
			ScopeMode:       conv.ScopeMode,
			EnvironmentID:   conv.EnvironmentID,
			EnvironmentName: conv.EnvironmentName,
		})
	}

	return history, nil
}

func (c *NubiClient) TriggerInvestigation(ctx context.Context, query string) error {
	req := client.NewRequest(`
		mutation AiTriggerInvestigateResponse($request: AITriggerInvestigationRequest!) {
		  ai_execute_investigation(request: $request) {
			data {
			  agent_step_response
			  response
			  query
			  chain_name
			}
		  }
		}
	`)

	request := map[string]any{"query": query, "session_id": c.SessionID, "async": true}
	if c.AccountID != "" {
		request["account_id"] = c.AccountID
	} else if c.Scope != nil {
		// A new chat with no account names its scope; the server checks it.
		request["config"] = map[string]any{"scope": c.Scope}
	}
	req.Var("request", request)

	var respData any
	return c.Client.Run(ctx, req, &respData)
}

func (c *NubiClient) GetConversation(ctx context.Context) (string, string, string, string, string, string, error) {
	// ai_get_conversation_v3 returns a "conversation shell + flat messages/agents/tool_calls deltas".
	// We re-correlate the flat lists by ID to preserve the previous nested-traversal behavior.
	req := client.NewRequest(`
		query GetLlmConversation($request: AiGetConversationV3Request!) {
		  ai_get_conversation_v3(request: $request) {
			conversation {
			  id
			  status
			}
			messages {
			  id
			  status
			  response
			  message_type
			  message_config
			  parent_agent_id
			}
			agents {
			  id
			  message_id
			  agent_name
			  status
			  response
			}
			tool_calls {
			  agent_id
			  tool_name
			  parameters
			}
		  }
		}
	`)

	if c.ConversationID != "" {
		req.Var("request", c.conversationRequest(c.ConversationID, ""))
	} else {
		req.Var("request", c.conversationRequest("", c.SessionID))
	}

	var respData struct {
		AiGetConversationV3 struct {
			Conversation struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"conversation"`
			Messages []struct {
				ID            string `json:"id"`
				Status        string `json:"status"`
				Response      string `json:"response"`
				MessageType   string `json:"message_type"`
				MessageConfig string `json:"message_config"`
				ParentAgentID string `json:"parent_agent_id"`
			} `json:"messages"`
			Agents []struct {
				ID        string `json:"id"`
				MessageID string `json:"message_id"`
				AgentName string `json:"agent_name"`
				Status    string `json:"status"`
				Response  string `json:"response"`
			} `json:"agents"`
			ToolCalls []struct {
				AgentID    string `json:"agent_id"`
				ToolName   string `json:"tool_name"`
				Parameters string `json:"parameters"`
			} `json:"tool_calls"`
		} `json:"ai_get_conversation_v3"`
	}

	if err := c.Client.Run(ctx, req, &respData); err != nil {
		return "", "", "", "", "", "", err
	}

	conv := respData.AiGetConversationV3
	if conv.Conversation.ID == "" {
		return "", "IN_PROGRESS", "", "", "", "", nil // Not ready yet
	}

	c.ConversationID = conv.Conversation.ID

	// Filter messages to generation/followup, matching the prior query.
	type msgT = struct {
		ID            string
		Status        string
		Response      string
		MessageType   string
		MessageConfig string
		ParentAgentID string
	}
	var messages []msgT
	for _, m := range conv.Messages {
		if m.MessageType == "generation" || m.MessageType == "followup" {
			messages = append(messages, msgT{m.ID, m.Status, m.Response, m.MessageType, m.MessageConfig, m.ParentAgentID})
		}
	}
	if len(messages) == 0 {
		return "", conv.Conversation.Status, "", "", "", "", nil
	}

	// Index agents by message_id and tool_calls by agent_id.
	agentsByMsg := map[string][]struct {
		ID        string
		AgentName string
		Status    string
		Response  string
	}{}
	for _, a := range conv.Agents {
		agentsByMsg[a.MessageID] = append(agentsByMsg[a.MessageID], struct {
			ID        string
			AgentName string
			Status    string
			Response  string
		}{a.ID, a.AgentName, a.Status, a.Response})
	}
	toolsByAgent := map[string][]struct {
		ToolName   string
		Parameters string
	}{}
	for _, t := range conv.ToolCalls {
		toolsByAgent[t.AgentID] = append(toolsByAgent[t.AgentID], struct {
			ToolName   string
			Parameters string
		}{t.ToolName, t.Parameters})
	}

	var latestAgentName, latestToolName, latestToolParams string
	var waitingMessageID, waitingAgentID string
	finalResponse := ""

	// Find the latest "generation" message for finalResponse
	for i := len(messages) - 1; i >= 0; i-- {
		msg := messages[i]
		if msg.MessageType == "generation" {
			finalResponse = msg.Response
			if msg.Status == "WAITING" {
				waitingMessageID = msg.ID
				for _, a := range agentsByMsg[msg.ID] {
					if strings.EqualFold(a.Status, "waiting") {
						waitingAgentID = a.ID
					}
				}
			}
			break
		}
	}

	// Fallback: if no generation response, use the last agent of the last message.
	if finalResponse == "" {
		lastMessage := messages[len(messages)-1]
		agents := agentsByMsg[lastMessage.ID]
		if len(agents) > 0 {
			latestAgent := agents[len(agents)-1]
			latestAgentName = latestAgent.AgentName
			finalResponse = latestAgent.Response
			toolCalls := toolsByAgent[latestAgent.ID]
			if len(toolCalls) > 0 {
				latestTool := toolCalls[len(toolCalls)-1]
				latestToolName = latestTool.ToolName
				latestToolParams = latestTool.Parameters
			}
		}
	}

	var followupMessageConfig string
	if waitingAgentID != "" {
		for _, msg := range messages {
			if msg.MessageType == "followup" && msg.ParentAgentID == waitingAgentID {
				followupMessageConfig = msg.MessageConfig
				break
			}
		}
	}

	statusText := fmt.Sprintf("Agent: %s, Tool: %s, Action: %s", latestAgentName, latestToolName, latestToolParams)

	return finalResponse, conv.Conversation.Status, statusText, followupMessageConfig, waitingMessageID, waitingAgentID, nil
}

type ConversationSummary struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

type ConversationDetails struct {
	Conversation ConversationSummary `json:"conversation"`
	Messages     []map[string]any    `json:"messages,omitempty"`
	Agents       []map[string]any    `json:"agents,omitempty"`
	ToolCalls    []map[string]any    `json:"tool_calls,omitempty"`
}

func (c *NubiClient) GetConversationDetails(ctx context.Context) (*ConversationDetails, error) {
	if c.ConversationID != "" {
		return c.fetchWithFallback(ctx, c.ConversationID, "", "", c.SessionID)
	}
	if c.SessionID != "" {
		return c.fetchWithFallback(ctx, "", c.SessionID, c.SessionID, "")
	}
	return nil, nil
}

func (c *NubiClient) fetchWithFallback(ctx context.Context, primConv, primSess, fallConv, fallSess string) (*ConversationDetails, error) {
	details, err := c.fetchDetails(ctx, primConv, primSess)
	hasFallback := fallConv != "" || fallSess != ""
	if (err == nil && details != nil && details.Conversation.ID != "") || !hasFallback {
		return details, err
	}

	fallbackDetails, fallbackErr := c.fetchDetails(ctx, fallConv, fallSess)
	if fallbackErr == nil && fallbackDetails != nil && fallbackDetails.Conversation.ID != "" {
		return fallbackDetails, nil
	}
	if err != nil {
		return nil, err
	}
	return fallbackDetails, fallbackErr
}

func (c *NubiClient) fetchDetails(ctx context.Context, conversationID, sessionID string) (*ConversationDetails, error) {
	req := client.NewRequest(`
		query GetLlmConversationDetails($request: AiGetConversationV3Request!) {
		  ai_get_conversation_v3(request: $request) {
			conversation {
			  id
			  status
			  created_at
			  updated_at
			}
			messages {
			  id
			  status
			  response
			  message_type
			  message_config
			  parent_agent_id
			  created_at
			  updated_at
			}
			agents {
			  id
			  message_id
			  agent_name
			  status
			  thought
			  response
			  created_at
			  updated_at
			}
			tool_calls {
			  id
			  agent_id
			  tool_name
			  parameters
			  response
			  thought
			  status
			  created_at
			  updated_at
			}
		  }
		}
	`)

	req.Var("request", c.conversationRequest(conversationID, sessionID))

	var respData struct {
		AiGetConversationV3 struct {
			Conversation ConversationSummary `json:"conversation"`
			Messages     []struct {
				ID            string     `json:"id"`
				Status        string     `json:"status"`
				Response      string     `json:"response"`
				MessageType   string     `json:"message_type"`
				MessageConfig string     `json:"message_config"`
				ParentAgentID string     `json:"parent_agent_id"`
				CreatedAt     *time.Time `json:"created_at"`
				UpdatedAt     *time.Time `json:"updated_at"`
			} `json:"messages"`
			Agents []struct {
				ID        string     `json:"id"`
				MessageID string     `json:"message_id"`
				AgentName string     `json:"agent_name"`
				Status    string     `json:"status"`
				Thought   string     `json:"thought"`
				Response  string     `json:"response"`
				CreatedAt *time.Time `json:"created_at"`
				UpdatedAt *time.Time `json:"updated_at"`
			} `json:"agents"`
			ToolCalls []struct {
				ID         string     `json:"id"`
				AgentID    string     `json:"agent_id"`
				ToolName   string     `json:"tool_name"`
				Parameters string     `json:"parameters"`
				Response   string     `json:"response"`
				Thought    string     `json:"thought"`
				Status     string     `json:"status"`
				CreatedAt  *time.Time `json:"created_at"`
				UpdatedAt  *time.Time `json:"updated_at"`
			} `json:"tool_calls"`
		} `json:"ai_get_conversation_v3"`
	}

	if err := c.Client.Run(ctx, req, &respData); err != nil {
		return nil, err
	}

	conv := respData.AiGetConversationV3
	details := &ConversationDetails{
		Conversation: conv.Conversation,
	}

	for _, m := range conv.Messages {
		msgMap := map[string]any{
			"id":              m.ID,
			"status":          m.Status,
			"message_type":    m.MessageType,
			"parent_agent_id": m.ParentAgentID,
		}
		if m.CreatedAt != nil {
			msgMap["created_at"] = m.CreatedAt.Format(time.RFC3339Nano)
		}
		if m.UpdatedAt != nil {
			msgMap["updated_at"] = m.UpdatedAt.Format(time.RFC3339Nano)
		}
		if m.Response != "" {
			var respAny any
			trimmed := strings.TrimSpace(m.Response)
			if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Unmarshal([]byte(trimmed), &respAny) == nil {
				msgMap["response"] = respAny
			} else {
				msgMap["response"] = m.Response
			}
		}
		if m.MessageConfig != "" {
			var cfgAny any
			trimmed := strings.TrimSpace(m.MessageConfig)
			if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Unmarshal([]byte(trimmed), &cfgAny) == nil {
				msgMap["message_config"] = cfgAny
			} else {
				msgMap["message_config"] = m.MessageConfig
			}
		}
		details.Messages = append(details.Messages, msgMap)
	}

	for _, a := range conv.Agents {
		agentMap := map[string]any{
			"id":         a.ID,
			"message_id": a.MessageID,
			"agent_name": a.AgentName,
			"status":     a.Status,
		}
		if a.Thought != "" {
			agentMap["thought"] = a.Thought
		}
		if a.CreatedAt != nil {
			agentMap["created_at"] = a.CreatedAt.Format(time.RFC3339Nano)
		}
		if a.UpdatedAt != nil {
			agentMap["updated_at"] = a.UpdatedAt.Format(time.RFC3339Nano)
		}
		if a.Response != "" {
			var respAny any
			trimmed := strings.TrimSpace(a.Response)
			if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Unmarshal([]byte(trimmed), &respAny) == nil {
				agentMap["response"] = respAny
			} else {
				agentMap["response"] = a.Response
			}
		}
		details.Agents = append(details.Agents, agentMap)
	}

	for _, t := range conv.ToolCalls {
		toolMap := map[string]any{
			"id":        t.ID,
			"agent_id":  t.AgentID,
			"tool_name": t.ToolName,
			"status":    t.Status,
		}
		if t.CreatedAt != nil {
			toolMap["created_at"] = t.CreatedAt.Format(time.RFC3339Nano)
		}
		if t.UpdatedAt != nil {
			toolMap["updated_at"] = t.UpdatedAt.Format(time.RFC3339Nano)
		}
		if t.CreatedAt != nil && t.UpdatedAt != nil && !t.UpdatedAt.Before(*t.CreatedAt) {
			dur := t.UpdatedAt.Sub(*t.CreatedAt)
			toolMap["duration_ms"] = dur.Milliseconds()
			toolMap["duration"] = dur.String()
		}
		if t.Thought != "" {
			toolMap["thought"] = t.Thought
		}
		if t.Response != "" {
			var respAny any
			trimmed := strings.TrimSpace(t.Response)
			if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Unmarshal([]byte(trimmed), &respAny) == nil {
				toolMap["response"] = respAny
			} else {
				toolMap["response"] = t.Response
			}
		}
		if t.Parameters != "" {
			var paramsAny any
			trimmed := strings.TrimSpace(t.Parameters)
			if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Unmarshal([]byte(trimmed), &paramsAny) == nil {
				toolMap["parameters"] = paramsAny
			} else {
				toolMap["parameters"] = t.Parameters
			}
		}
		details.ToolCalls = append(details.ToolCalls, toolMap)
	}

	return details, nil
}

func (c *NubiClient) SendFollowupResponse(ctx context.Context, query, agentID, messageID string) error {
	req := client.NewRequest(`
		mutation AiFollowupResponse($accountId: String!, $query: String!, $conversationId: String!, $agentId: String!, $messageId: String!) {
		  ai_get_followup_response(request: {account_id: $accountId, query: $query, conversation_id: $conversationId, agent_id: $agentId, message_id: $messageId, async: true}) {
			data {
			  response
			}
		  }
		}
	`)

	req.Var("accountId", c.AccountID)
	req.Var("query", query)
	req.Var("conversationId", c.ConversationID)
	req.Var("agentId", agentID)
	req.Var("messageId", messageID)

	var respData any
	return c.Client.Run(ctx, req, &respData)
}

func (c *NubiClient) StopConversation() {
	if c.ConversationID == "" {
		return
	}

	req := client.NewRequest(`
		mutation AiStopInvestigation($accountId: String!, $conversationId: String!) {
		  ai_cancel_investigation(request: {account_id: $accountId, conversation_id: $conversationId}) {
			data
		  }
		}
	`)

	req.Var("accountId", c.AccountID)
	req.Var("conversationId", c.ConversationID)

	go func() {
		if err := c.Client.Run(context.Background(), req, nil); err != nil {
			fmt.Fprintf(os.Stderr, "Error stopping conversation: %v\n", err)
		}
		c.ConversationID = ""
		c.SessionID = ""
	}()
}

type ConversationStats map[string]any

func (c *NubiClient) GetConversationStats(ctx context.Context, conversationID string) (ConversationStats, error) {
	if c.AccountID == "" {
		// Usage metrics are read by account; a chat with no account has none.
		return nil, nil
	}
	req := client.NewRequest(`
		mutation GetConversationUsageMetrics($accountId: String!, $conversationId: String!) {
		  ai_get_conversation_usage_metrics(request: {account_id: $accountId, conversation_id: $conversationId}) {
			data
		  }
		}
	`)

	if conversationID == "" {
		conversationID = c.ConversationID
		if conversationID == "" {
			conversationID = c.SessionID
		}
	}
	req.Var("accountId", c.AccountID)
	req.Var("conversationId", conversationID)

	var respData struct {
		AiGetConversationUsageMetrics struct {
			Data struct {
				Conversation map[string]any `json:"conversation"`
			} `json:"data"`
		} `json:"ai_get_conversation_usage_metrics"`
	}

	if err := c.Client.Run(ctx, req, &respData); err != nil {
		return nil, err
	}

	return respData.AiGetConversationUsageMetrics.Data.Conversation, nil
}

func getFloat64FromMap(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch val := v.(type) {
			case float64:
				return val
			case int:
				return float64(val)
			case int64:
				return float64(val)
			}
		}
	}
	return 0
}

func getIntFromMap(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch val := v.(type) {
			case float64:
				return int(val)
			case int:
				return val
			case int64:
				return int(val)
			}
		}
	}
	return 0
}

func (c *NubiClient) GetUsageMetrics(ctx context.Context) (string, error) {
	stats, err := c.GetConversationStats(ctx, "")
	if err != nil || stats == nil {
		return "", err
	}
	cost := getFloat64FromMap(stats, "total_cost_usd", "total_cost")
	inputTokens := getIntFromMap(stats, "total_input_tokens")
	outputTokens := getIntFromMap(stats, "total_output_tokens")
	cachedTokens := getIntFromMap(stats, "total_cached_input_tokens")
	hitRate := getFloat64FromMap(stats, "total_cache_hit_rate_percentage")

	if cachedTokens > 0 {
		return fmt.Sprintf("Cost: $%.6f, Input Tokens: %d (Cached: %d, %.1f%%), Output Tokens: %d", cost, inputTokens, cachedTokens, hitRate, outputTokens), nil
	}
	return fmt.Sprintf("Cost: $%.6f, Input Tokens: %d, Output Tokens: %d", cost, inputTokens, outputTokens), nil
}

func (c *NubiClient) AddBookmark(conversationID string) error {
	req := client.NewRequest(`
		mutation SaveConversation($data: SaveLLMConversationRequest!) {
		  ai_create_saved_conversation(request: $data) {
			data {
			  success
			}
		  }
		}
	`)

	type SaveLLMConversationRequest struct {
		ConversationID string `json:"conversation_id"`
	}

	req.Var("data", SaveLLMConversationRequest{
		ConversationID: conversationID,
	})

	return c.Client.Run(context.Background(), req, nil)
}

func (c *NubiClient) RemoveBookmark(conversationID string) error {
	req := client.NewRequest(`
		mutation DeleteSavedConversation($data: DeleteLLMConversationRequest!) {
		  ai_delete_saved_conversation(request: $data) {
			data {
			  success
			}
		  }
		}
	`)

	type DeleteLLMConversationRequest struct {
		ConversationID string `json:"conversation_id"`
	}

	req.Var("data", DeleteLLMConversationRequest{
		ConversationID: conversationID,
	})
	return c.Client.Run(context.Background(), req, nil)
}

type BookmarkItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func (c *NubiClient) ListBookmarks() ([]BookmarkItem, error) {
	req := client.NewRequest(`
		query ListBookmarks($where: LlmConversationListWhereRequest!) {
		  llm_conversations: ai_list_conversations(where: $where, order_by: [{column: "updated_at", order: desc}]) {
			rows {
			  id
			  title
			}
		  }
		}
	`)
	req.Var("where", map[string]any{
		"account_id":    map[string]any{"_eq": c.AccountID},
		"source":        map[string]any{"_eq": "UserInvestigation"},
		"user_username": map[string]any{"_eq": c.Username},
		"is_saved":      map[string]any{"_eq": true},
	})

	var respData struct {
		LlmConversations struct {
			Rows []BookmarkItem `json:"rows"`
		} `json:"llm_conversations"`
	}

	if err := c.Client.Run(context.Background(), req, &respData); err != nil {
		return nil, err
	}

	return respData.LlmConversations.Rows, nil
}

type AgentItem struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Tools       []string `json:"tools"`
}

func isAccessDeniedError(err error) bool {
	if err == nil {
		return false
	}
	var gqlErrors client.GraphQLErrors
	if errors.As(err, &gqlErrors) {
		for _, ge := range gqlErrors {
			if strings.Contains(strings.ToLower(ge.Message), "user does not have access") ||
				strings.Contains(strings.ToLower(ge.Message), "access-denied") ||
				strings.Contains(strings.ToLower(ge.Message), "unauthorized") {
				return true
			}
			if len(ge.Extensions) > 0 {
				var ext struct {
					Code string `json:"code"`
				}
				if json.Unmarshal(ge.Extensions, &ext) == nil {
					if strings.EqualFold(ext.Code, "access-denied") || strings.EqualFold(ext.Code, "unauthorized") {
						return true
					}
				}
			}
		}
	}
	errStr := strings.ToLower(err.Error())
	return strings.Contains(errStr, "user does not have access") ||
		strings.Contains(errStr, "access-denied") ||
		strings.Contains(errStr, "unauthorized")
}

func (c *NubiClient) listWithAccountFallback(ctx context.Context, queryName string) (json.RawMessage, error) {
	switch queryName {
	case "ai_list_agents", "ai_list_tools":
		// Allowed query names
	default:
		return nil, fmt.Errorf("invalid or disallowed query name: %q", queryName)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	req := client.NewRequest(fmt.Sprintf(`
		query ($accountId: String!) {
		  %s(request: {account_id: $accountId}) {
			data
		  }
		}
	`, queryName))
	req.Var("accountId", c.AccountID)

	var respData map[string]struct {
		Data json.RawMessage `json:"data"`
	}

	if err := c.Client.Run(ctx, req, &respData); err != nil {
		if c.AccountID != "" && isAccessDeniedError(err) {
			reqFallback := client.NewRequest(fmt.Sprintf(`
				query {
				  %s(request: {account_id: ""}) {
					data
				  }
				}
			`, queryName))
			var respDataFallback map[string]struct {
				Data json.RawMessage `json:"data"`
			}
			if errFallback := c.Client.Run(ctx, reqFallback, &respDataFallback); errFallback == nil {
				res, ok := respDataFallback[queryName]
				if !ok || len(res.Data) == 0 {
					return nil, fmt.Errorf("fallback query %s returned no data", queryName)
				}
				return res.Data, nil
			} else {
				return nil, fmt.Errorf("%w (fallback error: %v)", err, errFallback)
			}
		}
		return nil, err
	}

	res, ok := respData[queryName]
	if !ok || len(res.Data) == 0 {
		return nil, fmt.Errorf("query %s returned no data", queryName)
	}
	return res.Data, nil
}

func (c *NubiClient) ListAgents(ctx context.Context) ([]AgentItem, error) {
	rawData, err := c.listWithAccountFallback(ctx, "ai_list_agents")
	if err != nil {
		return nil, err
	}
	if len(rawData) == 0 || string(rawData) == "null" {
		return nil, nil
	}
	var agents []AgentItem
	if err := json.Unmarshal(rawData, &agents); err != nil {
		return nil, fmt.Errorf("failed to unmarshal agents data: %w", err)
	}
	return agents, nil
}

type ToolItem struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
	NBToolType  string `json:"nb_tool_type"`
}

func (c *NubiClient) ListTools(ctx context.Context) ([]ToolItem, error) {
	rawData, err := c.listWithAccountFallback(ctx, "ai_list_tools")
	if err != nil {
		return nil, err
	}
	if len(rawData) == 0 || string(rawData) == "null" {
		return nil, nil
	}
	var tools []ToolItem
	if err := json.Unmarshal(rawData, &tools); err != nil {
		return nil, fmt.Errorf("failed to unmarshal tools data: %w", err)
	}
	return tools, nil
}

type FunctionItem struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Variables   []string `json:"variables"`
}

func (f *FunctionItem) UnmarshalJSON(data []byte) error {
	type Alias FunctionItem
	aux := &struct {
		*Alias
		RawVars any `json:"variables"`
	}{
		Alias: (*Alias)(f),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	switch v := aux.RawVars.(type) {
	case string:
		var slice []string
		if err := json.Unmarshal([]byte(v), &slice); err == nil {
			f.Variables = slice
		} else if v != "" {
			f.Variables = []string{v}
		}
	case []any:
		for _, item := range v {
			f.Variables = append(f.Variables, fmt.Sprintf("%v", item))
		}
	}
	return nil
}

func (c *NubiClient) ListFunctions() ([]FunctionItem, error) {
	req := client.NewRequest(`
		query GetFunctions($where: LlmFunctionsWhereRequest!) {
		  llm_functions: ai_list_functions(where: $where) {
			rows {
			  id
			  name
			  description
			  status
			  variables
			}
		  }
		}
	`)
	req.Var("where", map[string]any{
		"account_id": map[string]any{"_eq": c.AccountID},
	})

	var respData struct {
		LlmFunctions struct {
			Rows []FunctionItem `json:"rows"`
		} `json:"llm_functions"`
	}

	if err := c.Client.Run(context.Background(), req, &respData); err != nil {
		return nil, err
	}

	return respData.LlmFunctions.Rows, nil
}

func (c *NubiClient) DeleteConversation(ctx context.Context, conversationID string) error {
	req := client.NewRequest(`
		mutation DeleteLlmConversation($conversationId: String!) {
		  ai_delete_llm_conversation_by_id(request: {conversation_id: $conversationId}) {
			data
		  }
		}
	`)

	req.Var("conversationId", conversationID)

	var respData struct {
		AiDeleteLlmConversationById struct {
			Data any `json:"data"`
		} `json:"ai_delete_llm_conversation_by_id"`
	}

	return c.Client.Run(ctx, req, &respData)
}

type PlaybookItem struct {
	ID        string `json:"id"`
	AlertName string `json:"alert_name"`
	Source    string `json:"source"`
	Processor string `json:"processor"`
	UpdatedAt string `json:"updated_at"`
}

func (c *NubiClient) ListPlaybooks(ctx context.Context) ([]PlaybookItem, error) {
	req := client.NewRequest(`
		query ListPlaybooks($where: AgentPlaybookWhereRequest!) {
		  agents_list_playbooks(where: $where) {
			rows {
			  id
			  alert_name
			  source
			  processor
			  updated_at
			}
		  }
		}
	`)
	req.Var("where", map[string]any{
		"cloud_account_id": map[string]any{"_eq": c.AccountID},
	})

	var respData struct {
		AgentsListPlaybooks struct {
			Rows []PlaybookItem `json:"rows"`
		} `json:"agents_list_playbooks"`
	}

	if err := c.Client.Run(ctx, req, &respData); err != nil {
		return nil, err
	}

	return respData.AgentsListPlaybooks.Rows, nil
}
