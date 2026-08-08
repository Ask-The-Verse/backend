package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEnablesStreamChat(t *testing.T) {
	t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv("AGENT_MAX_TOOL_ROUNDS", "10")
	t.Setenv("APP_STREAM_CHAT", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if !cfg.App.StreamChat {
		t.Fatal("App.StreamChat = false, want true")
	}
}

func TestLoadRejectsInvalidStreamChat(t *testing.T) {
	t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	t.Setenv("AGENT_MAX_TOOL_ROUNDS", "10")
	t.Setenv("APP_STREAM_CHAT", "sometimes")

	_, err := Load()
	if err == nil {
		t.Fatal("Load returned nil error")
	}
	if !strings.Contains(err.Error(), "APP_STREAM_CHAT must be a boolean") {
		t.Fatalf("Load error = %q", err)
	}
}
