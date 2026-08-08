// Package llm defines provider-neutral chat completion contracts.
package llm

import (
	"context"
	"encoding/json"
	"errors"
)

var ErrStreamingUnsupported = errors.New("streaming is not supported")

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role       Role
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
}

type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

type ToolDefinition struct {
	Name        string
	Description string
	Parameters  map[string]any
}

type ChatRequest struct {
	Messages []Message
	Tools    []ToolDefinition
}

type ChatResponse struct {
	Message Message
}

type Client interface {
	Complete(ctx context.Context, request ChatRequest) (ChatResponse, error)
}

type ChatStreamChunk struct {
	ContentDelta string
}

// ChatStream exposes incremental text while retaining the assembled response
// needed for tool calls and conversation history. Response must be called only
// after Next returns false and Err returns nil.
type ChatStream interface {
	Next() bool
	Current() ChatStreamChunk
	Response() (ChatResponse, error)
	Err() error
	Close() error
}

type StreamingClient interface {
	Client
	Stream(ctx context.Context, request ChatRequest) (ChatStream, error)
}
