package safety

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var (
	// Dangerous command patterns (compiled once at startup).
	// Best-effort warning, not a security boundary — the confirmation
	// prompt in executeCommand is the real gate.
	dangerousPatterns = []*regexp.Regexp{
		// rm with combined recursive+force flags (either order, extra flags
		// allowed) targeting root, a wildcard, or the bare home directory
		regexp.MustCompile(`rm\s+-(rf|fr)\w*\s+(/|\*|~(\s|$))`),
		// rm with a recursive flag in any form (-r -f, -Rf, --recursive) aimed at
		// root, root glob, a bare wildcard, or the home directory (~, ~/, $HOME)
		regexp.MustCompile(`\brm\s+(?:-\S+\s+)*(?:-[a-zA-Z]*[rR][a-zA-Z]*|--recursive)(?:\s+-\S+)*\s+(?:/\*?|\*|~/?|\$HOME/?|\$\{HOME\}/?)(?:\s|$|[;&|])`),
		regexp.MustCompile(`dd\s+.*of=/dev/`),
		regexp.MustCompile(`mkfs\.`),
		regexp.MustCompile(`\b(shred|wipefs)\s`),
		// macOS disk erasure
		regexp.MustCompile(`diskutil\s+(eraseDisk|eraseVolume|zeroDisk|randomDisk|secureErase|partitionDisk)`),
		// Fork bomb, tolerant of whitespace variants
		regexp.MustCompile(`:\(\)\s*\{\s*:\s*\|\s*:\s*&\s*\}\s*;\s*:`),
		// Writing straight to a block device
		regexp.MustCompile(`>\s*/dev/(sd|hd|vd|xvd|nvme|mmcblk|disk|rdisk)`),
		regexp.MustCompile(`mv\s+.*\s+/dev/null`),
		// Deleting from the filesystem root or home with find
		regexp.MustCompile(`\bfind\s+(?:/|~|\$HOME)\s.*(?:-delete|-exec\s+rm)`),
		// Piping anything into a shell (curl | sh installers etc.)
		regexp.MustCompile(`\|\s*(sudo\s+)?(ba|z|fi|da|k)?sh(\s|$)`),
		// Piping a download into a bare interpreter reading stdin
		regexp.MustCompile(`\|\s*(sudo\s+)?(python[0-9.]*|perl|ruby|node)\s*(-\s*)?$`),
		// World-writable or re-owned root
		regexp.MustCompile(`chmod\s+(-\w+\s+)*777\s+/(\s|$)`),
		regexp.MustCompile(`chown\s+-R\s+\S+\s+/(\s|$)`),
		// Rewriting shared git history (--force-with-lease is not matched)
		regexp.MustCompile(`git\s+push\s+.*(--force|-f)(\s|$)`),
	}
)

// SanitizeTerminalText removes characters a terminal would interpret instead
// of display: C0 controls other than tab and newline (including ESC and
// carriage return), DEL, C1 controls, and Unicode bidirectional controls.
// Model output can contain these (via prompt injection or a hostile
// endpoint) to hide part of a command from the user, rewrite the screen, or
// set the clipboard through OSC 52.
func SanitizeTerminalText(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f: // C0 controls (incl. ESC, CR) and DEL
			return -1
		case r >= 0x80 && r <= 0x9f: // C1 controls (incl. 8-bit CSI/OSC)
			return -1
		case r == 0x061c, r == 0x200e, r == 0x200f, // bidi marks
			r >= 0x202a && r <= 0x202e, // bidi embeddings/overrides
			r >= 0x2066 && r <= 0x2069: // bidi isolates
			return -1
		}
		return r
	}, s)
}

// ValidateCommand rejects commands that should never be passed
// to the shell: empty, multi-line, or containing terminal control characters
// (which could make the confirmed text differ from what actually runs).
func ValidateCommand(command string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New("empty command")
	}
	if strings.ContainsAny(command, "\n\r") {
		return errors.New("command spans multiple lines")
	}
	if SanitizeTerminalText(command) != command {
		return errors.New("command contains terminal control characters")
	}
	return nil
}

// IsDangerous checks if a command matches any dangerous patterns.
// Uses pre-compiled regex patterns for efficiency.
func IsDangerous(command string) bool {
	for _, pattern := range dangerousPatterns {
		if pattern.MatchString(command) {
			return true
		}
	}
	return false
}

// secretEnvVars are removed from the environment of commands run with -x.
// The command came from an AI model, so it must not see the API keys
// howtfdoi itself uses, even after the user approves it.
var secretEnvVars = []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"}

// commandEnv returns environ without secretEnvVars. Names are compared
// case-insensitively because Windows environment names are.
func commandEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		secret := false
		for _, s := range secretEnvVars {
			if strings.EqualFold(name, s) {
				secret = true
				break
			}
		}
		if !secret {
			out = append(out, kv)
		}
	}
	return out
}

// NewShellCommand builds the sh -c command used by -x in both modes, with
// API keys removed from its environment.
func NewShellCommand(command string) *exec.Cmd {
	cmd := exec.Command("sh", "-c", command) // #nosec G204 -- user-confirmed command is the purpose of -x
	cmd.Env = commandEnv(os.Environ())
	return cmd
}
