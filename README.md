# Ask The Verse Backend

Go backend and terminal application for Ask The Verse.

## Requirements

- Go 1.26 or newer
- An OpenRouter API key

## Setup

```bash
cp .env.example .env
```

Set `OPENROUTER_API_KEY` and `OPENROUTER_MODEL` in `.env`, then run:

```bash
go run ./cmd/ask-the-verse-terminal
```

## Quality Checks

```bash
gofmt -w .
go vet ./...
go test -race ./...
```

CI also runs `govulncheck` and CodeQL.

## Related Repositories

- [GitHub Pages and documentation](https://github.com/Ask-The-Verse/Ask-The-Verse)
- [Frontend](https://github.com/Ask-The-Verse/Ask-The-Verse-Frontend)
