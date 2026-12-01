package config

import (
	"bufio"
	"fmt"

	"github.com/fatih/color"
	"github.com/neckbeardprince/howtfdoi/internal/termio"
)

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
	switch termio.ReadLine(reader) {
	case "2":
		fc.Provider = ProviderOpenAI
	case "3":
		fc.Provider = ProviderLMStudio
	case "4":
		fc.Provider = ProviderOllama
	default:
		fc.Provider = ProviderAnthropic
	}

	// Prompt for provider-specific configuration
	switch fc.Provider {
	case ProviderOpenAI:
		fmt.Println("\nGet your API key at: https://platform.openai.com/api-keys")
		fmt.Println("Tip: enter a 1Password reference (op://vault/item/field) to keep the key out of this file.")
		fmt.Print("Enter your OpenAI API key (input hidden): ")
		key, err := termio.ReadSecret(reader)
		if err != nil {
			return fc, fmt.Errorf("could not read API key: %w", err)
		}
		if key == "" {
			return fc, fmt.Errorf("no API key provided")
		}
		fc.OpenAIKey = key
	case ProviderLMStudio:
		fmt.Println("\nLM Studio runs locally — no API key needed.")
		fmt.Println("Make sure LM Studio is running with a model loaded.")
		fmt.Println("Download LM Studio at: https://lmstudio.ai/")
		fmt.Printf("\nEnter LM Studio server URL [%s]: ", DefaultLMStudioBaseURL)
		fc.LMStudioBaseURL = firstNonEmpty(termio.ReadLine(reader), DefaultLMStudioBaseURL)
		fmt.Printf("Enter model name [%s]: ", DefaultLMStudioModel)
		fc.LMStudioModel = firstNonEmpty(termio.ReadLine(reader), DefaultLMStudioModel)
	case ProviderOllama:
		fmt.Println("\nOllama runs locally — no API key needed.")
		fmt.Println("Make sure Ollama is running with a model pulled.")
		fmt.Println("Install Ollama at: https://ollama.ai/")
		fmt.Printf("\nEnter Ollama server URL [%s]: ", DefaultOllamaBaseURL)
		fc.OllamaBaseURL = firstNonEmpty(termio.ReadLine(reader), DefaultOllamaBaseURL)
		fmt.Printf("Enter model name [%s]: ", DefaultOllamaModel)
		fc.OllamaModel = firstNonEmpty(termio.ReadLine(reader), DefaultOllamaModel)
	default:
		fmt.Println("\nGet your API key at: https://console.anthropic.com/settings/keys")
		fmt.Println("Tip: enter a 1Password reference (op://vault/item/field) to keep the key out of this file.")
		fmt.Print("Enter your Anthropic API key (input hidden): ")
		key, err := termio.ReadSecret(reader)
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
	color.Green("Configuration saved to %s", FilePath())
	color.Yellow("⚠️  This file contains your API key. Do NOT commit it to git.")
	fmt.Println()

	return fc, nil
}
