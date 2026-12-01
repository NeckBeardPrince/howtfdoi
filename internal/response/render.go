package response

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/fatih/color"
	"github.com/neckbeardprince/howtfdoi/internal/safety"
)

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
	cleaned, keep := cleanLine(safety.SanitizeTerminalText(raw))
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

// NewConsoleRenderer returns a lineRenderer that prints colored lines to stdout.
func NewConsoleRenderer(examples bool) *lineRenderer {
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

// StreamPrinter buffers streamed chunks and passes each complete line to a
// lineRenderer. Lines are sanitized as a whole, so an escape sequence split
// across chunks is still removed.
type StreamPrinter struct {
	buf      strings.Builder
	renderer *lineRenderer
}

func NewStreamPrinter(r *lineRenderer) *StreamPrinter {
	return &StreamPrinter{renderer: r}
}

// Write accepts a chunk of streamed text.
func (s *StreamPrinter) Write(chunk string) {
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
func (s *StreamPrinter) Flush() {
	if s.buf.Len() > 0 {
		s.renderer.Line(s.buf.String())
		s.buf.Reset()
	}
}

func Display(response *Response) {
	green := color.New(color.FgGreen, color.Bold)
	white := color.New(color.FgHiWhite)
	cyan := color.New(color.FgCyan, color.Bold)

	// Examples-mode renders as blocks of "# title / command / explanation",
	// separated by blank lines. Command/Explanation are empty for this Kind
	// so we render directly from FullText.
	if response.Kind == Examples {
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

// RenderExamplesLipgloss returns a styled string version of examples output
// for rendering inside the lipgloss/bubbletea TUI viewport.
func RenderExamplesLipgloss(text string, title, cmd, expl lipgloss.Style) string {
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
