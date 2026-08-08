// Package conversation owns per-conversation state and synchronization.
package conversation

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

type Runner interface {
	Chat(
		ctx context.Context,
		history []llm.Message,
		input string,
	) (answer string, updatedHistory []llm.Message, err error)
}

type StreamingRunner interface {
	Runner
	ChatStream(
		ctx context.Context,
		history []llm.Message,
		input string,
		yield func(contentDelta string) error,
	) (answer string, updatedHistory []llm.Message, err error)
}

type streamingSupport interface {
	SupportsStreaming() bool
}

// Session binds conversation history to a stateless shared runner. Calls on
// one session are serialized, while separate sessions can run concurrently.
type Session struct {
	mu      sync.Mutex
	runner  Runner
	history []llm.Message
}

func NewSession(runner Runner) (*Session, error) {
	if runner == nil {
		return nil, fmt.Errorf("create conversation session: runner is required")
	}
	return &Session{runner: runner}, nil
}

func (s *Session) Chat(ctx context.Context, input string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	history := cloneMessages(s.history)
	answer, updatedHistory, err := s.runner.Chat(ctx, history, input)
	if err != nil {
		return "", err
	}

	s.history = cloneMessages(updatedHistory)
	return answer, nil
}

func (s *Session) History() []llm.Message {
	s.mu.Lock()
	defer s.mu.Unlock()

	return cloneMessages(s.history)
}

func (s *Session) SupportsStreaming() bool {
	runner, ok := s.runner.(StreamingRunner)
	if !ok {
		return false
	}
	if support, ok := runner.(streamingSupport); ok {
		return support.SupportsStreaming()
	}
	return true
}

func (s *Session) ChatStream(
	ctx context.Context,
	input string,
	yield func(contentDelta string) error,
) (string, error) {
	runner, ok := s.runner.(StreamingRunner)
	if !ok {
		return "", fmt.Errorf("%w: conversation runner", llm.ErrStreamingUnsupported)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	history := cloneMessages(s.history)
	answer, updatedHistory, err := runner.ChatStream(ctx, history, input, yield)
	if err != nil {
		return "", err
	}

	s.history = cloneMessages(updatedHistory)
	return answer, nil
}

func cloneMessages(messages []llm.Message) []llm.Message {
	if len(messages) == 0 {
		return nil
	}

	cloned := make([]llm.Message, len(messages))
	for messageIndex, message := range messages {
		cloned[messageIndex] = message
		if len(message.ToolCalls) == 0 {
			continue
		}

		cloned[messageIndex].ToolCalls = make([]llm.ToolCall, len(message.ToolCalls))
		for callIndex, call := range message.ToolCalls {
			cloned[messageIndex].ToolCalls[callIndex] = call
			cloned[messageIndex].ToolCalls[callIndex].Arguments = append(
				json.RawMessage(nil),
				call.Arguments...,
			)
		}
	}
	return cloned
}
