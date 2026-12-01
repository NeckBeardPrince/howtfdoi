package main

import (
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestCommandEnvRemovesAPIKeys(t *testing.T) {
	in := []string{
		"PATH=/usr/bin",
		"ANTHROPIC_API_KEY=sk-ant-secret",
		"OPENAI_API_KEY=sk-secret",
		"openai_api_key=sk-lowercase", // Windows names are case-insensitive
		"ANTHROPIC_API_KEY_HINT=kept", // only exact names are removed
		"HOME=/home/me",
	}
	want := []string{"PATH=/usr/bin", "ANTHROPIC_API_KEY_HINT=kept", "HOME=/home/me"}
	if got := commandEnv(in); !slices.Equal(got, want) {
		t.Errorf("commandEnv = %v, want %v", got, want)
	}
}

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
		"one-shot": newShellCommand(script),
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
