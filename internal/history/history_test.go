package history

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/neckbeardprince/howtfdoi/internal/config"
)

func TestRotateHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 20)), 0600); err != nil {
		t.Fatal(err)
	}

	if err := rotateHistory(path, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("file under the limit must not be rotated")
	}

	if err := rotateHistory(path, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("file over the limit should have been moved")
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Errorf("rotated file missing: %v", err)
	}
}

func TestSaveToHistoryDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.log")
	Save(config.Config{HistoryFile: path, DisableHistory: true}, "q", "r")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("history file must not be written when history is disabled")
	}
}

// Vuln 4: history file must be created 0600 (queries can contain sensitive
// context), matching the config file's treatment.
func TestSaveToHistoryFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions not honored on Windows")
	}
	historyFile := filepath.Join(t.TempDir(), "history.log")

	Save(config.Config{HistoryFile: historyFile}, "test query", "test response")

	info, err := os.Stat(historyFile)
	if err != nil {
		t.Fatalf("history file not created: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("history file permissions = %v, want 0600", info.Mode().Perm())
	}
}

// Vuln 4: legacy history files created world-readable by older versions must
// be tightened to 0600 on the next write.
func TestSaveToHistoryFixesLegacyPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions not honored on Windows")
	}
	historyFile := filepath.Join(t.TempDir(), "history.log")
	if err := os.WriteFile(historyFile, []byte("old entry\n---\n"), 0644); err != nil {
		t.Fatalf("could not create legacy history file: %v", err)
	}

	Save(config.Config{HistoryFile: historyFile}, "test query", "test response")

	info, err := os.Stat(historyFile)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Errorf("legacy history file permissions = %v, want 0600", info.Mode().Perm())
	}
}
