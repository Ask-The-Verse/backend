package terminalapp

import (
	"bufio"
	"errors"
	"fmt"
	"io"
)

var errTerminalExit = errors.New("terminal exit requested")

type menuKey int

const (
	menuKeyUnknown menuKey = iota
	menuKeyUp
	menuKeyDown
	menuKeyEnter
	menuKeyBack
	menuKeyExit
)

const (
	menuSwitch = iota
	menuCreate
	menuRemove
	menuBack
)

func (a *TerminalApp) openSessionMenu(reader *bufio.Reader) error {
	interactive := isInteractiveTerminal(a.input, a.output)
	return withRawTerminal(a.input, func() error {
		for {
			active, _ := a.sessions.Active()
			choice, back, err := a.chooseMenuItem(
				reader,
				"Chat Sessions",
				"Current: "+active.Name,
				[]string{
					"Switch session",
					"Create session",
					"Remove session",
					"Back to chat",
				},
				0,
				interactive,
			)
			if err != nil {
				return err
			}
			if back || choice == menuBack {
				return a.leaveSessionMenu(
					fmt.Sprintf("Active session: %s", active.Name),
					interactive,
				)
			}

			switch choice {
			case menuSwitch:
				switched, err := a.selectAndSwitchSession(reader, interactive)
				if err != nil {
					return err
				}
				if switched {
					return nil
				}
			case menuCreate:
				session, err := a.sessions.Create()
				if err != nil {
					return fmt.Errorf("create chat session: %w", err)
				}
				a.log().Info(
					"chat session created",
					"session_id", session.ID,
					"session_name", session.Name,
				)
				return a.leaveSessionMenu(
					fmt.Sprintf("Created and switched to %s.", session.Name),
					interactive,
				)
			case menuRemove:
				removed, err := a.selectAndRemoveSession(reader, interactive)
				if err != nil {
					return err
				}
				if removed {
					return nil
				}
			}
		}
	})
}

func (a *TerminalApp) selectAndSwitchSession(
	reader *bufio.Reader,
	interactive bool,
) (bool, error) {
	sessions := a.sessions.List()
	selected := activeSessionIndex(sessions)
	choice, back, err := a.chooseMenuItem(
		reader,
		"Switch Session",
		"Select a chat session",
		sessionLabels(sessions),
		selected,
		interactive,
	)
	if err != nil || back {
		return false, err
	}

	session, err := a.sessions.Switch(sessions[choice].ID)
	if err != nil {
		return false, fmt.Errorf("switch chat session: %w", err)
	}
	a.log().Info(
		"chat session switched",
		"session_id", session.ID,
		"session_name", session.Name,
	)
	return true, a.leaveSessionMenu(
		fmt.Sprintf("Switched to %s.", session.Name),
		interactive,
	)
}

func (a *TerminalApp) selectAndRemoveSession(
	reader *bufio.Reader,
	interactive bool,
) (bool, error) {
	sessions := a.sessions.List()
	if len(sessions) == 1 {
		return true, a.leaveSessionMenu(
			"Cannot remove the only chat session.",
			interactive,
		)
	}

	choice, back, err := a.chooseMenuItem(
		reader,
		"Remove Session",
		"Select a chat session to remove",
		sessionLabels(sessions),
		activeSessionIndex(sessions),
		interactive,
	)
	if err != nil || back {
		return false, err
	}

	removed, active, err := a.sessions.Remove(sessions[choice].ID)
	if err != nil {
		return false, fmt.Errorf("remove chat session: %w", err)
	}
	a.log().Info(
		"chat session removed",
		"session_id", removed.ID,
		"session_name", removed.Name,
		"active_session_id", active.ID,
	)
	return true, a.leaveSessionMenu(
		fmt.Sprintf("Removed %s. Active session: %s.", removed.Name, active.Name),
		interactive,
	)
}

func (a *TerminalApp) chooseMenuItem(
	reader *bufio.Reader,
	title string,
	subtitle string,
	items []string,
	selected int,
	interactive bool,
) (choice int, back bool, err error) {
	if len(items) == 0 {
		return 0, true, nil
	}
	if selected < 0 || selected >= len(items) {
		selected = 0
	}

	for {
		if err := a.renderMenu(title, subtitle, items, selected, interactive); err != nil {
			return 0, false, err
		}

		key, err := readMenuKey(reader)
		if errors.Is(err, io.EOF) {
			return 0, true, nil
		}
		if err != nil {
			return 0, false, fmt.Errorf("read session menu input: %w", err)
		}

		switch key {
		case menuKeyUp:
			selected = (selected - 1 + len(items)) % len(items)
		case menuKeyDown:
			selected = (selected + 1) % len(items)
		case menuKeyEnter:
			return selected, false, nil
		case menuKeyBack:
			return 0, true, nil
		case menuKeyExit:
			return 0, false, errTerminalExit
		}
	}
}

func (a *TerminalApp) renderMenu(
	title string,
	subtitle string,
	items []string,
	selected int,
	interactive bool,
) error {
	if interactive {
		if _, err := io.WriteString(a.output, clearTerminalScreen); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(
		a.output,
		a.outputStyle.paint(ansiBold+ansiCyan, title),
	); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.output, subtitle); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(a.output); err != nil {
		return err
	}
	for index, item := range items {
		prefix := "  "
		style := ""
		if index == selected {
			prefix = "> "
			style = ansiBold + ansiGreen
		}
		if _, err := fmt.Fprintln(
			a.output,
			a.outputStyle.paint(style, prefix+item),
		); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(a.output, "\nUse Up/Down and Enter. Press q to go back.")
	return err
}

func (a *TerminalApp) leaveSessionMenu(message string, interactive bool) error {
	if interactive {
		if _, err := io.WriteString(a.output, clearTerminalScreen); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(
		a.output,
		a.outputStyle.paint(ansiBold+ansiCyan, message),
	)
	return err
}

func readMenuKey(reader *bufio.Reader) (menuKey, error) {
	first, err := reader.ReadByte()
	if err != nil {
		return menuKeyUnknown, err
	}
	switch first {
	case '\r', '\n':
		return menuKeyEnter, nil
	case 'q', 'Q':
		return menuKeyBack, nil
	case 0x03:
		return menuKeyExit, nil
	case 'k', 'K':
		return menuKeyUp, nil
	case 'j', 'J':
		return menuKeyDown, nil
	case 0x1b:
		second, err := reader.ReadByte()
		if err != nil {
			return menuKeyBack, nil
		}
		if second != '[' {
			return menuKeyBack, nil
		}
		third, err := reader.ReadByte()
		if err != nil {
			return menuKeyUnknown, err
		}
		switch third {
		case 'A':
			return menuKeyUp, nil
		case 'B':
			return menuKeyDown, nil
		}
	}
	return menuKeyUnknown, nil
}

func sessionLabels(sessions []sessionInfo) []string {
	labels := make([]string, 0, len(sessions))
	for _, session := range sessions {
		current := ""
		if session.Active {
			current = " [current]"
		}
		labels = append(labels, fmt.Sprintf(
			"%s%s - %d messages",
			session.Name,
			current,
			session.MessageCount,
		))
	}
	return labels
}

func activeSessionIndex(sessions []sessionInfo) int {
	for index, session := range sessions {
		if session.Active {
			return index
		}
	}
	return 0
}
