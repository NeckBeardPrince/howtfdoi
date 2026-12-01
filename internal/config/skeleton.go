package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/neckbeardprince/howtfdoi/internal/version"
	"go.yaml.in/yaml/v4"
)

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
			{"provider", ProviderAnthropic, []string{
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
			{"anthropic_model", fmt.Sprint(ClaudeModel), []string{
				"Env: HOWTFDOI_ANTHROPIC_MODEL",
			}},
		}},
		{"OpenAI (ChatGPT)", []configOption{
			{"openai_api_key", "sk-...", []string{
				"Get a key at https://platform.openai.com/api-keys. Env: OPENAI_API_KEY",
				"Or a 1Password secret reference, read with the op CLI on each run,",
				"for example op://Private/OpenAI/credential",
			}},
			{"openai_model", fmt.Sprint(GPTModel), []string{
				"Env: HOWTFDOI_OPENAI_MODEL",
			}},
			{"openai_reasoning_effort", fmt.Sprint(DefaultOpenAIReasoningEffort), []string{
				"Reasoning effort for OpenAI reasoning models: none, low, medium, high, xhigh, max.",
				fmt.Sprintf("Default: %s for %s, not sent for other models. Env: HOWTFDOI_OPENAI_REASONING_EFFORT",
					DefaultOpenAIReasoningEffort, GPTModel),
			}},
		}},
		{"LM Studio (local)", []configOption{
			{"lmstudio_base_url", DefaultLMStudioBaseURL, []string{"Env: LMSTUDIO_BASE_URL"}},
			{"lmstudio_model", DefaultLMStudioModel, []string{"Env: LMSTUDIO_MODEL"}},
		}},
		{"Ollama (local)", []configOption{
			{"ollama_base_url", DefaultOllamaBaseURL, []string{"Env: OLLAMA_BASE_URL"}},
			{"ollama_model", DefaultOllamaModel, []string{"Env: OLLAMA_MODEL"}},
		}},
		{"General", []configOption{
			{"request_timeout", fmt.Sprintf("%ds", int(DefaultRequestTimeout.Seconds())), []string{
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
	fmt.Fprintf(&b, "\n# --- Added by `howtfdoi config update` (version %s) ---\n", version.Version)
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

// IsSubcommand reports whether args (os.Args[1:]) is a config subcommand.
func IsSubcommand(args []string) bool {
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

// RunCommand runs `howtfdoi config <sub>` and returns the exit code.
func RunCommand(sub string, stdout, stderr io.Writer) int {
	path := FilePath()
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
