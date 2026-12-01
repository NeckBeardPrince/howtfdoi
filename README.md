[![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/NeckBeardPrince/howtfdoi)

# howtfdoi

[![CI](https://github.com/NeckBeardPrince/howtfdoi/actions/workflows/ci.yml/badge.svg)](https://github.com/NeckBeardPrince/howtfdoi/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/NeckBeardPrince/howtfdoi)](https://goreportcard.com/report/github.com/NeckBeardPrince/howtfdoi)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

**Instant coding answers via the command line** - powered by AI

Forget scrolling through Stack Overflow or man pages. Just ask.

Ask CLI questions in plain English and get instant answers powered by Claude, ChatGPT, or LM Studio.

## Features

- 🤖 **Multiple AI providers** - Choose between Claude (Anthropic), ChatGPT (OpenAI), LM Studio, or Ollama (both local)
- 🎨 **Color-coded output** - Commands in green, explanations in gray
- 📋 **Copy to clipboard** - One flag to copy commands instantly
- ⚡ **Direct execution** - Run commands with confirmation
- 📚 **Show examples** - Get multiple usage examples
- 🚀 **Interactive mode** - REPL for continuous queries
- 💾 **Query history** - XDG-compliant storage in `~/.local/state/howtfdoi/`
- 🖥️ **Platform-aware** - Detects your OS for tailored answers
- ⚠️ **Danger warnings** - Highlights risky commands in yellow
- 🔍 **Verbose mode** - Debug and troubleshoot with detailed logging
- ⚡ **Blazing fast** - Uses prompt caching for speed
- 📥 **Pipe in context** - `git status | howtfdoi undo my last commit` sends the piped text along with your question
- 🔧 **Config file** - Persist API keys and provider in `~/.config/howtfdoi/howtfdoi.yaml`
- 🧙 **First-run setup** - Interactive wizard configures your API key on first use
- 🏠 **Local AI support** - Use LM Studio or Ollama for completely local, private, free AI

## Demo

![howtfdoi demo](./assets/demo.gif)

## Performance

howtfdoi is optimized for speed with:

- **Streaming responses** - See output as it's generated
- **Prompt caching** - Reuse system prompts (Anthropic)
- **Pre-compiled regex** - Fast dangerous command detection
- **Single binary** - No runtime dependencies

Run benchmarks:

```bash
go test -bench=. -benchmem
```

## Installation

### Homebrew (recommended)

```bash
brew install neckbeardprince/tap/howtfdoi
```

**macOS Gatekeeper note:** If macOS blocks the binary with a "cannot be opened because the developer cannot be verified" error, remove the quarantine flag:

```bash
xattr -d com.apple.quarantine $(which howtfdoi)
```

### From source

```bash
# Build the binary
go build -o howtfdoi ./cmd/howtfdoi

# Optional: Install to your PATH
go install ./cmd/howtfdoi

# Or install directly
go install github.com/neckbeardprince/howtfdoi/cmd/howtfdoi@latest
```

## Setup

The easiest way to get started is to just run `howtfdoi` — the first-run setup wizard will walk you through selecting a provider and entering your API key. Your configuration is saved to `~/.config/howtfdoi/howtfdoi.yaml`.

Alternatively, you can configure via environment variables:

### Option 1: Claude (Anthropic) - Default

```bash
export ANTHROPIC_API_KEY='your-api-key-here'
```

Get your API key from: <https://console.anthropic.com/settings/keys>

### Option 2: ChatGPT (OpenAI)

```bash
export OPENAI_API_KEY='your-api-key-here'
```

Get your API key from: <https://platform.openai.com/api-keys>

### Option 3: LM Studio (Local)

Run AI models locally on your machine — completely private, offline, and free.

1. Download and install [LM Studio](https://lmstudio.ai/)
2. Load a model (recommended: `qwen2.5-coder-7b-instruct` for CLI tasks)
3. Start the local server in LM Studio
4. Configure howtfdoi:

```bash
export HOWTFDOI_AI_PROVIDER=lmstudio
# Optional: customize base URL and model name
export LMSTUDIO_BASE_URL='http://localhost:1234/v1'
export LMSTUDIO_MODEL='local-model'
```

Or add to your config file:

```yaml
provider: lmstudio
lmstudio_base_url: http://localhost:1234/v1
lmstudio_model: local-model
```

### Option 4: Ollama (Local)

Another way to run AI models locally — simple, fast, and private.

1. Install [Ollama](https://ollama.ai/)
2. Pull a model: `ollama pull llama3.2` or `ollama pull qwen2.5-coder:7b`
3. Ollama runs automatically when you use it
4. Configure howtfdoi:

```bash
export HOWTFDOI_AI_PROVIDER=ollama
# Optional: customize base URL and model name
export OLLAMA_BASE_URL='http://localhost:11434/v1'
export OLLAMA_MODEL='llama3.2'
```

Or add to your config file:

```yaml
provider: ollama
ollama_base_url: http://localhost:11434/v1
ollama_model: llama3.2
```

### Config File

API keys and provider preference are stored in a YAML config file:

**Default location:** `~/.config/howtfdoi/howtfdoi.yaml`

```yaml
# WARNING: This file contains API keys. Do NOT commit this file to git.
provider: anthropic
anthropic_api_key: sk-ant-...
openai_api_key: sk-...
# For LM Studio (local):
# provider: lmstudio
# lmstudio_base_url: http://localhost:1234/v1
# lmstudio_model: local-model
# For Ollama (local):
# provider: ollama
# ollama_base_url: http://localhost:11434/v1
# ollama_model: llama3.2
# Optional: pick a different model for a hosted provider
# anthropic_model: claude-sonnet-5-5
# openai_model: gpt-6-sol
# openai_reasoning_effort: low   # none, low, medium, high, xhigh, max
# Optional: stop saving queries to the history file
# disable_history: true
```

#### Keep API keys in 1Password

Any API key, in the config file or an environment variable, can be a [1Password secret reference](https://www.1password.dev/cli/secret-reference-syntax) instead of the key itself:

```yaml
provider: anthropic
anthropic_api_key: op://Private/Anthropic/credential
```

howtfdoi runs `op read` for the active provider's key on each run, so the key never touches disk. Install the CLI with `brew install 1password-cli` and turn on the 1Password app integration (Settings > Developer) to approve with Touch ID. First-run setup also accepts a reference.

#### Generate a config file with every option

```bash
howtfdoi config init      # write a config file listing every option, commented out
howtfdoi config update    # after upgrading: add options from the new release to your file
howtfdoi config example   # print the full file with defaults (also in examples/howtfdoi.example.yaml)
howtfdoi config path      # print where the config file lives
```

Every generated option is commented out, so built-in defaults apply until you uncomment a line. This means a release that changes a default, such as a newer model, takes effect without editing your file. `config update` appends only the options your file doesn't mention yet, set or commented out, and leaves your values and comments as they are. If your config file is a symlink, for example into a dotfiles repo, the link is kept and its target is updated.

A `.gitignore` is automatically created in the config directory to prevent accidental commits. The file is written with `0600` permissions, and howtfdoi warns if other users can read it. If the file cannot be parsed, howtfdoi stops with an error instead of running first-time setup, so your existing settings are never overwritten.

Set `XDG_CONFIG_HOME` to change the config directory:

```bash
export XDG_CONFIG_HOME=/custom/path
# Config stored at: /custom/path/howtfdoi/howtfdoi.yaml
```

### Priority Order

Environment variables always take precedence over the config file:

1. `HOWTFDOI_AI_PROVIDER` env var → `provider` in config → default "anthropic"
2. `ANTHROPIC_API_KEY` env var → `anthropic_api_key` in config
3. `OPENAI_API_KEY` env var → `openai_api_key` in config
4. `LMSTUDIO_BASE_URL` env var → `lmstudio_base_url` in config → default `http://localhost:1234/v1`
5. `LMSTUDIO_MODEL` env var → `lmstudio_model` in config → default `local-model`
6. `OLLAMA_BASE_URL` env var → `ollama_base_url` in config → default `http://localhost:11434/v1`
7. `OLLAMA_MODEL` env var → `ollama_model` in config → default `llama3.2`
8. `HOWTFDOI_ANTHROPIC_MODEL` env var → `anthropic_model` in config → default `claude-haiku-5-5`
9. `HOWTFDOI_OPENAI_MODEL` env var → `openai_model` in config → default `gpt-6-luna`
10. `HOWTFDOI_OPENAI_REASONING_EFFORT` env var → `openai_reasoning_effort` in config → default `none` for `gpt-6-luna` (fastest answers), not sent for other models unless you set it
11. `HOWTFDOI_NO_HISTORY=1` env var or `disable_history: true` in config turns off the history file

### Choosing a Provider

By default, `howtfdoi` uses Claude (Anthropic). To use other providers:

```bash
# Use OpenAI/ChatGPT
export HOWTFDOI_AI_PROVIDER=openai
howtfdoi list files

# Use LM Studio (local)
export HOWTFDOI_AI_PROVIDER=lmstudio
howtfdoi list files

# "chatgpt" is an alias for "openai"
HOWTFDOI_AI_PROVIDER=chatgpt howtfdoi list files
```

If you don't set `HOWTFDOI_AI_PROVIDER`, the tool will:

1. Use Anthropic if `ANTHROPIC_API_KEY` is set (env or config)
2. Fall back to OpenAI if only `OPENAI_API_KEY` is set
3. Use OpenAI if both keys are set but you specify the provider

## Usage

### Basic Usage

```bash
howtfdoi <your question>
```

### Examples

```bash
# Basic query
howtfdoi tarball a directory
# Output: tar -czf archive.tar.gz directory/
#         (Creates a compressed tarball)

# Copy to clipboard
howtfdoi -c find large files
# Command is copied to clipboard automatically

# Show multiple examples
howtfdoi -e grep
# Shows 5-7 practical grep examples

# Execute directly (with confirmation)
howtfdoi -x list files
# Runs 'ls' after confirmation

# Pipe in context (up to 32 KB of stdin is sent with the question)
git status | howtfdoi how do I undo my last commit
cat error.log | howtfdoi what is causing this

# Verbose mode (shows data directory, history saves)
howtfdoi -v compress files
# Displays: Using data directory: ~/.local/state/howtfdoi

# Show version
howtfdoi --version
# Output: howtfdoi version 1.1.0

# Show help
howtfdoi --help
# Shows usage, flags, and examples

# Interactive mode
howtfdoi
# Enters REPL - type questions continuously
```

### Flags

- `-c` - Copy command to clipboard
- `-e` - Show multiple examples
- `-v` - Enable verbose logging (shows data directory, history saves)
- `-x` - Execute the command after you confirm. The confirmation is read from the terminal itself, so piped input or scripts can never answer it. In interactive mode the command runs inside the TUI and returns to it when done. The command runs without `ANTHROPIC_API_KEY` and `OPENAI_API_KEY` in its environment, so it can't read your keys.
- `--version` - Show version information
- `--help` / `-h` - Show usage help and examples

### Interactive Mode

Run `howtfdoi` without arguments to enter interactive mode:

```bash
$ howtfdoi
🚀 Interactive mode - Type your questions or 'exit' to quit
Tip: Use -c to copy, -x to execute, -e for examples

howtfdoi> find files modified today
find . -mtime -1

howtfdoi> -c search for text recursively
grep -r "text" .
📋 Copied to clipboard!

howtfdoi> exit
Goodbye! 👋
```

## Features in Detail

### 🎨 Color Output

Commands are displayed in **bold green**, explanations in gray. Warnings and dangerous commands appear in yellow/red for visibility.

### ⚠️ Dangerous Command Detection

Automatically warns you about potentially dangerous commands:

- `rm -rf /`, `rm -rf ~/`, `rm -r -f $HOME`, and other recursive deletes of root or home
- `dd` operations on devices
- `mkfs` filesystem creation
- `diskutil eraseDisk`, `shred`, writes to block devices, `find / -delete`
- `curl ... | sh` style installers and `git push --force`
- Fork bombs and other risky patterns

howtfdoi also strips terminal control characters (escape sequences, carriage returns, bidirectional overrides) from every response before showing or running it, so a response cannot hide part of a command from you.

### 💾 Query History

All queries are saved with timestamps following the XDG Base Directory specification:

**Default location:** `~/.local/state/howtfdoi/history.log`

```
[2025-01-15 14:30:22] tarball a directory
tar -czf archive.tar.gz directory/
---
```

View your history anytime:

```bash
cat ~/.local/state/howtfdoi/history.log
```

**Custom location:** Set `XDG_STATE_HOME` to change the base directory:

```bash
export XDG_STATE_HOME=/custom/path
howtfdoi find files
# History saved to: /custom/path/howtfdoi/history.log
```

The history file is rotated to `history.log.1` once it reaches 1 MB. To stop saving history, set `HOWTFDOI_NO_HISTORY=1` or add `disable_history: true` to your config file.

### 🔍 Verbose Mode

Use the `-v` flag to enable detailed logging for debugging and troubleshooting:

```bash
$ howtfdoi -v find large files
Using data directory: /Users/you/.local/state/howtfdoi
Using config file: /Users/you/.config/howtfdoi/howtfdoi.yaml
Using AI provider: anthropic
find / -type f -size +100M -exec ls -lh {} \;
(Finds files larger than 100MB and lists them with sizes)
Saved to history: /Users/you/.local/state/howtfdoi/history.log
```

Verbose mode shows:

- Data directory location on startup
- Config file path
- Active AI provider
- History file save confirmations
- Warnings if history cannot be saved

### 🖥️ Platform Detection

Automatically detects your OS (macOS, Linux, Windows) and provides platform-specific commands when relevant.

## Example Queries

```bash
# File operations
howtfdoi compress a folder
howtfdoi extract tar.gz file
howtfdoi find files by name

# Git operations
howtfdoi undo last commit
howtfdoi show git branch history
howtfdoi cherry pick a commit

# System info
howtfdoi check disk space
howtfdoi show running processes
howtfdoi monitor system resources

# Text processing
howtfdoi replace text in files
howtfdoi count lines in a file
howtfdoi sort and remove duplicates

# Network
howtfdoi check open ports
howtfdoi download file from url
howtfdoi test network connection
```

## Why howtfdoi?

- **Blazing fast**: Uses fast models (Claude Haiku 5.5 or GPT-6 Luna) with streaming + prompt caching
- **Flexible**: Choose between Claude, ChatGPT, or local LM Studio/Ollama
- **Natural language**: Ask questions the way you think
- **CLI focused**: Specialized for command-line tools
- **No browser needed**: Everything in your terminal
- **Smart features**: Copy, execute, examples, history - all built-in
- **Safe**: Warns about dangerous commands before you run them

## How is this different from howdoi?

`howtfdoi` was inspired by the excellent [howdoi](https://github.com/gleitz/howdoi) project but takes a fundamentally different approach:

### Key Differences

| Feature                | howtfdoi                                  | howdoi                               |
| ---------------------- | ----------------------------------------- | ------------------------------------ |
| **Data Source**        | AI models (Claude, ChatGPT, local)        | Stack Overflow scraping              |
| **Answer Quality**     | Context-aware, generates precise commands | Extracts code blocks from SO answers |
| **Speed**              | Instant with streaming                    | Depends on web scraping              |
| **Offline Support**    | ✅ Yes (with LM Studio/Ollama)            | ❌ No                                |
| **Platform Awareness** | ✅ OS-specific answers                    | ❌ Generic answers                   |
| **Interactive Mode**   | ✅ Full REPL                              | ❌ Single queries only               |
| **Safety Warnings**    | ✅ Dangerous command detection            | ❌ No safety checks                  |
| **Examples Mode**      | ✅ Multiple examples on demand            | ❌ Single answer                     |
| **Execute Commands**   | ✅ With confirmation                      | ❌ Display only                      |
| **Maintenance**        | Active development                        | Last update 2+ years ago             |

### Why AI Instead of Stack Overflow?

1. **Fresh answers** - No outdated solutions from 2012
2. **Context-aware** - Understands your specific question and OS
3. **Complete solutions** - Not just code snippets without context
4. **Privacy option** - Run completely local with Ollama/LM Studio
5. **Natural language** - Ask exactly what you're thinking
6. **No web scraping** - Reliable, fast, and respectful of SO's terms

### When to Use Each

**Use howtfdoi when:**

- You want precise, tailored commands for your OS
- You need multiple examples or variations
- You want to run commands directly
- You prefer AI-generated answers
- You want offline/local capability

**Use howdoi when:**

- You specifically want Stack Overflow answers
- You prefer human-written solutions
- You want to see the source SO thread

## Advanced Tips

### Combine Flags

```bash
# Get examples and copy the first one
howtfdoi -e -c tar

# Show examples and execute one
howtfdoi -e -x list processes
```

### Quick Access

Add a shorter alias to your shell config:

```bash
# Add to ~/.bashrc or ~/.zshrc
alias h='howtfdoi'
alias hc='howtfdoi -c'
alias hv='howtfdoi -v'
alias hx='howtfdoi -x'
alias he='howtfdoi -e'
```

Then use:

```bash
h find large files
hc compress directory
hv debug issue          # verbose mode
he grep
```

## How it Works

1. Takes your natural language question
2. Determines which AI provider to use (Claude, ChatGPT, or LM Studio)
3. Streams to the selected API using fast models (Claude Haiku 5.5, GPT-6 Luna, or local)
4. Uses prompt caching for repeated queries (even faster with Claude!)
5. Platform detection ensures OS-specific answers
6. Parses and colorizes the output
7. Checks for dangerous patterns
8. Saves to history automatically

## Troubleshooting

**Colors not showing?**

- Make sure your terminal supports ANSI colors
- Try running `export TERM=xterm-256color`

**Clipboard not working?**

- macOS: Should work out of the box
- Linux: Install `xclip` or `xsel`
- Windows: WSL should work automatically

**API errors?**

- Verify your API key is set:
  - Check config file: `cat ~/.config/howtfdoi/howtfdoi.yaml`
  - Or env vars: `echo $ANTHROPIC_API_KEY` / `echo $OPENAI_API_KEY`
- Check which provider is being used: `howtfdoi -v list files`
- Re-run first-time setup: delete your config file and run `howtfdoi`
- Verify your account has credits (Anthropic Console or OpenAI Dashboard)

**LM Studio not working?**

- Make sure LM Studio is running with a model loaded
- Check the server URL: `howtfdoi -v list files` will show the base URL being used
- Verify the local server is responding: `curl http://localhost:1234/v1/models`

## Contributing

Issues and PRs welcome! This is a simple tool but there's always room for improvement.

## License

MIT

---

Made with ⚡ and Claude
