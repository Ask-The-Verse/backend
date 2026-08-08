package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadDefaultsAndCustomValues_BitsUT(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
		t.Setenv("OPENROUTER_API_KEY", "test-key")
		t.Setenv("AGENT_MAX_TOOL_ROUNDS", "")
		t.Setenv("APP_STREAM_CHAT", "true")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.OpenRouter.BaseURL != defaultBaseURL ||
			cfg.OpenRouter.Model != defaultModel ||
			cfg.Agent.MaxToolRounds != defaultMaxToolRounds ||
			!reflect.DeepEqual(cfg.Tools.Enabled, defaultEnabledTools) {
			t.Fatalf("default config = %#v", cfg)
		}
	})

	t.Run("custom values", func(t *testing.T) {
		t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
		t.Setenv("OPENROUTER_API_KEY", " custom-key ")
		t.Setenv("OPENROUTER_BASE_URL", " https://example.test/v1 ")
		t.Setenv("OPENROUTER_MODEL", "test-model")
		t.Setenv("OPENROUTER_APP_NAME", "Test App")
		t.Setenv("OPENROUTER_SITE_URL", "https://site.test")
		t.Setenv("AGENT_SYSTEM_PROMPT", "test prompt")
		t.Setenv("AGENT_MAX_TOOL_ROUNDS", "3")
		t.Setenv("AGENT_ENABLED_TOOLS", "first, second,first, ,third")
		t.Setenv("APP_STREAM_CHAT", "false")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.OpenRouter.APIKey != "custom-key" ||
			cfg.OpenRouter.BaseURL != "https://example.test/v1" ||
			cfg.Agent.MaxToolRounds != 3 ||
			cfg.App.StreamChat {
			t.Fatalf("custom config = %#v", cfg)
		}
		if !reflect.DeepEqual(cfg.Tools.Enabled, []string{"first", "second", "third"}) {
			t.Fatalf("enabled tools = %#v", cfg.Tools.Enabled)
		}
	})
}

func TestLoadRejectsInvalidEnvironment_BitsUT(t *testing.T) {
	t.Run("missing API key", func(t *testing.T) {
		t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
		t.Setenv("OPENROUTER_API_KEY", " ")
		t.Setenv("AGENT_MAX_TOOL_ROUNDS", "1")
		t.Setenv("APP_STREAM_CHAT", "true")

		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "OPENROUTER_API_KEY is required") {
			t.Fatalf("Load error = %v", err)
		}
	})

	t.Run("invalid tool rounds", func(t *testing.T) {
		t.Setenv("DOTENV_PATH", filepath.Join(t.TempDir(), "missing.env"))
		t.Setenv("OPENROUTER_API_KEY", "test-key")
		t.Setenv("AGENT_MAX_TOOL_ROUNDS", "0")

		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "must be a positive integer") {
			t.Fatalf("Load error = %v", err)
		}
	})

	t.Run("dotenv read failure", func(t *testing.T) {
		t.Setenv("DOTENV_PATH", t.TempDir())
		t.Setenv("OPENROUTER_API_KEY", "test-key")

		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "load environment file") {
			t.Fatalf("Load error = %v", err)
		}
	})
}

func TestEnvironmentHelpers_BitsUT(t *testing.T) {
	t.Setenv("BITS_VALUE", "  configured  ")
	if got := value("BITS_VALUE", "fallback"); got != "configured" {
		t.Fatalf("value = %q", got)
	}

	t.Setenv("BITS_POSITIVE", "")
	if got, err := positiveInt("BITS_POSITIVE", 7); err != nil || got != 7 {
		t.Fatalf("positiveInt fallback = (%d, %v)", got, err)
	}
	t.Setenv("BITS_POSITIVE", "12")
	if got, err := positiveInt("BITS_POSITIVE", 7); err != nil || got != 12 {
		t.Fatalf("positiveInt configured = (%d, %v)", got, err)
	}
	t.Setenv("BITS_POSITIVE", "bad")
	if _, err := positiveInt("BITS_POSITIVE", 7); err == nil {
		t.Fatal("positiveInt accepted a non-integer")
	}

	const boolKey = "BITS_BOOLEAN_UNSET"
	_ = os.Unsetenv(boolKey)
	t.Cleanup(func() { _ = os.Unsetenv(boolKey) })
	if got, err := boolean(boolKey, true); err != nil || !got {
		t.Fatalf("boolean fallback = (%v, %v)", got, err)
	}
	t.Setenv(boolKey, " false ")
	if got, err := boolean(boolKey, true); err != nil || got {
		t.Fatalf("boolean configured = (%v, %v)", got, err)
	}

	const listKey = "BITS_LIST_UNSET"
	_ = os.Unsetenv(listKey)
	t.Cleanup(func() { _ = os.Unsetenv(listKey) })
	fallback := []string{"one", "two"}
	got := stringList(listKey, fallback)
	got[0] = "changed"
	if fallback[0] != "one" {
		t.Fatal("stringList returned the fallback slice without copying it")
	}
	t.Setenv(listKey, "one, two,one, ,three")
	if got := stringList(listKey, nil); !reflect.DeepEqual(
		got,
		[]string{"one", "two", "three"},
	) {
		t.Fatalf("stringList = %#v", got)
	}
}
