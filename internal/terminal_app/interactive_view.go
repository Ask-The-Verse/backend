package terminalapp

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"sync"
)

type interactiveMode int

const (
	interactiveChat interactiveMode = iota
	interactiveMenu
	interactiveSwitch
	interactiveRemove
	interactiveHistory
)

type screenRole int

const (
	screenUser screenRole = iota
	screenAssistant
	screenError
)

type screenMessage struct {
	role    screenRole
	content string
}

type sessionView struct {
	mu       sync.Mutex
	messages []screenMessage
	busy     bool
	cancel   func()
}

func (v *sessionView) start(userMessage string, cancel func()) bool {
	v.mu.Lock()
	defer v.mu.Unlock()

	if v.busy {
		return false
	}
	v.messages = append(v.messages,
		screenMessage{role: screenUser, content: userMessage},
		screenMessage{role: screenAssistant},
	)
	v.busy = true
	v.cancel = cancel
	return true
}

func (v *sessionView) appendAssistant(delta string) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if !v.busy || len(v.messages) == 0 {
		return
	}
	last := len(v.messages) - 1
	v.messages[last].content += delta
}

func (v *sessionView) finish(answer string, chatErr error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if len(v.messages) != 0 {
		last := len(v.messages) - 1
		switch {
		case chatErr != nil:
			if v.messages[last].content != "" {
				v.messages[last].content += "\n"
			}
			v.messages[last].role = screenError
			v.messages[last].content += "Agent error: " + chatErr.Error()
		case answer != "":
			v.messages[last].content = answer
		}
	}
	v.busy = false
	v.cancel = nil
}

func (v *sessionView) snapshot() ([]screenMessage, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	return append([]screenMessage(nil), v.messages...), v.busy
}

func (v *sessionView) stop() {
	v.mu.Lock()
	cancel := v.cancel
	v.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

type crlfWriter struct {
	writer io.Writer
	lastCR bool
}

func (w *crlfWriter) Write(payload []byte) (int, error) {
	var converted bytes.Buffer
	converted.Grow(len(payload) + bytes.Count(payload, []byte{'\n'}))
	for _, current := range payload {
		if current == '\n' && !w.lastCR {
			converted.WriteByte('\r')
		}
		converted.WriteByte(current)
		w.lastCR = current == '\r'
		if current != '\r' && current != '\n' {
			w.lastCR = false
		}
	}
	if _, err := w.writer.Write(converted.Bytes()); err != nil {
		return 0, err
	}
	return len(payload), nil
}

func (u *interactiveUI) clearScreen() error {
	_, err := io.WriteString(u.output, clearTerminalScreen)
	return err
}

func (u *interactiveUI) render() error {
	switch u.mode {
	case interactiveChat:
		return u.renderChat()
	case interactiveMenu:
		return u.renderMainMenu()
	case interactiveSwitch:
		return u.renderSessionList("Switch Session")
	case interactiveRemove:
		return u.renderSessionList("Remove Session")
	case interactiveHistory:
		return u.renderHistory()
	default:
		return fmt.Errorf("render terminal: unsupported mode %d", u.mode)
	}
}

func (u *interactiveUI) renderChat() error {
	if err := u.clearScreen(); err != nil {
		return err
	}

	active, _ := u.app.sessions.Active()
	if _, err := fmt.Fprintln(
		u.output,
		u.app.outputStyle.paint(
			ansiBold+ansiCyan,
			fmt.Sprintf("Ask The Verse - %s", active.Name),
		),
	); err != nil {
		return err
	}
	if u.notice != "" {
		if _, err := fmt.Fprintln(
			u.output,
			u.app.outputStyle.paint(ansiYellow, u.notice),
		); err != nil {
			return err
		}
		u.notice = ""
	}
	if _, err := fmt.Fprintln(u.output); err != nil {
		return err
	}

	view := u.view(active.ID)
	messages, busy := view.snapshot()
	for _, message := range messages {
		label, color := "Assistant", ansiGreen
		switch message.role {
		case screenUser:
			label, color = "You", ansiBlue
		case screenError:
			label, color = "Error", ansiRed
		}
		content := message.content
		if content == "" && busy && message.role == screenAssistant {
			content = "..."
		}
		if _, err := fmt.Fprintf(
			u.output,
			"%s %s\n\n",
			u.app.outputStyle.paint(ansiBold+color, label+":"),
			content,
		); err != nil {
			return err
		}
	}

	if busy {
		_, err := fmt.Fprintln(
			u.output,
			u.app.outputStyle.paint(
				ansiGray,
				"Generating... Ctrl+S: sessions  Ctrl+H: history  Ctrl+Q: quit",
			),
		)
		return err
	}

	draft := string(u.drafts[active.ID])
	_, err := fmt.Fprint(
		u.output,
		u.app.outputStyle.paint(
			ansiBold+ansiBlue,
			fmt.Sprintf("You [%s]: ", active.Name),
		),
		draft,
	)
	return err
}

func (u *interactiveUI) renderMainMenu() error {
	active, _ := u.app.sessions.Active()
	return u.renderChoices(
		"Chat Sessions",
		"Current: "+active.Name,
		[]string{
			"Switch session",
			"Create session",
			"Remove session",
			"Back to chat",
		},
	)
}

func (u *interactiveUI) renderSessionList(title string) error {
	sessions := u.sessionList()
	return u.renderChoices(title, "Select a chat session", sessionLabels(sessions))
}

func (u *interactiveUI) renderChoices(
	title string,
	subtitle string,
	items []string,
) error {
	if err := u.clearScreen(); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(
		u.output,
		u.app.outputStyle.paint(ansiBold+ansiCyan, title),
	); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(u.output, subtitle); err != nil {
		return err
	}
	if u.notice != "" {
		if _, err := fmt.Fprintln(
			u.output,
			u.app.outputStyle.paint(ansiYellow, u.notice),
		); err != nil {
			return err
		}
		u.notice = ""
	}
	if _, err := fmt.Fprintln(u.output); err != nil {
		return err
	}

	if len(items) == 0 {
		u.selected = 0
	} else if u.selected < 0 || u.selected >= len(items) {
		u.selected = 0
	}
	for index, item := range items {
		line := "  " + item
		if index == u.selected {
			line = u.app.outputStyle.paint(ansiBold+ansiGreen, "> "+item)
		}
		if _, err := fmt.Fprintln(u.output, line); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(
		u.output,
		"\nUp/Down: move  Enter: select  Ctrl+S: back  Ctrl+Q: quit",
	)
	return err
}

func (u *interactiveUI) renderHistory() error {
	if err := u.clearScreen(); err != nil {
		return err
	}
	active, chatter := u.app.sessions.Active()
	view := u.view(active.ID)
	messages, busy := view.snapshot()
	if busy {
		if err := u.renderLiveHistory(messages); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(
			u.output,
			"\nThe current response is still generating.",
		); err != nil {
			return err
		}
	} else {
		history, ok := chatter.(HistoryProvider)
		if !ok {
			return fmt.Errorf("session %s does not expose chat history", active.Name)
		}
		if err := writeChatHistory(
			u.output,
			history.History(),
			u.app.outputStyle,
		); err != nil {
			return err
		}
	}

	_, err := fmt.Fprintln(
		u.output,
		"\nCtrl+H: return to chat  Ctrl+S: sessions  Ctrl+Q: quit",
	)
	return err
}

func (u *interactiveUI) renderLiveHistory(messages []screenMessage) error {
	if _, err := fmt.Fprintln(
		u.output,
		u.app.outputStyle.paint(
			ansiBold+ansiCyan,
			historySeparator("CHAT HISTORY", "="),
		),
	); err != nil {
		return err
	}
	if len(messages) == 0 {
		_, err := fmt.Fprintln(u.output, "History: (empty)")
		return err
	}

	for index, message := range messages {
		role, color := "ASSISTANT", ansiGreen
		switch message.role {
		case screenUser:
			role, color = "USER", ansiBlue
		case screenError:
			role, color = "ERROR", ansiRed
		}
		if _, err := fmt.Fprintln(
			u.output,
			u.app.outputStyle.paint(
				ansiBold+color,
				historySeparator(fmt.Sprintf("[%d] %s", index+1, role), "-"),
			),
		); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(u.output, message.content); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(
		u.output,
		u.app.outputStyle.paint(
			ansiBold+ansiCyan,
			historySeparator("END CHAT HISTORY", "="),
		),
	)
	return err
}

func normalizeScreenText(content string) string {
	return strings.ReplaceAll(content, "\r\n", "\n")
}
