// Package terminalapp implements the interactive terminal application.
package terminalapp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

type Chatter interface {
	Chat(ctx context.Context, input string) (string, error)
}

type StreamingChatter interface {
	Chatter
	ChatStream(
		ctx context.Context,
		input string,
		yield func(contentDelta string) error,
	) (string, error)
}

type HistoryProvider interface {
	History() []llm.Message
}

type Config struct {
	StreamChat bool
	Logger     *slog.Logger
}

type streamingSupport interface {
	SupportsStreaming() bool
}

var discardLogger = slog.New(slog.NewTextHandler(io.Discard, nil))

type TerminalApp struct {
	sessions    *sessionStore
	streamChat  bool
	logger      *slog.Logger
	input       io.Reader
	output      io.Writer
	errorOutput io.Writer
	outputStyle terminalStyle
	errorStyle  terminalStyle
}

func NewTerminalApp(
	sessionFactory SessionFactory,
	cfg Config,
	input io.Reader,
	output io.Writer,
	errorOutput io.Writer,
) (*TerminalApp, error) {
	if input == nil || output == nil || errorOutput == nil {
		return nil, fmt.Errorf("create terminal app: input and output streams are required")
	}
	sessions, err := newSessionStore(sessionFactory)
	if err != nil {
		return nil, fmt.Errorf("create terminal app: %w", err)
	}
	logger := cfg.Logger
	if logger == nil {
		logger = discardLogger
	}

	return &TerminalApp{
		sessions:    sessions,
		streamChat:  cfg.StreamChat,
		logger:      logger,
		input:       input,
		output:      output,
		errorOutput: errorOutput,
		outputStyle: newTerminalStyle(output),
		errorStyle:  newTerminalStyle(errorOutput),
	}, nil
}

func (a *TerminalApp) Run(ctx context.Context) error {
	a.log().Info("terminal app started", "stream_chat", a.streamChat)
	defer a.log().Info("terminal app stopped")

	if isInteractiveTerminal(a.input, a.output) {
		return withRawTerminal(a.input, func() error {
			return a.runInteractive(ctx)
		})
	}
	return a.runLineMode(ctx)
}

func (a *TerminalApp) runLineMode(ctx context.Context) error {
	reader := bufio.NewReader(a.input)
	fmt.Fprintln(
		a.output,
		a.outputStyle.paint(
			ansiBold+ansiCyan,
			"Ask The Verse. Type 'history' (or 'h') to view chat history; "+
				"type 'switch' (or 's') to manage chat sessions; "+
				"type 'exit' (or 'e') to quit.",
		),
	)

	streamingEnabled := a.streamChat
	streamWarningWritten := false
	warnStreamFallback := func() {
		if streamWarningWritten {
			return
		}
		a.log().Warn("streaming unavailable; using non-streaming chat")
		fmt.Fprintln(
			a.errorOutput,
			a.errorStyle.paint(
				ansiBold+ansiYellow,
				"Warning: streaming chat is enabled but the runner does not support streaming; falling back to non-streaming chat.",
			),
		)
		streamWarningWritten = true
	}
	_, initialChatter := a.sessions.Active()
	if streamingEnabled && a.streamingChatter(initialChatter, true) == nil {
		warnStreamFallback()
		streamingEnabled = false
	}

	for {
		activeSession, chatter := a.sessions.Active()
		fmt.Fprint(
			a.output,
			"\n",
			a.outputStyle.paint(
				ansiBold+ansiBlue,
				fmt.Sprintf("You [%s]: ", activeSession.Name),
			),
		)
		line, readErr := reader.ReadString('\n')
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			a.log().Error("read terminal input", "error", readErr)
			return fmt.Errorf("read input: %w", readErr)
		}
		if len(line) == 0 && errors.Is(readErr, io.EOF) {
			break
		}

		message := strings.TrimSpace(line)
		if message == "" {
			continue
		}
		if message == "exit" || message == "e" || message == "quit" || message == "q" {
			break
		}
		if message == "switch" || message == "s" {
			if err := a.openSessionMenu(reader); err != nil {
				if errors.Is(err, errTerminalExit) {
					return nil
				}
				a.log().Error("session menu", "error", err)
				fmt.Fprintln(
					a.errorOutput,
					a.errorStyle.paint(
						ansiRed,
						fmt.Sprintf("Session error: %v", err),
					),
				)
			}
			continue
		}
		if message == "history" || message == "h" {
			history, ok := chatter.(HistoryProvider)
			if !ok {
				a.log().Warn("chat history unavailable")
				fmt.Fprintln(
					a.errorOutput,
					a.errorStyle.paint(
						ansiRed,
						"History error: runner does not expose chat history",
					),
				)
				continue
			}
			if err := writeChatHistory(
				a.output,
				history.History(),
				a.outputStyle,
			); err != nil {
				a.log().Error("write chat history", "error", err)
				return fmt.Errorf("write chat history: %w", err)
			}
			continue
		}

		historyStart, trackToolCalls := historyPosition(chatter)
		streamingChatter := a.streamingChatter(chatter, streamingEnabled)
		if streamingChatter != nil {
			unsupported, err := a.stream(ctx, streamingChatter, message)
			if unsupported {
				warnStreamFallback()
				streamingEnabled = false
			} else {
				if err != nil {
					a.log().Error("stream chat", "error", err)
					fmt.Fprintln(
						a.errorOutput,
						a.errorStyle.paint(ansiRed, fmt.Sprintf("Agent error: %v", err)),
					)
				} else if trackToolCalls {
					if err := a.writeToolCallLogsSince(chatter, historyStart); err != nil {
						return err
					}
				}
				continue
			}
		}

		answer, err := chatter.Chat(ctx, message)
		if err != nil {
			a.log().Error("chat", "error", err)
			fmt.Fprintln(
				a.errorOutput,
				a.errorStyle.paint(ansiRed, fmt.Sprintf("Agent error: %v", err)),
			)
			continue
		}
		if trackToolCalls {
			if err := a.writeToolCallLogsSince(chatter, historyStart); err != nil {
				return err
			}
		}
		fmt.Fprintln(
			a.output,
			a.outputStyle.paint(ansiGreen, fmt.Sprintf("Assistant: %s", answer)),
		)
	}
	return nil
}

func historyPosition(chatter Chatter) (int, bool) {
	history, ok := chatter.(HistoryProvider)
	if !ok {
		return 0, false
	}
	return len(history.History()), true
}

func (a *TerminalApp) writeToolCallLogsSince(chatter Chatter, start int) error {
	for _, call := range toolCallsSince(chatter, start) {
		a.logToolCall(call)
		notice := fmt.Sprintf(
			"[tool] called %s (id: %s)",
			displayValue(call.Name),
			displayValue(call.ID),
		)
		if _, err := fmt.Fprintln(
			a.output,
			a.outputStyle.paint(ansiGray, notice),
		); err != nil {
			return fmt.Errorf("write tool call log: %w", err)
		}
	}
	return nil
}

func (a *TerminalApp) logToolCallsSince(chatter Chatter, start int) {
	for _, call := range toolCallsSince(chatter, start) {
		a.logToolCall(call)
	}
}

func (a *TerminalApp) logToolCall(call llm.ToolCall) {
	a.log().Info(
		"tool called",
		"tool", displayValue(call.Name),
		"call_id", displayValue(call.ID),
	)
}

func toolCallsSince(chatter Chatter, start int) []llm.ToolCall {
	history, ok := chatter.(HistoryProvider)
	if !ok {
		return nil
	}

	messages := history.History()
	if start < 0 || start > len(messages) {
		start = 0
	}
	var calls []llm.ToolCall
	for _, message := range messages[start:] {
		calls = append(calls, message.ToolCalls...)
	}
	return calls
}

func (a *TerminalApp) log() *slog.Logger {
	if a.logger == nil {
		return discardLogger
	}
	return a.logger
}

func (a *TerminalApp) streamingChatter(
	chatter Chatter,
	enabled bool,
) StreamingChatter {
	if !enabled {
		return nil
	}

	streamingChatter, ok := chatter.(StreamingChatter)
	if !ok {
		return nil
	}
	if support, ok := chatter.(streamingSupport); ok && !support.SupportsStreaming() {
		return nil
	}
	return streamingChatter
}

func (a *TerminalApp) stream(
	ctx context.Context,
	chatter StreamingChatter,
	input string,
) (unsupported bool, err error) {
	started := false
	answer, err := chatter.ChatStream(ctx, input, func(delta string) error {
		if delta == "" {
			return nil
		}
		if !started {
			if _, outputErr := fmt.Fprint(
				a.output,
				a.outputStyle.start(ansiGreen),
				"Assistant: ",
			); outputErr != nil {
				return outputErr
			}
			started = true
		}
		_, outputErr := io.WriteString(a.output, delta)
		return outputErr
	})
	if errors.Is(err, llm.ErrStreamingUnsupported) && !started {
		return true, nil
	}
	if started {
		if _, outputErr := fmt.Fprintln(a.output, a.outputStyle.reset()); outputErr != nil {
			return false, outputErr
		}
	}
	if err != nil {
		return false, err
	}
	if !started {
		if _, outputErr := fmt.Fprintln(
			a.output,
			a.outputStyle.paint(ansiGreen, fmt.Sprintf("Assistant: %s", answer)),
		); outputErr != nil {
			return false, outputErr
		}
	}
	return false, nil
}
