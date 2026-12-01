package main

import (
	"fmt"
	"os"

	"github.com/atotto/clipboard"
	"github.com/fatih/color"
	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/history"
	"github.com/neckbeardprince/howtfdoi/internal/response"
	"github.com/neckbeardprince/howtfdoi/internal/safety"
	"github.com/neckbeardprince/howtfdoi/internal/termio"
)

// handleResponse processes a response with all requested options.
// This consolidates post-processing logic: display, safety checks, history logging,
// clipboard copying, and execution.
func handleResponse(cfg config.Config, q string, resp *response.Response, opts response.Options) {
	// Display the response
	if !opts.AlreadyDisplayed {
		response.Display(resp)
	}

	// Check for dangerous commands
	if safety.IsDangerous(resp.Command) {
		color.Yellow("\n⚠️  WARNING: This command may be dangerous!")
		color.Yellow("Please review carefully before executing.")
	}

	// Save to history
	history.Save(cfg, q, resp.FullText)

	// Copy to clipboard if requested
	if opts.CopyToClipboard {
		if resp.Command == "" {
			color.Yellow("\nNothing copied: -c needs a single command (not -e examples output).")
		} else if err := clipboard.WriteAll(resp.Command); err != nil {
			color.Red("\nCould not copy to clipboard: %v%s", err, termio.ClipboardHint())
		} else {
			color.Cyan("\n📋 Command copied to clipboard!")
		}
	}

	// Execute if requested
	if opts.Execute {
		if resp.Command == "" {
			color.Yellow("\nNothing to execute: -x needs a single command (not -e examples output).")
		} else {
			executeCommand(resp.Command)
		}
	}
}

func executeCommand(command string) {
	if err := safety.ValidateCommand(command); err != nil {
		color.Red("\nRefusing to execute: %v", err)
		return
	}

	// Read the confirmation from the terminal itself, never from stdin,
	// so `echo y | howtfdoi -x ...` or a script cannot approve a command
	tty, err := termio.OpenTerminal()
	if err != nil {
		color.Red("\nRefusing to execute: -x needs an interactive terminal to confirm (%v)", err)
		return
	}
	defer tty.Close()

	color.Cyan("\n⚡ Executing: %s\n", command)
	fmt.Print("Continue? [y/N]: ")
	if !termio.Confirm(tty) {
		color.Yellow("Cancelled.")
		return
	}

	// Execute the command
	cmd := safety.NewShellCommand(command)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if termio.IsPipedInput(os.Stdin) {
		// stdin was consumed as query context; give the command the terminal
		cmd.Stdin = tty
	}

	if err := cmd.Run(); err != nil {
		color.Red("Error executing command: %v", err)
	}
}
