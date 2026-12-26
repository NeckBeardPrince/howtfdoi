# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.2.1] - 2026-12-26

Dependency updates and vulnerability fixes. No behavior changes in `howtfdoi` itself.

### Security

- Upgraded `golang.org/x/text` v0.27.0 → v0.41.0 to fix [GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970) (infinite loop on invalid input) and GO-2026-6629. An `anthropic-sdk-go` update after 1.2.0 added this module, so 1.2.0 is not affected.
- Upgraded `go.opentelemetry.io/otel` v1.33.0 → v1.47.0 to fix [GO-2026-6975](https://pkg.go.dev/vuln/GO-2026-6975). `howtfdoi` does not call the vulnerable code.

### Dependencies

- Upgraded `github.com/anthropics/anthropic-sdk-go/v2` v2.15.0 → v2.25.0
- Upgraded `charm.land/bubbletea/v2` v2.1.2 → v2.4.1
- Upgraded `golang.org/x/term` v0.48.0 → v0.49.0
- Upgraded `step-security/harden-runner` v2.23.0 → v2.24.1
- Upgraded `github/codeql-action` v4.39.5 → v4.39.7

## [1.2.0] - 2026-12-01

Repository restructure: the single `main.go` becomes `cmd/howtfdoi` plus `internal/` packages. No behavior changes.

### Changed

- **Package layout**: The single `main.go` is split into `cmd/howtfdoi` plus `internal/` packages (`config`, `provider`, `query`, `response`, `history`, `safety`, `termio`, `tui`, `version`), each with its tests beside it. Behavior is unchanged.
- **`go install` path**: Install from source with `go install github.com/neckbeardprince/howtfdoi/cmd/howtfdoi@latest`. The old module-root path no longer has a `main` package. Homebrew and release archives are unaffected.
- **Build version flag**: `-ldflags` now sets `github.com/neckbeardprince/howtfdoi/internal/version.Version` instead of `main.version`. The Makefile and GoReleaser config are updated.
- The example config moved to `examples/howtfdoi.example.yaml`. Release archives still contain it at the top level.
- `SECURITY.md` moved to `.github/`.
- **Renovate runs `go mod tidy`** on Go dependency updates, so its PRs pass the CI tidy check ([PR #190][pr190]).

### Dependencies

- Upgraded `github.com/anthropics/anthropic-sdk-go/v2` v2.13.0 → v2.15.0 ([PR #189][pr189])
- Upgraded `github.com/sashabaranov/go-openai` v1.43.0 → v1.44.0 ([PR #189][pr189])
- Upgraded `github/codeql-action` v4.39.4 → v4.39.5 ([PR #188][pr188])

[pr188]: https://github.com/NeckBeardPrince/howtfdoi/pull/188
[pr189]: https://github.com/NeckBeardPrince/howtfdoi/pull/189
[pr190]: https://github.com/NeckBeardPrince/howtfdoi/pull/190

## [1.1.0] - 2026-12-01

Security hardening, live streaming, piped context, 1Password API keys, a config file generator, and newer default models.

### Security

- **`-x` commands no longer see your API keys**: Commands run with `-x` previously inherited `ANTHROPIC_API_KEY` and `OPENAI_API_KEY`, so an AI-suggested command could read or send them. Both are now removed from the command's environment, in one-shot and interactive mode.
- **Terminal escape sanitization**: Model output is stripped of terminal control characters (escape sequences, carriage returns, C1 controls, bidirectional overrides) before it is displayed, copied, or executed. A response can no longer hide part of a command at the confirmation prompt or write to the clipboard through OSC 52.
- **`-x` confirmation reads the terminal**: The y/N answer is read from `/dev/tty` instead of stdin, so `echo y | howtfdoi -x ...` or a script cannot approve a command. `-x` refuses to run when no terminal is available, and also refuses multi-line commands or commands containing control characters.
- **Config file safety**: A config file that fails to parse is now a fatal error instead of being silently ignored. Previously, first-run setup would then overwrite it. First-run setup also merges into the existing config instead of replacing it, so other providers' keys and settings survive. The config is written atomically with `0600` permissions even when the old file was more permissive, and `howtfdoi` warns when other users can read it.
- **More dangerous-command patterns**: `rm -rf ~/`, `rm -r -f /`, `rm --recursive`, `$HOME` targets, `diskutil eraseDisk`, `shred`, `wipefs`, writes to NVMe and macOS disk devices, `find / -delete`, piping into `python`/`perl`/`ruby`/`node`, `chown -R ... /`, and `git push --force`.

### Added

- **Live streaming**: Answers print line by line as they arrive when stdout is a terminal.
- **Piped context**: `git status | howtfdoi undo my last commit` sends up to 32 KB of stdin to the model as context.
- **1Password API keys**: An API key in the config file or environment can be a 1Password secret reference (`op://vault/item/field`). howtfdoi resolves only the active provider's key with `op read`, passing the reference as one argument with no shell, and never lets `op` read piped stdin.
- **Config file skeleton**: `howtfdoi config init` writes a config file listing every option, commented out with its default. After an upgrade, `howtfdoi config update` appends options added since your file was written, without touching existing values or comments. `howtfdoi config example` prints the full file, and `howtfdoi config path` prints its location. The same content ships as `howtfdoi.example.yaml` in the repository and release archives.
- **Configurable hosted models**: `HOWTFDOI_ANTHROPIC_MODEL` / `anthropic_model` and `HOWTFDOI_OPENAI_MODEL` / `openai_model`.
- **OpenAI reasoning effort**: `HOWTFDOI_OPENAI_REASONING_EFFORT` / `openai_reasoning_effort`. It defaults to `none` for the default model and is left out for other models unless set, because non-reasoning models reject it.
- **History controls**: `HOWTFDOI_NO_HISTORY=1` or `disable_history: true` turns history off. The history file rotates to `history.log.1` at 1 MB.
- **In-TUI execution**: `-x` in interactive mode asks for confirmation inside the TUI, runs the command, and returns to the session instead of exiting.
- **Ctrl+C cancels a one-shot query cleanly** (exit code 130).
- **CI**: `golangci-lint`, `govulncheck`, and a `go mod tidy -diff` check now run on every push and pull request. Releases get a build provenance attestation for `checksums.txt`.

### Fixed

- A `# comment` line in a normal answer no longer switches the response into examples mode, which silently disabled `-c` and `-x`. The response kind now follows the `-e` flag.
- Clipboard failures are reported (with an install hint on Linux) instead of being ignored. `-c` and `-x` explain why they did nothing for `-e` output.
- `claude` is accepted as a provider alias in the config file, and an unknown provider in the config file now prints a warning.
- Help text lists Ollama and all environment variables, and describes `-x` correctly. Shell completions include the `completion` subcommand.
- Examples mode now tells the model which platform you're on.

### Changed

- **Default models**: Anthropic now uses `claude-haiku-5-5` (was `claude-haiku-4-5`), and OpenAI uses `gpt-6-luna` (was `gpt-4o-mini`), which OpenAI recommends for cost-sensitive, high-volume work. Requests to hosted OpenAI now send `max_completion_tokens` instead of the deprecated `max_tokens`, which reasoning models reject. LM Studio and Ollama still get `max_tokens`.
- Provider resolution, the LM Studio and Ollama providers, and the two examples renderers were each merged into a single implementation.
- `fieldalignment` is disabled in golangci-lint, and `unparam` is skipped in test files.
- Removed stale entries from `go.sum`.

## [1.0.20] - 2026-10-21

Migrates to `anthropic-sdk-go` v2 and replaces an unmaintained YAML dependency ([PR #168][pr168]).

### Changed

- **Anthropic SDK v2**: Imports moved to the `github.com/anthropics/anthropic-sdk-go/v2` module path. v2 turned `MessageParam` into a union type, so `AnthropicProvider.Query` now builds the user message with `anthropic.NewUserMessage(...)`. Streaming and prompt caching are unchanged.
- **YAML library**: Replaced the unmaintained `gopkg.in/yaml.v3` with the maintained fork `go.yaml.in/yaml/v3`. This is a drop-in import change, and the configuration file format is unchanged.
- **CI Go version**: Go bumped from 1.26.7 to 1.27.x in CI and release workflows.
- **Renovate configuration**: Renamed `renovate.json` to `renovate.jsonc` and simplified the rules.
- **Pre-commit**: The `golangci-lint` hook is temporarily disabled because the Homebrew bottle is built with an older Go than the standard library it checks. CI still lints.

### Added

- **Anthropic provider tests**: New `httptest`-based tests exercise the real `AnthropicProvider.Query` against a fake streaming endpoint, covering request shape, prompt caching, stream parsing, and API error handling. The provider was previously only covered through mocks.

### Dependencies

- Upgraded `github.com/anthropics/anthropic-sdk-go` v1.62.0 → `github.com/anthropics/anthropic-sdk-go/v2` v2.1.0
- Replaced `gopkg.in/yaml.v3` v3.0.1 with `go.yaml.in/yaml/v3` v3.0.5
- Upgraded `charm.land/bubbletea/v2` v2.0.8 → v2.1.0
- Upgraded `charm.land/bubbles/v2` v2.1.1 → v2.2.1
- Upgraded `charm.land/lipgloss/v2` v2.0.5 → v2.0.6
- Upgraded `github.com/sashabaranov/go-openai` v1.42.0 → v1.43.0
- Upgraded `golang.org/x/term` v0.45.0 → v0.47.0
- Upgraded CI action pins: `step-security/harden-runner` v2.21.0 → v2.22.2, `github/codeql-action` v4.37.6 → v4.39.1, `codecov/codecov-action` v7.0.0 → v7.1.1, `actions/upload-artifact` v7.0.1 → v7.0.2

[pr168]: https://github.com/NeckBeardPrince/howtfdoi/pull/168

## [1.0.19] - 2026-08-19

Routine dependency and CI supply-chain maintenance.

### Security

- **OSSF Scorecard workflow**: New `.github/workflows/scorecards.yml` runs supply-chain security analysis on push to `main`, on a weekly schedule, and on branch-protection changes, publishing results to the code-scanning dashboard ([PR #112][pr112]).
- **CodeQL workflow permissions tightened**: `.github/workflows/codeql.yml` now declares an explicit top-level `permissions: contents: read`.
- **Pre-commit hooks expanded**: Added `golangci-lint` and `shellcheck` pre-commit hooks alongside the existing `gitleaks` check ([PR #112][pr112]).
- **CI actions kept current**: `step-security/harden-runner`, `actions/checkout`, `actions/setup-go`, `codecov/codecov-action`, `github/codeql-action`, `ossf/scorecard-action`, `actions/upload-artifact`, and `goreleaser/goreleaser-action` were bumped across many small Renovate PRs to their latest pinned SHAs (see Dependencies below).

### Changed

- **Renovate fast-tracks `step-security/harden-runner`**: New `packageRules` entry gives the CI-hardening action a 1-day release-age window, automerge, and a `security-tooling` label so it stays current with minimal delay.

### Dependencies

- Upgraded `github.com/anthropics/anthropic-sdk-go` v1.46.0 → v1.62.0
- Upgraded `github.com/sashabaranov/go-openai` v1.41.2 → v1.42.0
- Upgraded `charm.land/bubbletea/v2` v2.0.6 → v2.0.8
- Upgraded `charm.land/bubbles/v2` v2.1.0 → v2.1.1
- Upgraded `charm.land/lipgloss/v2` v2.0.3 → v2.0.5
- Upgraded `github.com/mattn/go-isatty` v0.0.22 → v0.0.24
- Upgraded CI action pins: `step-security/harden-runner` v2.19.4 → v2.21.0, `actions/checkout` v6.0.2 → v7.0.1, `actions/setup-go` v6.4.0 → v7.0.0, `codecov/codecov-action` v6.0.1 → v7.0.0, `github/codeql-action` v4.36.0 → v4.37.6, `ossf/scorecard-action` v2.4.0 → v2.4.4, `actions/upload-artifact` v4.6.2 → v7.0.1, `goreleaser/goreleaser-action` v7.2.2 → v7.2.3

[pr112]: https://github.com/NeckBeardPrince/howtfdoi/pull/112

## [1.0.18] - 2026-06-09

Security hardening from a Fable model security review ([PR #104][pr104]).

### Security

- **TUI `-x` executes the command you actually saw**: The interactive mode execute path previously *re-queried* the AI after the TUI exited, so the executed command could differ from the one displayed and approved (and it skipped the dangerous-command warning entirely). The TUI now stores the displayed response and executes exactly that command, with the `isDangerous()` warning applied. Failed queries clear the stored response so a stale command from an earlier query can never run on exit.
- **Fork-bomb pattern actually matches fork bombs**: The pattern contained unescaped regex metacharacters (`|` parsed as alternation, `()` as an empty group), so whitespace variants like `:(){:|:&};:` slipped through. Now escaped and whitespace-tolerant.
- **Broader dangerous-command detection**: New patterns catch `rm -fr /` (flag order), `rm -rf ~` (bare home), pipe-to-shell installers (`curl ... | sh`, `| sudo bash`), and `chmod -R 777 /`. Safe commands like `rm -rf ./build` and `rm -rf ~/old-project` are not flagged. The pattern list is documented as best-effort — the confirmation prompt remains the real gate.
- **History file no longer world-readable**: `history.log` is now created with `0600` permissions (was `0644`) and the state directory with `0700`, matching the config-file treatment. Legacy history files are tightened to `0600` on the next write, since queries and responses can contain sensitive context.
- **API keys no longer echo during first-run setup**: Key prompts use no-echo terminal input (`golang.org/x/term.ReadPassword`), keeping keys out of terminal scrollback and session recordings. Piped/non-terminal input falls back to plain line reading.

### Added

- **Security test coverage**: New tests lock in the expanded dangerous patterns, history file/directory permissions (including the legacy-permission migration), the TUI stored-response execute invariant, and `readSecret` fallback behavior.

### Dependencies

- Added `golang.org/x/term` for no-echo API key entry

[pr104]: https://github.com/NeckBeardPrince/howtfdoi/pull/104

## [1.0.17] - 2026-04-28

Configurable request timeout for provider calls ([PR #83][pr83]).

### Added

- **Request timeout**: Provider API calls now have a configurable timeout (default 60s) so a stuck upstream no longer hangs the CLI indefinitely. Configurable via `HOWTFDOI_REQUEST_TIMEOUT` env var or `request_timeout` config field (Go duration strings like `"30s"`, `"2m"`). Set to a negative value to disable the timeout for slow local models.
- **Friendly timeout error**: On deadline expiry, the CLI shows a human-readable message with a hint to adjust `HOWTFDOI_REQUEST_TIMEOUT` instead of a raw `context.DeadlineExceeded`.
- **Timeout test coverage**: New tests for `runQueryWithProvider` timeout behavior, negative-timeout bypass, and `resolveRequestTimeout` priority/parsing logic.

### Changed

- **`runQuery` refactored**: Provider creation and query execution split into `runQuery` / `runQueryWithProvider` so tests can inject mock providers without hitting a real API.

[pr83]: https://github.com/NeckBeardPrince/howtfdoi/pull/83

## [1.0.16] - 2026-04-14

Fixes from the v1.0.15 Copilot review ([PR #70][pr70]).

### Fixed

- **Ollama lockout**: Selecting the `ollama` provider no longer exits with "no API key found". The API-key gate in `main()` now uses a shared `providerRequiresAPIKey()` helper, so local providers (LM Studio + Ollama) are exempted consistently across first-run setup and the startup validation path.
- **Examples mode (`-e`) parse regression**: `parseResponse` now tags responses with a `Kind` field (`ResponseSingle` / `ResponseExamples`) and leaves `Command`/`Explanation` empty for examples output. This prevents `-c` from copying a `# title` line, `-x` from "executing" a title, and `isDangerous()` from flagging title lines. The CLI and TUI render examples via dedicated renderers.
- **`TestQueryTimeout` was a no-op**: Replaced the immediately-returning mock with a `blockingMockProvider` that waits on `ctx.Done()` and returns `ctx.Err()`, so the test actually validates `context.DeadlineExceeded`.
- **Config-permission test was not Windows-portable**: Gated the `0600` permission assertion on `runtime.GOOS != "windows"` so `go test ./...` passes on Windows runners.

### Changed

- **Demo tape uses `bash` instead of `fish`**: `scripts/demo.tape` no longer requires fish to be installed; `record_demo.sh` now reads the `Output` path from the tape so the success message and optimization commands point at the actual `assets/demo.gif` path.
- **Codecov action SHA-pinned**: `.github/workflows/ci.yml` pins `codecov/codecov-action` to a commit SHA (v6.0.0) to match the supply-chain hardening of the other actions.

### Added

- **Examples-mode test coverage**: New `TestParseResponseExamples` and `TestParseResponseExamplesLeavesCommandEmpty` tests lock in the parse-kind invariant so a future refactor can't silently regress `-e` behavior.

[pr70]: https://github.com/NeckBeardPrince/howtfdoi/pull/70

## [1.0.15] - 2026-04-14

### Added

- **Ollama support**: New local AI provider alongside LM Studio for private, offline inference
  - Integrated into config, first-run setup wizard, and runtime via the OpenAI-compatible API
- **Test suite**: Comprehensive Go tests covering response parsing, dangerous command detection, config load/save, and provider interfaces, plus benchmarks
- **VHS demo**: Added a polished demo tape

### Changed

- **Examples mode (`-e`) rendering**: Reformatted output to `# title` / command / explanation blocks separated by blank lines
  - Titles render in bold cyan, commands in bold green, explanations in white
  - Auto-detected in `displayResponse` via a `#` title prefix — single-answer mode is untouched
- **CI workflow slimmed to tests-only**: Dropped `build` and `cross-compile` jobs since GoReleaser owns binary builds; kept step-security hardening, race detector, and Codecov upload
- Bumped Go toolchain target in CI to 1.26
- Expanded README with an "How is this different from howdoi?" comparison, CI/GitHub badges, performance/benchmark guidance, and Ollama setup docs

### Fixed

- **`tea_debug.log` no longer appears in the cwd**: Resolved upstream in `github.com/charmbracelet/ultraviolet`, which previously had an `init()` that unconditionally opened the file and rerouted the stdlib `log` package. Picked up via `charm.land/bubbletea/v2` v2.0.5 and an ultraviolet bump.

### Dependencies

- Upgraded `charm.land/bubbletea/v2` v2.0.4 → v2.0.5
- Upgraded `github.com/charmbracelet/ultraviolet` to the patched pseudo-version (`v0.0.0-20260413211237-bd52878bcec2`)
- Upgraded `github.com/anthropics/anthropic-sdk-go` to v1.35.1

## [1.0.14] - 2026-04-13

### Changed

- **Charmbracelet v2 migration**: Updated the TUI stack to use the v2 APIs across bubbletea, bubbles, and lipgloss
  - Import paths migrated from `github.com/charmbracelet/...` to `charm.land/.../v2` vanity domain
  - `View()` now returns `tea.View` (declarative) instead of `string`; `AltScreen` declared in view instead of as a program option
  - Key handling updated from `tea.KeyMsg`/`msg.Type` constants to `tea.KeyPressMsg`/`msg.String()` string matching
  - Viewport constructor updated to `viewport.New(viewport.WithWidth(...), viewport.WithHeight(...))` with setter methods
  - `tea.WithAltScreen()` program option removed (now declared via `v.AltScreen = true` in `View()`)

### Dependencies

- Upgraded `github.com/charmbracelet/bubbles` v1.0.0 → `charm.land/bubbles/v2` v2.1.0
- Upgraded `github.com/charmbracelet/bubbletea` v1.3.10 → `charm.land/bubbletea/v2` v2.0.4
- Upgraded `github.com/charmbracelet/lipgloss` v1.1.0 → `charm.land/lipgloss/v2` v2.0.3

## [1.0.10] - 2026-04-06

### Added

- **Bubbletea TUI for interactive mode**: Replaced the `readline` REPL with a full Charm stack interactive UI
  - Scrollable conversation viewport with full history
  - Non-blocking async AI queries with a spinner while waiting for responses
  - Alt-screen mode for a clean full-terminal experience that restores on exit
  - Lipgloss-styled output: bold green commands, white explanations, colored prompts and hints
  - Inline flags (`-c`, `-x`, `-e`) still supported inside the TUI input
- **Markdown stripping**: AI responses are now cleaned of backtick fences and inline backtick wrapping before display

### Changed

- System prompts now explicitly prohibit markdown and backtick-wrapped output to reduce fence noise from the AI
- Removed `github.com/chzyer/readline` dependency (replaced by `github.com/charmbracelet/bubbletea`)

### Dependencies

- Added `github.com/charmbracelet/bubbletea` v1.3.10
- Added `github.com/charmbracelet/bubbles` v1.0.0
- Added `github.com/charmbracelet/lipgloss` v1.1.0
- Removed `github.com/chzyer/readline`

## [1.0.9] - 2026-02-12

### Added

- **LM Studio Support**: Use local AI models via LM Studio for completely private, offline, free inference
  - New `lmstudio` provider option alongside `anthropic` and `openai`
  - `LMStudioProvider` embeds `OpenAIProvider` (no code duplication) since LM Studio uses an OpenAI-compatible API
  - Environment variables: `LMSTUDIO_BASE_URL` (default: <http://localhost:1234/v1>) and `LMSTUDIO_MODEL` (default: local-model)
  - Config file fields: `lmstudio_base_url` and `lmstudio_model`
  - First-run setup wizard now includes LM Studio as option 3
  - No API key required — works entirely locally
  - Verbose mode shows LM Studio base URL and model

### Changed

- `OpenAIProvider` now stores model as a field (instead of using a package-level constant) to support embedding by `LMStudioProvider`
- Updated help text, README, and CLAUDE.md with LM Studio setup instructions
- Provider selection now supports `lmstudio` in addition to `anthropic`, `openai`, and `chatgpt`

## [1.0.8] - 2026-02-11

### Fixed

- **Version display for `go install`**: `howtfdoi --version` now shows the correct version when installed via `go install github.com/neckbeardprince/howtfdoi@latest`. Removed hardcoded "dev" default; uses `runtime/debug.ReadBuildInfo()` as fallback when ldflags aren't set, shows "unknown" only as last resort.

## [1.0.7] - 2026-02-11

### Fixed

- **Version display for `go install`**: `howtfdoi --version` now shows the correct version when installed via `go install github.com/neckbeardprince/howtfdoi@latest`. Uses `runtime/debug.ReadBuildInfo()` as fallback when ldflags aren't set.

## [1.0.6] - 2026-02-11

### Added

- **XDG Config File Support**: API keys and provider preference now persist in a YAML config file
  - Config stored at `$XDG_CONFIG_HOME/howtfdoi/howtfdoi.yaml` (default `~/.config/howtfdoi/howtfdoi.yaml`)
  - Environment variables still take precedence over config file values
  - Config file created with `0600` permissions and config directory with `0700` for security
- **First-Run Setup Wizard**: Interactive prompt on first run when no API key is found
  - Guides users through provider selection (Anthropic or OpenAI)
  - Provides clickable links to developer dashboards for quick API key generation
  - Saves configuration automatically to the config file
- **Automatic `.gitignore`**: A `.gitignore` file is created in the config directory to prevent accidental commits of API keys
- Config and state directories are both created on first run
- Help output now shows config file location and documents `XDG_CONFIG_HOME` / `XDG_STATE_HOME` environment variables
- Verbose mode (`-v`) now logs config file path

### Changed

- **History file renamed**: From `.howtfdoi_history` to `history.log` (now at `$XDG_STATE_HOME/howtfdoi/history.log`)
- Error messages for missing API keys now reference the config file as an alternative to environment variables
- Getting started section in help text updated to mention first-run setup

### Removed

- **Alias suggestions**: Removed the shell alias suggestion feature (`shouldSuggestAlias`, `suggestAlias`, `generateAliasName`)
  - The feature was unreliable when the AI returned non-command responses
  - Removed `aliasLengthThreshold`, `aliasPipeThreshold` constants and `nonAlphanumericRegex`

### Dependencies

- Added `gopkg.in/yaml.v3` for YAML config file parsing

## [1.0.5] - 2025-10-21

### Added

- **Multiple AI Provider Support**: Choose between Claude (Anthropic) or ChatGPT (OpenAI)
  - New `HOWTFDOI_AI_PROVIDER` environment variable to select provider (anthropic, openai, or chatgpt)
  - Auto-detection: Uses Anthropic by default, falls back to OpenAI if only OpenAI key is set
  - Provider abstraction layer with `Provider` interface for extensibility
  - `AnthropicProvider` implementation with streaming and prompt caching
  - `OpenAIProvider` implementation with streaming support (uses GPT-4o-mini model)
- Enhanced help output with comprehensive getting started guide
  - Clear step-by-step setup instructions
  - Better organized sections (Getting Started, Usage, Flags, Environment Variables, Examples)
  - Direct links to API key signup pages (console.anthropic.com, platform.openai.com)
  - More realistic example queries
  - Interactive mode documentation in help text

### Changed

- Help message now includes detailed onboarding for new users
- Error messages now indicate which provider's API key is missing
- Verbose mode now displays which AI provider is being used
- Updated all documentation (README.md, CLAUDE.md) to reflect multi-provider support

### Dependencies

- Added `github.com/sashabaranov/go-openai` v1.41.2 for OpenAI API integration

## [1.0.4] - 2025-10-21

### Added

- Verbose logging mode with `-v` flag (shows data directory location and history save confirmations)
- XDG Base Directory specification support for state files
  - History now stored in `$XDG_STATE_HOME/howtfdoi/` (or `~/.local/state/howtfdoi/`)
  - Auto-creates directory structure on first run
- Enhanced help output with `--help` and `-h` flags now showing version information, usage, and examples
- Improved code documentation with detailed function comments

### Changed

- **BREAKING**: `-v` flag now enables verbose mode instead of showing version (use `--version` for version info)
- Refactored response handling into centralized `handleResponse()` function to reduce code duplication
- Pre-compiled dangerous command regex patterns for better performance
- Improved `parseResponse()` logic for cleaner parsing
- Error handling now fails explicitly instead of silently when home directory is unavailable
- History save failures now logged in verbose mode instead of failing silently

### Fixed

- Home directory fallback now provides clear error messages instead of silently falling back to current directory
- Invalid flags now display helpful usage information along with version details

### Performance

- Pre-compiled regex patterns eliminate repeated compilation overhead in `isDangerous()` checks
- Reduced redundant code execution through function consolidation

## [1.0.3] - 2025-10-15

### Added

- Version output with `-v` and `--version` flags
- Repository URL displayed in version output for easy access to downloads and documentation

## [1.0.2] - 2025-10-15

### Added

- Support for Haiku 4.5

## [1.0.1] - 2025-10-08

### Fixed

- Fixed module path in go.mod

## [1.0.0] - 2025-10-08

### Added

- Support for Claude AI (Haiku model) via Anthropic API
- Initial release of howtfdoi CLI tool
- Natural language command-line queries powered by Claude AI (Haiku model)
- Real-time streaming responses for instant answers
- Color-coded output (bold green for commands, white for explanations)
- `-c` flag to copy commands to clipboard automatically
- `-x` flag to execute commands directly with safety confirmation
- `-e` flag to show multiple practical examples (3-5 use cases)
- Interactive REPL mode - run without arguments for continuous queries
- Query history tracking saved to `~/.howtfdoi_history` with timestamps
- Platform detection (macOS, Linux, Windows) for OS-specific answers
- Dangerous command detection with warnings (rm -rf, dd, mkfs, etc.)
- Smart alias suggestions for complex commands (>40 chars or multiple pipes)
- Prompt caching for faster repeated queries and reduced API costs
- Cross-platform clipboard support (macOS, Linux with xclip/xsel, Windows WSL)
- Inline flag support in interactive mode
- GitHub Actions CI workflow with linting, testing, and cross-compilation
- GitHub Actions release workflow with automatic binary publishing
- Pre-commit hooks configuration with Go formatting and linting
- Comprehensive README with usage examples and troubleshooting
- CLAUDE.md for AI-assisted development guidance
- Contributing guidelines and development documentation
- Makefile with common development tasks
- golangci-lint configuration
- Dependabot configuration for automatic dependency updates

### Security

- Private key detection in pre-commit hooks
- Dangerous command pattern detection with user warnings
- Confirmation prompts before command execution
- API key validation on startup

[Unreleased]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.2.1...HEAD
[1.2.1]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.2.0...v1.2.1
[1.2.0]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.20...v1.1.0
[1.0.20]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.19...v1.0.20
[1.0.19]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.18...v1.0.19
[1.0.18]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.17...v1.0.18
[1.0.17]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.16...v1.0.17
[1.0.16]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.15...v1.0.16
[1.0.15]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.14...v1.0.15
[1.0.14]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.10...v1.0.14
[1.0.10]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.9...v1.0.10
[1.0.9]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.8...v1.0.9
[1.0.8]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.7...v1.0.8
[1.0.7]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.6...v1.0.7
[1.0.6]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.5...v1.0.6
[1.0.5]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.4...v1.0.5
[1.0.4]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.3...v1.0.4
[1.0.3]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.2...v1.0.3
[1.0.2]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.1...v1.0.2
[1.0.1]: https://github.com/NeckBeardPrince/howtfdoi/compare/v1.0.0...v1.0.1
[1.0.0]: https://github.com/NeckBeardPrince/howtfdoi/releases/tag/v1.0.0
