// Package agent orchestrates model calls and tool execution.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools"
)

type ToolSet interface {
	Definitions() []tools.Definition
	Execute(ctx context.Context, name string, arguments json.RawMessage) (string, error)
}

type Config struct {
	SystemPrompt  string
	MaxToolRounds int
}

type Agent struct {
	client          llm.Client
	tools           ToolSet
	systemPrompt    string
	maxToolRounds   int
	toolDefinitions []llm.ToolDefinition
}

func NewAgent(client llm.Client, toolSet ToolSet, cfg Config) (*Agent, error) {
	if client == nil {
		return nil, fmt.Errorf("create agent: LLM client is required")
	}
	if toolSet == nil {
		return nil, fmt.Errorf("create agent: tool set is required")
	}
	if strings.TrimSpace(cfg.SystemPrompt) == "" {
		return nil, fmt.Errorf("create agent: system prompt is required")
	}
	if cfg.MaxToolRounds <= 0 {
		return nil, fmt.Errorf("create agent: max tool rounds must be positive")
	}

	return &Agent{
		client:          client,
		tools:           toolSet,
		systemPrompt:    cfg.SystemPrompt,
		maxToolRounds:   cfg.MaxToolRounds,
		toolDefinitions: toLLMDefinitions(toolSet.Definitions()),
	}, nil
}

// Chat completes one user turn without retaining conversation state. The
// returned history excludes the system prompt and is safe to persist only when
// the call succeeds.
func (a *Agent) Chat(
	ctx context.Context,
	history []llm.Message,
	input string,
) (string, []llm.Message, error) {
	return a.runChat(ctx, history, input, func(
		ctx context.Context,
		request llm.ChatRequest,
	) (llm.Message, error) {
		response, err := a.client.Complete(ctx, request)
		if err != nil {
			return llm.Message{}, err
		}
		return response.Message, nil
	})
}

func (a *Agent) SupportsStreaming() bool {
	_, ok := a.client.(llm.StreamingClient)
	return ok
}

// ChatStream completes one user turn and sends each text delta to yield. Tool
// calls are assembled before execution, and the returned history is committed
// only after the final assistant message completes successfully.
func (a *Agent) ChatStream(
	ctx context.Context,
	history []llm.Message,
	input string,
	yield func(contentDelta string) error,
) (string, []llm.Message, error) {
	if yield == nil {
		return "", nil, fmt.Errorf("chat stream handler is required")
	}

	client, ok := a.client.(llm.StreamingClient)
	if !ok {
		return "", nil, fmt.Errorf("%w: LLM client", llm.ErrStreamingUnsupported)
	}

	return a.runChat(ctx, history, input, func(
		ctx context.Context,
		request llm.ChatRequest,
	) (llm.Message, error) {
		stream, err := client.Stream(ctx, request)
		if err != nil {
			return llm.Message{}, err
		}
		return consumeStream(stream, yield)
	})
}

type completeFunc func(
	ctx context.Context,
	request llm.ChatRequest,
) (llm.Message, error)

func (a *Agent) runChat(
	ctx context.Context,
	history []llm.Message,
	input string,
	complete completeFunc,
) (string, []llm.Message, error) {
	if strings.TrimSpace(input) == "" {
		return "", nil, fmt.Errorf("chat input is required")
	}

	// OPTIMIZE: pre-allocate conversation based on average tool call count
	conversation := make([]llm.Message, 0, len(history)+2)
	conversation = append(conversation, llm.Message{
		Role:    llm.RoleSystem,
		Content: a.systemPrompt,
	})
	conversation = append(conversation, history...)
	conversation = append(conversation, llm.Message{
		Role:    llm.RoleUser,
		Content: input,
	})

	for toolRound := 0; ; toolRound++ {
		message, err := complete(ctx, llm.ChatRequest{
			Messages: conversation,
			Tools:    a.toolDefinitions,
		})
		if err != nil {
			return "", nil, fmt.Errorf("complete chat: %w", err)
		}

		conversation = append(conversation, message)
		if len(message.ToolCalls) == 0 {
			if strings.TrimSpace(message.Content) == "" {
				return "", nil, fmt.Errorf("complete chat: model returned an empty response")
			}
			return message.Content, conversation[1:], nil
		}
		if toolRound >= a.maxToolRounds {
			return "", nil, fmt.Errorf("complete chat: tool-call limit reached")
		}

		for _, call := range message.ToolCalls {
			result, err := a.tools.Execute(ctx, call.Name, call.Arguments)
			if err != nil {
				result = toolErrorResult(err)
			}
			conversation = append(conversation, llm.Message{
				Role:       llm.RoleTool,
				Content:    result,
				ToolCallID: call.ID,
			})
		}
	}
}

func consumeStream(
	stream llm.ChatStream,
	yield func(contentDelta string) error,
) (message llm.Message, err error) {
	defer func() {
		if closeErr := stream.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("close chat stream: %w", closeErr)
		}
	}()

	for stream.Next() {
		if yieldErr := yield(stream.Current().ContentDelta); yieldErr != nil {
			return llm.Message{}, fmt.Errorf("handle chat stream: %w", yieldErr)
		}
	}
	if streamErr := stream.Err(); streamErr != nil {
		return llm.Message{}, streamErr
	}

	response, responseErr := stream.Response()
	if responseErr != nil {
		return llm.Message{}, responseErr
	}
	return response.Message, nil
}

func toLLMDefinitions(definitions []tools.Definition) []llm.ToolDefinition {
	result := make([]llm.ToolDefinition, 0, len(definitions))
	for _, definition := range definitions {
		result = append(result, llm.ToolDefinition{
			Name:        definition.Name,
			Description: definition.Description,
			Parameters:  definition.Parameters,
		})
	}
	return result
}

func toolErrorResult(err error) string {
	encoded, marshalErr := json.Marshal(map[string]string{"error": err.Error()})
	if marshalErr != nil {
		return `{"error":"tool execution failed"}`
	}
	return string(encoded)
}
