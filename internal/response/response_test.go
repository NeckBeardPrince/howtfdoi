package response

import (
	"strings"
	"testing"

	"github.com/neckbeardprince/howtfdoi/internal/safety"
)

// A response that hides part of the command with terminal tricks must come
// out of parsing with the hidden text visible and no control characters.
func TestParseResponseRemovesControlCharacters(t *testing.T) {
	resp := ParseForMode("ls -la \x1b[8mrm -rf ~\x1b[0m\nLists files", false)
	if strings.ContainsRune(resp.Command, 0x1b) {
		t.Fatalf("Command still contains ESC: %q", resp.Command)
	}
	if !strings.Contains(resp.Command, "rm -rf ~") {
		t.Errorf("hidden text should remain visible, got %q", resp.Command)
	}
	if err := safety.ValidateCommand(resp.Command); err != nil {
		t.Errorf("sanitized command should be executable, got %v", err)
	}
}

// A shell comment in a normal answer must not flip the response into
// examples mode, which would silently disable -c and -x.
func TestParseResponseForModeIgnoresHashComments(t *testing.T) {
	resp := ParseForMode("find . -size +100M\n# finds files over 100MB", false)
	if resp.Kind != Single {
		t.Fatalf("Kind = %v, want ResponseSingle", resp.Kind)
	}
	if resp.Command != "find . -size +100M" {
		t.Errorf("Command = %q, want the find command", resp.Command)
	}
	if resp.Explanation != "# finds files over 100MB" {
		t.Errorf("Explanation = %q", resp.Explanation)
	}
}

func TestParseResponseForModeExamples(t *testing.T) {
	// Examples mode is decided by the flag, even when the model skips titles
	resp := ParseForMode("docker ps\nShows containers", true)
	if resp.Kind != Examples {
		t.Fatalf("Kind = %v, want ResponseExamples", resp.Kind)
	}
	if resp.Command != "" {
		t.Errorf("examples Command must be empty, got %q", resp.Command)
	}
}

// Streaming output must classify lines the same way as the full parse, even
// when chunks split lines and escape sequences.
func TestStreamPrinterClassifiesLines(t *testing.T) {
	type out struct {
		kind lineKind
		text string
	}
	var got []out
	r := &lineRenderer{emit: func(k lineKind, s string) { got = append(got, out{k, s}) }}
	sp := NewStreamPrinter(r)
	for _, chunk := range []string{"```bash\nls -", "la\x1b", "[2K\n\nLists", " files\n# not a title", "\n```"} {
		sp.Write(chunk)
	}
	sp.Flush()

	want := []out{
		{lineCommand, "ls -la[2K"},
		{lineExplanation, "Lists files"},
		{lineExplanation, "# not a title"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d lines %+v, want %+v", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestLineRendererExamplesBlocks(t *testing.T) {
	var kinds []lineKind
	r := &lineRenderer{examples: true, emit: func(k lineKind, _ string) { kinds = append(kinds, k) }}
	r.Render("\n# A\ncmd-a\nexpl\n\n\n# B\ncmd-b\n# C\ncmd-c\n")

	want := []lineKind{lineTitle, lineCommand, lineExplanation, lineBlank, lineTitle, lineCommand, lineTitle, lineCommand}
	if len(kinds) != len(want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("kind %d = %v, want %v", i, kinds[i], want[i])
		}
	}
}

// Test parseResponse function
func TestParseResponse(t *testing.T) {
	tests := []struct {
		name        string
		input       string
		wantCommand string
		wantExplain string
	}{
		{
			name:        "standard response",
			input:       "ls -la\nLists all files including hidden ones",
			wantCommand: "ls -la",
			wantExplain: "Lists all files including hidden ones",
		},
		{
			name:        "response with empty lines",
			input:       "grep -r 'pattern' .\n\nSearches recursively for pattern",
			wantCommand: "grep -r 'pattern' .",
			wantExplain: "Searches recursively for pattern",
		},
		{
			name:        "command only",
			input:       "cd /home/user",
			wantCommand: "cd /home/user",
			wantExplain: "",
		},
		{
			name:        "multiline explanation",
			input:       "find . -type f -name '*.go'\nFinds all Go files\nRecursively searches directories",
			wantCommand: "find . -type f -name '*.go'",
			wantExplain: "Finds all Go files\nRecursively searches directories",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseResponse(tt.input)
			if got.Kind != Single {
				t.Errorf("parseResponse() Kind = %v, want ResponseSingle", got.Kind)
			}
			if got.Command != tt.wantCommand {
				t.Errorf("parseResponse() command = %v, want %v", got.Command, tt.wantCommand)
			}
			if got.Explanation != tt.wantExplain {
				t.Errorf("parseResponse() explanation = %v, want %v", got.Explanation, tt.wantExplain)
			}
		})
	}
}

// Test parseResponse handles examples-mode output: one or more "# title" blocks.
// Command/Explanation must be empty so copy/execute/safety don't act on a title.
func TestParseResponseExamples(t *testing.T) {
	input := "# List running containers\n" +
		"docker ps\n" +
		"Shows running containers.\n\n" +
		"# List all containers\n" +
		"docker ps -a\n" +
		"Includes stopped containers."

	got := parseResponse(input)

	if got.Kind != Examples {
		t.Fatalf("parseResponse() Kind = %v, want ResponseExamples", got.Kind)
	}
	if got.Command != "" {
		t.Errorf("parseResponse() Command should be empty for examples, got %q", got.Command)
	}
	if got.Explanation != "" {
		t.Errorf("parseResponse() Explanation should be empty for examples, got %q", got.Explanation)
	}
	if !strings.Contains(got.FullText, "docker ps -a") {
		t.Errorf("parseResponse() FullText missing example content")
	}
}

// Test the parse-level invariant that examples-mode responses leave Command
// empty. Downstream consumers (handleResponse, TUI render path) all gate
// clipboard copy / execute / danger scanning on Command != "", so keeping it
// empty is what prevents those side effects from acting on a "# title" line.
//
// Covers the single "# title" block case, which looksLikeExamples() defines
// as sufficient to trigger examples-mode. The consumer-side gating is
// verified by code review rather than a stubbed integration test.
func TestParseResponseExamplesLeavesCommandEmpty(t *testing.T) {
	resp := parseResponse("# Title\ncmd\nExplanation")
	if resp.Kind != Examples {
		t.Fatalf("parseResponse() Kind = %v, want ResponseExamples for a single example block", resp.Kind)
	}
	if resp.Command != "" {
		t.Fatalf("parseResponse() examples response must have empty Command, got %q", resp.Command)
	}
}

// Benchmark response parsing
func BenchmarkParseResponse(b *testing.B) {
	response := "find . -type f -name '*.go' -exec grep -l 'pattern' {} \\;\nFinds all Go files containing 'pattern'\nThis searches recursively through directories"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		parseResponse(response)
	}
}

// Benchmark stripMarkdown function
func BenchmarkStripMarkdown(b *testing.B) {
	input := "```bash\nls -la\n```\nThis is a command with **bold** and `code`"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		stripMarkdown(input)
	}
}
