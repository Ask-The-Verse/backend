package terminalapp

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestRunCreatesAndSwitchesIndependentSessions(t *testing.T) {
	t.Parallel()

	factory := newRecordingSessionFactory()
	input := strings.NewReader(
		"first\n" +
			"s\n" +
			"\x1b[B\r" +
			"second\n" +
			"s\n" +
			"\r" +
			"\x1b[A\r" +
			"third\n" +
			"exit\n",
	)
	var output bytes.Buffer
	var errorOutput bytes.Buffer
	application, err := NewTerminalApp(
		factory.New,
		Config{},
		input,
		&output,
		&errorOutput,
	)
	if err != nil {
		t.Fatalf("create terminal app: %v", err)
	}

	if err := application.Run(context.Background()); err != nil {
		t.Fatalf("run terminal app: %v", err)
	}
	if errorOutput.Len() != 0 {
		t.Fatalf("unexpected error output: %s", errorOutput.String())
	}

	sessions := factory.Sessions()
	if len(sessions) != 2 {
		t.Fatalf("session count = %d, want 2", len(sessions))
	}
	assertSessionInputs(t, sessions[0], []string{"first", "third"})
	assertSessionInputs(t, sessions[1], []string{"second"})

	rendered := output.String()
	for _, expected := range []string{
		"Created and switched to Chat 2.",
		"Switched to Chat 1.",
		"You [Chat 1]:",
		"You [Chat 2]:",
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("terminal output does not contain %q:\n%s", expected, rendered)
		}
	}
}

func TestRunRemovesSessionAndSelectsRemainingSession(t *testing.T) {
	t.Parallel()

	factory := newRecordingSessionFactory()
	input := strings.NewReader(
		"s\n" +
			"\x1b[B\r" +
			"second\n" +
			"s\n" +
			"\x1b[B\x1b[B\r" +
			"\r" +
			"after removal\n" +
			"exit\n",
	)
	var output bytes.Buffer
	var errorOutput bytes.Buffer
	application, err := NewTerminalApp(
		factory.New,
		Config{},
		input,
		&output,
		&errorOutput,
	)
	if err != nil {
		t.Fatalf("create terminal app: %v", err)
	}

	if err := application.Run(context.Background()); err != nil {
		t.Fatalf("run terminal app: %v", err)
	}
	if errorOutput.Len() != 0 {
		t.Fatalf("unexpected error output: %s", errorOutput.String())
	}

	created := factory.Sessions()
	if len(created) != 2 {
		t.Fatalf("created session count = %d, want 2", len(created))
	}
	assertSessionInputs(t, created[0], []string{"after removal"})
	assertSessionInputs(t, created[1], []string{"second"})

	remaining := application.sessions.List()
	if len(remaining) != 1 || remaining[0].Name != "Chat 1" || !remaining[0].Active {
		t.Fatalf("remaining sessions = %#v, want active Chat 1", remaining)
	}
	if !strings.Contains(
		output.String(),
		"Removed Chat 2. Active session: Chat 1.",
	) {
		t.Fatalf("terminal output does not contain removal status:\n%s", output.String())
	}
}

func TestSessionMenuCannotRemoveOnlySession(t *testing.T) {
	t.Parallel()

	factory := newRecordingSessionFactory()
	input := strings.NewReader(
		"s\n" +
			"\x1b[B\x1b[B\r" +
			"exit\n",
	)
	var output bytes.Buffer
	application, err := NewTerminalApp(
		factory.New,
		Config{},
		input,
		&output,
		&bytes.Buffer{},
	)
	if err != nil {
		t.Fatalf("create terminal app: %v", err)
	}

	if err := application.Run(context.Background()); err != nil {
		t.Fatalf("run terminal app: %v", err)
	}
	if !strings.Contains(output.String(), "Cannot remove the only chat session.") {
		t.Fatalf("terminal output does not contain single-session warning:\n%s", output.String())
	}
	if sessions := application.sessions.List(); len(sessions) != 1 {
		t.Fatalf("session count = %d, want 1", len(sessions))
	}
}

func assertSessionInputs(
	t *testing.T,
	session *recordingSessionChatter,
	want []string,
) {
	t.Helper()

	got := session.Inputs()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("session inputs = %v, want %v", got, want)
	}
}

type recordingSessionFactory struct {
	mu       sync.Mutex
	sessions []*recordingSessionChatter
}

func newRecordingSessionFactory() *recordingSessionFactory {
	return &recordingSessionFactory{}
}

func (f *recordingSessionFactory) New() (Chatter, error) {
	session := &recordingSessionChatter{}
	f.mu.Lock()
	f.sessions = append(f.sessions, session)
	f.mu.Unlock()
	return session, nil
}

func (f *recordingSessionFactory) Sessions() []*recordingSessionChatter {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]*recordingSessionChatter(nil), f.sessions...)
}

type recordingSessionChatter struct {
	mu       sync.Mutex
	inputs   []string
	messages []llm.Message
}

func (c *recordingSessionChatter) Chat(
	_ context.Context,
	input string,
) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.inputs = append(c.inputs, input)
	answer := "reply: " + input
	c.messages = append(c.messages,
		llm.Message{Role: llm.RoleUser, Content: input},
		llm.Message{Role: llm.RoleAssistant, Content: answer},
	)
	return answer, nil
}

func (c *recordingSessionChatter) History() []llm.Message {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]llm.Message(nil), c.messages...)
}

func (c *recordingSessionChatter) Inputs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]string(nil), c.inputs...)
}
