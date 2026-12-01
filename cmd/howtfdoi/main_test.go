package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/response"
)

// Test history file operations
func TestHistoryLogging(t *testing.T) {
	tempDir := t.TempDir()
	historyFile := filepath.Join(tempDir, "history.log")

	cfg := config.Config{
		HistoryFile: historyFile,
	}

	// Create a response to test with
	resp := &response.Response{
		Command:     "test command",
		Explanation: "test explanation",
		FullText:    "test command\ntest explanation",
	}

	// Test handleResponse writes to history
	opts := response.Options{
		CopyToClipboard: false,
		Execute:         false,
	}

	// Capture stdout to avoid test output
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	handleResponse(cfg, "test query", resp, opts)

	w.Close()
	os.Stdout = oldStdout
	io.Copy(io.Discard, r)

	// Read back and verify
	content, err := os.ReadFile(historyFile)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if !strings.Contains(string(content), "test query") {
		t.Errorf("History file doesn't contain query")
	}
	if !strings.Contains(string(content), "test command") {
		t.Errorf("History file doesn't contain command")
	}
	if !strings.Contains(string(content), "---") {
		t.Errorf("History file doesn't contain separator")
	}
}

// Test handleResponse function
func TestHandleResponse(t *testing.T) {
	// Create temp directory for history
	tempDir := t.TempDir()
	historyFile := filepath.Join(tempDir, "history.log")

	cfg := config.Config{
		HistoryFile: historyFile,
		Verbose:     false,
	}

	resp := &response.Response{
		Command:     "echo 'test'",
		Explanation: "Prints test",
		FullText:    "echo 'test'\nPrints test",
	}

	options := response.Options{
		CopyToClipboard: false,
		Execute:         false,
	}

	// Just test that it doesn't panic and writes to history
	handleResponse(cfg, "test query", resp, options)

	// Check that history was written
	content, err := os.ReadFile(historyFile)
	if err != nil {
		t.Fatalf("Failed to read history file: %v", err)
	}

	if !strings.Contains(string(content), "test query") {
		t.Errorf("History doesn't contain query")
	}
	if !strings.Contains(string(content), "echo 'test'") {
		t.Errorf("History doesn't contain command")
	}
}
