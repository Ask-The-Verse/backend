package terminalapp

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func TestCRLFWriterAlignsRawTerminalLines(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer
	writer := &crlfWriter{writer: &output}
	if _, err := writer.Write([]byte("first\nsecond\r\nthird\n")); err != nil {
		t.Fatalf("write terminal output: %v", err)
	}
	if got, want := output.String(), "first\r\nsecond\r\nthird\r\n"; got != want {
		t.Fatalf("terminal output = %q, want %q", got, want)
	}
}

func TestClearTerminalScreenErasesViewportAndScrollback(t *testing.T) {
	t.Parallel()

	for _, sequence := range []string{"\x1b[H", "\x1b[2J", "\x1b[3J"} {
		if !strings.Contains(clearTerminalScreen, sequence) {
			t.Fatalf("clear sequence %q does not contain %q", clearTerminalScreen, sequence)
		}
	}
}

func TestInteractiveKeysRequireControlModifiers(t *testing.T) {
	t.Parallel()

	reader := bufioReader("sqh\x13\x11\x08")
	for _, want := range []string{"s", "q", "h"} {
		key, text, err := readInteractiveKey(reader)
		if err != nil {
			t.Fatalf("read text key %q: %v", want, err)
		}
		if key != interactiveTextKey || text != want {
			t.Fatalf("key = (%v, %q), want text %q", key, text, want)
		}
	}

	for _, want := range []interactiveKey{
		interactiveControlSKey,
		interactiveControlQKey,
		interactiveControlHKey,
	} {
		key, _, err := readInteractiveKey(reader)
		if err != nil {
			t.Fatalf("read control key %v: %v", want, err)
		}
		if key != want {
			t.Fatalf("key = %v, want %v", key, want)
		}
	}
}

func TestInteractiveCanSwitchSessionsWhileChatIsRunning(t *testing.T) {
	t.Parallel()

	factory := newConcurrentInteractiveFactory()
	reader, writer := io.Pipe()
	go func() {
		_, _ = writer.Write([]byte("slow request\r"))
		<-factory.slow.started
		_, _ = writer.Write([]byte(
			"\x13" + // Ctrl+S: open sessions.
				"\x1b[B\r" + // Create Chat 2.
				"fast request\r" +
				"\x13" + // Open sessions while Chat 1 is still running.
				"\r" + // Switch session.
				"\x1b[A\r" + // Select Chat 1.
				"\x11", // Ctrl+Q: quit.
		))
		_ = writer.Close()
	}()

	var output bytes.Buffer
	application, err := NewTerminalApp(
		factory.New,
		Config{StreamChat: true},
		reader,
		&output,
		&bytes.Buffer{},
	)
	if err != nil {
		t.Fatalf("create terminal app: %v", err)
	}
	if err := application.runInteractive(context.Background()); err != nil {
		t.Fatalf("run interactive app: %v", err)
	}

	rendered := output.String()
	for _, expected := range []string{
		"Created and switched to Chat 2.",
		"Switched to Chat 1.",
		"You: slow request",
		"Assistant: partial response",
		"Generating... Ctrl+S: sessions",
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("terminal output does not contain %q:\n%q", expected, rendered)
		}
	}
	assertEveryNewlineHasCarriageReturn(t, output.Bytes())
	if got := factory.fast.Inputs(); len(got) != 1 || got[0] != "fast request" {
		t.Fatalf("Chat 2 inputs = %v, want [fast request]", got)
	}
}

func TestInteractiveHistoryClearsAndRestoresChat(t *testing.T) {
	t.Parallel()

	chatter := newNotifyingHistoryChatter()
	reader, writer := io.Pipe()
	go func() {
		_, _ = writer.Write([]byte("hello\r"))
		<-chatter.completed
		_, _ = writer.Write([]byte{
			0x08, // Ctrl+H: history.
			0x08, // Ctrl+H: return to chat.
			0x11, // Ctrl+Q: quit.
		})
		_ = writer.Close()
	}()

	var output bytes.Buffer
	application, err := NewTerminalApp(
		testSessionFactory(chatter),
		Config{},
		reader,
		&output,
		&bytes.Buffer{},
	)
	if err != nil {
		t.Fatalf("create terminal app: %v", err)
	}
	if err := application.runInteractive(context.Background()); err != nil {
		t.Fatalf("run interactive app: %v", err)
	}

	rendered := output.String()
	historyPosition := strings.Index(rendered, "CHAT HISTORY")
	restoredChatPosition := strings.LastIndex(rendered, "You: hello")
	if historyPosition < 0 {
		t.Fatalf("history screen was not rendered:\n%q", rendered)
	}
	if restoredChatPosition <= historyPosition {
		t.Fatalf("chat transcript was not restored after history:\n%q", rendered)
	}
	if count := strings.Count(rendered, clearTerminalScreen); count < 3 {
		t.Fatalf("screen and scrollback clear count = %d, want at least 3:\n%q", count, rendered)
	}
	assertEveryNewlineHasCarriageReturn(t, output.Bytes())
}

func TestInteractiveHistoryRemainsResponsiveDuringStreaming(t *testing.T) {
	t.Parallel()

	chatter := &blockingInteractiveChatter{started: make(chan struct{})}
	reader, writer := io.Pipe()
	go func() {
		_, _ = writer.Write([]byte("slow request\r"))
		<-chatter.started
		_, _ = writer.Write([]byte{
			0x08, // Ctrl+H: live history.
			0x08, // Ctrl+H: return to chat.
			0x11, // Ctrl+Q: quit.
		})
		_ = writer.Close()
	}()

	var output bytes.Buffer
	application, err := NewTerminalApp(
		testSessionFactory(chatter),
		Config{StreamChat: true},
		reader,
		&output,
		&bytes.Buffer{},
	)
	if err != nil {
		t.Fatalf("create terminal app: %v", err)
	}
	if err := application.runInteractive(context.Background()); err != nil {
		t.Fatalf("run interactive app: %v", err)
	}

	rendered := output.String()
	for _, expected := range []string{
		"CHAT HISTORY",
		"partial response",
		"The current response is still generating.",
	} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("terminal output does not contain %q:\n%q", expected, rendered)
		}
	}
}

func bufioReader(input string) *bufio.Reader {
	return bufio.NewReader(strings.NewReader(input))
}

func assertEveryNewlineHasCarriageReturn(t *testing.T, output []byte) {
	t.Helper()

	for index, current := range output {
		if current == '\n' && (index == 0 || output[index-1] != '\r') {
			t.Fatalf("newline at byte %d is not preceded by carriage return", index)
		}
	}
}

type concurrentInteractiveFactory struct {
	mu    sync.Mutex
	count int
	slow  *blockingInteractiveChatter
	fast  *recordingSessionChatter
}

func newConcurrentInteractiveFactory() *concurrentInteractiveFactory {
	return &concurrentInteractiveFactory{
		slow: &blockingInteractiveChatter{started: make(chan struct{})},
		fast: &recordingSessionChatter{},
	}
}

func (f *concurrentInteractiveFactory) New() (Chatter, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.count++
	if f.count == 1 {
		return f.slow, nil
	}
	return f.fast, nil
}

type blockingInteractiveChatter struct {
	started chan struct{}
	once    sync.Once
}

func (c *blockingInteractiveChatter) Chat(
	ctx context.Context,
	_ string,
) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func (c *blockingInteractiveChatter) SupportsStreaming() bool {
	return true
}

func (c *blockingInteractiveChatter) ChatStream(
	ctx context.Context,
	_ string,
	yield func(contentDelta string) error,
) (string, error) {
	if err := yield("partial response"); err != nil {
		return "", err
	}
	c.once.Do(func() {
		close(c.started)
	})
	<-ctx.Done()
	return "", ctx.Err()
}

type notifyingHistoryChatter struct {
	mu        sync.Mutex
	messages  []llm.Message
	completed chan struct{}
	once      sync.Once
}

func newNotifyingHistoryChatter() *notifyingHistoryChatter {
	return &notifyingHistoryChatter{completed: make(chan struct{})}
}

func (c *notifyingHistoryChatter) Chat(
	_ context.Context,
	input string,
) (string, error) {
	answer := "reply: " + input
	c.mu.Lock()
	c.messages = append(c.messages,
		llm.Message{Role: llm.RoleUser, Content: input},
		llm.Message{Role: llm.RoleAssistant, Content: answer},
	)
	c.mu.Unlock()
	c.once.Do(func() {
		close(c.completed)
	})
	return answer, nil
}

func (c *notifyingHistoryChatter) History() []llm.Message {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]llm.Message(nil), c.messages...)
}
