package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestStreamAccumulatesContentAndToolCalls(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/chat/completions" {
			t.Errorf("request path = %q, want %q", request.URL.Path, "/chat/completions")
		}

		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		if streaming, _ := body["stream"].(bool); !streaming {
			t.Errorf("stream = %#v, want true", body["stream"])
		}

		writer.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1,"model":"test-model","choices":[{"index":0,"delta":{"role":"assistant","content":"Looking "},"finish_reason":""}]}`,
			`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1,"model":"test-model","choices":[{"index":0,"delta":{"content":"up"},"finish_reason":""}]}`,
			`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1,"model":"test-model","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call-1","type":"function","function":{"name":"lookup_ship","arguments":"{\"name\":"}}]},"finish_reason":""}]}`,
			`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1,"model":"test-model","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Aurora\"}"}}]},"finish_reason":""}]}`,
			`{"id":"chatcmpl-test","object":"chat.completion.chunk","created":1,"model":"test-model","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		} {
			if _, err := fmt.Fprintf(writer, "data: %s\n\n", event); err != nil {
				return
			}
		}
		_, _ = fmt.Fprint(writer, "data: [DONE]\n\n")
	}))
	defer server.Close()

	client := NewClient(Config{
		APIKey:  "test-key",
		BaseURL: server.URL + "/",
		Model:   "test-model",
	})
	stream, err := client.Stream(context.Background(), llm.ChatRequest{
		Messages: []llm.Message{{
			Role:    llm.RoleUser,
			Content: "Find the ship",
		}},
		Tools: []llm.ToolDefinition{{
			Name:        "lookup_ship",
			Description: "Looks up a ship",
			Parameters: map[string]any{
				"type": "object",
			},
		}},
	})
	if err != nil {
		t.Fatalf("create stream: %v", err)
	}
	defer stream.Close()

	var deltas []string
	for stream.Next() {
		deltas = append(deltas, stream.Current().ContentDelta)
	}
	if streamErr := stream.Err(); streamErr != nil {
		t.Fatalf("consume stream: %v", streamErr)
	}
	if !reflect.DeepEqual(deltas, []string{"Looking ", "up"}) {
		t.Fatalf("content deltas = %#v", deltas)
	}

	response, err := stream.Response()
	if err != nil {
		t.Fatalf("get assembled response: %v", err)
	}
	if response.Message.Content != "Looking up" {
		t.Fatalf("response content = %q, want %q", response.Message.Content, "Looking up")
	}
	if len(response.Message.ToolCalls) != 1 {
		t.Fatalf("tool call count = %d, want 1", len(response.Message.ToolCalls))
	}
	call := response.Message.ToolCalls[0]
	if call.ID != "call-1" || call.Name != "lookup_ship" ||
		string(call.Arguments) != `{"name":"Aurora"}` {
		t.Fatalf("assembled tool call = %#v", call)
	}
}
