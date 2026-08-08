package terminalapp

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestRunDisplaysFullHistoryWithoutCallingAgent(t *testing.T) {
	t.Parallel()

	chatter := &historyChatter{messages: []llm.Message{
		{
			Role:    llm.RoleUser,
			Content: "Tell me about the Aurora",
		},
		{
			Role:    llm.RoleAssistant,
			Content: "Checking ship data.",
			ToolCalls: []llm.ToolCall{{
				ID:        "call-1",
				Name:      "lookup_ship",
				Arguments: json.RawMessage(`{"name":"Aurora"}`),
			}},
		},
		{
			Role:       llm.RoleTool,
			Content:    `{"manufacturer":"RSI","crew":1}`,
			ToolCallID: "call-1",
		},
		{
			Role:    llm.RoleAssistant,
			Content: "The Aurora is manufactured by RSI.",
		},
	}}

	var output bytes.Buffer
	var errorOutput bytes.Buffer
	application, err := NewTerminalApp(
		testSessionFactory(chatter),
		Config{},
		strings.NewReader("history\nexit\n"),
		&output,
		&errorOutput,
	)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	if err := application.Run(context.Background()); err != nil {
		t.Fatalf("run app: %v", err)
	}

	if chatter.chatCalls != 0 {
		t.Fatalf("chat calls = %d, want 0", chatter.chatCalls)
	}
	if errorOutput.Len() != 0 {
		t.Fatalf("unexpected error output: %s", errorOutput.String())
	}

	rendered := output.String()
	boundary := strings.Repeat("=", 64)
	for _, expected := range []string{
		"==================== CHAT HISTORY ====================",
		"-------------------- [1] USER --------------------",
		"Content:\n" + boundary + "\nTell me about the Aurora\n" + boundary,
		"-------------------- [2] ASSISTANT --------------------",
		"Content:\n" + boundary + "\nChecking ship data.\n" + boundary,
		"-------------------- TOOL CALL 1 --------------------",
		"ID: call-1",
		"Name: lookup_ship",
		"Arguments:\n" + boundary + "\n{\n  \"name\": \"Aurora\"\n}\n" + boundary,
		"-------------------- [3] TOOL RESULT --------------------",
		"Tool Call ID: call-1",
		"Result:\n" + boundary + "\n{\n  \"manufacturer\": \"RSI\",\n  \"crew\": 1\n}\n" + boundary,
		"-------------------- [4] ASSISTANT --------------------",
		"Content:\n" + boundary + "\nThe Aurora is manufactured by RSI.\n" + boundary,
		"==================== END CHAT HISTORY ====================",
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("history output does not contain %q:\n%s", expected, rendered)
		}
	}
}

func TestWriteChatHistoryUsesTerminalColors(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer
	err := writeChatHistory(
		&output,
		[]llm.Message{
			{Role: llm.RoleUser, Content: "question"},
			{Role: llm.RoleAssistant, Content: "answer"},
			{Role: llm.RoleTool, Content: `{}`, ToolCallID: "call-1"},
		},
		terminalStyle{enabled: true},
	)
	if err != nil {
		t.Fatalf("write history: %v", err)
	}

	rendered := output.String()
	for _, expected := range []string{
		ansiBold + ansiCyan + "==================== CHAT HISTORY",
		ansiBold + ansiBlue + "-------------------- [1] USER",
		ansiBold + ansiGreen + "-------------------- [2] ASSISTANT",
		ansiBold + ansiYellow + "-------------------- [3] TOOL RESULT",
		ansiGray + strings.Repeat("=", 64) + ansiReset,
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("colored history does not contain %q:\n%q", expected, rendered)
		}
	}
}

type historyChatter struct {
	messages  []llm.Message
	chatCalls int
}

func (c *historyChatter) Chat(
	context.Context,
	string,
) (string, error) {
	c.chatCalls++
	return "", nil
}

func (c *historyChatter) History() []llm.Message {
	return append([]llm.Message(nil), c.messages...)
}
