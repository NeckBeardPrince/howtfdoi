package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/fatih/color"
	"github.com/mattn/go-isatty"
	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/provider"
	"github.com/neckbeardprince/howtfdoi/internal/query"
	"github.com/neckbeardprince/howtfdoi/internal/response"
	"github.com/neckbeardprince/howtfdoi/internal/termio"
	"github.com/neckbeardprince/howtfdoi/internal/tui"
	"github.com/neckbeardprince/howtfdoi/internal/version"
)

func main() {
	// Handle `howtfdoi completion <shell>` before flag parsing so it works
	// without an API key (goreleaser calls this at release time).
	if len(os.Args) == 3 && os.Args[1] == "completion" {
		runCompletion(os.Args[2])
		os.Exit(0)
	}
	if len(os.Args) == 2 && os.Args[1] == "completion" {
		fmt.Fprintf(os.Stderr, "Usage: howtfdoi completion <bash|zsh|fish>\n")
		os.Exit(1)
	}
	// `howtfdoi config <init|update|example|path>` also needs no API key.
	if config.IsSubcommand(os.Args[1:]) {
		os.Exit(config.RunCommand(os.Args[2], os.Stdout, os.Stderr))
	}

	flag.Usage = printUsage

	// Parse flags
	versionFlag := flag.Bool("version", false, "Show version information")
	verboseFlag := flag.Bool("v", false, "Enable verbose logging")
	copyFlag := flag.Bool("c", false, "Copy command to clipboard")
	executeFlag := flag.Bool("x", false, "Execute the command (asks for confirmation first)")
	examplesFlag := flag.Bool("e", false, "Show multiple examples")
	flag.Parse()

	// Handle version flag
	if *versionFlag {
		fmt.Printf("howtfdoi version %s\n", version.Version)
		fmt.Printf("Download and documentation: %s\n", version.Repository)
		os.Exit(0)
	}

	// Setup config
	cfg := config.Setup(*verboseFlag)

	// Check API key (local providers don't need one)
	if cfg.APIKey == "" && config.ProviderRequiresAPIKey(cfg.Provider) {
		configPath := config.FilePath()
		if cfg.Provider == config.ProviderAnthropic {
			color.Red("Error: No Anthropic API key found")
			fmt.Fprintf(os.Stderr, "Set it via environment variable: export ANTHROPIC_API_KEY='your-api-key'\n")
		} else {
			color.Red("Error: No OpenAI API key found")
			fmt.Fprintf(os.Stderr, "Set it via environment variable: export OPENAI_API_KEY='your-api-key'\n")
		}
		fmt.Fprintf(os.Stderr, "Or add it to your config file: %s\n", configPath)
		os.Exit(1)
	}

	// If no arguments, enter interactive mode
	args := flag.Args()
	if len(args) == 0 {
		tui.Run(cfg)
		return
	}

	os.Exit(runOneShot(cfg, strings.Join(args, " "), *examplesFlag, response.Options{
		CopyToClipboard: *copyFlag,
		Execute:         *executeFlag,
	}))
}

// runOneShot answers a single query from the command line and returns the
// process exit code.
func runOneShot(cfg config.Config, q string, showExamples bool, opts response.Options) int {
	// Text piped into howtfdoi (e.g. `git status | howtfdoi ...`) is sent as context
	historyQuery := q
	if termio.IsPipedInput(os.Stdin) {
		piped, truncated, err := query.ReadPipedContext(os.Stdin, query.MaxStdinContextBytes)
		if err != nil {
			color.Red("Error reading piped input: %v", err)
			return 1
		}
		q = query.AppendPipedContext(q, piped, truncated)
		if strings.TrimSpace(piped) != "" {
			historyQuery = fmt.Sprintf("%s (+%d bytes piped context)", historyQuery, len(piped))
		}
	}

	provider, err := provider.New(cfg)
	if err != nil {
		color.Red("Error: %v", err)
		return 1
	}

	// Ctrl+C cancels the request cleanly instead of killing mid-write
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Stream the answer as it arrives when writing to a terminal
	var printer *response.StreamPrinter
	var onChunk func(string)
	if isatty.IsTerminal(os.Stdout.Fd()) || isatty.IsCygwinTerminal(os.Stdout.Fd()) {
		printer = response.NewStreamPrinter(response.NewConsoleRenderer(showExamples))
		onChunk = printer.Write
	}

	resp, err := query.RunStreaming(ctx, cfg, provider, q, showExamples, onChunk)
	if printer != nil {
		printer.Flush()
	}
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			color.Yellow("Cancelled.")
			return 130
		}
		color.Red("Error: %v", err)
		return 1
	}
	stop()

	opts.AlreadyDisplayed = printer != nil
	handleResponse(cfg, historyQuery, resp, opts)
	return 0
}
