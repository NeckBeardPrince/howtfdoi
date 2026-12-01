package termio

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/mattn/go-isatty"
	"golang.org/x/term"
)

// ReadSecret reads a secret (API key) from stdin without echoing it to the
// terminal, keeping it out of scrollback and session recordings. Falls back
// to plain line reading when stdin is not a terminal (piped input, tests).
func ReadSecret(reader *bufio.Reader) (string, error) {
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		secret, err := term.ReadPassword(fd)
		fmt.Println() // ReadPassword swallows the user's newline
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(secret)), nil
	}

	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// ReadLine reads one trimmed line. EOF and read errors end the input, so the
// caller sees whatever was read (or "") and falls back to its default.
func ReadLine(reader *bufio.Reader) string {
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return ""
	}
	return strings.TrimSpace(line)
}

// IsPipedInput reports whether f is a pipe or regular file (e.g.
// `cmd | howtfdoi ...` or `howtfdoi ... < file`), as opposed to a terminal
// or a device such as /dev/null.
func IsPipedInput(f *os.File) bool {
	if isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd()) {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	mode := info.Mode()
	return mode&os.ModeNamedPipe != 0 || mode.IsRegular()
}

// ClipboardHint explains how to fix clipboard support on the current platform.
func ClipboardHint() string {
	if runtime.GOOS == "linux" {
		return " (install xclip, xsel, or wl-clipboard)"
	}
	return ""
}

// OpenTerminal opens the controlling terminal directly, so confirmation
// prompts cannot be answered by piped stdin.
func OpenTerminal() (*os.File, error) {
	if runtime.GOOS == "windows" {
		return os.OpenFile("CONIN$", os.O_RDWR, 0)
	}
	return os.OpenFile("/dev/tty", os.O_RDWR, 0)
}

// Confirm reads one answer line and reports whether it is "y" or "yes".
func Confirm(r io.Reader) bool {
	answer := strings.ToLower(ReadLine(bufio.NewReader(r)))
	return answer == "y" || answer == "yes"
}
