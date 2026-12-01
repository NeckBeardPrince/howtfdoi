package tui

import (
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/response"
	"github.com/neckbeardprince/howtfdoi/internal/safety"
)

// The real -x command must not see the keys, in one-shot and TUI mode.
func TestShellCommandsDoNotInheritAPIKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-secret")
	t.Setenv("OPENAI_API_KEY", "sk-secret")
	t.Setenv("HOWTFDOI_TEST_KEEP", "kept")

	script := `printf '%s|%s|%s' "${ANTHROPIC_API_KEY-unset}" "${OPENAI_API_KEY-unset}" "$HOWTFDOI_TEST_KEEP"`
	cmds := map[string]*exec.Cmd{
		"one-shot": safety.NewShellCommand(script),
		"tui":      newPausingExec(script).cmd,
	}
	for name, cmd := range cmds {
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := strings.TrimSpace(string(out)); got != "unset|unset|kept" {
			t.Errorf("%s: command saw %q, want unset|unset|kept", name, got)
		}
	}
}

func keyPress(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// -x in the TUI asks for confirmation inside the TUI; any key but y cancels.
func TestTUIExecuteConfirmCancel(t *testing.T) {
	m := newTUIModel(config.Config{HistoryFile: filepath.Join(t.TempDir(), "history.log")})
	resp := &response.Response{Command: "ls -la", FullText: "ls -la"}

	updated, _ := m.Update(queryResultMsg{resp: resp, q: "list files", opts: response.Options{Execute: true}})
	fm := updated.(tuiModel)
	if fm.state != tuiStateConfirm || fm.pendingCommand != "ls -la" {
		t.Fatalf("state = %v pending = %q, want confirm with ls -la", fm.state, fm.pendingCommand)
	}

	updated, cmd := fm.Update(keyPress('n'))
	fm = updated.(tuiModel)
	if fm.state != tuiStateInput || fm.pendingCommand != "" {
		t.Errorf("after n: state = %v pending = %q, want input and cleared", fm.state, fm.pendingCommand)
	}
	if cmd == nil {
		t.Error("expected a blink command after cancelling")
	}
}

func TestTUIExecuteConfirmYesRunsExec(t *testing.T) {
	m := newTUIModel(config.Config{HistoryFile: filepath.Join(t.TempDir(), "history.log")})
	resp := &response.Response{Command: "ls -la", FullText: "ls -la"}
	updated, _ := m.Update(queryResultMsg{resp: resp, q: "list files", opts: response.Options{Execute: true}})

	updated, cmd := updated.(tuiModel).Update(keyPress('y'))
	fm := updated.(tuiModel)
	if cmd == nil {
		t.Fatal("expected an exec command after y")
	}
	if fm.pendingCommand != "" || fm.state != tuiStateInput {
		t.Errorf("after y: state = %v pending = %q", fm.state, fm.pendingCommand)
	}
}

// Examples output has no single command, so -x must not enter confirmation.
func TestTUIExecuteExamplesDoesNotConfirm(t *testing.T) {
	m := newTUIModel(config.Config{HistoryFile: filepath.Join(t.TempDir(), "history.log")})
	resp := &response.Response{Kind: response.Examples, FullText: "# A\nls"}
	updated, _ := m.Update(queryResultMsg{resp: resp, q: "ls", opts: response.Options{Execute: true}})
	if fm := updated.(tuiModel); fm.state == tuiStateConfirm {
		t.Error("examples response must not prompt to execute")
	}
}

// Vuln 1: the TUI must store the response the user actually saw, so the
// post-TUI execute path runs that exact command instead of re-querying the
// AI (which could return something different from what was approved).
func TestTUIStoresResponseForExecute(t *testing.T) {
	cfg := config.Config{HistoryFile: filepath.Join(t.TempDir(), "history.log")}
	m := newTUIModel(cfg)

	resp := &response.Response{Command: "ls -la", FullText: "ls -la\nLists files"}
	updated, _ := m.Update(queryResultMsg{
		resp: resp,
		q:    "list files",
		opts: response.Options{Execute: true},
	})

	fm, ok := updated.(tuiModel)
	if !ok {
		t.Fatal("Update did not return a tuiModel")
	}
	if fm.lastResponse != resp {
		t.Errorf("lastResponse = %v, want the response the user saw (%v)", fm.lastResponse, resp)
	}
}

// Vuln 1: a failed query must clear any previously stored response so a
// stale command from an earlier query can never be executed on exit.
func TestTUIClearsStoredResponseOnError(t *testing.T) {
	cfg := config.Config{HistoryFile: filepath.Join(t.TempDir(), "history.log")}
	m := newTUIModel(cfg)

	// First a successful query stores a response...
	resp := &response.Response{Command: "ls -la", FullText: "ls -la"}
	updated, _ := m.Update(queryResultMsg{resp: resp, q: "list files"})
	fm := updated.(tuiModel)

	// ...then a failed query must clear it.
	updated, _ = fm.Update(queryResultMsg{q: "broken", err: errors.New("boom")})
	fm = updated.(tuiModel)

	if fm.lastResponse != nil {
		t.Errorf("lastResponse = %v after error, want nil", fm.lastResponse)
	}
}

// Test parseInteractiveLine function
func TestParseInteractiveLine(t *testing.T) {
	tests := []struct {
		name             string
		input            string
		wantQuery        string
		wantOptions      response.Options
		wantShowExamples bool
	}{
		{
			name:      "query only",
			input:     "how to list files",
			wantQuery: "how to list files",
			wantOptions: response.Options{
				CopyToClipboard: false,
				Execute:         false,
			},
			wantShowExamples: false,
		},
		{
			name:      "query with -c flag",
			input:     "list files -c",
			wantQuery: "list files",
			wantOptions: response.Options{
				CopyToClipboard: true,
				Execute:         false,
			},
			wantShowExamples: false,
		},
		{
			name:      "query with multiple flags",
			input:     "-e -c find large files -x",
			wantQuery: "find large files",
			wantOptions: response.Options{
				CopyToClipboard: true,
				Execute:         true,
			},
			wantShowExamples: true,
		},
		{
			name:      "flags mixed with query",
			input:     "how -c to -e list -x files",
			wantQuery: "how to list files",
			wantOptions: response.Options{
				CopyToClipboard: true,
				Execute:         true,
			},
			wantShowExamples: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotQuery, gotOptions, gotShowExamples := parseInteractiveLine(tt.input)
			if gotQuery != tt.wantQuery {
				t.Errorf("parseInteractiveLine() query = %v, want %v", gotQuery, tt.wantQuery)
			}
			if gotOptions != tt.wantOptions {
				t.Errorf("parseInteractiveLine() options = %v, want %v", gotOptions, tt.wantOptions)
			}
			if gotShowExamples != tt.wantShowExamples {
				t.Errorf("parseInteractiveLine() showExamples = %v, want %v", gotShowExamples, tt.wantShowExamples)
			}
		})
	}
}
