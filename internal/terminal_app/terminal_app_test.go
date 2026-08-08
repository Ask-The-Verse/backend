package terminalapp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestRunUsesStreamingWhenEnabled(t *testing.T) {
	t.Parallel()

	chatter := &configurableChatter{supportsStreaming: true}
	output, errorOutput := runTestApp(t, chatter, Config{StreamChat: true})

	if chatter.streamCalls != 1 {
		t.Fatalf("stream calls = %d, want 1", chatter.streamCalls)
	}
	if chatter.chatCalls != 0 {
		t.Fatalf("chat calls = %d, want 0", chatter.chatCalls)
	}
	if !strings.Contains(output, "Assistant: streamed: hello\n") {
		t.Fatalf("output does not contain streamed answer:\n%s", output)
	}
	if errorOutput != "" {
		t.Fatalf("unexpected error output: %s", errorOutput)
	}
}

func TestRunUsesChatWhenStreamingDisabled(t *testing.T) {
	t.Parallel()

	chatter := &configurableChatter{supportsStreaming: true}
	output, errorOutput := runTestApp(t, chatter, Config{StreamChat: false})

	if chatter.chatCalls != 1 {
		t.Fatalf("chat calls = %d, want 1", chatter.chatCalls)
	}
	if chatter.streamCalls != 0 {
		t.Fatalf("stream calls = %d, want 0", chatter.streamCalls)
	}
	if !strings.Contains(output, "Assistant: sync: hello\n") {
		t.Fatalf("output does not contain synchronous answer:\n%s", output)
	}
	if errorOutput != "" {
		t.Fatalf("unexpected error output: %s", errorOutput)
	}
}

func TestRunColorsNormalChatAndLogsToolCalls(t *testing.T) {
	t.Parallel()

	chatter := &toolCallingChatter{}
	var output bytes.Buffer
	var errorOutput bytes.Buffer
	var logOutput bytes.Buffer
	application, err := NewTerminalApp(
		testSessionFactory(chatter),
		Config{Logger: slog.New(slog.NewTextHandler(&logOutput, nil))},
		strings.NewReader("hello\nexit\n"),
		&output,
		&errorOutput,
	)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	application.outputStyle = terminalStyle{enabled: true}
	if err := application.Run(context.Background()); err != nil {
		t.Fatalf("run app: %v", err)
	}

	rendered := output.String()
	for _, expected := range []string{
		ansiBold + ansiCyan + "Ask The Verse.",
		ansiBold + ansiBlue + "You [Chat 1]: " + ansiReset,
		ansiGray + "[tool] called lookup_ship (id: call-1)" + ansiReset,
		ansiGreen + "Assistant: final answer" + ansiReset,
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("colored chat does not contain %q:\n%q", expected, rendered)
		}
	}
	for _, expected := range []string{
		"msg=\"tool called\"",
		"tool=lookup_ship",
		"call_id=call-1",
	} {
		if !strings.Contains(logOutput.String(), expected) {
			t.Fatalf("application log does not contain %q:\n%s", expected, logOutput.String())
		}
	}
}

func TestRunColorsStreamingChat(t *testing.T) {
	t.Parallel()

	chatter := &configurableChatter{supportsStreaming: true}
	var output bytes.Buffer
	var errorOutput bytes.Buffer
	application, err := NewTerminalApp(
		testSessionFactory(chatter),
		Config{StreamChat: true},
		strings.NewReader("hello\nexit\n"),
		&output,
		&errorOutput,
	)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	application.outputStyle = terminalStyle{enabled: true}
	if err := application.Run(context.Background()); err != nil {
		t.Fatalf("run app: %v", err)
	}

	expected := ansiGreen + "Assistant: streamed: hello" + ansiReset
	if !strings.Contains(output.String(), expected) {
		t.Fatalf("colored stream does not contain %q:\n%q", expected, output.String())
	}
}

func TestRunWarnsAndFallsBackWhenStreamingUnsupported(t *testing.T) {
	t.Parallel()

	chatter := &configurableChatter{supportsStreaming: false}
	output, errorOutput := runTestApp(t, chatter, Config{StreamChat: true})

	if chatter.chatCalls != 1 {
		t.Fatalf("chat calls = %d, want 1", chatter.chatCalls)
	}
	if chatter.streamCalls != 0 {
		t.Fatalf("stream calls = %d, want 0", chatter.streamCalls)
	}
	if !strings.Contains(output, "Assistant: sync: hello\n") {
		t.Fatalf("output does not contain fallback answer:\n%s", output)
	}
	if count := strings.Count(errorOutput, "falling back to non-streaming chat"); count != 1 {
		t.Fatalf("fallback warning count = %d, want 1:\n%s", count, errorOutput)
	}
}

func TestRunFallsBackWhenStreamReturnsUnsupported(t *testing.T) {
	t.Parallel()

	chatter := &runtimeUnsupportedChatter{}
	output, errorOutput := runTestApp(t, chatter, Config{StreamChat: true})

	if chatter.streamCalls != 1 {
		t.Fatalf("stream calls = %d, want 1", chatter.streamCalls)
	}
	if chatter.chatCalls != 1 {
		t.Fatalf("chat calls = %d, want 1", chatter.chatCalls)
	}
	if !strings.Contains(output, "Assistant: sync: hello\n") {
		t.Fatalf("output does not contain fallback answer:\n%s", output)
	}
	if count := strings.Count(errorOutput, "falling back to non-streaming chat"); count != 1 {
		t.Fatalf("fallback warning count = %d, want 1:\n%s", count, errorOutput)
	}
}

func runTestApp(t *testing.T, chatter Chatter, cfg Config) (string, string) {
	t.Helper()

	var output bytes.Buffer
	var errorOutput bytes.Buffer
	application, err := NewTerminalApp(
		testSessionFactory(chatter),
		cfg,
		strings.NewReader("hello\nexit\n"),
		&output,
		&errorOutput,
	)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	if err := application.Run(context.Background()); err != nil {
		t.Fatalf("run app: %v", err)
	}
	return output.String(), errorOutput.String()
}

type configurableChatter struct {
	supportsStreaming bool
	chatCalls         int
	streamCalls       int
}

func (c *configurableChatter) SupportsStreaming() bool {
	return c.supportsStreaming
}

func (c *configurableChatter) Chat(
	_ context.Context,
	input string,
) (string, error) {
	c.chatCalls++
	return "sync: " + input, nil
}

func (c *configurableChatter) ChatStream(
	_ context.Context,
	input string,
	yield func(contentDelta string) error,
) (string, error) {
	c.streamCalls++
	for _, delta := range []string{"streamed: ", input} {
		if err := yield(delta); err != nil {
			return "", fmt.Errorf("yield stream: %w", err)
		}
	}
	return "streamed: " + input, nil
}

type runtimeUnsupportedChatter struct {
	chatCalls   int
	streamCalls int
}

func (c *runtimeUnsupportedChatter) Chat(
	_ context.Context,
	input string,
) (string, error) {
	c.chatCalls++
	return "sync: " + input, nil
}

func (c *runtimeUnsupportedChatter) ChatStream(
	context.Context,
	string,
	func(contentDelta string) error,
) (string, error) {
	c.streamCalls++
	return "", fmt.Errorf("%w: test runner", llm.ErrStreamingUnsupported)
}

type toolCallingChatter struct {
	messages []llm.Message
}

func (c *toolCallingChatter) Chat(
	_ context.Context,
	input string,
) (string, error) {
	c.messages = append(c.messages,
		llm.Message{Role: llm.RoleUser, Content: input},
		llm.Message{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{{
				ID:        "call-1",
				Name:      "lookup_ship",
				Arguments: json.RawMessage(`{"name":"Aurora"}`),
			}},
		},
		llm.Message{
			Role:       llm.RoleTool,
			Content:    `{"result":"ok"}`,
			ToolCallID: "call-1",
		},
		llm.Message{Role: llm.RoleAssistant, Content: "final answer"},
	)
	return "final answer", nil
}

func (c *toolCallingChatter) History() []llm.Message {
	return append([]llm.Message(nil), c.messages...)
}

func testSessionFactory(chatter Chatter) SessionFactory {
	return func() (Chatter, error) {
		return chatter, nil
	}
}
