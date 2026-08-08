package conversation

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestSessionsKeepIndependentHistories(t *testing.T) {
	t.Parallel()

	runner := newRecordingRunner()
	first, err := NewSession(runner)
	if err != nil {
		t.Fatalf("create first session: %v", err)
	}
	second, err := NewSession(runner)
	if err != nil {
		t.Fatalf("create second session: %v", err)
	}

	if _, err := first.Chat(context.Background(), "first-a"); err != nil {
		t.Fatalf("complete first session turn: %v", err)
	}
	if _, err := second.Chat(context.Background(), "first-b"); err != nil {
		t.Fatalf("complete second session turn: %v", err)
	}
	if _, err := first.Chat(context.Background(), "second-a"); err != nil {
		t.Fatalf("complete second turn in first session: %v", err)
	}

	assertMessages(t, runner.HistoryFor("first-a"), nil)
	assertMessages(t, runner.HistoryFor("first-b"), nil)
	assertMessages(t, runner.HistoryFor("second-a"), []llm.Message{
		{Role: llm.RoleUser, Content: "first-a"},
		{Role: llm.RoleAssistant, Content: "reply: first-a"},
	})
}

func TestSessionDoesNotCommitFailedTurn(t *testing.T) {
	t.Parallel()

	runner := newRecordingRunner()
	runner.failInput = "failed"
	session, err := NewSession(runner)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	if _, err := session.Chat(context.Background(), "failed"); err == nil {
		t.Fatal("failed turn returned nil error")
	}
	if _, err := session.Chat(context.Background(), "succeeded"); err != nil {
		t.Fatalf("complete successful turn: %v", err)
	}

	assertMessages(t, runner.HistoryFor("succeeded"), nil)
}

func TestSessionHistoryReturnsDefensiveSnapshot(t *testing.T) {
	t.Parallel()

	session, err := NewSession(newRecordingRunner())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	session.history = []llm.Message{{
		Role:    llm.RoleAssistant,
		Content: "checking",
		ToolCalls: []llm.ToolCall{{
			ID:        "call-1",
			Name:      "lookup_ship",
			Arguments: []byte(`{"name":"Aurora"}`),
		}},
	}}

	snapshot := session.History()
	snapshot[0].Content = "changed"
	snapshot[0].ToolCalls[0].Arguments[0] = '['

	unchanged := session.History()
	if unchanged[0].Content != "checking" {
		t.Fatalf("history content = %q", unchanged[0].Content)
	}
	if string(unchanged[0].ToolCalls[0].Arguments) != `{"name":"Aurora"}` {
		t.Fatalf("tool arguments = %s", unchanged[0].ToolCalls[0].Arguments)
	}
}

func TestSessionReportsStreamingSupport(t *testing.T) {
	t.Parallel()

	nonStreaming, err := NewSession(newRecordingRunner())
	if err != nil {
		t.Fatalf("create non-streaming session: %v", err)
	}
	if nonStreaming.SupportsStreaming() {
		t.Fatal("non-streaming session reported streaming support")
	}

	streaming, err := NewSession(&streamingRecordingRunner{
		recordingRunner: newRecordingRunner(),
	})
	if err != nil {
		t.Fatalf("create streaming session: %v", err)
	}
	if !streaming.SupportsStreaming() {
		t.Fatal("streaming session did not report streaming support")
	}
}

func TestSessionChatStreamCommitsHistory(t *testing.T) {
	t.Parallel()

	recording := newRecordingRunner()
	runner := &streamingRecordingRunner{recordingRunner: recording}
	session, err := NewSession(runner)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	var streamed strings.Builder
	yield := func(delta string) error {
		streamed.WriteString(delta)
		return nil
	}
	if _, err := session.ChatStream(context.Background(), "first", yield); err != nil {
		t.Fatalf("stream first turn: %v", err)
	}
	if _, err := session.ChatStream(context.Background(), "second", yield); err != nil {
		t.Fatalf("stream second turn: %v", err)
	}

	if streamed.String() != "reply: firstreply: second" {
		t.Fatalf("streamed content = %q", streamed.String())
	}
	assertMessages(t, recording.HistoryFor("second"), []llm.Message{
		{Role: llm.RoleUser, Content: "first"},
		{Role: llm.RoleAssistant, Content: "reply: first"},
	})
}

func TestSeparateSessionsRunConcurrently(t *testing.T) {
	t.Parallel()

	started := make(chan string, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseAll := func() {
		releaseOnce.Do(func() {
			close(release)
		})
	}
	defer releaseAll()

	runner := blockingRunner{
		started: started,
		release: release,
	}
	first, err := NewSession(runner)
	if err != nil {
		t.Fatalf("create first session: %v", err)
	}
	second, err := NewSession(runner)
	if err != nil {
		t.Fatalf("create second session: %v", err)
	}

	errors := make(chan error, 2)
	go func() {
		_, err := first.Chat(context.Background(), "first")
		errors <- err
	}()
	go func() {
		_, err := second.Chat(context.Background(), "second")
		errors <- err
	}()

	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("separate sessions did not enter the runner concurrently")
		}
	}
	releaseAll()

	for range 2 {
		if err := <-errors; err != nil {
			t.Fatalf("complete concurrent turn: %v", err)
		}
	}
}

func assertMessages(t *testing.T, got, want []llm.Message) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("message count = %d, want %d: %#v", len(got), len(want), got)
	}
	for index := range want {
		if got[index].Role != want[index].Role ||
			got[index].Content != want[index].Content {
			t.Fatalf("messages[%d] = %#v, want %#v", index, got[index], want[index])
		}
	}
}

type recordingRunner struct {
	mu        sync.Mutex
	histories map[string][]llm.Message
	failInput string
}

func newRecordingRunner() *recordingRunner {
	return &recordingRunner{
		histories: make(map[string][]llm.Message),
	}
}

func (r *recordingRunner) Chat(
	_ context.Context,
	history []llm.Message,
	input string,
) (string, []llm.Message, error) {
	r.mu.Lock()
	r.histories[input] = append([]llm.Message(nil), history...)
	r.mu.Unlock()

	if input == r.failInput {
		return "", nil, fmt.Errorf("forced failure")
	}

	answer := "reply: " + input
	updated := make([]llm.Message, 0, len(history)+2)
	updated = append(updated, history...)
	updated = append(updated,
		llm.Message{Role: llm.RoleUser, Content: input},
		llm.Message{Role: llm.RoleAssistant, Content: answer},
	)
	return answer, updated, nil
}

func (r *recordingRunner) HistoryFor(input string) []llm.Message {
	r.mu.Lock()
	defer r.mu.Unlock()

	return append([]llm.Message(nil), r.histories[input]...)
}

type blockingRunner struct {
	started chan<- string
	release <-chan struct{}
}

func (r blockingRunner) Chat(
	ctx context.Context,
	history []llm.Message,
	input string,
) (string, []llm.Message, error) {
	select {
	case r.started <- input:
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}

	select {
	case <-r.release:
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}

	answer := "reply: " + input
	updated := append([]llm.Message(nil), history...)
	updated = append(updated,
		llm.Message{Role: llm.RoleUser, Content: input},
		llm.Message{Role: llm.RoleAssistant, Content: answer},
	)
	return answer, updated, nil
}

type streamingRecordingRunner struct {
	*recordingRunner
}

func (r *streamingRecordingRunner) ChatStream(
	ctx context.Context,
	history []llm.Message,
	input string,
	yield func(contentDelta string) error,
) (string, []llm.Message, error) {
	answer := "reply: " + input
	if err := yield(answer); err != nil {
		return "", nil, err
	}
	return r.Chat(ctx, history, input)
}
