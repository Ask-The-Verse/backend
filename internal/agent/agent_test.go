package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools"
)

func TestChatDoesNotRetainConversationHistory(t *testing.T) {
	t.Parallel()

	client := &echoClient{}
	registry, err := tools.NewRegistry()
	if err != nil {
		t.Fatalf("create tool registry: %v", err)
	}
	chatAgent, err := NewAgent(client, registry, Config{
		SystemPrompt:  "system prompt",
		MaxToolRounds: 2,
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	answer, updatedHistory, err := chatAgent.Chat(context.Background(), nil, "first")
	if err != nil {
		t.Fatalf("complete first turn: %v", err)
	}
	if answer != "reply: first" {
		t.Fatalf("first answer = %q, want %q", answer, "reply: first")
	}
	assertHistory(t, updatedHistory, []llm.Message{
		{Role: llm.RoleUser, Content: "first"},
		{Role: llm.RoleAssistant, Content: "reply: first"},
	})

	answer, updatedHistory, err = chatAgent.Chat(context.Background(), nil, "second")
	if err != nil {
		t.Fatalf("complete second turn: %v", err)
	}
	if answer != "reply: second" {
		t.Fatalf("second answer = %q, want %q", answer, "reply: second")
	}
	assertHistory(t, updatedHistory, []llm.Message{
		{Role: llm.RoleUser, Content: "second"},
		{Role: llm.RoleAssistant, Content: "reply: second"},
	})

	requests := client.Requests()
	if len(requests) != 2 {
		t.Fatalf("request count = %d, want 2", len(requests))
	}
	for index, request := range requests {
		if len(request.Messages) != 2 {
			t.Fatalf("request %d message count = %d, want 2", index, len(request.Messages))
		}
		if request.Messages[0].Role != llm.RoleSystem ||
			request.Messages[0].Content != "system prompt" {
			t.Fatalf("request %d system message = %#v", index, request.Messages[0])
		}
	}
}

func TestChatStreamExecutesToolsAndReturnsHistory(t *testing.T) {
	t.Parallel()

	client := &scriptedStreamingClient{
		scripts: []streamScript{
			{
				deltas: []string{"Checking"},
				message: llm.Message{
					Role:    llm.RoleAssistant,
					Content: "Checking",
					ToolCalls: []llm.ToolCall{{
						ID:        "call-1",
						Name:      "lookup_ship",
						Arguments: json.RawMessage(`{"name":"Aurora"}`),
					}},
				},
			},
			{
				deltas: []string{"Final ", "answer"},
				message: llm.Message{
					Role:    llm.RoleAssistant,
					Content: "Final answer",
				},
			},
		},
	}
	toolSet := &recordingToolSet{}
	chatAgent, err := NewAgent(client, toolSet, Config{
		SystemPrompt:  "system prompt",
		MaxToolRounds: 2,
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}

	var streamed strings.Builder
	answer, history, err := chatAgent.ChatStream(
		context.Background(),
		nil,
		"find Aurora",
		func(delta string) error {
			streamed.WriteString(delta)
			return nil
		},
	)
	if err != nil {
		t.Fatalf("stream chat: %v", err)
	}
	if answer != "Final answer" {
		t.Fatalf("answer = %q, want %q", answer, "Final answer")
	}
	if streamed.String() != "CheckingFinal answer" {
		t.Fatalf("streamed content = %q", streamed.String())
	}
	if toolSet.executedName != "lookup_ship" ||
		string(toolSet.executedArguments) != `{"name":"Aurora"}` {
		t.Fatalf(
			"executed tool = %q(%s)",
			toolSet.executedName,
			toolSet.executedArguments,
		)
	}

	if len(history) != 4 {
		t.Fatalf("history length = %d, want 4: %#v", len(history), history)
	}
	if history[0].Role != llm.RoleUser || history[0].Content != "find Aurora" {
		t.Fatalf("user history = %#v", history[0])
	}
	if history[1].Role != llm.RoleAssistant ||
		len(history[1].ToolCalls) != 1 {
		t.Fatalf("tool-call history = %#v", history[1])
	}
	if history[2].Role != llm.RoleTool ||
		history[2].ToolCallID != "call-1" ||
		history[2].Content != `{"result":"ok"}` {
		t.Fatalf("tool-result history = %#v", history[2])
	}
	if history[3].Role != llm.RoleAssistant ||
		history[3].Content != "Final answer" {
		t.Fatalf("assistant history = %#v", history[3])
	}

	requests := client.Requests()
	if len(requests) != 2 {
		t.Fatalf("stream request count = %d, want 2", len(requests))
	}
	if len(requests[1].Messages) != 4 {
		t.Fatalf("second stream request messages = %#v", requests[1].Messages)
	}
}

func assertHistory(t *testing.T, got, want []llm.Message) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("history length = %d, want %d: %#v", len(got), len(want), got)
	}
	for index := range want {
		if got[index].Role != want[index].Role ||
			got[index].Content != want[index].Content {
			t.Fatalf("history[%d] = %#v, want %#v", index, got[index], want[index])
		}
	}
}

type echoClient struct {
	mu       sync.Mutex
	requests []llm.ChatRequest
}

func (c *echoClient) Complete(
	_ context.Context,
	request llm.ChatRequest,
) (llm.ChatResponse, error) {
	c.mu.Lock()
	c.requests = append(c.requests, llm.ChatRequest{
		Messages: append([]llm.Message(nil), request.Messages...),
		Tools:    append([]llm.ToolDefinition(nil), request.Tools...),
	})
	c.mu.Unlock()

	for index := len(request.Messages) - 1; index >= 0; index-- {
		if request.Messages[index].Role == llm.RoleUser {
			return llm.ChatResponse{Message: llm.Message{
				Role:    llm.RoleAssistant,
				Content: "reply: " + request.Messages[index].Content,
			}}, nil
		}
	}
	return llm.ChatResponse{}, fmt.Errorf("user message not found")
}

func (c *echoClient) Requests() []llm.ChatRequest {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]llm.ChatRequest(nil), c.requests...)
}

type streamScript struct {
	deltas  []string
	message llm.Message
	err     error
}

type scriptedStreamingClient struct {
	mu       sync.Mutex
	scripts  []streamScript
	next     int
	requests []llm.ChatRequest
}

func (c *scriptedStreamingClient) Complete(
	context.Context,
	llm.ChatRequest,
) (llm.ChatResponse, error) {
	return llm.ChatResponse{}, fmt.Errorf("unexpected synchronous completion")
}

func (c *scriptedStreamingClient) Stream(
	_ context.Context,
	request llm.ChatRequest,
) (llm.ChatStream, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.next >= len(c.scripts) {
		return nil, fmt.Errorf("stream script exhausted")
	}
	script := c.scripts[c.next]
	c.next++
	c.requests = append(c.requests, llm.ChatRequest{
		Messages: append([]llm.Message(nil), request.Messages...),
		Tools:    append([]llm.ToolDefinition(nil), request.Tools...),
	})
	return &scriptedStream{script: script}, nil
}

func (c *scriptedStreamingClient) Requests() []llm.ChatRequest {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]llm.ChatRequest(nil), c.requests...)
}

type scriptedStream struct {
	script  streamScript
	next    int
	current llm.ChatStreamChunk
}

func (s *scriptedStream) Next() bool {
	if s.next >= len(s.script.deltas) {
		return false
	}
	s.current = llm.ChatStreamChunk{
		ContentDelta: s.script.deltas[s.next],
	}
	s.next++
	return true
}

func (s *scriptedStream) Current() llm.ChatStreamChunk {
	return s.current
}

func (s *scriptedStream) Response() (llm.ChatResponse, error) {
	if s.next < len(s.script.deltas) {
		return llm.ChatResponse{}, fmt.Errorf("stream is not finished")
	}
	if s.script.err != nil {
		return llm.ChatResponse{}, s.script.err
	}
	return llm.ChatResponse{Message: s.script.message}, nil
}

func (s *scriptedStream) Err() error {
	return s.script.err
}

func (s *scriptedStream) Close() error {
	return nil
}

type recordingToolSet struct {
	executedName      string
	executedArguments json.RawMessage
	executeCalls      int
}

func (t *recordingToolSet) Definitions() []tools.Definition {
	return []tools.Definition{{
		Name:        "lookup_ship",
		Description: "Looks up a ship",
		Parameters: map[string]any{
			"type": "object",
		},
	}}
}

func (t *recordingToolSet) Execute(
	_ context.Context,
	name string,
	arguments json.RawMessage,
) (string, error) {
	t.executeCalls++
	t.executedName = name
	t.executedArguments = append(json.RawMessage(nil), arguments...)
	return `{"result":"ok"}`, nil
}
