package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/fatih/color"
	"github.com/mattn/go-isatty"
	openai "github.com/sashabaranov/go-openai"
	"go.yaml.in/yaml/v4"
)

const (
	// Default models (override with HOWTFDOI_ANTHROPIC_MODEL / HOWTFDOI_OPENAI_MODEL
	// or anthropic_model / openai_model in the config file)
	ClaudeModel = anthropic.ModelClaudeHaiku5_5
	GPTModel    = openai.GPT6Luna
	// Reasoning effort sent with the default OpenAI model. "none" skips
	// reasoning so answers come back fast. Override with
	// HOWTFDOI_OPENAI_REASONING_EFFORT or openai_reasoning_effort.
	DefaultOpenAIReasoningEffort = openai.ReasoningEffortNone

	// History file name
	historyFileName = "history.log"

	// Config file name
	configFileName = "howtfdoi.yaml"

	// Provider types
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
	providerChatGPT   = "chatgpt" // alias for openai
	ProviderLMStudio  = "lmstudio"
	ProviderOllama    = "ollama"
)

// ProviderRequiresAPIKey reports whether the given provider needs an API key.
// Local providers (LM Studio, Ollama) run against a local server and never do.
func ProviderRequiresAPIKey(name string) bool {
	return name != ProviderLMStudio && name != ProviderOllama
}

const (

	// LM Studio defaults
	DefaultLMStudioBaseURL = "http://localhost:1234/v1"
	DefaultLMStudioModel   = "local-model"

	// Ollama defaults
	DefaultOllamaBaseURL = "http://localhost:11434/v1"
	DefaultOllamaModel   = "llama3.2"

	// Default timeout for provider API calls (0 = use this default, <0 = no timeout)
	DefaultRequestTimeout = 60 * time.Second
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

// ResolveReasoningEffort picks the reasoning_effort to send to OpenAI. An
// explicit setting always wins. Otherwise the default model gets
// defaultOpenAIReasoningEffort, and any other model gets none at all, since
// non-reasoning models (e.g. gpt-4o-mini) reject the parameter.
func ResolveReasoningEffort(model, configured string) string {
	if configured != "" {
		return configured
	}
	if model == GPTModel {
		return DefaultOpenAIReasoningEffort
	}
	return ""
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
	baseURL = firstNonEmpty(os.Getenv("LMSTUDIO_BASE_URL"), fileConfig.LMStudioBaseURL, DefaultLMStudioBaseURL)
	model = firstNonEmpty(os.Getenv("LMSTUDIO_MODEL"), fileConfig.LMStudioModel, DefaultLMStudioModel)
	return
}

// resolveOllamaConfig resolves Ollama base URL and model from env vars, config file, then defaults.
func resolveOllamaConfig(fileConfig FileConfig) (baseURL, model string) {
	baseURL = firstNonEmpty(os.Getenv("OLLAMA_BASE_URL"), fileConfig.OllamaBaseURL, DefaultOllamaBaseURL)
	model = firstNonEmpty(os.Getenv("OLLAMA_MODEL"), fileConfig.OllamaModel, DefaultOllamaModel)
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
		color.Yellow("Warning: Invalid HOWTFDOI_REQUEST_TIMEOUT value %q, using default (%v)", envVal, DefaultRequestTimeout)
	} else if fileVal != "" {
		if d, err := time.ParseDuration(fileVal); err == nil {
			return d
		}
		color.Yellow("Warning: Invalid request_timeout value %q in config file, using default (%v)", fileVal, DefaultRequestTimeout)
	}
	return DefaultRequestTimeout
}

// normalizeProvider maps a provider name or alias to its canonical name.
// ok is false for unknown names.
func normalizeProvider(name string) (provider string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case ProviderAnthropic, "claude":
		return ProviderAnthropic, true
	case ProviderOpenAI, providerChatGPT:
		return ProviderOpenAI, true
	case ProviderLMStudio:
		return ProviderLMStudio, true
	case ProviderOllama:
		return ProviderOllama, true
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
		return ProviderAnthropic, false
	}
	if fc.Provider != "" {
		if p, ok := normalizeProvider(fc.Provider); ok {
			return p, p == ProviderAnthropic
		}
		color.Yellow("Warning: Unknown provider '%s' in config file, defaulting to Anthropic", fc.Provider)
	}
	return ProviderAnthropic, true
}

// applyProviderSettings fills in the API key, model, and base URL for
// cfg.Provider. Priority: env vars > config file > defaults.
func applyProviderSettings(cfg *Config, fc FileConfig) {
	cfg.APIKey, cfg.Model, cfg.BaseURL, cfg.ReasoningEffort = "", "", "", ""
	switch cfg.Provider {
	case ProviderAnthropic:
		cfg.APIKey = firstNonEmpty(os.Getenv("ANTHROPIC_API_KEY"), fc.AnthropicKey)
		cfg.Model = firstNonEmpty(os.Getenv("HOWTFDOI_ANTHROPIC_MODEL"), fc.AnthropicModel, ClaudeModel)
	case ProviderOpenAI:
		cfg.APIKey = firstNonEmpty(os.Getenv("OPENAI_API_KEY"), fc.OpenAIKey)
		cfg.Model = firstNonEmpty(os.Getenv("HOWTFDOI_OPENAI_MODEL"), fc.OpenAIModel, GPTModel)
		cfg.ReasoningEffort = ResolveReasoningEffort(cfg.Model,
			firstNonEmpty(os.Getenv("HOWTFDOI_OPENAI_REASONING_EFFORT"), fc.OpenAIReasoningEffort))
	case ProviderLMStudio:
		cfg.BaseURL, cfg.Model = resolveLMStudioConfig(fc)
	case ProviderOllama:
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

func Setup(verbose bool) Config {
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
		color.Cyan("Using config file: %s", FilePath())
	}

	// Load config file. A broken file is fatal: continuing would trigger
	// first-run setup, which would overwrite the user's existing settings.
	fileConfig, err := readConfigFile()
	if err != nil {
		color.Red("Error: %v", err)
		fmt.Fprintf(os.Stderr, "Fix or remove the file, then try again.\n")
		os.Exit(1)
	}
	if warning := configPermissionWarning(FilePath()); warning != "" {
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
	if cfg.Provider == ProviderAnthropic && cfg.APIKey == "" && autoDetect &&
		firstNonEmpty(os.Getenv("OPENAI_API_KEY"), fileConfig.OpenAIKey) != "" {
		cfg.Provider = ProviderOpenAI
		applyProviderSettings(&cfg, fileConfig)
	}

	// If still no API key (and not LM Studio/Ollama) and stdin is a terminal, run first-time setup
	if cfg.APIKey == "" && ProviderRequiresAPIKey(cfg.Provider) && isatty.IsTerminal(os.Stdin.Fd()) {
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

// FilePath returns the full path of the YAML config file.
func FilePath() string {
	return filepath.Join(getConfigDirectory(), configFileName)
}

// readConfigFile reads and parses the YAML config file. A missing file is
// not an error and yields a zero-value FileConfig.
func readConfigFile() (FileConfig, error) {
	configPath := FilePath()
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

	if err := writeConfigAtomic(FilePath(), []byte(configFileHeader+"\n"+string(data))); err != nil {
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
