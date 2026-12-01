package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/version"
)

func printUsage() {
	w := os.Stderr
	fmt.Fprintf(w, "howtfdoi version %s\n", version.Version)
	fmt.Fprintf(w, "Download and documentation: %s\n\n", version.Repository)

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
	fmt.Fprintf(w, "  %s\n", config.FilePath())
	fmt.Fprintf(w, "  API keys and provider preference can be stored in this YAML file.\n")
	fmt.Fprintf(w, "  Environment variables take precedence over config file values.\n")
	fmt.Fprintf(w, "  An API key can be a 1Password reference (op://vault/item/field), read with the op CLI.\n")
	fmt.Fprintf(w, "  Run `howtfdoi config example` to see every option and its default.\n")

	fmt.Fprintf(w, "\nENVIRONMENT VARIABLES:\n")
	fmt.Fprintf(w, "  ANTHROPIC_API_KEY         Your Anthropic API key (get it at console.anthropic.com)\n")
	fmt.Fprintf(w, "  OPENAI_API_KEY            Your OpenAI API key (get it at platform.openai.com)\n")
	fmt.Fprintf(w, "  HOWTFDOI_AI_PROVIDER      Override provider choice: anthropic, claude, openai, chatgpt, lmstudio, or ollama\n")
	fmt.Fprintf(w, "                            (defaults to anthropic, or auto-detects from available keys)\n")
	fmt.Fprintf(w, "  HOWTFDOI_ANTHROPIC_MODEL  Anthropic model (default: %s)\n", config.ClaudeModel)
	fmt.Fprintf(w, "  HOWTFDOI_OPENAI_MODEL     OpenAI model (default: %s)\n", config.GPTModel)
	fmt.Fprintf(w, "  HOWTFDOI_OPENAI_REASONING_EFFORT  OpenAI reasoning effort, e.g. none, low, medium\n")
	fmt.Fprintf(w, "                            (default: %s for %s, not sent for other models)\n", config.DefaultOpenAIReasoningEffort, config.GPTModel)
	fmt.Fprintf(w, "  HOWTFDOI_REQUEST_TIMEOUT  Request timeout as a Go duration (e.g. 30s, 2m). Default: %v.\n", config.DefaultRequestTimeout)
	fmt.Fprintf(w, "                            Set to a negative value (e.g. -1s) to disable the timeout.\n")
	fmt.Fprintf(w, "  HOWTFDOI_NO_HISTORY       Set to 1 to stop saving queries to the history file\n")
	fmt.Fprintf(w, "  LMSTUDIO_BASE_URL         LM Studio server URL (default: %s)\n", config.DefaultLMStudioBaseURL)
	fmt.Fprintf(w, "  LMSTUDIO_MODEL            LM Studio model name (default: %s)\n", config.DefaultLMStudioModel)
	fmt.Fprintf(w, "  OLLAMA_BASE_URL           Ollama server URL (default: %s)\n", config.DefaultOllamaBaseURL)
	fmt.Fprintf(w, "  OLLAMA_MODEL              Ollama model name (default: %s)\n", config.DefaultOllamaModel)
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
