package config

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/mattn/go-isatty"
)

const (
	// onePasswordRefPrefix marks an API key value as a 1Password secret
	// reference (op://vault/item/[section/]field) instead of a literal key.
	onePasswordRefPrefix = "op://"
	// onePasswordTimeout bounds `op read`, leaving time for a Touch ID prompt.
	onePasswordTimeout = 2 * time.Minute
)

// opCommand is the 1Password CLI binary. A variable so tests can use a fake.
var opCommand = "op"

// isOnePasswordRef reports whether an API key value is a 1Password reference.
func isOnePasswordRef(s string) bool {
	return strings.HasPrefix(s, onePasswordRefPrefix)
}

// readOnePasswordSecret resolves a 1Password secret reference with
// `op read --no-newline <ref>`. The reference is passed as a single argument,
// never through a shell. op's own messages (sign-in prompts, errors) go to
// the terminal; stdin is only connected when it is a terminal, so op can
// never consume text piped into howtfdoi as context.
func readOnePasswordSecret(ref string) (string, error) {
	for _, r := range ref {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("1Password reference %q contains a control character", ref)
		}
	}
	path, err := exec.LookPath(opCommand)
	if err != nil {
		return "", fmt.Errorf("API key is a 1Password reference (%s), but the 1Password CLI (op) was not found. Install it with: brew install 1password-cli", ref)
	}

	ctx, cancel := context.WithTimeout(context.Background(), onePasswordTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "read", "--no-newline", ref) // #nosec G204 -- fixed binary, ref is one argv entry
	cmd.Stderr = os.Stderr
	if isatty.IsTerminal(os.Stdin.Fd()) {
		cmd.Stdin = os.Stdin
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("could not read %s with the 1Password CLI: %w", ref, err)
	}
	key := strings.TrimSpace(string(out))
	if key == "" {
		return "", fmt.Errorf("1Password returned an empty value for %s", ref)
	}
	return key, nil
}
