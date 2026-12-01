package provider

import (
	"context"
	"fmt"

	"github.com/neckbeardprince/howtfdoi/internal/config"
)

// maxTokens caps the length of every answer.
const maxTokens = 1024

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

// New builds the Provider selected by config.
func New(cfg config.Config) (Provider, error) {
	switch cfg.Provider {
	case config.ProviderOpenAI:
		return NewOpenAI(cfg.APIKey, cfg.Model, cfg.ReasoningEffort), nil
	case config.ProviderAnthropic:
		return NewAnthropic(cfg.APIKey, cfg.Model), nil
	case config.ProviderLMStudio, config.ProviderOllama:
		return NewOpenAICompatible(cfg.BaseURL, cfg.Model), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s", cfg.Provider)
	}
}
