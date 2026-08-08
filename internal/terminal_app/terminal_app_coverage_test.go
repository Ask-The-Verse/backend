package terminalapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestNewValidatesInputs_BitsUT(t *testing.T) {
	validChatter := &configurableChatter{}
	validReader := strings.NewReader("")
	validWriter := &bytes.Buffer{}

	tests := []struct {
		name        string
		chatter     Chatter
		input       io.Reader
		output      io.Writer
		errorOutput io.Writer
		wantError   string
	}{
		{
			name:        "missing session factory",
			input:       validReader,
			output:      validWriter,
			errorOutput: validWriter,
			wantError:   "session factory is required",
		},
		{
			name:        "missing input",
			chatter:     validChatter,
			output:      validWriter,
			errorOutput: validWriter,
			wantError:   "input and output streams are required",
		},
		{
			name:        "missing output",
			chatter:     validChatter,
			input:       validReader,
			errorOutput: validWriter,
			wantError:   "input and output streams are required",
		},
		{
			name:      "missing error output",
			chatter:   validChatter,
			input:     validReader,
			output:    validWriter,
			wantError: "input and output streams are required",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var factory SessionFactory
			if test.chatter != nil {
				factory = testSessionFactory(test.chatter)
			}
			_, err := NewTerminalApp(
				factory,
				Config{},
				test.input,
				test.output,
				test.errorOutput,
			)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("New error = %v, want error containing %q", err, test.wantError)
			}
		})
	}
}

func TestStreamReturnsFinalOutputErrors_BitsUT(t *testing.T) {
	t.Run("streamed answer terminator", func(t *testing.T) {
		writer := &failOnWrite{failAt: 3}
		application := &TerminalApp{
			output:      writer,
			outputStyle: terminalStyle{},
		}
		chatter := directStreamingChatter{
			deltas: []string{"answer"},
			answer: "answer",
		}

		unsupported, err := application.stream(
			context.Background(),
			chatter,
			"question",
		)
		if unsupported {
			t.Fatal("stream unexpectedly reported unsupported")
		}
		if err == nil || !strings.Contains(err.Error(), "write failed") {
			t.Fatalf("stream error = %v, want final output write error", err)
		}
	})

	t.Run("non-delta answer", func(t *testing.T) {
		writer := &failOnWrite{failAt: 1}
		application := &TerminalApp{
			output:      writer,
			outputStyle: terminalStyle{},
		}
		chatter := directStreamingChatter{answer: "answer"}

		unsupported, err := application.stream(
			context.Background(),
			chatter,
			"question",
		)
		if unsupported {
			t.Fatal("stream unexpectedly reported unsupported")
		}
		if err == nil || !strings.Contains(err.Error(), "write failed") {
			t.Fatalf("stream error = %v, want answer output write error", err)
		}
	})
}

func TestRunHandlesCommandAndInputErrors_BitsUT(t *testing.T) {
	t.Run("history unsupported", func(t *testing.T) {
		var output bytes.Buffer
		var errorOutput bytes.Buffer
		application, err := NewTerminalApp(
			testSessionFactory(&configurableChatter{}),
			Config{},
			strings.NewReader("history\nexit\n"),
			&output,
			&errorOutput,
		)
		if err != nil {
			t.Fatalf("create app: %v", err)
		}
		if err := application.Run(context.Background()); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !strings.Contains(errorOutput.String(), "does not expose chat history") {
			t.Fatalf("error output = %q", errorOutput.String())
		}
	})

	t.Run("chat failure", func(t *testing.T) {
		var output bytes.Buffer
		var errorOutput bytes.Buffer
		application, err := NewTerminalApp(
			testSessionFactory(failingChatter{}),
			Config{},
			strings.NewReader("\nquestion\nexit\n"),
			&output,
			&errorOutput,
		)
		if err != nil {
			t.Fatalf("create app: %v", err)
		}
		if err := application.Run(context.Background()); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !strings.Contains(errorOutput.String(), "Agent error: chat failed") {
			t.Fatalf("error output = %q", errorOutput.String())
		}
	})

	t.Run("scanner failure", func(t *testing.T) {
		application, err := NewTerminalApp(
			testSessionFactory(&configurableChatter{}),
			Config{},
			errorReader{},
			&bytes.Buffer{},
			&bytes.Buffer{},
		)
		if err != nil {
			t.Fatalf("create app: %v", err)
		}
		err = application.Run(context.Background())
		if err == nil || !strings.Contains(err.Error(), "read input: input failed") {
			t.Fatalf("Run error = %v", err)
		}
	})
}

func TestAppHistoryHelpers_BitsUT(t *testing.T) {
	t.Run("history position unavailable", func(t *testing.T) {
		if position, ok := historyPosition(&configurableChatter{}); ok || position != 0 {
			t.Fatalf("historyPosition = (%d, %v)", position, ok)
		}
	})

	t.Run("invalid start is reset and tool calls are written", func(t *testing.T) {
		var output bytes.Buffer
		chatter := &historyChatter{messages: []llm.Message{{
			Role: llm.RoleAssistant,
			ToolCalls: []llm.ToolCall{{
				ID:   "call-1",
				Name: "lookup",
			}},
		}}}
		application := &TerminalApp{
			output:      &output,
			outputStyle: terminalStyle{},
		}
		if err := application.writeToolCallLogsSince(chatter, 99); err != nil {
			t.Fatalf("write tool logs: %v", err)
		}
		if !strings.Contains(output.String(), "[tool] called lookup (id: call-1)") {
			t.Fatalf("tool log output = %q", output.String())
		}
	})

	t.Run("write failure", func(t *testing.T) {
		chatter := &historyChatter{messages: []llm.Message{{
			ToolCalls: []llm.ToolCall{{ID: "call-1", Name: "lookup"}},
		}}}
		application := &TerminalApp{
			output: &failOnWrite{failAt: 1},
		}
		err := application.writeToolCallLogsSince(chatter, 0)
		if err == nil || !strings.Contains(err.Error(), "write tool call log") {
			t.Fatalf("writeToolCallLogsSince error = %v", err)
		}
	})
}

func TestHistoryFormattingHelpers_BitsUT(t *testing.T) {
	if got := historySeparator("TITLE", "-"); got !=
		"-------------------- TITLE --------------------" {
		t.Fatalf("historySeparator = %q", got)
	}

	roleTests := []struct {
		role      llm.Role
		wantLabel string
		wantColor string
	}{
		{llm.RoleSystem, "SYSTEM", ansiMagenta},
		{llm.RoleUser, "USER", ansiBlue},
		{llm.RoleAssistant, "ASSISTANT", ansiGreen},
		{llm.RoleTool, "TOOL RESULT", ansiYellow},
		{llm.Role("custom"), "CUSTOM", ansiCyan},
	}
	for _, test := range roleTests {
		if got := historyRole(test.role); got != test.wantLabel {
			t.Fatalf("historyRole(%q) = %q", test.role, got)
		}
		if got := historyRoleColor(test.role); got != test.wantColor {
			t.Fatalf("historyRoleColor(%q) = %q", test.role, got)
		}
	}

	if got := prettyJSON(nil); got != "(empty)" {
		t.Fatalf("prettyJSON(nil) = %q", got)
	}
	if got := prettyJSON([]byte("not-json")); got != "not-json" {
		t.Fatalf("prettyJSON(invalid) = %q", got)
	}
	if got := displayValue(""); got != "(empty)" {
		t.Fatalf("displayValue(empty) = %q", got)
	}
}

func TestHistoryWriterStopsAfterWriteError_BitsUT(t *testing.T) {
	writer := &failOnWrite{failAt: 1}
	err := writeChatHistory(writer, nil, terminalStyle{})
	if err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("writeChatHistory error = %v", err)
	}
	if writer.calls != 1 {
		t.Fatalf("writer calls = %d, want 1", writer.calls)
	}
}

func TestTerminalStyleHelpers_BitsUT(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if style := newTerminalStyle(&bytes.Buffer{}); style.enabled {
		t.Fatal("NO_COLOR style is enabled")
	}

	enabled := terminalStyle{enabled: true}
	if got := enabled.paint(ansiGreen, "text"); got != ansiGreen+"text"+ansiReset {
		t.Fatalf("paint = %q", got)
	}
	if got := enabled.start(ansiBlue); got != ansiBlue {
		t.Fatalf("start = %q", got)
	}
	if got := enabled.reset(); got != ansiReset {
		t.Fatalf("reset = %q", got)
	}

	disabled := terminalStyle{}
	if got := disabled.paint(ansiGreen, "text"); got != "text" {
		t.Fatalf("disabled paint = %q", got)
	}
	if disabled.start(ansiBlue) != "" || disabled.reset() != "" {
		t.Fatal("disabled style emitted ANSI sequences")
	}
}

type directStreamingChatter struct {
	deltas []string
	answer string
	err    error
}

func (c directStreamingChatter) Chat(
	context.Context,
	string,
) (string, error) {
	return c.answer, c.err
}

func (c directStreamingChatter) ChatStream(
	_ context.Context,
	_ string,
	yield func(contentDelta string) error,
) (string, error) {
	for _, delta := range c.deltas {
		if err := yield(delta); err != nil {
			return "", err
		}
	}
	return c.answer, c.err
}

type failingChatter struct{}

func (failingChatter) Chat(context.Context, string) (string, error) {
	return "", errors.New("chat failed")
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) {
	return 0, errors.New("input failed")
}

type failOnWrite struct {
	calls  int
	failAt int
}

func (w *failOnWrite) Write(payload []byte) (int, error) {
	w.calls++
	if w.calls == w.failAt {
		return 0, fmt.Errorf("write failed at call %d", w.calls)
	}
	return len(payload), nil
}
