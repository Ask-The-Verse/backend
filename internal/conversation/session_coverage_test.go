package conversation

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestNewSessionRejectsNilRunner_BitsUT(t *testing.T) {
	_, err := NewSession(nil)
	if err == nil || !strings.Contains(err.Error(), "runner is required") {
		t.Fatalf("NewSession error = %v", err)
	}
}

func TestSessionReportsDisabledStreamingSupport_BitsUT(t *testing.T) {
	session, err := NewSession(&disabledStreamingRunner{
		recordingRunner: newRecordingRunner(),
	})
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if session.SupportsStreaming() {
		t.Fatal("session reported disabled streaming support")
	}
}

func TestSessionChatStreamRejectsNonStreamingRunner_BitsUT(t *testing.T) {
	session, err := NewSession(newRecordingRunner())
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	_, err = session.ChatStream(
		context.Background(),
		"question",
		func(string) error { return nil },
	)
	if !errors.Is(err, llm.ErrStreamingUnsupported) {
		t.Fatalf("ChatStream error = %v, want ErrStreamingUnsupported", err)
	}
}

func TestSessionDoesNotCommitFailedStreamingTurn_BitsUT(t *testing.T) {
	runner := &failingStreamingRunner{recordingRunner: newRecordingRunner()}
	session, err := NewSession(runner)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	session.history = []llm.Message{{Role: llm.RoleUser, Content: "existing"}}

	_, err = session.ChatStream(
		context.Background(),
		"question",
		func(string) error { return nil },
	)
	if err == nil || !strings.Contains(err.Error(), "stream failed") {
		t.Fatalf("ChatStream error = %v", err)
	}
	history := session.History()
	if len(history) != 1 || history[0].Content != "existing" {
		t.Fatalf("history after failed stream = %#v", history)
	}
}

func TestCloneMessagesHandlesEmptyInput_BitsUT(t *testing.T) {
	if cloned := cloneMessages(nil); cloned != nil {
		t.Fatalf("cloneMessages(nil) = %#v", cloned)
	}
}

type disabledStreamingRunner struct {
	*recordingRunner
}

func (r *disabledStreamingRunner) SupportsStreaming() bool {
	return false
}

func (r *disabledStreamingRunner) ChatStream(
	ctx context.Context,
	history []llm.Message,
	input string,
	yield func(string) error,
) (string, []llm.Message, error) {
	return r.Chat(ctx, history, input)
}

type failingStreamingRunner struct {
	*recordingRunner
}

func (r *failingStreamingRunner) ChatStream(
	context.Context,
	[]llm.Message,
	string,
	func(string) error,
) (string, []llm.Message, error) {
	return "", nil, errors.New("stream failed")
}
