# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

`howtfdoi` is a CLI tool that provides instant command-line answers powered by AI (Claude, ChatGPT, or LM Studio). Users ask natural language questions about CLI commands and get immediate, concise answers with syntax highlighting.

## Building & Testing

```bash
# Build the binary
go build -o howtfdoi ./cmd/howtfdoi

# Build with version info (uses Makefile)
make build

# Install to Go bin directory
go install ./cmd/howtfdoi

# Test basic functionality
./howtfdoi tarball a directory

# Test with flags
./howtfdoi -c list files          # Copy to clipboard
./howtfdoi -e tar                 # Show examples
./howtfdoi -x list files          # Execute with confirmation
./howtfdoi -v find large files    # Verbose mode (shows data dir, config file, history saves)

# Config file skeleton
./howtfdoi config example          # print every option with its default
XDG_CONFIG_HOME=/tmp/testconfig ./howtfdoi config init
XDG_CONFIG_HOME=/tmp/testconfig ./howtfdoi config update

# Test version and help
./howtfdoi --version              # Show version info
./howtfdoi --help                 # Show usage, flags, and examples

# Test interactive mode
./howtfdoi                        # Launches REPL (or first-run setup if no API key)

# Test with OpenAI/ChatGPT
export OPENAI_API_KEY="your-key"
HOWTFDOI_AI_PROVIDER=openai ./howtfdoi list files
HOWTFDOI_AI_PROVIDER=chatgpt ./howtfdoi list files  # chatgpt is an alias for openai

# Test with LM Studio (local)
# First, start LM Studio and load a model
HOWTFDOI_AI_PROVIDER=lmstudio ./howtfdoi list files
LMSTUDIO_BASE_URL=http://localhost:1234/v1 LMSTUDIO_MODEL=local-model HOWTFDOI_AI_PROVIDER=lmstudio ./howtfdoi list files

# Check history (XDG Base Directory compliant)
cat ~/.local/state/howtfdoi/history.log

# Test with custom XDG directories
XDG_STATE_HOME=/tmp/test ./howtfdoi list files
XDG_CONFIG_HOME=/tmp/testconfig ./howtfdoi list files

# Test first-run setup (delete config file, unset env vars)
rm ~/.config/howtfdoi/howtfdoi.yaml
ANTHROPIC_API_KEY="" OPENAI_API_KEY="" ./howtfdoi list files
```

## Architecture

### Package Layout

The binary lives in `cmd/howtfdoi`; everything else is in `internal/` packages, each with its tests beside it (tests use the package's unexported functions, so they cannot live in a separate `tests/` directory). Dependencies flow one way, top to bottom:

| Package | Responsibility |
|---|---|
| `cmd/howtfdoi` | `main`, flag parsing, `runOneShot`, `handleResponse`, `executeCommand`, help text (`printUsage`), shell completions |
| `internal/tui` | Bubbletea v2 interactive mode (`tui.Run`), inline flag parsing (`parseInteractiveLine`), in-TUI `-x` via `pausingExec` |
| `internal/query` | `query.Run` / `query.RunStreaming` (system prompt, timeout, streaming), piped stdin context (`ReadPipedContext`, `AppendPipedContext`) |
| `internal/history` | `history.Save` (0600 file, rotation at 1 MB, `disable_history`) |
| `internal/provider` | `Provider` / `StreamingProvider` interfaces, `Anthropic`, `OpenAI` (also LM Studio and Ollama via `NewOpenAICompatible`), `provider.New(cfg)` |
| `internal/response` | `Response` parsing (`ParseForMode`), `lineRenderer`, `StreamPrinter`, `Display`, `RenderExamplesLipgloss` |
| `internal/config` | `Config` / `FileConfig`, `config.Setup` (env > file > defaults), first-run setup, 1Password `op://` keys, config skeleton and `howtfdoi config ...` subcommands |
| `internal/safety` | `SanitizeTerminalText`, `ValidateCommand`, `IsDangerous`, `NewShellCommand` (strips API keys from the `-x` environment) |
| `internal/termio` | Terminal I/O helpers: `ReadLine`, `ReadSecret`, `OpenTerminal`, `Confirm`, `IsPipedInput`, `ClipboardHint` |
| `internal/version` | `Version` (set with `-ldflags -X github.com/neckbeardprince/howtfdoi/internal/version.Version=...`) and `Repository` |

### Core Flow

1. **Argument parsing** (`cmd/howtfdoi`): `completion` and `config` subcommands are handled before flags; then `-c`, `-e`, `-x`, `-v`
2. **Config loading** (`config.Setup`): config file, provider and API key resolution (env vars > config file > first-run setup), `op://` keys resolved with `op read`
3. **Query** (`query.RunStreaming`): `provider.New(cfg)` builds the provider; the answer streams through `response.StreamPrinter` when stdout is a terminal
4. **Post-processing** (`handleResponse`): dangerous-command warning, `history.Save`, clipboard, `-x` execution (`executeCommand`)

### Key Components

**Config** (`internal/config`)

- YAML at `$XDG_CONFIG_HOME/howtfdoi/howtfdoi.yaml` (default `~/.config/howtfdoi/howtfdoi.yaml`), written atomically by `writeConfigAtomic()` (0600 temp file + rename, follows symlinks); `ensureConfigGitignore()` adds a `.gitignore` next to it
- `readConfigFile()`: a missing file is a zero value, a parse error is returned and is fatal in `Setup`, so first-run setup never overwrites a broken file
- `configSections()` (`skeleton.go`): single source of truth for every config option. Drives `howtfdoi config example|init|update|path` and `examples/howtfdoi.example.yaml`. **When adding a `FileConfig` field, add it here too**, then run `make example-config`. `TestConfigSectionsCoverFileConfig` and `TestExampleConfigFileUpToDate` fail until both are done
- `updateConfigFile()`: appends options missing from an existing file as commented lines; existing bytes are kept as is
- `readOnePasswordSecret()` (`onepassword.go`): resolves an `op://` key with `op read --no-newline` (no shell, 2-minute timeout, stdin attached only when it is a terminal). `opCommand` is a variable so tests use a fake `op` script
- `runFirstTimeSetup()` (`setup.go`): runs when no API key is found and stdin is a terminal; merges answers into the existing config

**Providers** (`internal/provider`)

- `Anthropic`: Anthropic SDK streaming with prompt caching
- `OpenAI`: hosted OpenAI sends `max_completion_tokens` and a reasoning effort; `NewOpenAICompatible` targets LM Studio or Ollama and sends `max_tokens`

**Response** (`internal/response`)

- `ParseForMode()` sanitizes output and follows the `-e` flag for the response kind
- `lineRenderer` is shared by streamed output (`StreamPrinter`), non-streamed output (`Display`), and the TUI (`RenderExamplesLipgloss`)

**Safety** (`internal/safety`, `cmd/howtfdoi/handle.go`)

- `IsDangerous()`: pre-compiled `dangerousPatterns` regexes; warnings only, the confirmation prompt is the real gate
- `SanitizeTerminalText()`: strips C0/C1 controls, ESC, CR, DEL, and bidi overrides from every response
- `ValidateCommand()`: refuses empty, multi-line, or control-character commands
- `executeCommand()`: reads y/N from `/dev/tty` (`termio.OpenTerminal`), never stdin; `NewShellCommand` removes `ANTHROPIC_API_KEY` and `OPENAI_API_KEY` from the command's environment

**Interactive Mode** (`internal/tui`)

- `-x` enters `tuiStateConfirm`, then runs the command with `tea.Exec` (`pausingExec`) and returns to the TUI
- Supports inline flags within queries (`-c`, `-x`, `-e`); exit with "exit" or "quit"

## System Prompt Strategy

Two prompt modes:

1. **Standard mode**: Concise answers, command + brief explanation
2. **Examples mode** (`-e` flag): 3-5 practical use cases

Both prompts include platform info and are optimized for brevity. When using Anthropic, the system prompt has prompt caching enabled to reduce latency and cost on repeated queries.

## Dependencies

- `github.com/anthropics/anthropic-sdk-go` - Claude API client
- `github.com/sashabaranov/go-openai` - OpenAI/ChatGPT API client (also used for LM Studio)
- `github.com/fatih/color` - Terminal colors
- `github.com/atotto/clipboard` - Cross-platform clipboard
- `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2` - Interactive TUI
- `github.com/mattn/go-isatty` - Terminal detection for first-run setup
- `go.yaml.in/yaml/v4` - YAML config file parsing
- `golang.org/x/term` - Hidden API key input

## Environment Requirements

- `ANTHROPIC_API_KEY` environment variable or config file entry (required for Claude/Anthropic)
- `OPENAI_API_KEY` environment variable or config file entry (required for ChatGPT/OpenAI)
- `HOWTFDOI_AI_PROVIDER` environment variable (optional, defaults to anthropic)
- `LMSTUDIO_BASE_URL` environment variable (optional for LM Studio, defaults to http://localhost:1234/v1)
- `LMSTUDIO_MODEL` environment variable (optional for LM Studio, defaults to local-model)
- `XDG_CONFIG_HOME` to override config directory (default: `~/.config`)
- `XDG_STATE_HOME` to override state directory (default: `~/.local/state`)
- Terminal with ANSI color support for best experience
- Clipboard support requires platform-specific tools (xclip/xsel on Linux)
- For LM Studio: LM Studio application running locally with a model loaded

## Config File

Located at `$XDG_CONFIG_HOME/howtfdoi/howtfdoi.yaml` (default `~/.config/howtfdoi/howtfdoi.yaml`):

```yaml
# WARNING: This file contains API keys. Do NOT commit this file to git.
# Add this file to your .gitignore if it is inside a repository.
provider: anthropic
anthropic_api_key: sk-ant-...
openai_api_key: sk-...
# For LM Studio (local):
# provider: lmstudio
# lmstudio_base_url: http://localhost:1234/v1
# lmstudio_model: local-model
```

A `.gitignore` is automatically created in the config directory to ignore `howtfdoi.yaml`.

## Feature Flags

- `-c` Copy command to clipboard
- `-e` Show multiple examples (changes prompt strategy)
- `-x` Execute command with confirmation prompt
- `-v` Enable verbose mode (shows data directory, config file path, AI provider, history save confirmations)
- `--version` Show version information and repository URL
- `--help` / `-h` Show usage, available flags, and examples

## History Format

Stored at `$XDG_STATE_HOME/howtfdoi/history.log` (or `~/.local/state/howtfdoi/history.log` by default):

```
[YYYY-MM-DD HH:MM:SS] query text
response text
---
```

The tool follows the XDG Base Directory specification for state files. Set `XDG_STATE_HOME` to customize the location.

## Response Parsing Logic

The parser assumes:

- First non-empty line is the command
- Remaining lines are explanation
- Handles cases where Claude returns unstructured text

## Adding New Dangerous Patterns

Update the `dangerousPatterns` slice in `internal/safety/safety.go` with pre-compiled `*regexp.Regexp` objects. The patterns are compiled once at startup for performance. The checker runs on all responses and displays yellow warnings.

Example:
```go
dangerousPatterns = []*regexp.Regexp{
    regexp.MustCompile(`rm\s+-rf\s+/`),
    regexp.MustCompile(`your-new-pattern-here`),
}
```

## Platform-Specific Behavior

The tool detects `darwin`, `linux`, `windows` via `runtime.GOOS` and includes platform context in queries. Claude adapts commands accordingly (e.g., `open` vs `xdg-open`).
