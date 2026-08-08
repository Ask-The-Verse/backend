package terminalapp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm"
)

func writeChatHistory(
	writer io.Writer,
	messages []llm.Message,
	style terminalStyle,
) error {
	output := historyWriter{
		writer: writer,
		style:  style,
	}
	output.styledLine(ansiBold+ansiCyan, historySeparator("CHAT HISTORY", "="))

	if len(messages) == 0 {
		output.content("History", "(empty)")
	} else {
		for index, message := range messages {
			output.line("")
			output.styledLine(
				ansiBold+historyRoleColor(message.Role),
				historySeparator(
					fmt.Sprintf("[%d] %s", index+1, historyRole(message.Role)),
					"-",
				),
			)

			switch message.Role {
			case llm.RoleTool:
				output.line("Tool Call ID: %s", displayValue(message.ToolCallID))
				output.content("Result", prettyJSON([]byte(message.Content)))
			default:
				if message.Content != "" || len(message.ToolCalls) == 0 {
					output.content("Content", displayValue(message.Content))
				}
			}

			for callIndex, call := range message.ToolCalls {
				output.styledLine(
					ansiBold+ansiYellow,
					historySeparator(fmt.Sprintf("TOOL CALL %d", callIndex+1), "-"),
				)
				output.line("ID: %s", displayValue(call.ID))
				output.line("Name: %s", displayValue(call.Name))
				output.content("Arguments", prettyJSON(call.Arguments))
			}
		}
	}

	output.styledLine(ansiBold+ansiCyan, historySeparator("END CHAT HISTORY", "="))
	return output.err
}

func historySeparator(title, symbol string) string {
	const sideWidth = 20

	side := strings.Repeat(symbol, sideWidth)
	return side + " " + title + " " + side
}

func historyRole(role llm.Role) string {
	switch role {
	case llm.RoleSystem:
		return "SYSTEM"
	case llm.RoleUser:
		return "USER"
	case llm.RoleAssistant:
		return "ASSISTANT"
	case llm.RoleTool:
		return "TOOL RESULT"
	default:
		return strings.ToUpper(string(role))
	}
}

func historyRoleColor(role llm.Role) string {
	switch role {
	case llm.RoleSystem:
		return ansiMagenta
	case llm.RoleUser:
		return ansiBlue
	case llm.RoleAssistant:
		return ansiGreen
	case llm.RoleTool:
		return ansiYellow
	default:
		return ansiCyan
	}
}

func prettyJSON(raw []byte) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "(empty)"
	}

	var formatted bytes.Buffer
	if err := json.Indent(&formatted, raw, "", "  "); err == nil {
		return formatted.String()
	}
	return string(raw)
}

func displayValue(value string) string {
	if value == "" {
		return "(empty)"
	}
	return value
}

type historyWriter struct {
	writer io.Writer
	style  terminalStyle
	err    error
}

func (w *historyWriter) line(format string, arguments ...any) {
	if w.err != nil {
		return
	}
	_, w.err = fmt.Fprintf(w.writer, format+"\n", arguments...)
}

func (w *historyWriter) styledLine(color, content string) {
	w.line("%s", w.style.paint(color, content))
}

func (w *historyWriter) content(label, content string) {
	w.line("%s:", label)
	w.styledLine(ansiGray, strings.Repeat("=", 64))
	w.line("%s", content)
	w.styledLine(ansiGray, strings.Repeat("=", 64))
}
