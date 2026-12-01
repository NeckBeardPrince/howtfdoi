package provider

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/neckbeardprince/howtfdoi/internal/config"
	openai "github.com/sashabaranov/go-openai"
)

// OpenAI implements Provider for OpenAI's API and any
// OpenAI-compatible server (LM Studio, Ollama).
type OpenAI struct {
	client          *openai.Client
	model           string
	reasoningEffort string // sent as reasoning_effort when non-empty
	// legacyMaxTokens sends max_tokens instead of max_completion_tokens.
	// OpenAI's reasoning models reject max_tokens, but local
	// OpenAI-compatible servers (LM Studio, Ollama) expect it.
	legacyMaxTokens bool
}

// NewOpenAI creates a new OpenAI provider. An empty model uses
// gptModel; an empty reasoningEffort is left out of the request.
func NewOpenAI(apiKey, model, reasoningEffort string) *OpenAI {
	if model == "" {
		model = config.GPTModel
	}
	return &OpenAI{
		client:          openai.NewClient(apiKey),
		model:           model,
		reasoningEffort: reasoningEffort,
	}
}

// NewOpenAICompatible creates a provider for a local OpenAI-compatible
// server such as LM Studio or Ollama. No API key is sent.
func NewOpenAICompatible(baseURL, model string) *OpenAI {
	cfg := openai.DefaultConfig("")
	cfg.BaseURL = baseURL
	return &OpenAI{
		client:          openai.NewClientWithConfig(cfg),
		model:           model,
		legacyMaxTokens: true,
	}
}

// buildRequest builds the streaming chat completion request for this provider.
func (p *OpenAI) buildRequest(systemPrompt, userQuery string) openai.ChatCompletionRequest {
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
func (p *OpenAI) Query(ctx context.Context, systemPrompt, userQuery string) (string, error) {
	return p.QueryStream(ctx, systemPrompt, userQuery, nil)
}

// QueryStream sends a query to OpenAI's API, passing each content delta to onChunk.
func (p *OpenAI) QueryStream(ctx context.Context, systemPrompt, userQuery string, onChunk func(string)) (string, error) {
	stream, err := p.client.CreateChatCompletionStream(ctx, p.buildRequest(systemPrompt, userQuery))
	if err != nil {
		return "", err
	}
	defer stream.Close()

	var fullResponse strings.Builder
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", err
		}

		if len(resp.Choices) > 0 {
			text := resp.Choices[0].Delta.Content
			fullResponse.WriteString(text)
			if onChunk != nil && text != "" {
				onChunk(text)
			}
		}
	}

	return fullResponse.String(), nil
}
