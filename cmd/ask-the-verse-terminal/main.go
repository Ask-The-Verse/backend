package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/agent"
	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/config"
	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/conversation"
	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/llm/openai"
	terminalapp "github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/terminal_app"
	"github.com/Ask-The-Verse/Ask-The-Verse-Backend/internal/tools"
)

const logFilePath = "logs/app.log"

func main() {
	if err := execute(
		context.Background(),
		os.Stdin,
		os.Stdout,
		os.Stderr,
		logFilePath,
	); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func execute(
	ctx context.Context,
	input io.Reader,
	output io.Writer,
	errorOutput io.Writer,
	logPath string,
) (runErr error) {
	logger, logFile, err := newFileLogger(logPath)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := logFile.Close(); runErr == nil && closeErr != nil {
			runErr = fmt.Errorf("close application log: %w", closeErr)
		}
	}()

	previousLogger := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(previousLogger)

	logger.Info("application starting", "command", "ask-the-verse-terminal")
	application, err := initializeApplication(input, output, errorOutput, logger)
	if err != nil {
		logger.Error("initialize application", "error", err)
		return err
	}
	if err = run(ctx, application); err != nil {
		logger.Error("run application", "error", err)
		return err
	}
	logger.Info("application stopped", "command", "ask-the-verse-terminal")
	return nil
}

func newFileLogger(path string) (*slog.Logger, *os.File, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil, fmt.Errorf("create application log: path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, nil, fmt.Errorf("create application log directory: %w", err)
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, nil, fmt.Errorf("open application log: %w", err)
	}
	return slog.New(slog.NewTextHandler(file, nil)), file, nil
}

func initializeApplication(
	input io.Reader,
	output io.Writer,
	errorOutput io.Writer,
	logger *slog.Logger,
) (*terminalapp.TerminalApp, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}

	enabledTools := make([]tools.Tool, 0, len(cfg.Tools.Enabled))
	for _, name := range cfg.Tools.Enabled {
		tool, exists := tools.Lookup(name)
		if !exists {
			logger.Warn("configured tool not found", "tool", name)
			continue
		}
		enabledTools = append(enabledTools, tool)
	}

	// Only configured tools are exposed to the model and executable by the agent.
	toolRegistry, err := tools.NewRegistry(enabledTools...)
	if err != nil {
		return nil, fmt.Errorf("create tool registry: %w", err)
	}

	llmClient := openai.NewClient(openai.Config{
		APIKey:  cfg.OpenRouter.APIKey,
		BaseURL: cfg.OpenRouter.BaseURL,
		Model:   cfg.OpenRouter.Model,
		AppName: cfg.OpenRouter.AppName,
		SiteURL: cfg.OpenRouter.SiteURL,
	})

	chatAgent, err := agent.NewAgent(llmClient, toolRegistry, agent.Config{
		SystemPrompt:  cfg.Agent.SystemPrompt,
		MaxToolRounds: cfg.Agent.MaxToolRounds,
	})
	if err != nil {
		return nil, err
	}

	sessionFactory := func() (terminalapp.Chatter, error) {
		return conversation.NewSession(chatAgent)
	}
	application, err := terminalapp.NewTerminalApp(sessionFactory, terminalapp.Config{
		StreamChat: cfg.App.StreamChat,
		Logger:     logger,
	}, input, output, errorOutput)
	if err != nil {
		return nil, err
	}
	return application, nil
}

func run(ctx context.Context, application *terminalapp.TerminalApp) error {
	return application.Run(ctx)
}
