package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
	sdk "github.com/openai/openai-go/v3"
)

func TestCompleteSendsRequestAndConvertsResponse_BitsUT(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(
		writer http.ResponseWriter,
		request *http.Request,
	) {
		if request.URL.Path != "/chat/completions" {
			t.Errorf("request path = %q", request.URL.Path)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		if got := request.Header.Get("HTTP-Referer"); got != "https://site.test" {
			t.Errorf("HTTP-Referer = %q", got)
		}
		if got := request.Header.Get("X-Title"); got != "Test App" {
			t.Errorf("X-Title = %q", got)
		}

		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if body["model"] != "test-model" {
			t.Errorf("model = %#v", body["model"])
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(writer, `{
			"id":"chatcmpl-test",
			"object":"chat.completion",
			"created":1,
			"model":"test-model",
			"choices":[{
				"index":0,
				"message":{
					"role":"assistant",
					"content":"checking",
					"tool_calls":[{
						"id":"call-1",
						"type":"function",
						"function":{"name":"lookup","arguments":"{\"id\":1}"}
					}]
				},
				"finish_reason":"tool_calls"
			}]
		}`)
	}))
	defer server.Close()

	client := NewClient(Config{
		APIKey:  "test-key",
		BaseURL: server.URL + "/",
		Model:   "test-model",
		AppName: "Test App",
		SiteURL: "https://site.test",
	})
	response, err := client.Complete(context.Background(), llm.ChatRequest{
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: "system"},
			{Role: llm.RoleUser, Content: "question"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
				ID:        "previous-call",
				Name:      "lookup",
				Arguments: json.RawMessage(`{"id":0}`),
			}}},
			{Role: llm.RoleTool, ToolCallID: "previous-call", Content: `{"ok":true}`},
		},
		Tools: []llm.ToolDefinition{{
			Name:        "lookup",
			Description: "look up an item",
			Parameters:  map[string]any{"type": "object"},
		}},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if response.Message.Content != "checking" || len(response.Message.ToolCalls) != 1 {
		t.Fatalf("response = %#v", response)
	}
	call := response.Message.ToolCalls[0]
	if call.ID != "call-1" || call.Name != "lookup" ||
		string(call.Arguments) != `{"id":1}` {
		t.Fatalf("tool call = %#v", call)
	}
}

func TestCompleteErrorPaths_BitsUT(t *testing.T) {
	t.Run("invalid request message", func(t *testing.T) {
		client := NewClient(Config{BaseURL: "https://example.test/", Model: "test"})
		_, err := client.Complete(context.Background(), llm.ChatRequest{
			Messages: []llm.Message{{Role: llm.Role("invalid")}},
		})
		if err == nil || !strings.Contains(err.Error(), "unsupported role") {
			t.Fatalf("Complete error = %v", err)
		}
	})

	t.Run("provider error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(
			writer http.ResponseWriter,
			_ *http.Request,
		) {
			http.Error(writer, "unavailable", http.StatusServiceUnavailable)
		}))
		defer server.Close()

		client := NewClient(Config{BaseURL: server.URL + "/", Model: "test"})
		_, err := client.Complete(context.Background(), llm.ChatRequest{})
		if err == nil || !strings.Contains(err.Error(), "chat completion") {
			t.Fatalf("Complete error = %v", err)
		}
	})

	t.Run("no choices", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(
			writer http.ResponseWriter,
			_ *http.Request,
		) {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(writer, `{
				"id":"chatcmpl-test",
				"object":"chat.completion",
				"created":1,
				"model":"test",
				"choices":[]
			}`)
		}))
		defer server.Close()

		client := NewClient(Config{BaseURL: server.URL + "/", Model: "test"})
		_, err := client.Complete(context.Background(), llm.ChatRequest{})
		if err == nil || !strings.Contains(err.Error(), "returned no choices") {
			t.Fatalf("Complete error = %v", err)
		}
	})
}

func TestMessageConversionValidation_BitsUT(t *testing.T) {
	for _, message := range []llm.Message{
		{Role: llm.RoleSystem, Content: "system"},
		{Role: llm.RoleUser, Content: "user"},
		{Role: llm.RoleAssistant, Content: "assistant"},
		{Role: llm.RoleTool, ToolCallID: "call-1", Content: "result"},
	} {
		if _, err := toSDKMessage(message); err != nil {
			t.Fatalf("toSDKMessage(%q): %v", message.Role, err)
		}
	}

	if _, err := toSDKMessage(llm.Message{Role: llm.RoleTool}); err == nil ||
		!strings.Contains(err.Error(), "tool call ID is required") {
		t.Fatalf("missing tool ID error = %v", err)
	}
	if _, err := toSDKMessage(llm.Message{Role: llm.Role("custom")}); err == nil ||
		!strings.Contains(err.Error(), "unsupported role") {
		t.Fatalf("unsupported role error = %v", err)
	}

	_, err := fromSDKMessage(sdk.ChatCompletionMessage{
		ToolCalls: []sdk.ChatCompletionMessageToolCallUnion{{
			ID:   "call-1",
			Type: "custom",
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported tool-call type") {
		t.Fatalf("fromSDKMessage error = %v", err)
	}
}
