// Package config owns environment loading, defaults, and validation.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	defaultEnvFile       = ".env"
	defaultBaseURL       = "https://openrouter.ai/api/v1"
	defaultModel         = "google/gemma-4-26b-a4b-it:free"
	defaultAppName       = "Ask The Verse"
	defaultSiteURL       = "http://localhost"
	defaultMaxToolRounds = 10
	defaultSystemPrompt  = "You are Ask The Verse, a concise Star Citizen assistant. Use the available tools whenever they can provide relevant game data."
	defaultStreamChat    = true
)

var defaultEnabledTools = []string{
	"get_ship_info",
	"compare_ships",
	"find_components",
}

type Config struct {
	OpenRouter OpenRouter
	Agent      Agent
	Tools      Tools
	App        App
}

type OpenRouter struct {
	APIKey  string
	BaseURL string
	Model   string
	AppName string
	SiteURL string
}

type Agent struct {
	SystemPrompt  string
	MaxToolRounds int
}

type Tools struct {
	Enabled []string
}

type App struct {
	StreamChat bool
}

// Load reads .env first and then builds a validated configuration. Existing
// process environment variables take precedence over values in .env.
func Load() (Config, error) {
	envFile := value("DOTENV_PATH", defaultEnvFile)
	if err := godotenv.Load(envFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("load environment file %q: %w", envFile, err)
	}

	maxToolRounds, err := positiveInt("AGENT_MAX_TOOL_ROUNDS", defaultMaxToolRounds)
	if err != nil {
		return Config{}, err
	}
	streamChat, err := boolean("APP_STREAM_CHAT", defaultStreamChat)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		OpenRouter: OpenRouter{
			APIKey:  value("OPENROUTER_API_KEY", ""),
			BaseURL: value("OPENROUTER_BASE_URL", defaultBaseURL),
			Model:   value("OPENROUTER_MODEL", defaultModel),
			AppName: value("OPENROUTER_APP_NAME", defaultAppName),
			SiteURL: value("OPENROUTER_SITE_URL", defaultSiteURL),
		},
		Agent: Agent{
			SystemPrompt:  value("AGENT_SYSTEM_PROMPT", defaultSystemPrompt),
			MaxToolRounds: maxToolRounds,
		},
		Tools: Tools{
			Enabled: stringList("AGENT_ENABLED_TOOLS", defaultEnabledTools),
		},
		App: App{
			StreamChat: streamChat,
		},
	}

	if cfg.OpenRouter.APIKey == "" {
		return Config{}, fmt.Errorf("OPENROUTER_API_KEY is required")
	}
	return cfg, nil
}

func value(key, fallback string) string {
	if configured, exists := os.LookupEnv(key); exists {
		return strings.TrimSpace(configured)
	}
	return fallback
}

func positiveInt(key string, fallback int) (int, error) {
	raw := value(key, "")
	if raw == "" {
		return fallback, nil
	}

	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", key)
	}
	return parsed, nil
}

func boolean(key string, fallback bool) (bool, error) {
	raw, exists := os.LookupEnv(key)
	if !exists {
		return fallback, nil
	}

	parsed, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean", key)
	}
	return parsed, nil
}

func stringList(key string, fallback []string) []string {
	raw, exists := os.LookupEnv(key)
	if !exists {
		return append([]string(nil), fallback...)
	}

	seen := make(map[string]struct{})
	result := make([]string, 0)
	for item := range strings.SplitSeq(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, duplicate := seen[item]; duplicate {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return result
}
