package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/atotto/clipboard"
	"github.com/fatih/color"
	"github.com/mattn/go-isatty"
	openai "github.com/sashabaranov/go-openai"
	"go.yaml.in/yaml/v4"
	"golang.org/x/term"
)

const (
	// Default models (override with HOWTFDOI_ANTHROPIC_MODEL / HOWTFDOI_OPENAI_MODEL
	// or anthropic_model / openai_model in the config file)
	claudeModel = anthropic.ModelClaudeHaiku5_5
	gptModel    = openai.GPT6Luna
	// Reasoning effort sent with the default OpenAI model. "none" skips
	// reasoning so answers come back fast. Override with
	// HOWTFDOI_OPENAI_REASONING_EFFORT or openai_reasoning_effort.
	defaultOpenAIReasoningEffort = openai.ReasoningEffortNone
	maxTokens                    = 1024

	// History file name
	historyFileName = "history.log"
	// History is rotated to history.log.1 once it grows past this size
	maxHistoryBytes = 1 << 20

	// Maximum amount of piped stdin sent to the model as context
	maxStdinContextBytes = 32 << 10

	// Config file name
	configFileName = "howtfdoi.yaml"

	// Provider types
	providerAnthropic = "anthropic"
	providerOpenAI    = "openai"
	providerChatGPT   = "chatgpt" // alias for openai
	providerLMStudio  = "lmstudio"
	providerOllama    = "ollama"
)

// providerRequiresAPIKey reports whether the given provider needs an API key.
// Local providers (LM Studio, Ollama) run against a local server and never do.
func providerRequiresAPIKey(name string) bool {
	return name != providerLMStudio && name != providerOllama
}

const (

	// LM Studio defaults
	defaultLMStudioBaseURL = "http://localhost:1234/v1"
	defaultLMStudioModel   = "local-model"

	// Ollama defaults
	defaultOllamaBaseURL = "http://localhost:11434/v1"
	defaultOllamaModel   = "llama3.2"

	// Default timeout for provider API calls (0 = use this default, <0 = no timeout)
	defaultRequestTimeout = 60 * time.Second
)

var (
	// version is set at build time via -ldflags, or read from Go module info
	version = ""
	// repository URL for documentation and downloads
	repository = "https://github.com/NeckBeardPrince/howtfdoi"
)

func init() {
	if version != "" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	} else {
		version = "unknown"
	}
}

var (
	// Dangerous command patterns (compiled once at startup).
	// Best-effort warning, not a security boundary — the confirmation
	// prompt in executeCommand is the real gate.
	dangerousPatterns = []*regexp.Regexp{
		// rm with combined recursive+force flags (either order, extra flags
		// allowed) targeting root, a wildcard, or the bare home directory
		regexp.MustCompile(`rm\s+-(rf|fr)\w*\s+(/|\*|~(\s|$))`),
		// rm with a recursive flag in any form (-r -f, -Rf, --recursive) aimed at
		// root, root glob, a bare wildcard, or the home directory (~, ~/, $HOME)
		regexp.MustCompile(`\brm\s+(?:-\S+\s+)*(?:-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)(?:\s+-\S+)*\s+(?:/\*?|\*|~/?|\$HOME/?|\$\{HOME\}/?)(?:\s|$|[;&|])`),
		regexp.MustCompile(`dd\s+.*of=/dev/`),
		regexp.MustCompile(`mkfs\.`),
		regexp.MustCompile(`\b(shred|wipefs)\s`),
		// macOS disk erasure
		regexp.MustCompile(`diskutil\s+(eraseDisk|eraseVolume|zeroDisk|randomDisk|secureErase|partitionDisk)`),
		// Fork bomb, tolerant of whitespace variants
		regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`),
		// Writing straight to a block device
		regexp.MustCompile(`>\s*/dev/(sd|hd|vd|xvd|nvme|mmcblk|disk|rdisk)`),
		regexp.MustCompile(`mv\s+.*\s+/dev/null`),
		// Deleting from the filesystem root or home with find
		regexp.MustCompile(`\bfind\s+(?:/|~|\$HOME)\s.*(?:-delete|-exec\s+rm)`),
		// Piping anything into a shell (curl | sh installers etc.)
		regexp.MustCompile(`\|\s*(sudo\s+)?(ba|z|fi|da|k)?sh(\s|$)`),
		// Piping a download into a bare interpreter reading stdin
		regexp.MustCompile(`\|\s*(sudo\s+)?(python[0-9.]*|perl|ruby|node)\s*(-\s*)?$`),
		// World-writable or re-owned root
		regexp.MustCompile(`chmod\s+(-\w+\s+)*777\s+/(\s|$)`),
		regexp.MustCompile(`chown\s+-R\s+\S+\s+/(\s|$)`),
		// Rewriting shared git history (--force-with-lease is not matched)
		regexp.MustCompile(`git\s+push\s+.*(--force|-f)(\s|$)`),
	}
)

// FileConfig holds configuration loaded from the YAML config file
type FileConfig struct {
	Provider       string `yaml:"provider,omitempty"`
	AnthropicKey   string `yaml:"anthropic_api_key,omitempty"`
	OpenAIKey      string `yaml:"openai_api_key,omitempty"`
	AnthropicModel string `yaml:"anthropic_model,omitempty"`
	OpenAIModel    string `yaml:"openai_model,omitempty"`
	// Reasoning effort for OpenAI reasoning models: none, low, medium, high, ...
	OpenAIReasoningEffort string `yaml:"openai_reasoning_effort,omitempty"`
	LMStudioBaseURL       string `yaml:"lmstudio_base_url,omitempty"`
	LMStudioModel         string `yaml:"lmstudio_model,omitempty"`
	OllamaBaseURL         string `yaml:"ollama_base_url,omitempty"`
	OllamaModel           string `yaml:"ollama_model,omitempty"`
	RequestTimeout        string `yaml:"request_timeout,omitempty"` // Go duration string, e.g. "30s", "2m"
	DisableHistory        bool   `yaml:"disable_history,omitempty"`
}

// Config holds runtime configuration
type Config struct {
	APIKey          string
	HistoryFile     string
	DisableHistory  bool
	Platform        string
	Verbose         bool
	Provider        string        // "anthropic", "openai", "lmstudio", or "ollama"
	Model           string        // model name for the selected provider
	ReasoningEffort string        // OpenAI reasoning_effort; "" = not sent
	BaseURL         string        // server URL for local OpenAI-compatible providers
	RequestTimeout  time.Duration // 0 = use defaultRequestTimeout, <0 = no timeout
}

// Response holds the parsed response.
// Kind distinguishes a single-answer reply (one command + explanation) from
// an examples-mode reply (one or more "# title" blocks). Command/Explanation
// are only populated for single-answer responses; examples responses must be
// rendered from FullText.
type Response struct {
	Kind        ResponseKind
	Command     string
	Explanation string
	FullText    string
}

// ResponseKind classifies a parsed response.
type ResponseKind int

const (
	ResponseSingle   ResponseKind = iota // single command + explanation
	ResponseExamples                     // one or more "# title" example blocks
)

// ResponseOptions holds options for processing responses
type ResponseOptions struct {
	CopyToClipboard bool
	Execute         bool
	// AlreadyDisplayed is set when the response was streamed to the terminal
	// as it arrived, so handleResponse must not print it a second time.
	AlreadyDisplayed bool
}

// Provider defines the interface for AI providers (Anthropic, OpenAI, etc.)
type Provider interface {
	// Query sends a query to the AI provider and returns the response text
	Query(ctx context.Context, systemPrompt, userQuery string) (string, error)
}

// StreamingProvider is implemented by providers that can report response
// text as it arrives. onChunk may be nil.
type StreamingProvider interface {
	Provider
	QueryStream(ctx context.Context, systemPrompt, userQuery string, onChunk func(string)) (string, error)
}

// AnthropicProvider implements Provider for Anthropic's Claude API
type AnthropicProvider struct {
	client anthropic.Client
	model  anthropic.Model
}

// NewAnthropicProvider creates a new Anthropic provider. An empty model uses claudeModel.
func NewAnthropicProvider(apiKey, model string) *AnthropicProvider {
	return &AnthropicProvider{
		client: anthropic.NewClient(option.WithAPIKey(apiKey)),
		model:  model,
	}
}

// Query sends a query to Anthropic's API
func (p *AnthropicProvider) Query(ctx context.Context, systemPrompt, userQuery string) (string, error) {
	return p.QueryStream(ctx, systemPrompt, userQuery, nil)
}

// QueryStream sends a query to Anthropic's API, passing each text delta to onChunk.
func (p *AnthropicProvider) QueryStream(ctx context.Context, systemPrompt, userQuery string, onChunk func(string)) (string, error) {
	model := p.model
	if model == "" {
		model = claudeModel
	}
	stream := p.client.Messages.NewStreaming(ctx, anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: maxTokens,
		System: []anthropic.TextBlockParam{
			{
				Type: "text",
				Text: systemPrompt,
				// Enable prompt caching for the system prompt
				CacheControl: anthropic.CacheControlEphemeralParam{
					Type: "ephemeral",
				},
			},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(userQuery)),
		},
	})

	var fullResponse strings.Builder
	for stream.Next() {
		event := stream.Current()
		if event.Type == "content_block_delta" {
			text := event.AsContentBlockDelta().Delta.AsTextDelta().Text
			fullResponse.WriteString(text)
			if onChunk != nil && text != "" {
				onChunk(text)
			}
		}
	}

	if err := stream.Err(); err != nil {
		return "", err
	}

	return fullResponse.String(), nil
}

// OpenAIProvider implements Provider for OpenAI's API and any
// OpenAI-compatible server (LM Studio, Ollama).
type OpenAIProvider struct {
	client          *openai.Client
	model           string
	reasoningEffort string // sent as reasoning_effort when non-empty
	// legacyMaxTokens sends max_tokens instead of max_completion_tokens.
	// OpenAI's reasoning models reject max_tokens, but local
	// OpenAI-compatible servers (LM Studio, Ollama) expect it.
	legacyMaxTokens bool
}

// NewOpenAIProvider creates a new OpenAI provider. An empty model uses
// gptModel; an empty reasoningEffort is left out of the request.
func NewOpenAIProvider(apiKey, model, reasoningEffort string) *OpenAIProvider {
	if model == "" {
		model = gptModel
	}
	return &OpenAIProvider{
		client:          openai.NewClient(apiKey),
		model:           model,
		reasoningEffort: reasoningEffort,
	}
}

// resolveReasoningEffort picks the reasoning_effort to send to OpenAI. An
// explicit setting always wins. Otherwise the default model gets
// defaultOpenAIReasoningEffort, and any other model gets none at all, since
// non-reasoning models (e.g. gpt-4o-mini) reject the parameter.
func resolveReasoningEffort(model, configured string) string {
	if configured != "" {
		return configured
	}
	if model == gptModel {
		return defaultOpenAIReasoningEffort
	}
	return ""
}

// NewOpenAICompatibleProvider creates a provider for a local OpenAI-compatible
// server such as LM Studio or Ollama. No API key is sent.
func NewOpenAICompatibleProvider(baseURL, model string) *OpenAIProvider {
	config := openai.DefaultConfig("")
	config.BaseURL = baseURL
	return &OpenAIProvider{
		client:          openai.NewClientWithConfig(config),
		model:           model,
		legacyMaxTokens: true,
	}
}

// buildRequest builds the streaming chat completion request for this provider.
func (p *OpenAIProvider) buildRequest(systemPrompt, userQuery string) openai.ChatCompletionRequest {
	req := openai.ChatCompletionRequest{
		Model:           p.model,
		ReasoningEffort: p.reasoningEffort,
		Messages: []openai.ChatCompletionMessage{
			{
				Role:    openai.ChatMessageRoleSystem,
				Content: systemPrompt,
			},
			{
				Role:    openai.ChatMessageRoleUser,
				Content: userQuery,
			},
		},
	}
	if p.legacyMaxTokens {
		req.MaxTokens = maxTokens //nolint:staticcheck // local servers accept max_tokens, see legacyMaxTokens
	} else {
		req.MaxCompletionTokens = maxTokens
	}
	return req
}

// Query sends a query to OpenAI's API
func (p *OpenAIProvider) Query(ctx context.Context, systemPrompt, userQuery string) (string, error) {
	return p.QueryStream(ctx, systemPrompt, userQuery, nil)
}

// QueryStream sends a query to OpenAI's API, passing each content delta to onChunk.
func (p *OpenAIProvider) QueryStream(ctx context.Context, systemPrompt, userQuery string, onChunk func(string)) (string, error) {
	stream, err := p.client.CreateChatCompletionStream(ctx, p.buildRequest(systemPrompt, userQuery))
	if err != nil {
		return "", err
	}
	defer stream.Close()

	var fullResponse strings.Builder
	for {
		response, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}

		if len(response.Choices) > 0 {
			text := response.Choices[0].Delta.Content
			fullResponse.WriteString(text)
			if onChunk != nil && text != "" {
				onChunk(text)
			}
		}
	}

	return fullResponse.String(), nil
}

// newProvider builds the Provider selected by config.
func newProvider(config Config) (Provider, error) {
	switch config.Provider {
	case providerOpenAI:
		return NewOpenAIProvider(config.APIKey, config.Model, config.ReasoningEffort), nil
	case providerAnthropic:
		return NewAnthropicProvider(config.APIKey, config.Model), nil
	case providerLMStudio, providerOllama:
		return NewOpenAICompatibleProvider(config.BaseURL, config.Model), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s", config.Provider)
	}
}

// completionBash returns a bash completion script for howtfdoi.
func completionBash() string {
	return `# bash completion for howtfdoi
_howtfdoi() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    local flags="-c -e -x -v --version --help"

    if [[ "${prev}" == "completion" ]]; then
        COMPREPLY=($(compgen -W "bash zsh fish" -- "${cur}"))
        return 0
    fi
    if [[ "${prev}" == "config" ]]; then
        COMPREPLY=($(compgen -W "init update example path" -- "${cur}"))
        return 0
    fi

    case "${cur}" in
        -*)
            COMPREPLY=($(compgen -W "${flags}" -- "${cur}"))
            return 0
            ;;
    esac

    if [[ ${COMP_CWORD} -eq 1 ]]; then
        COMPREPLY=($(compgen -W "completion config" -- "${cur}"))
        return 0
    fi

    COMPREPLY=()
}

complete -F _howtfdoi howtfdoi
`
}

// completionZsh returns a zsh completion script for howtfdoi.
func completionZsh() string {
	return `#compdef howtfdoi

_howtfdoi() {
    if [[ ${words[2]} == completion ]]; then
        _values 'shell' bash zsh fish
        return
    fi
    if [[ ${words[2]} == config ]]; then
        _values 'config command' init update example path
        return
    fi
    _arguments \
        '-c[Copy command to clipboard]' \
        '-e[Show multiple examples]' \
        '-x[Execute the command after confirmation]' \
        '-v[Enable verbose logging]' \
        '--version[Show version information]' \
        '--help[Show help]' \
        '*:query: '
}

_howtfdoi "$@"
`
}

// completionFish returns a fish completion script for howtfdoi.
func completionFish() string {
	return `# fish completion for howtfdoi
complete -c howtfdoi -f
complete -c howtfdoi -s c -d 'Copy command to clipboard'
complete -c howtfdoi -s e -d 'Show multiple examples'
complete -c howtfdoi -s x -d 'Execute the command after confirmation'
complete -c howtfdoi -s v -d 'Enable verbose logging'
complete -c howtfdoi -l version -d 'Show version information'
complete -c howtfdoi -l help -d 'Show help'
complete -c howtfdoi -n '__fish_use_subcommand' -a completion -d 'Print a shell completion script'
complete -c howtfdoi -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'
complete -c howtfdoi -n '__fish_use_subcommand' -a config -d 'Create, update, or print the config file'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a init -d 'Write a config file listing every option'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a update -d 'Add options from newer releases'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a example -d 'Print the full config file'
complete -c howtfdoi -n '__fish_seen_subcommand_from config' -a path -d 'Print the config file location'
`
}

// runCompletion prints the shell completion script for the requested shell.
func runCompletion(shell string) {
	switch strings.ToLower(shell) {
	case "bash":
		fmt.Print(completionBash())
	case "zsh":
		fmt.Print(completionZsh())
	case "fish":
		fmt.Print(completionFish())
	default:
		fmt.Fprintf(os.Stderr, "Error: unknown shell %q — supported: bash, zsh, fish\n", shell)
		os.Exit(1)
	}
}

func printUsage() {
	w := os.Stderr
	fmt.Fprintf(w, "howtfdoi version %s\n", version)
	fmt.Fprintf(w, "Download and documentation: %s\n\n", repository)

	fmt.Fprintf(w, "Ask CLI questions in plain English and get instant answers powered by AI.\n\n")

	fmt.Fprintf(w, "GETTING STARTED:\n")
	fmt.Fprintf(w, "  1. Run howtfdoi — first-time setup will prompt you for your API key.\n")
	fmt.Fprintf(w, "     Or set up manually via environment variable:\n")
	fmt.Fprintf(w, "     • For Claude:     export ANTHROPIC_API_KEY='your-key-here'\n")
	fmt.Fprintf(w, "     • For ChatGPT:    export OPENAI_API_KEY='your-key-here'\n")
	fmt.Fprintf(w, "     • For LM Studio:  export HOWTFDOI_AI_PROVIDER='lmstudio'\n")
	fmt.Fprintf(w, "     • For Ollama:     export HOWTFDOI_AI_PROVIDER='ollama'\n\n")
	fmt.Fprintf(w, "  2. Ask a question:\n")
	fmt.Fprintf(w, "     howtfdoi compress a directory\n\n")

	fmt.Fprintf(w, "USAGE:\n")
	fmt.Fprintf(w, "  howtfdoi [flags] <query>\n")
	fmt.Fprintf(w, "  <command> | howtfdoi [flags] <query>   (piped text is sent as context)\n")
	fmt.Fprintf(w, "  howtfdoi              (interactive mode)\n")
	fmt.Fprintf(w, "  howtfdoi completion <bash|zsh|fish>\n")
	fmt.Fprintf(w, "  howtfdoi config init      (write a config file listing every option)\n")
	fmt.Fprintf(w, "  howtfdoi config update    (add options from newer releases to your config file)\n")
	fmt.Fprintf(w, "  howtfdoi config example   (print the full config file with defaults)\n")
	fmt.Fprintf(w, "  howtfdoi config path      (print the config file location)\n\n")

	fmt.Fprintf(w, "FLAGS:\n")
	flag.PrintDefaults()

	fmt.Fprintf(w, "\nCONFIG FILE:\n")
	fmt.Fprintf(w, "  %s\n", configFilePath())
	fmt.Fprintf(w, "  API keys and provider preference can be stored in this YAML file.\n")
	fmt.Fprintf(w, "  Environment variables take precedence over config file values.\n")
	fmt.Fprintf(w, "  An API key can be a 1Password reference (op://vault/item/field), read with the op CLI.\n")
	fmt.Fprintf(w, "  Run `howtfdoi config example` to see every option and its default.\n")

	fmt.Fprintf(w, "\nENVIRONMENT VARIABLES:\n")
	fmt.Fprintf(w, "  ANTHROPIC_API_KEY         Your Anthropic API key (get it at console.anthropic.com)\n")
	fmt.Fprintf(w, "  OPENAI_API_KEY            Your OpenAI API key (get it at platform.openai.com)\n")
	fmt.Fprintf(w, "  HOWTFDOI_AI_PROVIDER      Override provider choice: anthropic, claude, openai, chatgpt, lmstudio, or ollama\n")
	fmt.Fprintf(w, "                            (defaults to anthropic, or auto-detects from available keys)\n")
	fmt.Fprintf(w, "  HOWTFDOI_ANTHROPIC_MODEL  Anthropic model (default: %s)\n", claudeModel)
	fmt.Fprintf(w, "  HOWTFDOI_OPENAI_MODEL     OpenAI model (default: %s)\n", gptModel)
	fmt.Fprintf(w, "  HOWTFDOI_OPENAI_REASONING_EFFORT  OpenAI reasoning effort, e.g. none, low, medium\n")
	fmt.Fprintf(w, "                            (default: %s for %s, not sent for other models)\n", defaultOpenAIReasoningEffort, gptModel)
	fmt.Fprintf(w, "  HOWTFDOI_REQUEST_TIMEOUT  Request timeout as a Go duration (e.g. 30s, 2m). Default: %v.\n", defaultRequestTimeout)
	fmt.Fprintf(w, "                            Set to a negative value (e.g. -1s) to disable the timeout.\n")
	fmt.Fprintf(w, "  HOWTFDOI_NO_HISTORY       Set to 1 to stop saving queries to the history file\n")
	fmt.Fprintf(w, "  LMSTUDIO_BASE_URL         LM Studio server URL (default: %s)\n", defaultLMStudioBaseURL)
	fmt.Fprintf(w, "  LMSTUDIO_MODEL            LM Studio model name (default: %s)\n", defaultLMStudioModel)
	fmt.Fprintf(w, "  OLLAMA_BASE_URL           Ollama server URL (default: %s)\n", defaultOllamaBaseURL)
	fmt.Fprintf(w, "  OLLAMA_MODEL              Ollama model name (default: %s)\n", defaultOllamaModel)
	fmt.Fprintf(w, "  XDG_CONFIG_HOME           Override config directory (default: ~/.config)\n")
	fmt.Fprintf(w, "  XDG_STATE_HOME            Override state directory (default: ~/.local/state)\n")

	fmt.Fprintf(w, "\nEXAMPLES:\n")
	fmt.Fprintf(w, "  howtfdoi list files\n")
	fmt.Fprintf(w, "  howtfdoi find large files over 100MB\n")
	fmt.Fprintf(w, "  howtfdoi -c compress a directory    # copy to clipboard\n")
	fmt.Fprintf(w, "  howtfdoi -e tar                     # show examples\n")
	fmt.Fprintf(w, "  howtfdoi -x git commit              # execute with confirmation\n")
	fmt.Fprintf(w, "  git status | howtfdoi undo the last commit\n")
	fmt.Fprintf(w, "  HOWTFDOI_AI_PROVIDER=openai howtfdoi list files\n\n")
}

func main() {
	// Handle `howtfdoi completion <shell>` before flag parsing so it works
	// without an API key (goreleaser calls this at release time).
	if len(os.Args) == 3 && os.Args[1] == "completion" {
		runCompletion(os.Args[2])
		os.Exit(0)
	}
	if len(os.Args) == 2 && os.Args[1] == "completion" {
		fmt.Fprintf(os.Stderr, "Usage: howtfdoi completion <bash|zsh|fish>\n")
		os.Exit(1)
	}
	// `howtfdoi config <init|update|example|path>` also needs no API key.
	if isConfigSubcommand(os.Args[1:]) {
		os.Exit(runConfigCommand(os.Args[2], os.Stdout, os.Stderr))
	}

	flag.Usage = printUsage

	// Parse flags
	versionFlag := flag.Bool("version", false, "Show version information")
	verboseFlag := flag.Bool("v", false, "Enable verbose logging")
	copyFlag := flag.Bool("c", false, "Copy command to clipboard")
	executeFlag := flag.Bool("x", false, "Execute the command (asks for confirmation first)")
	examplesFlag := flag.Bool("e", false, "Show multiple examples")
	flag.Parse()

	// Handle version flag
	if *versionFlag {
		fmt.Printf("howtfdoi version %s\n", version)
		fmt.Printf("Download and documentation: %s\n", repository)
		os.Exit(0)
	}

	// Setup config
	config := setupConfig(*verboseFlag)

	// Check API key (local providers don't need one)
	if config.APIKey == "" && providerRequiresAPIKey(config.Provider) {
		configPath := configFilePath()
		if config.Provider == providerAnthropic {
			color.Red("Error: No Anthropic API key found")
			fmt.Fprintf(os.Stderr, "Set it via environment variable: export ANTHROPIC_API_KEY='your-api-key'\n")
		} else {
			color.Red("Error: No OpenAI API key found")
			fmt.Fprintf(os.Stderr, "Set it via environment variable: export OPENAI_API_KEY='your-api-key'\n")
		}
		fmt.Fprintf(os.Stderr, "Or add it to your config file: %s\n", configPath)
		os.Exit(1)
	}

	// If no arguments, enter interactive mode
	args := flag.Args()
	if len(args) == 0 {
		runInteractiveMode(config)
		return
	}

	os.Exit(runOneShot(config, strings.Join(args, " "), *examplesFlag, ResponseOptions{
		CopyToClipboard: *copyFlag,
		Execute:         *executeFlag,
	}))
}

// runOneShot answers a single query from the command line and returns the
// process exit code.
func runOneShot(config Config, query string, showExamples bool, opts ResponseOptions) int {
	// Text piped into howtfdoi (e.g. `git status | howtfdoi ...`) is sent as context
	historyQuery := query
	if isPipedInput(os.Stdin) {
		piped, truncated, err := readPipedContext(os.Stdin, maxStdinContextBytes)
		if err != nil {
			color.Red("Error reading piped input: %v", err)
			return 1
		}
		query = appendPipedContext(query, piped, truncated)
		if strings.TrimSpace(piped) != "" {
			historyQuery = fmt.Sprintf("%s (+%d bytes piped context)", historyQuery, len(piped))
		}
	}

	provider, err := newProvider(config)
	if err != nil {
		color.Red("Error: %v", err)
		return 1
	}

	// Ctrl+C cancels the request cleanly instead of killing mid-write
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Stream the answer as it arrives when writing to a terminal
	var printer *streamPrinter
	var onChunk func(string)
	if isatty.IsTerminal(os.Stdout.Fd()) || isatty.IsCygwinTerminal(os.Stdout.Fd()) {
		printer = newStreamPrinter(newConsoleRenderer(showExamples))
		onChunk = printer.Write
	}

	response, err := runQueryStreaming(ctx, config, provider, query, showExamples, onChunk)
	if printer != nil {
		printer.Flush()
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			color.Yellow("Cancelled.")
			return 130
		}
		color.Red("Error: %v", err)
		return 1
	}
	stop()

	opts.AlreadyDisplayed = printer != nil
	handleResponse(config, historyQuery, response, opts)
	return 0
}

// firstNonEmpty returns the first argument that is not an empty string.
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// resolveLMStudioConfig resolves LM Studio base URL and model from env vars, config file, then defaults.
func resolveLMStudioConfig(fileConfig FileConfig) (baseURL, model string) {
	baseURL = firstNonEmpty(os.Getenv("LMSTUDIO_BASE_URL"), fileConfig.LMStudioBaseURL, defaultLMStudioBaseURL)
	model = firstNonEmpty(os.Getenv("LMSTUDIO_MODEL"), fileConfig.LMStudioModel, defaultLMStudioModel)
	return
}

// resolveOllamaConfig resolves Ollama base URL and model from env vars, config file, then defaults.
func resolveOllamaConfig(fileConfig FileConfig) (baseURL, model string) {
	baseURL = firstNonEmpty(os.Getenv("OLLAMA_BASE_URL"), fileConfig.OllamaBaseURL, defaultOllamaBaseURL)
	model = firstNonEmpty(os.Getenv("OLLAMA_MODEL"), fileConfig.OllamaModel, defaultOllamaModel)
	return
}

// resolveRequestTimeout parses a request timeout from envVal (env var) or fileVal
// (config file string). Returns defaultRequestTimeout when neither is set or valid.
// A negative duration disables the timeout; zero means use the default.
func resolveRequestTimeout(envVal, fileVal string) time.Duration {
	if envVal != "" {
		if d, err := time.ParseDuration(envVal); err == nil {
			return d
		}
		color.Yellow("Warning: Invalid HOWTFDOI_REQUEST_TIMEOUT value %q, using default (%v)", envVal, defaultRequestTimeout)
	} else if fileVal != "" {
		if d, err := time.ParseDuration(fileVal); err == nil {
			return d
		}
		color.Yellow("Warning: Invalid request_timeout value %q in config file, using default (%v)", fileVal, defaultRequestTimeout)
	}
	return defaultRequestTimeout
}

// normalizeProvider maps a provider name or alias to its canonical name.
// ok is false for unknown names.
func normalizeProvider(name string) (provider string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case providerAnthropic, "claude":
		return providerAnthropic, true
	case providerOpenAI, providerChatGPT:
		return providerOpenAI, true
	case providerLMStudio:
		return providerLMStudio, true
	case providerOllama:
		return providerOllama, true
	}
	return "", false
}

// resolveProvider picks the provider from HOWTFDOI_AI_PROVIDER, then the
// config file, then the anthropic default. autoDetect reports whether the
// choice may fall back to OpenAI when no Anthropic key exists: true unless
// the env var named a provider explicitly.
func resolveProvider(fc FileConfig) (provider string, autoDetect bool) {
	if env := os.Getenv("HOWTFDOI_AI_PROVIDER"); env != "" {
		if p, ok := normalizeProvider(env); ok {
			return p, false
		}
		color.Yellow("Warning: Unknown HOWTFDOI_AI_PROVIDER '%s', defaulting to Anthropic", env)
		return providerAnthropic, false
	}
	if fc.Provider != "" {
		if p, ok := normalizeProvider(fc.Provider); ok {
			return p, p == providerAnthropic
		}
		color.Yellow("Warning: Unknown provider '%s' in config file, defaulting to Anthropic", fc.Provider)
	}
	return providerAnthropic, true
}

// applyProviderSettings fills in the API key, model, and base URL for
// cfg.Provider. Priority: env vars > config file > defaults.
func applyProviderSettings(cfg *Config, fc FileConfig) {
	cfg.APIKey, cfg.Model, cfg.BaseURL, cfg.ReasoningEffort = "", "", "", ""
	switch cfg.Provider {
	case providerAnthropic:
		cfg.APIKey = firstNonEmpty(os.Getenv("ANTHROPIC_API_KEY"), fc.AnthropicKey)
		cfg.Model = firstNonEmpty(os.Getenv("HOWTFDOI_ANTHROPIC_MODEL"), fc.AnthropicModel, claudeModel)
	case providerOpenAI:
		cfg.APIKey = firstNonEmpty(os.Getenv("OPENAI_API_KEY"), fc.OpenAIKey)
		cfg.Model = firstNonEmpty(os.Getenv("HOWTFDOI_OPENAI_MODEL"), fc.OpenAIModel, gptModel)
		cfg.ReasoningEffort = resolveReasoningEffort(cfg.Model,
			firstNonEmpty(os.Getenv("HOWTFDOI_OPENAI_REASONING_EFFORT"), fc.OpenAIReasoningEffort))
	case providerLMStudio:
		cfg.BaseURL, cfg.Model = resolveLMStudioConfig(fc)
	case providerOllama:
		cfg.BaseURL, cfg.Model = resolveOllamaConfig(fc)
	}
}

// envTruthy reports whether an environment variable is set to a true-ish value.
func envTruthy(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func setupConfig(verbose bool) Config {
	dataDir := getDataDirectory()
	configDir := getConfigDirectory()

	// Ensure both directories exist on first run
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		color.Red("Error: Could not create data directory at %s: %v", dataDir, err)
		os.Exit(1)
	}
	if err := os.MkdirAll(configDir, 0700); err != nil {
		color.Red("Error: Could not create config directory at %s: %v", configDir, err)
		os.Exit(1)
	}

	if verbose {
		color.Cyan("Using data directory: %s", dataDir)
		color.Cyan("Using config file: %s", configFilePath())
	}

	// Load config file. A broken file is fatal: continuing would trigger
	// first-run setup, which would overwrite the user's existing settings.
	fileConfig, err := readConfigFile()
	if err != nil {
		color.Red("Error: %v", err)
		fmt.Fprintf(os.Stderr, "Fix or remove the file, then try again.\n")
		os.Exit(1)
	}
	if warning := configPermissionWarning(configFilePath()); warning != "" {
		color.Yellow("Warning: %s", warning)
	}

	cfg := Config{
		HistoryFile: filepath.Join(dataDir, historyFileName),
		Platform:    runtime.GOOS,
		Verbose:     verbose,
	}

	var autoDetect bool
	cfg.Provider, autoDetect = resolveProvider(fileConfig)
	applyProviderSettings(&cfg, fileConfig)

	// No Anthropic key and no explicit provider choice: use OpenAI if a key exists
	if cfg.Provider == providerAnthropic && cfg.APIKey == "" && autoDetect &&
		firstNonEmpty(os.Getenv("OPENAI_API_KEY"), fileConfig.OpenAIKey) != "" {
		cfg.Provider = providerOpenAI
		applyProviderSettings(&cfg, fileConfig)
	}

	// If still no API key (and not LM Studio/Ollama) and stdin is a terminal, run first-time setup
	if cfg.APIKey == "" && providerRequiresAPIKey(cfg.Provider) && isatty.IsTerminal(os.Stdin.Fd()) {
		fc, err := runFirstTimeSetup(fileConfig, bufio.NewReader(os.Stdin))
		if err != nil {
			color.Red("Error during setup: %v", err)
			os.Exit(1)
		}
		fileConfig = fc
		cfg.Provider, _ = normalizeProvider(fc.Provider)
		applyProviderSettings(&cfg, fileConfig)
	}

	// The key may be a 1Password reference (op://...). Only the active
	// provider's key is resolved, so op runs at most once per invocation.
	if isOnePasswordRef(cfg.APIKey) {
		ref := cfg.APIKey
		key, err := readOnePasswordSecret(ref)
		if err != nil {
			color.Red("Error: %v", err)
			os.Exit(1)
		}
		cfg.APIKey = key
		if verbose {
			color.Cyan("API key: read from 1Password (%s)", ref)
		}
	}

	cfg.RequestTimeout = resolveRequestTimeout(os.Getenv("HOWTFDOI_REQUEST_TIMEOUT"), fileConfig.RequestTimeout)
	cfg.DisableHistory = fileConfig.DisableHistory || envTruthy("HOWTFDOI_NO_HISTORY")

	if verbose {
		color.Cyan("Using AI provider: %s", cfg.Provider)
		color.Cyan("Model: %s", cfg.Model)
		if cfg.ReasoningEffort != "" {
			color.Cyan("Reasoning effort: %s", cfg.ReasoningEffort)
		}
		if cfg.BaseURL != "" {
			color.Cyan("Base URL: %s", cfg.BaseURL)
		}
		if cfg.DisableHistory {
			color.Cyan("History: disabled")
		}
	}

	return cfg
}

// getDataDirectory returns the appropriate data directory following XDG Base Directory spec
func getDataDirectory() string {
	// Check for XDG_STATE_HOME first (for logs and history)
	if xdgStateHome := os.Getenv("XDG_STATE_HOME"); xdgStateHome != "" {
		return filepath.Join(xdgStateHome, "howtfdoi")
	}

	// Fall back to ~/.local/state/howtfdoi
	homeDir, err := os.UserHomeDir()
	if err != nil {
		// If we can't get home directory, fail explicitly
		color.Red("Error: Could not determine home directory: %v", err)
		os.Exit(1)
	}

	return filepath.Join(homeDir, ".local", "state", "howtfdoi")
}

// getConfigDirectory returns the appropriate config directory following XDG Base Directory spec
func getConfigDirectory() string {
	if xdgConfigHome := os.Getenv("XDG_CONFIG_HOME"); xdgConfigHome != "" {
		return filepath.Join(xdgConfigHome, "howtfdoi")
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		color.Red("Error: Could not determine home directory: %v", err)
		os.Exit(1)
	}

	return filepath.Join(homeDir, ".config", "howtfdoi")
}

// configFilePath returns the full path of the YAML config file.
func configFilePath() string {
	return filepath.Join(getConfigDirectory(), configFileName)
}

// readConfigFile reads and parses the YAML config file. A missing file is
// not an error and yields a zero-value FileConfig.
func readConfigFile() (FileConfig, error) {
	configPath := configFilePath()
	data, err := os.ReadFile(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return FileConfig{}, nil
	}
	if err != nil {
		return FileConfig{}, fmt.Errorf("could not read config file %s: %w", configPath, err)
	}

	var fc FileConfig
	if err := yaml.Unmarshal(data, &fc); err != nil {
		return FileConfig{}, fmt.Errorf("could not parse config file %s: %w", configPath, err)
	}
	return fc, nil
}

// loadConfigFile reads and parses the YAML config file.
// Returns a zero-value FileConfig (with a warning) if the file is missing or invalid.
func loadConfigFile() FileConfig {
	fc, err := readConfigFile()
	if err != nil {
		color.Yellow("Warning: %v", err)
	}
	return fc
}

// configPermissionWarning returns a warning when the config file (which holds
// API keys) is readable or writable by other users, or "" when it is fine.
func configPermissionWarning(path string) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	if info.Mode().Perm()&0077 != 0 {
		return fmt.Sprintf("%s is accessible by other users (mode %v). Run: chmod 600 %s", path, info.Mode().Perm(), path)
	}
	return ""
}

// saveConfigFile writes the FileConfig to the YAML config file. The file is
// written to a temporary file (created 0600) and renamed into place, so an
// existing file with looser permissions is replaced rather than reused.
func saveConfigFile(fc FileConfig) error {
	configDir := getConfigDirectory()
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return fmt.Errorf("could not create config directory: %w", err)
	}

	data, err := yaml.Marshal(&fc)
	if err != nil {
		return fmt.Errorf("could not marshal config: %w", err)
	}

	if err := writeConfigAtomic(configFilePath(), []byte(configFileHeader+"\n"+string(data))); err != nil {
		return err
	}
	ensureConfigGitignore(configDir)
	return nil
}

// configFileHeader opens every config file howtfdoi writes.
const configFileHeader = "# WARNING: This file contains API keys. Do NOT commit this file to git.\n" +
	"# Add this file to your .gitignore if it is inside a repository.\n"

// writeConfigAtomic writes data to path through a 0600 temporary file that is
// renamed into place, so readers never see a half-written file and an existing
// file with looser permissions is replaced rather than reused. A symlinked
// config file (for example one kept in a dotfiles repo) is followed, so the
// link stays intact and its target is updated.
func writeConfigAtomic(path string, data []byte) error {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".howtfdoi-*.yaml")
	if err != nil {
		return fmt.Errorf("could not write config file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op after a successful rename

	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set config file permissions: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not write config file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("could not write config file: %w", err)
	}
	return nil
}

// ensureConfigGitignore writes a .gitignore next to the config file to
// protect against accidental commits. Failure is reported but not fatal.
func ensureConfigGitignore(configDir string) {
	gitignorePath := filepath.Join(configDir, ".gitignore")
	if _, err := os.Stat(gitignorePath); os.IsNotExist(err) {
		gitignoreContent := "# Ignore config file containing API keys\n" + configFileName + "\n"
		if err := os.WriteFile(gitignorePath, []byte(gitignoreContent), 0600); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: Could not create .gitignore in config directory: %v\n", err)
		}
	}
}

// configOption describes one key of the YAML config file.
type configOption struct {
	Key     string
	Value   string   // default or example value, written commented out
	Comment []string // lines written above the key, without the "# " prefix
}

// configSection groups related options under a heading in the skeleton.
type configSection struct {
	Title   string
	Options []configOption
}

// configSections is the single source of truth for every config file option.
// It drives `howtfdoi config example|init|update` and howtfdoi.example.yaml.
// TestConfigSectionsCoverFileConfig fails when a FileConfig field is missing
// here, so a new option cannot ship without showing up in the skeleton.
func configSections() []configSection {
	return []configSection{
		{"Provider", []configOption{
			{"provider", providerAnthropic, []string{
				"AI provider: anthropic (alias: claude), openai (alias: chatgpt), lmstudio, or ollama.",
				"When unset, howtfdoi uses whichever API key it finds. Env: HOWTFDOI_AI_PROVIDER",
			}},
		}},
		{"Anthropic (Claude)", []configOption{
			{"anthropic_api_key", "sk-ant-...", []string{
				"Get a key at https://console.anthropic.com/settings/keys. Env: ANTHROPIC_API_KEY",
				"Or a 1Password secret reference, read with the op CLI on each run,",
				"for example op://Private/Anthropic/credential",
			}},
			{"anthropic_model", fmt.Sprint(claudeModel), []string{
				"Env: HOWTFDOI_ANTHROPIC_MODEL",
			}},
		}},
		{"OpenAI (ChatGPT)", []configOption{
			{"openai_api_key", "sk-...", []string{
				"Get a key at https://platform.openai.com/api-keys. Env: OPENAI_API_KEY",
				"Or a 1Password secret reference, read with the op CLI on each run,",
				"for example op://Private/OpenAI/credential",
			}},
			{"openai_model", fmt.Sprint(gptModel), []string{
				"Env: HOWTFDOI_OPENAI_MODEL",
			}},
			{"openai_reasoning_effort", fmt.Sprint(defaultOpenAIReasoningEffort), []string{
				"Reasoning effort for OpenAI reasoning models: none, low, medium, high, xhigh, max.",
				fmt.Sprintf("Default: %s for %s, not sent for other models. Env: HOWTFDOI_OPENAI_REASONING_EFFORT",
					defaultOpenAIReasoningEffort, gptModel),
			}},
		}},
		{"LM Studio (local)", []configOption{
			{"lmstudio_base_url", defaultLMStudioBaseURL, []string{"Env: LMSTUDIO_BASE_URL"}},
			{"lmstudio_model", defaultLMStudioModel, []string{"Env: LMSTUDIO_MODEL"}},
		}},
		{"Ollama (local)", []configOption{
			{"ollama_base_url", defaultOllamaBaseURL, []string{"Env: OLLAMA_BASE_URL"}},
			{"ollama_model", defaultOllamaModel, []string{"Env: OLLAMA_MODEL"}},
		}},
		{"General", []configOption{
			{"request_timeout", fmt.Sprintf("%ds", int(defaultRequestTimeout.Seconds())), []string{
				"Request timeout as a Go duration (30s, 2m). A negative value disables it.",
				"Env: HOWTFDOI_REQUEST_TIMEOUT",
			}},
			{"disable_history", "false", []string{
				"Stop saving queries and answers to the history file. Env: HOWTFDOI_NO_HISTORY=1",
			}},
		}},
	}
}

// writeConfigOption writes one commented-out option with its description.
func writeConfigOption(b *strings.Builder, o configOption) {
	for _, line := range o.Comment {
		b.WriteString("# " + line + "\n")
	}
	fmt.Fprintf(b, "# %s: %s\n", o.Key, o.Value)
}

// configSkeleton returns a config file listing every option, commented out.
// Leaving an option commented keeps the built-in default, so a later release
// that changes a default (a newer model, say) takes effect automatically.
func configSkeleton() string {
	var b strings.Builder
	b.WriteString(configFileHeader)
	b.WriteString("#\n")
	b.WriteString("# howtfdoi config file. Every option is commented out, so built-in defaults apply.\n")
	b.WriteString("# Uncomment a line to override it. Environment variables override this file.\n")
	b.WriteString("# Add options from newer releases with: howtfdoi config update\n")
	for _, s := range configSections() {
		fmt.Fprintf(&b, "\n# --- %s ---\n", s.Title)
		for i, o := range s.Options {
			if i > 0 {
				b.WriteString("\n")
			}
			writeConfigOption(&b, o)
		}
	}
	return b.String()
}

// missingConfigOptions returns the options that do not appear in data, set
// or commented out. A commented-out key counts as present: the user has
// already seen it, so `config update` does not add it again.
func missingConfigOptions(data []byte) []configOption {
	var missing []configOption
	for _, s := range configSections() {
		for _, o := range s.Options {
			re := regexp.MustCompile(`(?m)^[ \t]*#?[ \t]*` + regexp.QuoteMeta(o.Key) + `[ \t]*:`)
			if !re.Match(data) {
				missing = append(missing, o)
			}
		}
	}
	return missing
}

// initConfigFile writes the config skeleton to path. It refuses to replace an
// existing file.
func initConfigFile(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists. Run `howtfdoi config update` to add new options to it", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("could not create config directory: %w", err)
	}
	if err := writeConfigAtomic(path, []byte(configSkeleton())); err != nil {
		return err
	}
	ensureConfigGitignore(filepath.Dir(path))
	return nil
}

// updateConfigFile appends every option missing from the config file at path,
// commented out, and returns the keys it added. Existing values and comments
// are kept byte for byte. When the file does not exist it is created from the
// skeleton and created is true. A file that does not parse is left untouched.
func updateConfigFile(path string) (added []string, created bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, initConfigFile(path)
	}
	if err != nil {
		return nil, false, fmt.Errorf("could not read config file %s: %w", path, err)
	}
	var fc FileConfig
	if err := yaml.Unmarshal(data, &fc); err != nil {
		return nil, false, fmt.Errorf("could not parse config file %s, fix it first: %w", path, err)
	}

	missing := missingConfigOptions(data)
	if len(missing) == 0 {
		return nil, false, nil
	}

	var b strings.Builder
	b.Write(data)
	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\n# --- Added by `howtfdoi config update` (version %s) ---\n", version)
	b.WriteString("# Uncomment a line to override its default.\n")
	for _, o := range missing {
		b.WriteString("\n")
		writeConfigOption(&b, o)
		added = append(added, o.Key)
	}

	if err := writeConfigAtomic(path, []byte(b.String())); err != nil {
		return nil, false, err
	}
	return added, false, nil
}

// configSubcommands lists the subcommands `howtfdoi config` accepts. Only an
// exact match is treated as a subcommand, so a question that starts with the
// word "config" still goes to the AI.
var configSubcommands = []string{"init", "update", "example", "path"}

// isConfigSubcommand reports whether args (os.Args[1:]) is a config subcommand.
func isConfigSubcommand(args []string) bool {
	if len(args) != 2 || args[0] != "config" {
		return false
	}
	for _, s := range configSubcommands {
		if args[1] == s {
			return true
		}
	}
	return false
}

// runConfigCommand runs `howtfdoi config <sub>` and returns the exit code.
func runConfigCommand(sub string, stdout, stderr io.Writer) int {
	path := configFilePath()
	switch sub {
	case "example":
		fmt.Fprint(stdout, configSkeleton())
	case "path":
		fmt.Fprintln(stdout, path)
	case "init":
		if err := initConfigFile(path); err != nil {
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Created %s\nEvery option is commented out. Uncomment the ones you want to change.\n", path)
	case "update":
		added, created, err := updateConfigFile(path)
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "Error: %v\n", err)
			return 1
		case created:
			fmt.Fprintf(stdout, "Created %s with every option commented out.\n", path)
		case len(added) == 0:
			fmt.Fprintf(stdout, "%s already lists every option.\n", path)
		default:
			fmt.Fprintf(stdout, "Added %d option(s) to %s, commented out:\n", len(added), path)
			for _, k := range added {
				fmt.Fprintf(stdout, "  %s\n", k)
			}
		}
	default:
		fmt.Fprintf(stderr, "Usage: howtfdoi config <%s>\n", strings.Join(configSubcommands, "|"))
		return 1
	}
	return 0
}

// readSecret reads a secret (API key) from stdin without echoing it to the
// terminal, keeping it out of scrollback and session recordings. Falls back
// to plain line reading when stdin is not a terminal (piped input, tests).
func readSecret(reader *bufio.Reader) (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		secret, err := term.ReadPassword(fd)
		fmt.Println() // ReadPassword swallows the user's newline
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(secret)), nil
	}

	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

const (
	// onePasswordRefPrefix marks an API key value as a 1Password secret
	// reference (op://vault/item/[section/]field) instead of a literal key.
	onePasswordRefPrefix = "op://"
	// onePasswordTimeout bounds `op read`, leaving time for a Touch ID prompt.
	onePasswordTimeout = 2 * time.Minute
)

// opCommand is the 1Password CLI binary. A variable so tests can use a fake.
var opCommand = "op"

// isOnePasswordRef reports whether an API key value is a 1Password reference.
func isOnePasswordRef(s string) bool {
	return strings.HasPrefix(s, onePasswordRefPrefix)
}

// readOnePasswordSecret resolves a 1Password secret reference with
// `op read --no-newline <ref>`. The reference is passed as a single argument,
// never through a shell. op's own messages (sign-in prompts, errors) go to
// the terminal; stdin is only connected when it is a terminal, so op can
// never consume text piped into howtfdoi as context.
func readOnePasswordSecret(ref string) (string, error) {
	for _, r := range ref {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("1Password reference %q contains a control character", ref)
		}
	}
	path, err := exec.LookPath(opCommand)
	if err != nil {
		return "", fmt.Errorf("API key is a 1Password reference (%s), but the 1Password CLI (op) was not found. Install it with: brew install 1password-cli", ref)
	}

	ctx, cancel := context.WithTimeout(context.Background(), onePasswordTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "read", "--no-newline", ref) // #nosec G204 -- fixed binary, ref is one argv entry
	cmd.Stderr = os.Stderr
	if isatty.IsTerminal(os.Stdin.Fd()) {
		cmd.Stdin = os.Stdin
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("could not read %s with the 1Password CLI: %w", ref, err)
	}
	key := strings.TrimSpace(string(out))
	if key == "" {
		return "", fmt.Errorf("1Password returned an empty value for %s", ref)
	}
	return key, nil
}

// readLine reads one trimmed line. EOF and read errors end the input, so the
// caller sees whatever was read (or "") and falls back to its default.
func readLine(reader *bufio.Reader) string {
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return ""
	}
	return strings.TrimSpace(line)
}

// runFirstTimeSetup interactively prompts the user to configure their API key
// and provider. Answers are merged into existing so settings the user did not
// change (other providers' keys, timeouts, models) are kept.
func runFirstTimeSetup(existing FileConfig, reader *bufio.Reader) (FileConfig, error) {
	fmt.Println()
	color.Cyan("Welcome to howtfdoi! Let's set up your configuration.")
	fmt.Println()

	// Prompt for provider
	fmt.Println("Which AI provider would you like to use?")
	fmt.Println("  1. Anthropic (Claude) — default")
	fmt.Println("  2. OpenAI (ChatGPT)")
	fmt.Println("  3. LM Studio (Local)")
	fmt.Println("  4. Ollama (Local)")
	fmt.Print("Enter 1, 2, 3, or 4 [1]: ")

	fc := existing
	switch readLine(reader) {
	case "2":
		fc.Provider = providerOpenAI
	case "3":
		fc.Provider = providerLMStudio
	case "4":
		fc.Provider = providerOllama
	default:
		fc.Provider = providerAnthropic
	}

	// Prompt for provider-specific configuration
	switch fc.Provider {
	case providerOpenAI:
		fmt.Println("\nGet your API key at: https://platform.openai.com/api-keys")
		fmt.Println("Tip: enter a 1Password reference (op://vault/item/field) to keep the key out of this file.")
		fmt.Print("Enter your OpenAI API key (input hidden): ")
		key, err := readSecret(reader)
		if err != nil {
			return fc, fmt.Errorf("could not read API key: %w", err)
		}
		if key == "" {
			return fc, fmt.Errorf("no API key provided")
		}
		fc.OpenAIKey = key
	case providerLMStudio:
		fmt.Println("\nLM Studio runs locally — no API key needed.")
		fmt.Println("Make sure LM Studio is running with a model loaded.")
		fmt.Println("Download LM Studio at: https://lmstudio.ai/")
		fmt.Printf("\nEnter LM Studio server URL [%s]: ", defaultLMStudioBaseURL)
		fc.LMStudioBaseURL = firstNonEmpty(readLine(reader), defaultLMStudioBaseURL)
		fmt.Printf("Enter model name [%s]: ", defaultLMStudioModel)
		fc.LMStudioModel = firstNonEmpty(readLine(reader), defaultLMStudioModel)
	case providerOllama:
		fmt.Println("\nOllama runs locally — no API key needed.")
		fmt.Println("Make sure Ollama is running with a model pulled.")
		fmt.Println("Install Ollama at: https://ollama.ai/")
		fmt.Printf("\nEnter Ollama server URL [%s]: ", defaultOllamaBaseURL)
		fc.OllamaBaseURL = firstNonEmpty(readLine(reader), defaultOllamaBaseURL)
		fmt.Printf("Enter model name [%s]: ", defaultOllamaModel)
		fc.OllamaModel = firstNonEmpty(readLine(reader), defaultOllamaModel)
	default:
		fmt.Println("\nGet your API key at: https://console.anthropic.com/settings/keys")
		fmt.Println("Tip: enter a 1Password reference (op://vault/item/field) to keep the key out of this file.")
		fmt.Print("Enter your Anthropic API key (input hidden): ")
		key, err := readSecret(reader)
		if err != nil {
			return fc, fmt.Errorf("could not read API key: %w", err)
		}
		if key == "" {
			return fc, fmt.Errorf("no API key provided")
		}
		fc.AnthropicKey = key
	}

	// Save config
	if err := saveConfigFile(fc); err != nil {
		return fc, fmt.Errorf("could not save config: %w", err)
	}

	fmt.Println()
	color.Green("Configuration saved to %s", configFilePath())
	color.Yellow("⚠️  This file contains your API key. Do NOT commit it to git.")
	fmt.Println()

	return fc, nil
}

// isPipedInput reports whether f is a pipe or regular file (e.g.
// `cmd | howtfdoi ...` or `howtfdoi ... < file`), as opposed to a terminal
// or a device such as /dev/null.
func isPipedInput(f *os.File) bool {
	if isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd()) {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	mode := info.Mode()
	return mode&os.ModeNamedPipe != 0 || mode.IsRegular()
}

// readPipedContext reads up to limit bytes from r. truncated reports whether
// more input was available.
func readPipedContext(r io.Reader, limit int) (text string, truncated bool, err error) {
	data, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > limit {
		return string(data[:limit]), true, nil
	}
	return string(data), false, nil
}

// appendPipedContext adds piped stdin text to the query sent to the model.
func appendPipedContext(query, piped string, truncated bool) string {
	if strings.TrimSpace(piped) == "" {
		return query
	}
	out := query + "\n\nContext (piped from stdin):\n" + strings.TrimRight(piped, "\n")
	if truncated {
		out += "\n[context truncated]"
	}
	return out
}

// runQueryWithProvider sends the query to p using the timeout from config.
// Extracted so tests can inject a mock provider without hitting a real API.
func runQueryWithProvider(config Config, p Provider, query string, showExamples bool) (*Response, error) {
	return runQueryStreaming(context.Background(), config, p, query, showExamples, nil)
}

// runQueryStreaming sends the query to p, applying the timeout from config on
// top of parent. When onChunk is non-nil and p supports streaming, response
// text is passed to onChunk as it arrives.
func runQueryStreaming(parent context.Context, config Config, p Provider, query string, showExamples bool, onChunk func(string)) (*Response, error) {
	systemPrompt := buildSystemPrompt(config.Platform, showExamples)
	userQuery := fmt.Sprintf("Platform: %s\nQuery: %s", config.Platform, query)

	ctx := parent
	var appliedTimeout time.Duration
	if config.RequestTimeout >= 0 {
		appliedTimeout = config.RequestTimeout
		if appliedTimeout == 0 {
			appliedTimeout = defaultRequestTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(parent, appliedTimeout)
		defer cancel()
	}

	var fullResponse string
	var err error
	if sp, ok := p.(StreamingProvider); ok && onChunk != nil {
		fullResponse, err = sp.QueryStream(ctx, systemPrompt, userQuery, onChunk)
	} else {
		fullResponse, err = p.Query(ctx, systemPrompt, userQuery)
	}
	if err != nil {
		if appliedTimeout > 0 && errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("request timed out after %v. If you're on a slow local model, set HOWTFDOI_REQUEST_TIMEOUT to a larger value", appliedTimeout)
		}
		return nil, err
	}

	return parseResponseForMode(fullResponse, showExamples), nil
}

func runQuery(config Config, query string, showExamples bool) (*Response, error) {
	p, err := newProvider(config)
	if err != nil {
		return nil, err
	}
	return runQueryWithProvider(config, p, query, showExamples)
}

func buildSystemPrompt(platform string, showExamples bool) string {
	noMarkdownRule := "- Output in PLAIN TEXT ONLY — no markdown, no backticks, no code fences. Never wrap commands in backtick or triple-backtick blocks."

	if showExamples {
		return fmt.Sprintf("You are a command-line expert assistant for %s systems. Provide multiple practical examples for the requested command or tool.\n\n"+
			"Rules:\n"+
			noMarkdownRule+"\n"+
			"- Show 3-5 different use cases\n"+
			"- Each example: a short title line prefixed with '# ', then the command on the next line, then a brief explanation on the following line\n"+
			"- Separate each example with a blank line\n"+
			"- Focus on common, practical scenarios\n\n"+
			"Example format:\n"+
			"# Create a compressed tarball\n"+
			"tar -czf archive.tar.gz directory/\n"+
			"Creates a gzip-compressed archive of the directory.\n\n"+
			"# Extract a compressed tarball\n"+
			"tar -xzf archive.tar.gz\n"+
			"Extracts the archive into the current directory.\n\n"+
			"# List archive contents\n"+
			"tar -tzf archive.tar.gz\n"+
			"Lists files in the archive without extracting them.",
			platform)
	}

	return fmt.Sprintf(
		"You are a command-line expert assistant for %s systems. Provide concise, accurate answers about CLI tools and commands.\n\n"+
			"Rules:\n"+
			noMarkdownRule+"\n"+
			"- Give the command/answer directly and immediately\n"+
			"- Be extremely concise - no unnecessary explanation unless the command is complex\n"+
			"- Show the actual command first, then a brief one-line explanation if needed\n"+
			"- Provide platform-specific commands when relevant (%s vs Linux vs Windows)\n"+
			"- Focus on common Unix/Linux CLI tools\n"+
			"- If the query includes piped context, use it to tailor the answer\n\n"+
			"Example format:\n"+
			"tar -czf archive.tar.gz directory/\n"+
			"(Creates a compressed tarball of the directory)",
		platform, platform,
	)
}

// sanitizeTerminalText removes characters a terminal would interpret instead
// of display: C0 controls other than tab and newline (including ESC and
// carriage return), DEL, C1 controls, and Unicode bidirectional controls.
// Model output can contain these (via prompt injection or a hostile
// endpoint) to hide part of a command from the user, rewrite the screen, or
// set the clipboard through OSC 52.
func sanitizeTerminalText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f: // C0 controls (incl. ESC, CR) and DEL
			return -1
		case r >= 0x80 && r <= 0x9f: // C1 controls (incl. 8-bit CSI/OSC)
			return -1
		case r == 0x061c, r == 0x200e, r == 0x200f, // bidi marks
			r >= 0x202a && r <= 0x202e, // bidi embeddings/overrides
			r >= 0x2066 && r <= 0x2069: // bidi isolates
			return -1
		}
		return r
	}, s)
}

// validateCommandForExecution rejects commands that should never be passed
// to the shell: empty, multi-line, or containing terminal control characters
// (which could make the confirmed text differ from what actually runs).
func validateCommandForExecution(command string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New("empty command")
	}
	if strings.ContainsAny(command, "\n\r") {
		return errors.New("command spans multiple lines")
	}
	if sanitizeTerminalText(command) != command {
		return errors.New("command contains terminal control characters")
	}
	return nil
}

// cleanLine applies the markdown cleanup rules to one line. keep is false
// for lines that should be dropped entirely (code fences).
func cleanLine(line string) (cleaned string, keep bool) {
	trimmed := strings.TrimSpace(line)
	// Drop lines that are only a code fence (``` or ```bash etc.)
	if strings.HasPrefix(trimmed, "```") {
		return "", false
	}
	// Strip inline backtick wrapping from a whole line (e.g. `command`)
	if strings.HasPrefix(trimmed, "`") && strings.HasSuffix(trimmed, "`") && len(trimmed) > 2 {
		return trimmed[1 : len(trimmed)-1], true
	}
	return line, true
}

// stripMarkdown removes markdown code fences and inline backticks from text.
// The AI occasionally returns backtick-fenced blocks despite being told not to.
func stripMarkdown(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if cleaned, keep := cleanLine(line); keep {
			out = append(out, cleaned)
		}
	}
	return strings.Join(out, "\n")
}

// parseResponse extracts the command and explanation from the model's response,
// guessing the response kind from its content. Prefer parseResponseForMode
// when the requested mode is known.
// The expected format is:
//   - First non-empty line: the actual command
//   - Remaining lines: explanation/context
//
// Examples-mode responses (one or more "# title" blocks) are flagged with
// Kind=ResponseExamples and Command/Explanation are intentionally left empty
// so downstream features (copy, execute, safety warnings) don't act on a title
// line. Renderers must use FullText for examples output.
func parseResponse(text string) *Response {
	clean := stripMarkdown(sanitizeTerminalText(text))
	return buildResponse(clean, looksLikeExamples(clean))
}

// parseResponseForMode parses a response for a known mode. Unlike
// parseResponse, a "# comment" line in a single-answer response does not
// switch it to examples mode (which would silently disable -c and -x).
func parseResponseForMode(text string, examples bool) *Response {
	return buildResponse(stripMarkdown(sanitizeTerminalText(text)), examples)
}

func buildResponse(clean string, examples bool) *Response {
	response := &Response{
		Kind:     ResponseSingle,
		FullText: clean,
	}

	if examples {
		response.Kind = ResponseExamples
		return response
	}

	// Filter out empty lines first to simplify parsing
	var nonEmptyLines []string
	for _, line := range strings.Split(clean, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			nonEmptyLines = append(nonEmptyLines, trimmed)
		}
	}

	if len(nonEmptyLines) > 0 {
		response.Command = nonEmptyLines[0]
	}
	if len(nonEmptyLines) > 1 {
		response.Explanation = strings.Join(nonEmptyLines[1:], "\n")
	}
	return response
}

func looksLikeExamples(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "# ") {
			return true
		}
	}
	return false
}

// lineKind classifies one rendered output line.
type lineKind int

const (
	lineBlank lineKind = iota
	lineTitle
	lineCommand
	lineExplanation
)

// lineRenderer classifies response text line by line and hands each line to
// emit. It works on complete responses and on streamed text alike, so the
// streamed output matches what displayResponse would print.
//
// Single mode: the first non-empty line is the command, the rest are
// explanation, blank lines are dropped. Examples mode: "# " lines are titles,
// the first other line after a title or blank line is a command, and runs of
// blank lines collapse into one separator.
type lineRenderer struct {
	examples     bool
	sawCmd       bool
	started      bool
	pendingBlank bool
	emit         func(kind lineKind, text string)
}

// Line processes one raw line (without its trailing newline).
func (r *lineRenderer) Line(raw string) {
	cleaned, keep := cleanLine(sanitizeTerminalText(raw))
	if !keep {
		return
	}
	trimmed := strings.TrimSpace(cleaned)

	if trimmed == "" {
		if r.examples {
			r.sawCmd = false
			r.pendingBlank = r.started
		}
		return
	}

	if r.pendingBlank {
		r.emit(lineBlank, "")
		r.pendingBlank = false
	}
	r.started = true

	switch {
	case r.examples && strings.HasPrefix(trimmed, "# "):
		r.sawCmd = false
		r.emit(lineTitle, trimmed)
	case !r.sawCmd:
		r.sawCmd = true
		r.emit(lineCommand, trimmed)
	default:
		r.emit(lineExplanation, trimmed)
	}
}

// Render processes a complete block of text.
func (r *lineRenderer) Render(text string) {
	for _, line := range strings.Split(text, "\n") {
		r.Line(line)
	}
}

// newConsoleRenderer returns a lineRenderer that prints colored lines to stdout.
func newConsoleRenderer(examples bool) *lineRenderer {
	return newColorRenderer(examples,
		color.New(color.FgCyan, color.Bold),
		color.New(color.FgGreen, color.Bold),
		color.New(color.FgHiWhite))
}

func newColorRenderer(examples bool, titleColor, cmdColor, explColor *color.Color) *lineRenderer {
	return &lineRenderer{
		examples: examples,
		emit: func(kind lineKind, text string) {
			switch kind {
			case lineBlank:
				fmt.Println()
			case lineTitle:
				titleColor.Println(text)
			case lineCommand:
				cmdColor.Println(text)
			default:
				explColor.Println(text)
			}
		},
	}
}

// streamPrinter buffers streamed chunks and passes each complete line to a
// lineRenderer. Lines are sanitized as a whole, so an escape sequence split
// across chunks is still removed.
type streamPrinter struct {
	buf      strings.Builder
	renderer *lineRenderer
}

func newStreamPrinter(r *lineRenderer) *streamPrinter {
	return &streamPrinter{renderer: r}
}

// Write accepts a chunk of streamed text.
func (s *streamPrinter) Write(chunk string) {
	s.buf.WriteString(chunk)
	pending := s.buf.String()
	i := strings.LastIndexByte(pending, '\n')
	if i < 0 {
		return
	}
	for _, line := range strings.Split(pending[:i], "\n") {
		s.renderer.Line(line)
	}
	s.buf.Reset()
	s.buf.WriteString(pending[i+1:])
}

// Flush renders any final line that did not end in a newline.
func (s *streamPrinter) Flush() {
	if s.buf.Len() > 0 {
		s.renderer.Line(s.buf.String())
		s.buf.Reset()
	}
}

func displayResponse(response *Response) {
	green := color.New(color.FgGreen, color.Bold)
	white := color.New(color.FgHiWhite)
	cyan := color.New(color.FgCyan, color.Bold)

	// Examples-mode renders as blocks of "# title / command / explanation",
	// separated by blank lines. Command/Explanation are empty for this Kind
	// so we render directly from FullText.
	if response.Kind == ResponseExamples {
		renderExamples(response.FullText, cyan, green, white)
		return
	}

	if response.Command != "" {
		green.Println(response.Command)
		if response.Explanation != "" {
			white.Println(response.Explanation)
		}
	} else {
		fmt.Println(response.FullText)
	}
}

// renderExamplesLipgloss returns a styled string version of examples output
// for rendering inside the lipgloss/bubbletea TUI viewport.
func renderExamplesLipgloss(text string, title, cmd, expl lipgloss.Style) string {
	var out []string
	r := &lineRenderer{
		examples: true,
		emit: func(kind lineKind, line string) {
			switch kind {
			case lineBlank:
				out = append(out, "")
			case lineTitle:
				out = append(out, title.Render(line))
			case lineCommand:
				out = append(out, cmd.Render(line))
			default:
				out = append(out, expl.Render(line))
			}
		},
	}
	r.Render(text)
	return strings.Join(out, "\n")
}

// renderExamples prints examples-mode output preserving blank-line separators
// between blocks. Within each block: "# title" → cyan, first non-title line →
// green (the command), remaining lines → white (the explanation).
func renderExamples(text string, titleColor, cmdColor, explColor *color.Color) {
	newColorRenderer(true, titleColor, cmdColor, explColor).Render(text)
}

// clipboardHint explains how to fix clipboard support on the current platform.
func clipboardHint() string {
	if runtime.GOOS == "linux" {
		return " (install xclip, xsel, or wl-clipboard)"
	}
	return ""
}

// handleResponse processes a response with all requested options.
// This consolidates post-processing logic: display, safety checks, history logging,
// clipboard copying, and execution.
func handleResponse(config Config, query string, response *Response, opts ResponseOptions) {
	// Display the response
	if !opts.AlreadyDisplayed {
		displayResponse(response)
	}

	// Check for dangerous commands
	if isDangerous(response.Command) {
		color.Yellow("\n⚠️  WARNING: This command may be dangerous!")
		color.Yellow("Please review carefully before executing.")
	}

	// Save to history
	saveToHistory(config, query, response.FullText)

	// Copy to clipboard if requested
	if opts.CopyToClipboard {
		if response.Command == "" {
			color.Yellow("\nNothing copied: -c needs a single command (not -e examples output).")
		} else if err := clipboard.WriteAll(response.Command); err != nil {
			color.Red("\nCould not copy to clipboard: %v%s", err, clipboardHint())
		} else {
			color.Cyan("\n📋 Command copied to clipboard!")
		}
	}

	// Execute if requested
	if opts.Execute {
		if response.Command == "" {
			color.Yellow("\nNothing to execute: -x needs a single command (not -e examples output).")
		} else {
			executeCommand(response.Command)
		}
	}
}

// isDangerous checks if a command matches any dangerous patterns.
// Uses pre-compiled regex patterns for efficiency.
func isDangerous(command string) bool {
	for _, pattern := range dangerousPatterns {
		if pattern.MatchString(command) {
			return true
		}
	}
	return false
}

// rotateHistory renames path to path+".1" (replacing any older rotation)
// once it reaches limit bytes.
func rotateHistory(path string, limit int64) error {
	info, err := os.Stat(path)
	if err != nil || info.Size() < limit {
		return nil
	}
	return os.Rename(path, path+".1")
}

// saveToHistory appends a query and response to the history file.
// Logs warnings in verbose mode if saving fails.
func saveToHistory(config Config, query, response string) {
	if config.DisableHistory {
		return
	}

	if err := rotateHistory(config.HistoryFile, maxHistoryBytes); err != nil && config.Verbose {
		color.Yellow("Warning: Could not rotate history file: %v", err)
	}

	f, err := os.OpenFile(config.HistoryFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		if config.Verbose {
			color.Yellow("Warning: Could not open history file: %v", err)
		}
		return
	}
	defer f.Close()

	// Queries can contain sensitive context; tighten files created
	// world-readable by older versions (OpenFile only sets the mode on create)
	if err := f.Chmod(0600); err != nil && config.Verbose {
		color.Yellow("Warning: Could not set history file permissions: %v", err)
	}

	timestamp := time.Now().Format("2006-01-02 15:04:05")
	entry := fmt.Sprintf("[%s] %s\n%s\n---\n", timestamp, query, response)
	if _, err := f.WriteString(entry); err != nil {
		if config.Verbose {
			color.Yellow("Warning: Could not write to history file: %v", err)
		}
		return
	}

	if config.Verbose {
		color.Cyan("Saved to history: %s", config.HistoryFile)
	}
}

// openTerminal opens the controlling terminal directly, so confirmation
// prompts cannot be answered by piped stdin.
func openTerminal() (*os.File, error) {
	if runtime.GOOS == "windows" {
		return os.OpenFile("CONIN$", os.O_RDWR, 0)
	}
	return os.OpenFile("/dev/tty", os.O_RDWR, 0)
}

// confirmExecution reads one answer line and reports whether it is "y" or "yes".
func confirmExecution(r io.Reader) bool {
	answer := strings.ToLower(readLine(bufio.NewReader(r)))
	return answer == "y" || answer == "yes"
}

// secretEnvVars are removed from the environment of commands run with -x.
// The command came from an AI model, so it must not see the API keys
// howtfdoi itself uses, even after the user approves it.
var secretEnvVars = []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"}

// commandEnv returns environ without secretEnvVars. Names are compared
// case-insensitively because Windows environment names are.
func commandEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		secret := false
		for _, s := range secretEnvVars {
			if strings.EqualFold(name, s) {
				secret = true
				break
			}
		}
		if !secret {
			out = append(out, kv)
		}
	}
	return out
}

// newShellCommand builds the sh -c command used by -x in both modes, with
// API keys removed from its environment.
func newShellCommand(command string) *exec.Cmd {
	cmd := exec.Command("sh", "-c", command) // #nosec G204 -- user-confirmed command is the purpose of -x
	cmd.Env = commandEnv(os.Environ())
	return cmd
}

func executeCommand(command string) {
	if err := validateCommandForExecution(command); err != nil {
		color.Red("\nRefusing to execute: %v", err)
		return
	}

	// Read the confirmation from the terminal itself, never from stdin,
	// so `echo y | howtfdoi -x ...` or a script cannot approve a command
	tty, err := openTerminal()
	if err != nil {
		color.Red("\nRefusing to execute: -x needs an interactive terminal to confirm (%v)", err)
		return
	}
	defer tty.Close()

	color.Cyan("\n⚡ Executing: %s\n", command)
	fmt.Print("Continue? [y/N]: ")
	if !confirmExecution(tty) {
		color.Yellow("Cancelled.")
		return
	}

	// Execute the command
	cmd := newShellCommand(command)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if isPipedInput(os.Stdin) {
		// stdin was consumed as query context; give the command the terminal
		cmd.Stdin = tty
	}

	if err := cmd.Run(); err != nil {
		color.Red("Error executing command: %v", err)
	}
}

// parseInteractiveLine extracts query and flags from an interactive line.
// Supports inline flags: -c (copy), -x (execute), -e (examples)
func parseInteractiveLine(line string) (query string, opts ResponseOptions, showExamples bool) {
	parts := strings.Fields(line)
	var queryParts []string

	for _, part := range parts {
		switch part {
		case "-c":
			opts.CopyToClipboard = true
		case "-x":
			opts.Execute = true
		case "-e":
			showExamples = true
		default:
			queryParts = append(queryParts, part)
		}
	}

	query = strings.Join(queryParts, " ")
	return
}

// --- Bubbletea TUI for interactive mode ---

// tuiState represents what the TUI is currently doing
type tuiState int

const (
	tuiStateInput   tuiState = iota // waiting for user input
	tuiStateLoading                 // querying the AI
	tuiStateConfirm                 // waiting for y/N before running a command
)

// queryResultMsg carries the result of an async AI query back to the TUI
type queryResultMsg struct {
	response *Response
	query    string
	opts     ResponseOptions
	err      error
}

// execDoneMsg reports that a command run from the TUI has finished.
type execDoneMsg struct {
	command string
	err     error
}

// pausingExec runs a shell command for tea.Exec and waits for Enter
// afterwards, so the command's output stays readable before the TUI
// returns to the alternate screen.
type pausingExec struct {
	cmd    *exec.Cmd
	stdin  io.Reader
	stdout io.Writer
}

func newPausingExec(command string) *pausingExec {
	return &pausingExec{cmd: newShellCommand(command)}
}

func (p *pausingExec) SetStdin(r io.Reader)  { p.stdin = r; p.cmd.Stdin = r }
func (p *pausingExec) SetStdout(w io.Writer) { p.stdout = w; p.cmd.Stdout = w }
func (p *pausingExec) SetStderr(w io.Writer) { p.cmd.Stderr = w }

func (p *pausingExec) Run() error {
	if p.stdin == nil {
		p.SetStdin(os.Stdin)
	}
	if p.stdout == nil {
		p.SetStdout(os.Stdout)
	}
	if p.cmd.Stderr == nil {
		p.SetStderr(os.Stderr)
	}
	err := p.cmd.Run()
	fmt.Fprint(p.stdout, "\n[Press Enter to return to howtfdoi]")
	readLine(bufio.NewReader(p.stdin))
	return err
}

// tuiModel is the Bubbletea application model
type tuiModel struct {
	config         Config
	state          tuiState
	textarea       textarea.Model
	viewport       viewport.Model
	spinner        spinner.Model
	history        []string // rendered response history
	width          int
	height         int
	lastQuery      string
	lastOpts       ResponseOptions
	lastResponse   *Response
	pendingCommand string // command awaiting y/N confirmation
	err            error

	// styles
	stylePrompt   lipgloss.Style
	styleResponse lipgloss.Style
	styleCommand  lipgloss.Style
	styleTitle    lipgloss.Style
	styleHint     lipgloss.Style
	styleError    lipgloss.Style
	styleWarn     lipgloss.Style
	styleBorder   lipgloss.Style
}

func newTUIModel(config Config) tuiModel {
	ta := textarea.New()
	ta.Placeholder = "Ask a CLI question... (Enter to send, Ctrl+D or 'exit' to quit)"
	ta.Focus()
	ta.SetWidth(80)
	ta.SetHeight(3)
	ta.ShowLineNumbers = false
	ta.KeyMap.InsertNewline.SetEnabled(false) // Enter submits, not newlines

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))

	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	vp.SetContent("")

	return tuiModel{
		config:   config,
		state:    tuiStateInput,
		textarea: ta,
		viewport: vp,
		spinner:  sp,

		stylePrompt:   lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true),
		styleResponse: lipgloss.NewStyle().Foreground(lipgloss.Color("15")),
		styleCommand:  lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true),
		styleTitle:    lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
		styleHint:     lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
		styleError:    lipgloss.NewStyle().Foreground(lipgloss.Color("1")),
		styleWarn:     lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true),
		styleBorder:   lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("6")).Padding(0, 1),
	}
}

func (m tuiModel) Init() tea.Cmd {
	return textarea.Blink
}

// asyncQuery runs the AI query in a goroutine and returns a tea.Cmd
func asyncQuery(config Config, query string, opts ResponseOptions, showExamples bool) tea.Cmd {
	return func() tea.Msg {
		resp, err := runQuery(config, query, showExamples)
		return queryResultMsg{response: resp, query: query, opts: opts, err: err}
	}
}

// refreshViewport re-renders the history into the viewport and scrolls to the end.
func (m *tuiModel) refreshViewport() {
	m.viewport.SetContent(strings.Join(m.history, "\n\n"))
	m.viewport.GotoBottom()
}

// handleConfirmKey processes a key press while a command awaits confirmation.
// Only y/Y runs it; any other key cancels.
func (m tuiModel) handleConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	command := m.pendingCommand
	m.pendingCommand = ""
	m.state = tuiStateInput

	switch msg.String() {
	case "ctrl+c", "ctrl+d":
		return m, tea.Quit
	case "y", "Y", "shift+y":
		m.history = append(m.history, m.styleHint.Render("Running: ")+m.styleCommand.Render(command))
		m.refreshViewport()
		return m, tea.Exec(newPausingExec(command), func(err error) tea.Msg {
			return execDoneMsg{command: command, err: err}
		})
	default:
		m.history = append(m.history, m.styleHint.Render("Cancelled."))
		m.refreshViewport()
		return m, textarea.Blink
	}
}

func (m tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.state == tuiStateConfirm {
			return m.handleConfirmKey(msg)
		}
		switch msg.String() {
		case "ctrl+c", "ctrl+d":
			return m, tea.Quit
		case "enter":
			if m.state != tuiStateInput {
				break
			}
			line := strings.TrimSpace(m.textarea.Value())
			if line == "" {
				break
			}
			if line == "exit" || line == "quit" {
				return m, tea.Quit
			}

			query, opts, showExamples := parseInteractiveLine(line)
			if query == "" {
				m.textarea.Reset()
				break
			}

			m.lastQuery = query
			m.lastOpts = opts
			m.lastResponse = nil
			m.state = tuiStateLoading
			m.textarea.Reset()
			cmds = append(cmds, asyncQuery(m.config, query, opts, showExamples), m.spinner.Tick)
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(max(msg.Width-4, 10))
		m.viewport.SetWidth(max(msg.Width-4, 10))
		m.viewport.SetHeight(max(msg.Height-10, 3))
		m.viewport.SetContent(strings.Join(m.history, "\n\n"))

	case queryResultMsg:
		m.state = tuiStateInput
		prompt := m.stylePrompt.Render("howtfdoi> ") + m.styleHint.Render(msg.query)
		if msg.err != nil {
			m.err = msg.err
			m.lastResponse = nil // never execute a stale command from an earlier query
			m.history = append(m.history, prompt, m.styleError.Render("Error: "+msg.err.Error()))
		} else {
			// Store the response the user is shown so the execute path runs
			// exactly this command (never a re-queried variant)
			m.lastResponse = msg.response

			// Save to history file
			saveToHistory(m.config, msg.query, msg.response.FullText)

			// Build rendered entry
			parts := []string{prompt}
			switch {
			case msg.response.Kind == ResponseExamples:
				parts = append(parts, renderExamplesLipgloss(msg.response.FullText, m.styleTitle, m.styleCommand, m.styleResponse))
			case msg.response.Command != "":
				parts = append(parts, m.styleCommand.Render(msg.response.Command))
				if msg.response.Explanation != "" {
					parts = append(parts, m.styleResponse.Render(msg.response.Explanation))
				}
				if isDangerous(msg.response.Command) {
					parts = append(parts, m.styleError.Render("WARNING: This command may be dangerous!"))
				}
			default:
				parts = append(parts, m.styleResponse.Render(msg.response.FullText))
			}

			// Copy to clipboard if requested
			if msg.opts.CopyToClipboard {
				if msg.response.Command == "" {
					parts = append(parts, m.styleHint.Render("Nothing copied: -c needs a single command (not -e examples)."))
				} else if err := clipboard.WriteAll(msg.response.Command); err != nil {
					parts = append(parts, m.styleError.Render("Could not copy to clipboard: "+err.Error()+clipboardHint()))
				} else {
					parts = append(parts, m.styleHint.Render("Copied to clipboard."))
				}
			}

			// Execute: ask for confirmation inside the TUI, then run with tea.Exec
			if msg.opts.Execute {
				switch err := validateCommandForExecution(msg.response.Command); {
				case msg.response.Command == "":
					parts = append(parts, m.styleHint.Render("Nothing to execute: -x needs a single command (not -e examples)."))
				case err != nil:
					parts = append(parts, m.styleError.Render("Refusing to execute: "+err.Error()))
				default:
					m.pendingCommand = msg.response.Command
					m.state = tuiStateConfirm
					parts = append(parts, m.styleWarn.Render("Run this command? [y/N]"))
				}
			}
			m.history = append(m.history, strings.Join(parts, "\n"))
		}

		m.refreshViewport()
		if m.state == tuiStateInput {
			cmds = append(cmds, textarea.Blink)
		}

	case execDoneMsg:
		if msg.err != nil {
			m.history = append(m.history, m.styleError.Render("Command failed: "+msg.err.Error()))
		} else {
			m.history = append(m.history, m.styleHint.Render("Command finished."))
		}
		m.refreshViewport()
		cmds = append(cmds, textarea.Blink)

	case spinner.TickMsg:
		if m.state == tuiStateLoading {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			cmds = append(cmds, cmd)
		}
	}

	// Update child components
	var taCmd, vpCmd tea.Cmd
	if m.state == tuiStateInput {
		m.textarea, taCmd = m.textarea.Update(msg)
		cmds = append(cmds, taCmd)
	}
	m.viewport, vpCmd = m.viewport.Update(msg)
	cmds = append(cmds, vpCmd)

	return m, tea.Batch(cmds...)
}

func (m tuiModel) View() tea.View {
	if m.width == 0 {
		return tea.NewView("Loading...")
	}

	hint := m.styleHint.Render("Flags: -c copy  -x execute  -e examples  |  Ctrl+D or 'exit' to quit")

	var statusLine string
	switch m.state {
	case tuiStateLoading:
		statusLine = m.spinner.View() + " " + m.styleHint.Render("Asking AI...")
	case tuiStateConfirm:
		statusLine = m.styleWarn.Render("Run ") + m.styleCommand.Render(m.pendingCommand) + m.styleWarn.Render(" ? [y/N]")
	default:
		statusLine = m.stylePrompt.Render("howtfdoi")
	}

	vpView := m.styleBorder.Width(m.width - 4).Render(m.viewport.View())
	taView := m.styleBorder.Width(m.width - 4).Render(m.textarea.View())

	content := lipgloss.JoinVertical(lipgloss.Left,
		vpView,
		"",
		statusLine,
		taView,
		hint,
	)
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

func runInteractiveMode(config Config) {
	m := newTUIModel(config)
	p := tea.NewProgram(m)

	if _, err := p.Run(); err != nil {
		color.Red("Error running interactive mode: %v", err)
		os.Exit(1)
	}

	fmt.Println("Goodbye!")
}
