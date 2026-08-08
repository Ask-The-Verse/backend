package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools"
)

func TestNewValidatesDependenciesAndConfiguration_BitsUT(t *testing.T) {
	tests := []struct {
		name      string
		client    llm.Client
		toolSet   ToolSet
		cfg       Config
		wantError string
	}{
		{
			name:      "missing client",
			toolSet:   &recordingToolSet{},
			cfg:       Config{SystemPrompt: "system", MaxToolRounds: 1},
			wantError: "LLM client is required",
		},
		{
			name:      "missing tool set",
			client:    &echoClient{},
			cfg:       Config{SystemPrompt: "system", MaxToolRounds: 1},
			wantError: "tool set is required",
		},
		{
			name:      "blank system prompt",
			client:    &echoClient{},
			toolSet:   &recordingToolSet{},
			cfg:       Config{SystemPrompt: " ", MaxToolRounds: 1},
			wantError: "system prompt is required",
		},
		{
			name:      "non-positive tool rounds",
			client:    &echoClient{},
			toolSet:   &recordingToolSet{},
			cfg:       Config{SystemPrompt: "system"},
			wantError: "max tool rounds must be positive",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewAgent(test.client, test.toolSet, test.cfg)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("New error = %v, want error containing %q", err, test.wantError)
			}
		})
	}
}

func TestAgentReportsStreamingSupport_BitsUT(t *testing.T) {
	nonStreaming, err := NewAgent(&echoClient{}, &recordingToolSet{}, Config{
		SystemPrompt:  "system",
		MaxToolRounds: 1,
	})
	if err != nil {
		t.Fatalf("create non-streaming agent: %v", err)
	}
	if nonStreaming.SupportsStreaming() {
		t.Fatal("non-streaming client reported streaming support")
	}

	streaming, err := NewAgent(&scriptedStreamingClient{}, &recordingToolSet{}, Config{
		SystemPrompt:  "system",
		MaxToolRounds: 1,
	})
	if err != nil {
		t.Fatalf("create streaming agent: %v", err)
	}
	if !streaming.SupportsStreaming() {
		t.Fatal("streaming client did not report streaming support")
	}
}

func TestAgentToolRoundAllowsFinalResponse_BitsUT(t *testing.T) {
	client := &sequenceClient{responses: []llm.ChatResponse{
		{Message: llm.Message{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{{
				ID:        "call-1",
				Name:      "lookup_ship",
				Arguments: json.RawMessage(`{"name":"Aurora"}`),
			}},
		}},
		{Message: llm.Message{Role: llm.RoleAssistant, Content: "final answer"}},
	}}
	toolSet := &recordingToolSet{}
	chatAgent, err := NewAgent(client, toolSet, Config{
		SystemPrompt:  "system",
		MaxToolRounds: 1,
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	answer, _, err := chatAgent.Chat(context.Background(), nil, "question")
	if err != nil {
		t.Fatalf("Chat after one allowed tool round: %v", err)
	}
	if answer != "final answer" {
		t.Fatalf("answer = %q, want final answer", answer)
	}
	if len(client.requests) != 2 {
		t.Fatalf("completion requests = %d, want 2", len(client.requests))
	}
}

func TestAgentDoesNotExecuteToolCallsBeyondLimit_BitsUT(t *testing.T) {
	client := &sequenceClient{responses: []llm.ChatResponse{
		{Message: llm.Message{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{{
				ID:        "call-1",
				Name:      "lookup_ship",
				Arguments: json.RawMessage(`{"name":"Aurora"}`),
			}},
		}},
		{Message: llm.Message{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{{
				ID:        "call-2",
				Name:      "lookup_ship",
				Arguments: json.RawMessage(`{"name":"Carrack"}`),
			}},
		}},
	}}
	toolSet := &recordingToolSet{}
	chatAgent := mustTestAgent(t, client, toolSet, 1)

	_, _, err := chatAgent.Chat(context.Background(), nil, "question")
	if err == nil || !strings.Contains(err.Error(), "tool-call limit reached") {
		t.Fatalf("Chat error = %v, want tool-call limit error", err)
	}
	if len(client.requests) != 2 {
		t.Fatalf("completion requests = %d, want 2", len(client.requests))
	}
	if toolSet.executeCalls != 1 {
		t.Fatalf("tool executions = %d, want 1", toolSet.executeCalls)
	}
}

func TestAgentChatErrorPaths_BitsUT(t *testing.T) {
	t.Run("blank input", func(t *testing.T) {
		chatAgent := mustTestAgent(t, &echoClient{}, &recordingToolSet{}, 1)
		_, _, err := chatAgent.Chat(context.Background(), nil, " ")
		if err == nil || !strings.Contains(err.Error(), "chat input is required") {
			t.Fatalf("Chat error = %v", err)
		}
	})

	t.Run("completion error", func(t *testing.T) {
		chatAgent := mustTestAgent(
			t,
			&sequenceClient{err: errors.New("provider unavailable")},
			&recordingToolSet{},
			1,
		)
		_, _, err := chatAgent.Chat(context.Background(), nil, "question")
		if err == nil || !strings.Contains(err.Error(), "provider unavailable") {
			t.Fatalf("Chat error = %v", err)
		}
	})

	t.Run("empty response", func(t *testing.T) {
		chatAgent := mustTestAgent(
			t,
			&sequenceClient{responses: []llm.ChatResponse{{
				Message: llm.Message{Role: llm.RoleAssistant},
			}}},
			&recordingToolSet{},
			1,
		)
		_, _, err := chatAgent.Chat(context.Background(), nil, "question")
		if err == nil || !strings.Contains(err.Error(), "empty response") {
			t.Fatalf("Chat error = %v", err)
		}
	})

	t.Run("tool failure becomes model-visible result", func(t *testing.T) {
		client := &sequenceClient{responses: []llm.ChatResponse{
			{Message: llm.Message{
				Role: llm.RoleAssistant,
				ToolCalls: []llm.ToolCall{{
					ID:        "call-1",
					Name:      "broken",
					Arguments: json.RawMessage(`{}`),
				}},
			}},
			{Message: llm.Message{Role: llm.RoleAssistant, Content: "recovered"}},
		}}
		chatAgent := mustTestAgent(t, client, errorToolSet{}, 2)
		answer, _, err := chatAgent.Chat(context.Background(), nil, "question")
		if err != nil {
			t.Fatalf("Chat: %v", err)
		}
		if answer != "recovered" {
			t.Fatalf("answer = %q", answer)
		}
		messages := client.requests[1].Messages
		if got := messages[len(messages)-1].Content; got != `{"error":"tool failed"}` {
			t.Fatalf("tool error result = %q", got)
		}
	})
}

func TestAgentChatStreamValidation_BitsUT(t *testing.T) {
	nonStreaming := mustTestAgent(t, &echoClient{}, &recordingToolSet{}, 1)
	if _, _, err := nonStreaming.ChatStream(
		context.Background(),
		nil,
		"question",
		func(string) error { return nil },
	); !errors.Is(err, llm.ErrStreamingUnsupported) {
		t.Fatalf("ChatStream error = %v, want ErrStreamingUnsupported", err)
	}

	streaming := mustTestAgent(t, &scriptedStreamingClient{}, &recordingToolSet{}, 1)
	if _, _, err := streaming.ChatStream(
		context.Background(),
		nil,
		"question",
		nil,
	); err == nil || !strings.Contains(err.Error(), "handler is required") {
		t.Fatalf("ChatStream error = %v", err)
	}
}

func TestConsumeStreamPropagatesFailuresAndCloses_BitsUT(t *testing.T) {
	t.Run("yield error", func(t *testing.T) {
		stream := &controlledStream{
			chunks:   []string{"delta"},
			response: llm.ChatResponse{Message: llm.Message{Content: "answer"}},
		}
		_, err := consumeStream(stream, func(string) error {
			return errors.New("writer failed")
		})
		if err == nil || !strings.Contains(err.Error(), "handle chat stream: writer failed") {
			t.Fatalf("consumeStream error = %v", err)
		}
		if !stream.closed {
			t.Fatal("stream was not closed")
		}
	})

	t.Run("stream error", func(t *testing.T) {
		stream := &controlledStream{streamErr: errors.New("source failed")}
		_, err := consumeStream(stream, func(string) error { return nil })
		if err == nil || err.Error() != "source failed" {
			t.Fatalf("consumeStream error = %v", err)
		}
	})

	t.Run("response error", func(t *testing.T) {
		stream := &controlledStream{responseErr: errors.New("response failed")}
		_, err := consumeStream(stream, func(string) error { return nil })
		if err == nil || err.Error() != "response failed" {
			t.Fatalf("consumeStream error = %v", err)
		}
	})

	t.Run("close error", func(t *testing.T) {
		stream := &controlledStream{
			response: llm.ChatResponse{Message: llm.Message{Content: "answer"}},
			closeErr: errors.New("close failed"),
		}
		_, err := consumeStream(stream, func(string) error { return nil })
		if err == nil || !strings.Contains(err.Error(), "close chat stream: close failed") {
			t.Fatalf("consumeStream error = %v", err)
		}
	})
}

func TestAgentHelpers_BitsUT(t *testing.T) {
	definitions := toLLMDefinitions([]tools.Definition{{
		Name:        "lookup",
		Description: "look up",
		Parameters:  map[string]any{"type": "object"},
	}})
	if len(definitions) != 1 || definitions[0].Name != "lookup" {
		t.Fatalf("definitions = %#v", definitions)
	}
	if got := toolErrorResult(errors.New("failed")); got != `{"error":"failed"}` {
		t.Fatalf("toolErrorResult = %q", got)
	}
}

func mustTestAgent(
	t *testing.T,
	client llm.Client,
	toolSet ToolSet,
	maxToolRounds int,
) *Agent {
	t.Helper()

	chatAgent, err := NewAgent(client, toolSet, Config{
		SystemPrompt:  "system",
		MaxToolRounds: maxToolRounds,
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	return chatAgent
}

type sequenceClient struct {
	responses []llm.ChatResponse
	requests  []llm.ChatRequest
	err       error
}

func (c *sequenceClient) Complete(
	_ context.Context,
	request llm.ChatRequest,
) (llm.ChatResponse, error) {
	c.requests = append(c.requests, request)
	if c.err != nil {
		return llm.ChatResponse{}, c.err
	}
	if len(c.responses) == 0 {
		return llm.ChatResponse{}, fmt.Errorf("response script exhausted")
	}
	response := c.responses[0]
	c.responses = c.responses[1:]
	return response, nil
}

type errorToolSet struct{}

func (errorToolSet) Definitions() []tools.Definition {
	return []tools.Definition{{
		Name:        "broken",
		Description: "always fails",
		Parameters:  map[string]any{"type": "object"},
	}}
}

func (errorToolSet) Execute(
	context.Context,
	string,
	json.RawMessage,
) (string, error) {
	return "", errors.New("tool failed")
}

type controlledStream struct {
	chunks      []string
	next        int
	current     llm.ChatStreamChunk
	response    llm.ChatResponse
	responseErr error
	streamErr   error
	closeErr    error
	closed      bool
}

func (s *controlledStream) Next() bool {
	if s.next >= len(s.chunks) {
		return false
	}
	s.current = llm.ChatStreamChunk{ContentDelta: s.chunks[s.next]}
	s.next++
	return true
}

func (s *controlledStream) Current() llm.ChatStreamChunk {
	return s.current
}

func (s *controlledStream) Response() (llm.ChatResponse, error) {
	return s.response, s.responseErr
}

func (s *controlledStream) Err() error {
	return s.streamErr
}

func (s *controlledStream) Close() error {
	s.closed = true
	return s.closeErr
}
