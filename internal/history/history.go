package history

import (
	"fmt"
	"os"
	"time"

	"github.com/fatih/color"
	"github.com/neckbeardprince/howtfdoi/internal/config"
)

// maxHistoryBytes is the size at which history.log is rotated to history.log.1.
const maxHistoryBytes = 1 << 20

// rotateHistory renames path to path+".1" (replacing any older rotation)
// once it reaches limit bytes.
func rotateHistory(path string, limit int64) error {
	info, err := os.Stat(path)
	if err != nil || info.Size() < limit {
		return nil
	}
	return os.Rename(path, path+".1")
}

// Save appends a query and response to the history file.
// Logs warnings in verbose mode if saving fails.
func Save(cfg config.Config, query, resp string) {
	if cfg.DisableHistory {
		return
	}

	if err := rotateHistory(cfg.HistoryFile, maxHistoryBytes); err != nil && cfg.Verbose {
		color.Yellow("Warning: Could not rotate history file: %v", err)
	}

	f, err := os.OpenFile(cfg.HistoryFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		if cfg.Verbose {
			color.Yellow("Warning: Could not open history file: %v", err)
		}
		return
	}
	defer f.Close()

	// Queries can contain sensitive context; tighten files created
	// world-readable by older versions (OpenFile only sets the mode on create)
	if err := f.Chmod(0600); err != nil && cfg.Verbose {
		color.Yellow("Warning: Could not set history file permissions: %v", err)
	}

	timestamp := time.Now().Format("2006-01-02 15:04:05")
	entry := fmt.Sprintf("[%s] %s\n%s\n---\n", timestamp, query, resp)
	if _, err := f.WriteString(entry); err != nil {
		if cfg.Verbose {
			color.Yellow("Warning: Could not write to history file: %v", err)
		}
		return
	}

	if cfg.Verbose {
		color.Cyan("Saved to history: %s", cfg.HistoryFile)
	}
}
