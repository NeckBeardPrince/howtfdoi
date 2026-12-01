package provider

import (
	"context"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/neckbeardprince/howtfdoi/internal/config"
)

// Anthropic implements Provider for Anthropic's Claude API
type Anthropic struct {
	client anthropic.Client
	model  anthropic.Model
}

// NewAnthropic creates a new Anthropic provider. An empty model uses claudeModel.
func NewAnthropic(apiKey, model string) *Anthropic {
	return &Anthropic{
		client: anthropic.NewClient(option.WithAPIKey(apiKey)),
		model:  model,
	}
}

// Query sends a query to Anthropic's API
func (p *Anthropic) Query(ctx context.Context, systemPrompt, userQuery string) (string, error) {
	return p.QueryStream(ctx, systemPrompt, userQuery, nil)
}

// QueryStream sends a query to Anthropic's API, passing each text delta to onChunk.
func (p *Anthropic) QueryStream(ctx context.Context, systemPrompt, userQuery string, onChunk func(string)) (string, error) {
	model := p.model
	if model == "" {
		model = config.ClaudeModel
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
