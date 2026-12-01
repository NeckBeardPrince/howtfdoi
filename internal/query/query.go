package query

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/provider"
	"github.com/neckbeardprince/howtfdoi/internal/response"
)

// runQueryWithProvider sends the query to p using the timeout from config.
// Extracted so tests can inject a mock provider without hitting a real API.
func runQueryWithProvider(cfg config.Config, p provider.Provider, query string, showExamples bool) (*response.Response, error) {
	return RunStreaming(context.Background(), cfg, p, query, showExamples, nil)
}

// RunStreaming sends the query to p, applying the timeout from config on
// top of parent. When onChunk is non-nil and p supports streaming, response
// text is passed to onChunk as it arrives.
func RunStreaming(parent context.Context, cfg config.Config, p provider.Provider, query string, showExamples bool, onChunk func(string)) (*response.Response, error) {
	systemPrompt := buildSystemPrompt(cfg.Platform, showExamples)
	userQuery := fmt.Sprintf("Platform: %s\nQuery: %s", cfg.Platform, query)

	ctx := parent
	var appliedTimeout time.Duration
	if cfg.RequestTimeout >= 0 {
		appliedTimeout = cfg.RequestTimeout
		if appliedTimeout == 0 {
			appliedTimeout = config.DefaultRequestTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(parent, appliedTimeout)
		defer cancel()
	}

	var fullResponse string
	var err error
	if sp, ok := p.(provider.StreamingProvider); ok && onChunk != nil {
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

	return response.ParseForMode(fullResponse, showExamples), nil
}

func Run(cfg config.Config, query string, showExamples bool) (*response.Response, error) {
	p, err := provider.New(cfg)
	if err != nil {
		return nil, err
	}
	return runQueryWithProvider(cfg, p, query, showExamples)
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
