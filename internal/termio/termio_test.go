package termio

import (
	"bufio"
	"strings"
	"testing"
)

func TestConfirmExecution(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"y\n", true},
		{"Y\n", true},
		{"yes\n", true},
		{" YES \n", true},
		{"\n", false},
		{"", false},
		{"n\n", false},
		{"yep\n", false},
	}
	for _, tt := range tests {
		if got := Confirm(strings.NewReader(tt.in)); got != tt.want {
			t.Errorf("confirmExecution(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// Vuln 5: readSecret must fall back to plain line reading when stdin is not
// a terminal (the terminal path uses no-echo input, which can't run in tests).
func TestReadSecretFallbackNonTerminal(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("  sk-test-12345  \n"))
	got, err := ReadSecret(reader)
	if err != nil {
		t.Fatalf("readSecret() error = %v", err)
	}
	if got != "sk-test-12345" {
		t.Errorf("readSecret() = %q, want %q", got, "sk-test-12345")
	}
}

// readSecret must handle EOF without a trailing newline (e.g. piped input).
func TestReadSecretEOFWithoutNewline(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("sk-test-12345"))
	got, err := ReadSecret(reader)
	if err != nil {
		t.Fatalf("readSecret() error = %v", err)
	}
	if got != "sk-test-12345" {
		t.Errorf("readSecret() = %q, want %q", got, "sk-test-12345")
	}
}
