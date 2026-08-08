package terminalapp

import (
	"fmt"
	"io"
	"os"

	"golang.org/x/term"
)

const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiGray    = "\x1b[90m"
	ansiRed     = "\x1b[31m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiBlue    = "\x1b[34m"
	ansiMagenta = "\x1b[35m"
	ansiCyan    = "\x1b[36m"
)

const clearTerminalScreen = "\x1b[H\x1b[2J\x1b[3J"

type terminalStyle struct {
	enabled bool
}

func newTerminalStyle(writer io.Writer) terminalStyle {
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled {
		return terminalStyle{}
	}
	if os.Getenv("TERM") == "dumb" {
		return terminalStyle{}
	}

	file, ok := writer.(*os.File)
	if !ok {
		return terminalStyle{}
	}
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return terminalStyle{}
	}
	return terminalStyle{enabled: true}
}

func isInteractiveTerminal(input io.Reader, output io.Writer) bool {
	inputFile, inputOK := input.(*os.File)
	outputFile, outputOK := output.(*os.File)
	return inputOK &&
		outputOK &&
		term.IsTerminal(int(inputFile.Fd())) &&
		term.IsTerminal(int(outputFile.Fd()))
}

func withRawTerminal(input io.Reader, run func() error) (runErr error) {
	file, ok := input.(*os.File)
	if !ok || !term.IsTerminal(int(file.Fd())) {
		return run()
	}

	state, err := term.MakeRaw(int(file.Fd()))
	if err != nil {
		return fmt.Errorf("enable raw terminal input: %w", err)
	}
	defer func() {
		if err := term.Restore(int(file.Fd()), state); runErr == nil && err != nil {
			runErr = fmt.Errorf("restore terminal input: %w", err)
		}
	}()
	return run()
}

func (s terminalStyle) paint(color, content string) string {
	if !s.enabled {
		return content
	}
	return color + content + ansiReset
}

func (s terminalStyle) start(color string) string {
	if !s.enabled {
		return ""
	}
	return color
}

func (s terminalStyle) reset() string {
	if !s.enabled {
		return ""
	}
	return ansiReset
}
