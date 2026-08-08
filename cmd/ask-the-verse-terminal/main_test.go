package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitializeApplicationWiresConfiguredTools_BitsUT(t *testing.T) {
	t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv("AGENT_ENABLED_TOOLS", "get_ship_info,missing_tool")
	t.Setenv("APP_STREAM_CHAT", "false")

	var output bytes.Buffer
	var errorOutput bytes.Buffer
	var logOutput bytes.Buffer
	application, err := initializeApplication(
		strings.NewReader("exit\n"),
		&output,
		&errorOutput,
		slog.New(slog.NewTextHandler(&logOutput, nil)),
	)
	if err != nil {
		t.Fatalf("initialize application: %v", err)
	}
	if err := run(context.Background(), application); err != nil {
		t.Fatalf("run application: %v", err)
	}
	if !strings.Contains(output.String(), "Ask The Verse") {
		t.Fatalf("output = %q, want application banner", output.String())
	}
	if !strings.Contains(logOutput.String(), "configured tool not found") ||
		!strings.Contains(logOutput.String(), "missing_tool") {
		t.Fatalf("log output = %q, want unknown-tool warning", logOutput.String())
	}
	if errorOutput.Len() != 0 {
		t.Fatalf("error output = %q, want no operational logs", errorOutput.String())
	}
}

func TestInitializeApplicationReturnsConfigurationError_BitsUT(t *testing.T) {
	t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
	t.Setenv("OPENROUTER_API_KEY", "")

	_, err := initializeApplication(
		strings.NewReader("exit\n"),
		&bytes.Buffer{},
		&bytes.Buffer{},
		slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	)
	if err == nil || !strings.Contains(err.Error(), "OPENROUTER_API_KEY is required") {
		t.Fatalf("run error = %v, want missing API key error", err)
	}
}

func TestExecuteWritesApplicationLog_BitsUT(t *testing.T) {
	t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv("AGENT_ENABLED_TOOLS", "")
	t.Setenv("APP_STREAM_CHAT", "false")

	logPath := filepath.Join(t.TempDir(), "logs", "app.log")
	err := execute(
		context.Background(),
		strings.NewReader("exit\n"),
		&bytes.Buffer{},
		&bytes.Buffer{},
		logPath,
	)
	if err != nil {
		t.Fatalf("execute application: %v", err)
	}

	logContent, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read application log: %v", err)
	}
	for _, expected := range []string{
		"application starting",
		"terminal app started",
		"terminal app stopped",
		"application stopped",
	} {
		if !strings.Contains(string(logContent), expected) {
			t.Fatalf("application log does not contain %q:\n%s", expected, logContent)
		}
	}
}
