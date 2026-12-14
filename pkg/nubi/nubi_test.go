package nubi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nudgebee/nbctl/pkg/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestNubiClient(handler http.HandlerFunc) (*NubiClient, func()) {
	srv := httptest.NewServer(handler)
	c := client.NewClient(client.WithEndpoint(srv.URL), client.WithApiKey("sk-nb-test"))
	nubiClient := New(c, "test-account", "test-user", "test-session", srv.URL)
	return nubiClient, srv.Close
}

func TestNubiClient_GetConversationMessages(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_get_conversation_v3": map[string]any{
					"messages": []map[string]any{
						{"role": "user", "message": "hello"},
						{"role": "assistant", "response": "hi there"},
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	messages, err := c.GetConversationMessages("test-conversation")
	assert.NoError(t, err)
	assert.Len(t, messages, 2)
	assert.Equal(t, "user", messages[0].Role)
	assert.Equal(t, "hello", messages[0].Message)
	assert.Equal(t, "assistant", messages[1].Role)
	assert.Equal(t, "hi there", messages[1].Response)
}

func TestNubiClient_ShowHistory(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"llm_conversations": map[string]any{
					"rows": []map[string]any{
						{"id": "1", "title": "conv 1", "updated_at": "2023-01-01T12:00:00.000000"},
						{"id": "2", "title": "conv 2", "updated_at": "2023-01-02T12:00:00.000000"},
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	history, err := c.ShowHistory(2)
	assert.NoError(t, err)
	assert.Len(t, history, 2)
	assert.Equal(t, "1", history[0].ID)
	assert.Equal(t, "conv 1", history[0].Title)
	expectedTime, _ := time.Parse("2006-01-02T15:04:05.999999", "2023-01-01T12:00:00.000000")
	assert.Equal(t, expectedTime, history[0].UpdatedAt)
}

func TestNubiClient_TriggerInvestigation(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_execute_investigation": map[string]any{
					"data": "{}",
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	err := c.TriggerInvestigation(context.Background(), "test query")
	assert.NoError(t, err)
}

func TestNubiClient_SwitchToConversation(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_get_conversation_v3": map[string]any{
					"conversation": map[string]any{
						"id":         "test-conv",
						"session_id": "test-sess",
					},
					"messages": []map[string]any{},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	messages, err := c.SwitchToConversation("test-conv")
	assert.NoError(t, err)
	assert.Empty(t, messages)
	assert.Equal(t, "test-conv", c.ConversationID)
	assert.Equal(t, "test-sess", c.SessionID)
}

func TestNubiClient_GetConversation(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_get_conversation_v3": map[string]any{
					"conversation": map[string]any{
						"id":     "test-conv",
						"status": "COMPLETED",
					},
					"messages": []map[string]any{
						{
							"id":           "msg-1",
							"status":       "COMPLETED",
							"response":     "Final Response",
							"message_type": "generation",
						},
					},
					"agents":     []map[string]any{},
					"tool_calls": []map[string]any{},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	finalResponse, status, _, _, _, _, err := c.GetConversation(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, "Final Response", finalResponse)
	assert.Equal(t, "COMPLETED", status)
}

func TestNubiClient_GetConversation_ParameterIsolation(t *testing.T) {
	var capturedVars map[string]any

	handler := func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		capturedVars = reqBody.Variables

		resp := map[string]any{
			"data": map[string]any{
				"ai_get_conversation_v3": map[string]any{
					"conversation": map[string]any{
						"id":     "conv-resolved-123",
						"status": "COMPLETED",
					},
					"messages": []map[string]any{
						{
							"id":           "msg-1",
							"status":       "COMPLETED",
							"response":     "Done",
							"message_type": "generation",
						},
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	// 1. When ConversationID is empty, only sessionId should be sent
	c.ConversationID = ""
	c.SessionID = "sess-uuid-456"
	_, _, _, _, _, _, err := c.GetConversation(context.Background())
	require.NoError(t, err)
	request := capturedVars["request"].(map[string]any)
	assert.Equal(t, "sess-uuid-456", request["session_id"])
	assert.Nil(t, request["conversation_id"])
	assert.Equal(t, "test-account", request["account_id"])
	assert.Equal(t, "conv-resolved-123", c.ConversationID)

	// 2. Subsequent call now has ConversationID populated, only conversationId should be sent
	_, _, _, _, _, _, err = c.GetConversation(context.Background())
	require.NoError(t, err)
	request = capturedVars["request"].(map[string]any)
	assert.Equal(t, "conv-resolved-123", request["conversation_id"])
	assert.Nil(t, request["session_id"])
}

// captureVariables answers every request with resp and keeps the variables of the last one.
func captureVariables(t *testing.T, resp map[string]any, captured *map[string]any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		*captured = body.Variables
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}
}

// A chat with no account starts with its scope and no account_id; an account
// chat is unchanged.
func TestNubiClient_TriggerInvestigation_Scope(t *testing.T) {
	var vars map[string]any
	c, teardown := newTestNubiClient(captureVariables(t, map[string]any{"data": map[string]any{"ai_execute_investigation": map[string]any{}}}, &vars))
	defer teardown()

	require.NoError(t, c.TriggerInvestigation(context.Background(), "q"))
	assert.Equal(t, map[string]any{"account_id": "test-account", "query": "q", "session_id": "test-session", "async": true}, vars["request"])

	c.AccountID = ""
	c.Scope = &Scope{Mode: ScopeEnvironment, EnvironmentID: "env-1"}
	require.NoError(t, c.TriggerInvestigation(context.Background(), "q"))
	assert.Equal(t, map[string]any{
		"query": "q", "session_id": "test-session", "async": true,
		"config": map[string]any{"scope": map[string]any{"mode": "environment", "environment_id": "env-1"}},
	}, vars["request"])
}

// A chat with no account is read with no account_id.
func TestNubiClient_GetConversation_NoAccount(t *testing.T) {
	var vars map[string]any
	c, teardown := newTestNubiClient(captureVariables(t, map[string]any{"data": map[string]any{"ai_get_conversation_v3": map[string]any{}}}, &vars))
	defer teardown()
	c.AccountID = ""
	c.ConversationID = "conv-1"

	_, err := c.GetConversationMessages("conv-1")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"conversation_id": "conv-1"}, vars["request"])
}

func TestNubiClient_ShowHistory_NoAccount(t *testing.T) {
	var vars map[string]any
	c, teardown := newTestNubiClient(captureVariables(t, map[string]any{"data": map[string]any{"llm_conversations": map[string]any{"rows": []any{}}}}, &vars))
	defer teardown()
	c.AccountID = ""

	_, err := c.ShowHistory(5)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"_is_null": true}, vars["where"].(map[string]any)["account_id"])
}

// Usage metrics are read by account: a chat with no account asks for none.
func TestNubiClient_GetUsageMetrics_NoAccount(t *testing.T) {
	c, teardown := newTestNubiClient(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("no request expected")
	})
	defer teardown()
	c.AccountID = ""

	metrics, err := c.GetUsageMetrics(context.Background())
	require.NoError(t, err)
	assert.Empty(t, metrics)
}

func TestNubiClient_ConversationURL(t *testing.T) {
	c := New(nil, "acc-1", "u", "s", "https://app.example/")
	assert.Equal(t, "https://app.example/ask-nudgebee?conversation_id=c1&accountId=acc-1", c.ConversationURL("c1"))

	c.AccountID = ""
	c.Scope = &Scope{Mode: ScopeTenant}
	assert.Equal(t, "https://app.example/ask-nudgebee?conversation_id=c1&scope=tenant", c.ConversationURL("c1"))

	c.Scope = &Scope{Mode: ScopeEnvironment, EnvironmentID: "env-1"}
	assert.Equal(t, "https://app.example/ask-nudgebee?conversation_id=c1&scope=environment&environmentId=env-1", c.ConversationURL("c1"))
}

func TestNubiClient_SendFollowupResponse(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_get_followup_response": map[string]any{
					"data": "{}",
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()
	c.ConversationID = "test-conv"

	err := c.SendFollowupResponse(context.Background(), "test query", "agent-1", "msg-1")
	assert.NoError(t, err)
}

func TestNubiClient_StopConversation(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_cancel_investigation": map[string]any{
					"data": "{}",
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()
	c.ConversationID = "test-conv"

	c.StopConversation()
	// No error to assert, just ensuring it doesn't panic
}

func TestNubiClient_GetUsageMetrics(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_get_conversation_usage_metrics": map[string]any{
					"data": map[string]any{
						"conversation": map[string]any{
							"total_cost":          0.00123,
							"total_input_tokens":  100,
							"total_output_tokens": 200,
						},
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	metrics, err := c.GetUsageMetrics(context.Background())
	assert.NoError(t, err)
	assert.Equal(t, "Cost: $0.001230, Input Tokens: 100, Output Tokens: 200", metrics)
}

func TestNubiClient_AddBookmark(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_create_saved_conversation": map[string]any{
					"data": map[string]any{
						"success": true,
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	err := c.AddBookmark("test-conv")
	assert.NoError(t, err)
}

func TestNubiClient_RemoveBookmark(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_delete_saved_conversation": map[string]any{
					"data": "{}",
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	err := c.RemoveBookmark("test-conv")
	assert.NoError(t, err)
}

func TestNubiClient_ListBookmarks(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"llm_conversations": map[string]any{
					"rows": []map[string]any{
						{"id": "1", "title": "bookmark 1"},
						{"id": "2", "title": "bookmark 2"},
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	bookmarks, err := c.ListBookmarks()
	assert.NoError(t, err)
	assert.Len(t, bookmarks, 2)
	assert.Equal(t, "1", bookmarks[0].ID)
	assert.Equal(t, "bookmark 1", bookmarks[0].Title)
}

func TestNubiClient_ListAgents(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_list_agents": map[string]any{
					"data": json.RawMessage(`[{"name":"agent1","description":"desc1"}]`),
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	agents, err := c.ListAgents(context.Background())
	assert.NoError(t, err)
	assert.Len(t, agents, 1)
	assert.Equal(t, "agent1", agents[0].Name)
	assert.Equal(t, "desc1", agents[0].Description)
}

func TestNubiClient_ListAgents_Fallback(t *testing.T) {
	callCount := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount == 1 {
			resp := map[string]any{
				"errors": []map[string]any{
					{"message": "User does not have access"},
				},
			}
			require.NoError(t, json.NewEncoder(w).Encode(resp))
			return
		}
		resp := map[string]any{
			"data": map[string]any{
				"ai_list_agents": map[string]any{
					"data": json.RawMessage(`[{"name":"fallback-agent","description":"fallback-desc"}]`),
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()
	c.AccountID = "acc-restricted"

	agents, err := c.ListAgents(context.Background())
	assert.NoError(t, err)
	assert.Len(t, agents, 1)
	assert.Equal(t, "fallback-agent", agents[0].Name)
	assert.Equal(t, 2, callCount)
}

func TestNubiClient_ListAgents_Fallback_BothFail(t *testing.T) {
	callCount := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount == 1 {
			resp := map[string]any{
				"errors": []map[string]any{
					{"message": "User does not have access"},
				},
			}
			require.NoError(t, json.NewEncoder(w).Encode(resp))
			return
		}
		resp := map[string]any{
			"errors": []map[string]any{
				{"message": "server down"},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()
	c.AccountID = "acc-restricted"

	_, err := c.ListAgents(context.Background())
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "fallback error")
	assert.Equal(t, 2, callCount)
}

func TestNubiClient_ListTools(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_list_tools": map[string]any{
					"data": json.RawMessage(`[{"name":"tool1","description":"desc1"}]`),
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	tools, err := c.ListTools(context.Background())
	assert.NoError(t, err)
	assert.Len(t, tools, 1)
	assert.Equal(t, "tool1", tools[0].Name)
	assert.Equal(t, "desc1", tools[0].Description)
}

func TestNubiClient_ListTools_Fallback(t *testing.T) {
	callCount := 0
	handler := func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount == 1 {
			resp := map[string]any{
				"errors": []map[string]any{
					{"message": "access-denied to tools"},
				},
			}
			require.NoError(t, json.NewEncoder(w).Encode(resp))
			return
		}
		resp := map[string]any{
			"data": map[string]any{
				"ai_list_tools": map[string]any{
					"data": json.RawMessage(`[{"name":"fallback-tool","description":"fallback-tool-desc"}]`),
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()
	c.AccountID = "acc-restricted"

	tools, err := c.ListTools(context.Background())
	assert.NoError(t, err)
	assert.Len(t, tools, 1)
	assert.Equal(t, "fallback-tool", tools[0].Name)
	assert.Equal(t, 2, callCount)
}

func TestNubiClient_ListAgents_EmptyData(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_list_agents": map[string]any{},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	agents, err := c.ListAgents(context.Background())
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "returned no data")
	assert.Nil(t, agents)
}

func TestNubiClient_ListTools_NullData(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_list_tools": map[string]any{
					"data": nil,
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	tools, err := c.ListTools(context.Background())
	assert.NoError(t, err)
	assert.Nil(t, tools)
}

func TestNubiClient_ListWithAccountFallback_DisallowedQuery(t *testing.T) {
	c := &NubiClient{}
	_, err := c.listWithAccountFallback(context.Background(), "malicious_query")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid or disallowed query name")
}

func TestNubiClient_ListFunctions(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"llm_functions": map[string]any{
					"rows": []map[string]any{
						{"name": "func1", "description": "desc1"},
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()

	functions, err := c.ListFunctions()
	assert.NoError(t, err)
	assert.Len(t, functions, 1)
	assert.Equal(t, "func1", functions[0].Name)
	assert.Equal(t, "desc1", functions[0].Description)
}

func TestNubiClient_GetConversationDetails(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		resp := map[string]any{
			"data": map[string]any{
				"ai_get_conversation_v3": map[string]any{
					"conversation": map[string]any{
						"id":         "test-conv",
						"status":     "COMPLETED",
						"created_at": "2026-08-22T17:00:00Z",
						"updated_at": "2026-08-22T17:00:05Z",
					},
					"messages": []map[string]any{
						{
							"id":           "msg-1",
							"status":       "COMPLETED",
							"response":     "Found pods",
							"message_type": "generation",
							"created_at":   "2026-08-22T17:00:00Z",
							"updated_at":   "2026-08-22T17:00:05Z",
						},
					},
					"agents": []map[string]any{
						{
							"id":         "agent-1",
							"message_id": "msg-1",
							"agent_name": "k8s_agent",
							"status":     "COMPLETED",
							"thought":    "listing pods",
							"response":   "done",
							"created_at": "2026-08-22T17:00:00Z",
							"updated_at": "2026-08-22T17:00:04Z",
						},
					},
					"tool_calls": []map[string]any{
						{
							"id":         "tool-1",
							"agent_id":   "agent-1",
							"tool_name":  "k8s_get_pods",
							"parameters": `{"namespace":"default"}`,
							"status":     "SUCCESS",
							"thought":    "get all pods",
							"created_at": "2026-08-22T17:00:01Z",
							"updated_at": "2026-08-22T17:00:03Z",
						},
						{
							"id":         "tool-2",
							"agent_id":   "agent-1",
							"tool_name":  "logs_query",
							"parameters": `{"query":"error"}`,
							"status":     "SUCCESS",
							"thought":    "query logs",
							"created_at": "2026-08-22T17:00:01Z",
							"updated_at": "2026-08-22T17:00:04Z",
						},
					},
				},
			},
		}
		require.NoError(t, json.NewEncoder(w).Encode(resp))
	}

	c, teardown := newTestNubiClient(handler)
	defer teardown()
	c.ConversationID = "test-conv"

	details, err := c.GetConversationDetails(context.Background())
	assert.NoError(t, err)
	require.NotNil(t, details)
	assert.Equal(t, "test-conv", details.Conversation.ID)
	assert.Equal(t, "COMPLETED", details.Conversation.Status)
	require.NotNil(t, details.Conversation.CreatedAt)
	require.NotNil(t, details.Conversation.UpdatedAt)
	require.Len(t, details.Messages, 1)
	assert.Equal(t, "2026-08-22T17:00:00Z", details.Messages[0]["created_at"])
	assert.Equal(t, "2026-08-22T17:00:05Z", details.Messages[0]["updated_at"])
	require.Len(t, details.Agents, 1)
	assert.Equal(t, "listing pods", details.Agents[0]["thought"])
	assert.Equal(t, "2026-08-22T17:00:00Z", details.Agents[0]["created_at"])
	assert.Equal(t, "2026-08-22T17:00:04Z", details.Agents[0]["updated_at"])
	require.Len(t, details.ToolCalls, 2)

	tool1 := details.ToolCalls[0]
	assert.Equal(t, "tool-1", tool1["id"])
	assert.Equal(t, "k8s_get_pods", tool1["tool_name"])
	assert.Equal(t, "SUCCESS", tool1["status"])
	assert.Equal(t, "2026-08-22T17:00:01Z", tool1["created_at"])
	assert.Equal(t, "2026-08-22T17:00:03Z", tool1["updated_at"])
	assert.Equal(t, int64(2000), tool1["duration_ms"])
	assert.Equal(t, "2s", tool1["duration"])

	tool2 := details.ToolCalls[1]
	assert.Equal(t, "tool-2", tool2["id"])
	assert.Equal(t, "logs_query", tool2["tool_name"])
	assert.Equal(t, "SUCCESS", tool2["status"])
	assert.Equal(t, "2026-08-22T17:00:01Z", tool2["created_at"])
	assert.Equal(t, "2026-08-22T17:00:04Z", tool2["updated_at"])
	assert.Equal(t, int64(3000), tool2["duration_ms"])
	assert.Equal(t, "3s", tool2["duration"])
}

func TestNubiClient_GetConversationDetails_SessionID(t *testing.T) {
	t.Run("empty conversation and session IDs", func(t *testing.T) {
		c, teardown := newTestNubiClient(func(w http.ResponseWriter, r *http.Request) {})
		defer teardown()
		c.ConversationID = ""
		c.SessionID = ""

		details, err := c.GetConversationDetails(context.Background())
		assert.NoError(t, err)
		assert.Nil(t, details)
	})

	t.Run("lookup by session_id", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Variables map[string]any `json:"variables"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "sess-123", body.Variables["request"].(map[string]any)["session_id"])

			resp := map[string]any{
				"data": map[string]any{
					"ai_get_conversation_v3": map[string]any{
						"conversation": map[string]any{
							"id":     "conv-from-sess",
							"status": "COMPLETED",
						},
					},
				},
			}
			require.NoError(t, json.NewEncoder(w).Encode(resp))
		}

		c, teardown := newTestNubiClient(handler)
		defer teardown()
		c.ConversationID = ""
		c.SessionID = "sess-123"

		details, err := c.GetConversationDetails(context.Background())
		assert.NoError(t, err)
		require.NotNil(t, details)
		assert.Equal(t, "conv-from-sess", details.Conversation.ID)
	})

	t.Run("lookup by conversation_id fallback to session_id", func(t *testing.T) {
		callCount := 0
		handler := func(w http.ResponseWriter, r *http.Request) {
			callCount++
			var body struct {
				Variables map[string]any `json:"variables"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))

			if callCount == 1 {
				// First call with conversationId returns empty conversation
				assert.Equal(t, "conv-not-found", body.Variables["request"].(map[string]any)["conversation_id"])
				resp := map[string]any{
					"data": map[string]any{
						"ai_get_conversation_v3": map[string]any{
							"conversation": map[string]any{"id": ""},
						},
					},
				}
				require.NoError(t, json.NewEncoder(w).Encode(resp))
				return
			}

			// Second call with sessionId succeeds
			assert.Equal(t, "sess-fallback", body.Variables["request"].(map[string]any)["session_id"])
			resp := map[string]any{
				"data": map[string]any{
					"ai_get_conversation_v3": map[string]any{
						"conversation": map[string]any{
							"id":     "conv-found-by-session",
							"status": "COMPLETED",
						},
					},
				},
			}
			require.NoError(t, json.NewEncoder(w).Encode(resp))
		}

		c, teardown := newTestNubiClient(handler)
		defer teardown()
		c.ConversationID = "conv-not-found"
		c.SessionID = "sess-fallback"

		details, err := c.GetConversationDetails(context.Background())
		assert.NoError(t, err)
		require.NotNil(t, details)
		assert.Equal(t, "conv-found-by-session", details.Conversation.ID)
		assert.Equal(t, 2, callCount)
	})
}
