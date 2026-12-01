package response

import (
	"strings"

	"github.com/neckbeardprince/howtfdoi/internal/safety"
)

// Response holds the parsed response.
// Kind distinguishes a single-answer reply (one command + explanation) from
// an examples-mode reply (one or more "# title" blocks). Command/Explanation
// are only populated for single-answer responses; examples responses must be
// rendered from FullText.
type Response struct {
	Kind        Kind
	Command     string
	Explanation string
	FullText    string
}

// Kind classifies a parsed response.
type Kind int

const (
	Single   Kind = iota // single command + explanation
	Examples             // one or more "# title" example blocks
)

// Options holds options for processing responses
type Options struct {
	CopyToClipboard bool
	Execute         bool
	// AlreadyDisplayed is set when the response was streamed to the terminal
	// as it arrived, so handleResponse must not print it a second time.
	AlreadyDisplayed bool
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
	clean := stripMarkdown(safety.SanitizeTerminalText(text))
	return buildResponse(clean, looksLikeExamples(clean))
}

// ParseForMode parses a response for a known mode. Unlike
// parseResponse, a "# comment" line in a single-answer response does not
// switch it to examples mode (which would silently disable -c and -x).
func ParseForMode(text string, examples bool) *Response {
	return buildResponse(stripMarkdown(safety.SanitizeTerminalText(text)), examples)
}

func buildResponse(clean string, examples bool) *Response {
	response := &Response{
		Kind:     Single,
		FullText: clean,
	}

	if examples {
		response.Kind = Examples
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
