package terminalapp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

type interactiveEventKind int

const (
	interactiveInputEvent interactiveEventKind = iota
	interactiveDeltaEvent
	interactiveDoneEvent
)

type interactiveKey int

const (
	interactiveUnknownKey interactiveKey = iota
	interactiveTextKey
	interactiveEnterKey
	interactiveBackspaceKey
	interactiveUpKey
	interactiveDownKey
	interactiveControlSKey
	interactiveControlQKey
	interactiveControlHKey
)

type interactiveEvent struct {
	kind      interactiveEventKind
	key       interactiveKey
	text      string
	sessionID uint64
	err       error
}

type interactiveUI struct {
	app      *TerminalApp
	ctx      context.Context
	output   io.Writer
	reader   *bufio.Reader
	events   chan interactiveEvent
	views    map[uint64]*sessionView
	drafts   map[uint64][]rune
	mode     interactiveMode
	selected int
	notice   string
	chatWG   sync.WaitGroup
}

func (a *TerminalApp) runInteractive(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	ui := &interactiveUI{
		app:    a,
		ctx:    runCtx,
		output: &crlfWriter{writer: a.output},
		reader: bufio.NewReader(a.input),
		events: make(chan interactiveEvent, 256),
		views:  make(map[uint64]*sessionView),
		drafts: make(map[uint64][]rune),
		mode:   interactiveChat,
	}
	for _, session := range a.sessions.Metadata() {
		ui.views[session.ID] = &sessionView{}
	}
	ui.startInput()
	defer func() {
		cancel()
		ui.stopAllChats()
		ui.chatWG.Wait()
	}()

	if err := ui.render(); err != nil {
		return fmt.Errorf("render terminal: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event := <-ui.events:
			quit, err := ui.handleEvent(event)
			if err != nil {
				return err
			}
			if quit {
				return nil
			}
		}
	}
}

func (u *interactiveUI) startInput() {
	go func() {
		for {
			key, text, err := readInteractiveKey(u.reader)
			event := interactiveEvent{
				kind: interactiveInputEvent,
				key:  key,
				text: text,
				err:  err,
			}
			select {
			case u.events <- event:
			case <-u.ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
}

func (u *interactiveUI) handleEvent(event interactiveEvent) (bool, error) {
	switch event.kind {
	case interactiveDeltaEvent, interactiveDoneEvent:
		return false, u.handleChatEvent(event)
	case interactiveInputEvent:
		if errors.Is(event.err, io.EOF) {
			return true, nil
		}
		if event.err != nil {
			return false, fmt.Errorf("read terminal input: %w", event.err)
		}
		return u.handleInput(event)
	default:
		return false, nil
	}
}

func (u *interactiveUI) handleInput(event interactiveEvent) (bool, error) {
	switch event.key {
	case interactiveControlQKey:
		return true, nil
	case interactiveControlSKey:
		if u.mode == interactiveMenu ||
			u.mode == interactiveSwitch ||
			u.mode == interactiveRemove {
			u.mode = interactiveChat
		} else {
			u.mode = interactiveMenu
			u.selected = 0
		}
		return false, u.render()
	case interactiveControlHKey:
		if u.mode == interactiveHistory {
			u.mode = interactiveChat
		} else {
			u.mode = interactiveHistory
		}
		return false, u.render()
	}

	switch u.mode {
	case interactiveChat:
		return false, u.handleChatInput(event)
	case interactiveMenu, interactiveSwitch, interactiveRemove:
		return false, u.handleMenuInput(event)
	case interactiveHistory:
		return false, nil
	default:
		return false, nil
	}
}

func (u *interactiveUI) handleChatInput(event interactiveEvent) error {
	active, _ := u.app.sessions.Active()
	view := u.view(active.ID)
	_, busy := view.snapshot()
	if busy {
		return nil
	}

	switch event.key {
	case interactiveTextKey:
		runes := []rune(event.text)
		u.drafts[active.ID] = append(u.drafts[active.ID], runes...)
		_, err := io.WriteString(u.output, event.text)
		return err
	case interactiveBackspaceKey:
		draft := u.drafts[active.ID]
		if len(draft) == 0 {
			return nil
		}
		u.drafts[active.ID] = draft[:len(draft)-1]
		_, err := io.WriteString(u.output, "\b \b")
		return err
	case interactiveEnterKey:
		message := strings.TrimSpace(string(u.drafts[active.ID]))
		u.drafts[active.ID] = nil
		if message == "" {
			return u.renderChat()
		}
		if err := u.startChat(active.ID, message); err != nil {
			u.notice = err.Error()
		}
		return u.renderChat()
	default:
		return nil
	}
}

func (u *interactiveUI) handleMenuInput(event interactiveEvent) error {
	itemCount := 4
	if u.mode == interactiveSwitch || u.mode == interactiveRemove {
		itemCount = len(u.sessionList())
	}
	if itemCount == 0 {
		u.selected = 0
		return nil
	}

	switch event.key {
	case interactiveUpKey:
		u.selected = (u.selected - 1 + itemCount) % itemCount
		return u.render()
	case interactiveDownKey:
		u.selected = (u.selected + 1) % itemCount
		return u.render()
	case interactiveEnterKey:
		return u.selectMenuItem()
	default:
		return nil
	}
}

func (u *interactiveUI) selectMenuItem() error {
	switch u.mode {
	case interactiveMenu:
		return u.selectMainMenuItem()
	case interactiveSwitch:
		return u.switchSession()
	case interactiveRemove:
		return u.removeSession()
	default:
		return nil
	}
}

func (u *interactiveUI) selectMainMenuItem() error {
	switch u.selected {
	case menuSwitch:
		sessions := u.sessionList()
		u.mode = interactiveSwitch
		u.selected = activeSessionIndex(sessions)
	case menuCreate:
		session, err := u.app.sessions.Create()
		if err != nil {
			u.notice = "Create session: " + err.Error()
			return u.render()
		}
		u.views[session.ID] = &sessionView{}
		u.app.log().Info(
			"chat session created",
			"session_id", session.ID,
			"session_name", session.Name,
		)
		u.mode = interactiveChat
		u.notice = "Created and switched to " + session.Name + "."
	case menuRemove:
		sessions := u.sessionList()
		if len(sessions) == 1 {
			u.notice = "Cannot remove the only chat session."
			return u.render()
		}
		u.mode = interactiveRemove
		u.selected = activeSessionIndex(sessions)
	case menuBack:
		u.mode = interactiveChat
	}
	return u.render()
}

func (u *interactiveUI) switchSession() error {
	sessions := u.sessionList()
	if u.selected < 0 || u.selected >= len(sessions) {
		return fmt.Errorf("switch session: invalid selection")
	}
	session, err := u.app.sessions.Switch(sessions[u.selected].ID)
	if err != nil {
		return fmt.Errorf("switch session: %w", err)
	}
	u.app.log().Info(
		"chat session switched",
		"session_id", session.ID,
		"session_name", session.Name,
	)
	u.mode = interactiveChat
	u.notice = "Switched to " + session.Name + "."
	return u.render()
}

func (u *interactiveUI) removeSession() error {
	sessions := u.sessionList()
	if u.selected < 0 || u.selected >= len(sessions) {
		return fmt.Errorf("remove session: invalid selection")
	}

	id := sessions[u.selected].ID
	if view, exists := u.views[id]; exists {
		view.stop()
	}
	removed, active, err := u.app.sessions.Remove(id)
	if err != nil {
		return fmt.Errorf("remove session: %w", err)
	}
	delete(u.views, id)
	delete(u.drafts, id)
	u.app.log().Info(
		"chat session removed",
		"session_id", removed.ID,
		"session_name", removed.Name,
		"active_session_id", active.ID,
	)
	u.mode = interactiveChat
	u.notice = fmt.Sprintf(
		"Removed %s. Active session: %s.",
		removed.Name,
		active.Name,
	)
	return u.render()
}

func (u *interactiveUI) handleChatEvent(event interactiveEvent) error {
	active, _ := u.app.sessions.Active()
	if event.sessionID != active.ID {
		return nil
	}
	if u.mode == interactiveChat ||
		(u.mode == interactiveHistory && event.kind == interactiveDoneEvent) {
		return u.render()
	}
	return nil
}

func (u *interactiveUI) startChat(sessionID uint64, input string) error {
	active, chatter := u.app.sessions.Active()
	if active.ID != sessionID {
		return fmt.Errorf("active session changed")
	}

	chatCtx, cancel := context.WithCancel(u.ctx)
	view := u.view(sessionID)
	if !view.start(input, cancel) {
		cancel()
		return fmt.Errorf("%s is already generating a response", active.Name)
	}

	historyStart, trackToolCalls := historyPosition(chatter)
	u.chatWG.Add(1)
	go func() {
		defer u.chatWG.Done()

		answer, err := u.executeChat(chatCtx, sessionID, chatter, input, view)
		if err == nil && trackToolCalls {
			u.app.logToolCallsSince(chatter, historyStart)
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			u.app.log().Error(
				"chat",
				"session_id", sessionID,
				"error", err,
			)
		}
		view.finish(normalizeScreenText(answer), err)

		select {
		case u.events <- interactiveEvent{
			kind:      interactiveDoneEvent,
			sessionID: sessionID,
			err:       err,
		}:
		case <-u.ctx.Done():
		}
	}()
	return nil
}

func (u *interactiveUI) executeChat(
	ctx context.Context,
	sessionID uint64,
	chatter Chatter,
	input string,
	view *sessionView,
) (string, error) {
	streaming := u.app.streamingChatter(chatter, u.app.streamChat)
	if streaming == nil {
		return chatter.Chat(ctx, input)
	}

	started := false
	answer, err := streaming.ChatStream(ctx, input, func(delta string) error {
		if delta == "" {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		started = true
		view.appendAssistant(normalizeScreenText(delta))
		select {
		case u.events <- interactiveEvent{
			kind:      interactiveDeltaEvent,
			sessionID: sessionID,
		}:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if errors.Is(err, llm.ErrStreamingUnsupported) && !started {
		return chatter.Chat(ctx, input)
	}
	return answer, err
}

func (u *interactiveUI) view(sessionID uint64) *sessionView {
	view, exists := u.views[sessionID]
	if !exists {
		view = &sessionView{}
		u.views[sessionID] = view
	}
	return view
}

func (u *interactiveUI) sessionList() []sessionInfo {
	sessions := u.app.sessions.Metadata()
	for index := range sessions {
		view := u.view(sessions[index].ID)
		messages, _ := view.snapshot()
		sessions[index].MessageCount = len(messages)
	}
	return sessions
}

func (u *interactiveUI) stopAllChats() {
	for _, view := range u.views {
		view.stop()
	}
}

func readInteractiveKey(reader *bufio.Reader) (interactiveKey, string, error) {
	current, _, err := reader.ReadRune()
	if err != nil {
		return interactiveUnknownKey, "", err
	}
	switch current {
	case 0x13:
		return interactiveControlSKey, "", nil
	case 0x11, 0x03:
		return interactiveControlQKey, "", nil
	case 0x08:
		return interactiveControlHKey, "", nil
	case 0x7f:
		return interactiveBackspaceKey, "", nil
	case '\r', '\n':
		return interactiveEnterKey, "", nil
	case 0x1b:
		next, _, err := reader.ReadRune()
		if err != nil {
			return interactiveUnknownKey, "", err
		}
		if next != '[' {
			return interactiveUnknownKey, "", nil
		}
		direction, _, err := reader.ReadRune()
		if err != nil {
			return interactiveUnknownKey, "", err
		}
		switch direction {
		case 'A':
			return interactiveUpKey, "", nil
		case 'B':
			return interactiveDownKey, "", nil
		}
		return interactiveUnknownKey, "", nil
	default:
		if current < 0x20 {
			return interactiveUnknownKey, "", nil
		}
		return interactiveTextKey, string(current), nil
	}
}
