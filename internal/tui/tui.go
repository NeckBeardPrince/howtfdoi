package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"
	"github.com/fatih/color"
	"github.com/neckbeardprince/howtfdoi/internal/config"
	"github.com/neckbeardprince/howtfdoi/internal/history"
	"github.com/neckbeardprince/howtfdoi/internal/query"
	"github.com/neckbeardprince/howtfdoi/internal/response"
	"github.com/neckbeardprince/howtfdoi/internal/safety"
	"github.com/neckbeardprince/howtfdoi/internal/termio"
)

// parseInteractiveLine extracts query and flags from an interactive line.
// Supports inline flags: -c (copy), -x (execute), -e (examples)
func parseInteractiveLine(line string) (q string, opts response.Options, showExamples bool) {
	parts := strings.Fields(line)
	var queryParts []string

	for _, part := range parts {
		switch part {
		case "-c":
			opts.CopyToClipboard = true
		case "-x":
			opts.Execute = true
		case "-e":
			showExamples = true
		default:
			queryParts = append(queryParts, part)
		}
	}

	q = strings.Join(queryParts, " ")
	return
}

// --- Bubbletea TUI for interactive mode ---

// tuiState represents what the TUI is currently doing
type tuiState int

const (
	tuiStateInput   tuiState = iota // waiting for user input
	tuiStateLoading                 // querying the AI
	tuiStateConfirm                 // waiting for y/N before running a command
)

// queryResultMsg carries the result of an async AI query back to the TUI
type queryResultMsg struct {
	resp *response.Response
	q    string
	opts response.Options
	err  error
}

// execDoneMsg reports that a command run from the TUI has finished.
type execDoneMsg struct {
	command string
	err     error
}

// pausingExec runs a shell command for tea.Exec and waits for Enter
// afterwards, so the command's output stays readable before the TUI
// returns to the alternate screen.
type pausingExec struct {
	cmd    *exec.Cmd
	stdin  io.Reader
	stdout io.Writer
}

func newPausingExec(command string) *pausingExec {
	return &pausingExec{cmd: safety.NewShellCommand(command)}
}

func (p *pausingExec) SetStdin(r io.Reader) { p.stdin = r; p.cmd.Stdin = r }

func (p *pausingExec) SetStdout(w io.Writer) { p.stdout = w; p.cmd.Stdout = w }

func (p *pausingExec) SetStderr(w io.Writer) { p.cmd.Stderr = w }

func (p *pausingExec) Run() error {
	if p.stdin == nil {
		p.SetStdin(os.Stdin)
	}
	if p.stdout == nil {
		p.SetStdout(os.Stdout)
	}
	if p.cmd.Stderr == nil {
		p.SetStderr(os.Stderr)
	}
	err := p.cmd.Run()
	fmt.Fprint(p.stdout, "\n[Press Enter to return to howtfdoi]")
	termio.ReadLine(bufio.NewReader(p.stdin))
	return err
}

// tuiModel is the Bubbletea application model
type tuiModel struct {
	cfg            config.Config
	state          tuiState
	textarea       textarea.Model
	viewport       viewport.Model
	spinner        spinner.Model
	history        []string // rendered response history
	width          int
	height         int
	lastQuery      string
	lastOpts       response.Options
	lastResponse   *response.Response
	pendingCommand string // command awaiting y/N confirmation
	err            error

	// styles
	stylePrompt   lipgloss.Style
	styleResponse lipgloss.Style
	styleCommand  lipgloss.Style
	styleTitle    lipgloss.Style
	styleHint     lipgloss.Style
	styleError    lipgloss.Style
	styleWarn     lipgloss.Style
	styleBorder   lipgloss.Style
}

func newTUIModel(cfg config.Config) tuiModel {
	ta := textarea.New()
	ta.Placeholder = "Ask a CLI question... (Enter to send, Ctrl+D or 'exit' to quit)"
	ta.Focus()
	ta.SetWidth(80)
	ta.SetHeight(3)
	ta.ShowLineNumbers = false
	ta.KeyMap.InsertNewline.SetEnabled(false) // Enter submits, not newlines

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))

	vp := viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))
	vp.SetContent("")

	return tuiModel{
		cfg:      cfg,
		state:    tuiStateInput,
		textarea: ta,
		viewport: vp,
		spinner:  sp,

		stylePrompt:   lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true),
		styleResponse: lipgloss.NewStyle().Foreground(lipgloss.Color("15")),
		styleCommand:  lipgloss.NewStyle().Foreground(lipgloss.Color("2")).Bold(true),
		styleTitle:    lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
		styleHint:     lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
		styleError:    lipgloss.NewStyle().Foreground(lipgloss.Color("1")),
		styleWarn:     lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true),
		styleBorder:   lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("6")).Padding(0, 1),
	}
}

func (m tuiModel) Init() tea.Cmd {
	return textarea.Blink
}

// asyncQuery runs the AI query in a goroutine and returns a tea.Cmd
func asyncQuery(cfg config.Config, q string, opts response.Options, showExamples bool) tea.Cmd {
	return func() tea.Msg {
		resp, err := query.Run(cfg, q, showExamples)
		return queryResultMsg{resp: resp, q: q, opts: opts, err: err}
	}
}

// refreshViewport re-renders the history into the viewport and scrolls to the end.
func (m *tuiModel) refreshViewport() {
	m.viewport.SetContent(strings.Join(m.history, "\n\n"))
	m.viewport.GotoBottom()
}

// handleConfirmKey processes a key press while a command awaits confirmation.
// Only y/Y runs it; any other key cancels.
func (m tuiModel) handleConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	command := m.pendingCommand
	m.pendingCommand = ""
	m.state = tuiStateInput

	switch msg.String() {
	case "ctrl+c", "ctrl+d":
		return m, tea.Quit
	case "y", "Y", "shift+y":
		m.history = append(m.history, m.styleHint.Render("Running: ")+m.styleCommand.Render(command))
		m.refreshViewport()
		return m, tea.Exec(newPausingExec(command), func(err error) tea.Msg {
			return execDoneMsg{command: command, err: err}
		})
	default:
		m.history = append(m.history, m.styleHint.Render("Cancelled."))
		m.refreshViewport()
		return m, textarea.Blink
	}
}

func (m tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if m.state == tuiStateConfirm {
			return m.handleConfirmKey(msg)
		}
		switch msg.String() {
		case "ctrl+c", "ctrl+d":
			return m, tea.Quit
		case "enter":
			if m.state != tuiStateInput {
				break
			}
			line := strings.TrimSpace(m.textarea.Value())
			if line == "" {
				break
			}
			if line == "exit" || line == "quit" {
				return m, tea.Quit
			}

			q, opts, showExamples := parseInteractiveLine(line)
			if q == "" {
				m.textarea.Reset()
				break
			}

			m.lastQuery = q
			m.lastOpts = opts
			m.lastResponse = nil
			m.state = tuiStateLoading
			m.textarea.Reset()
			cmds = append(cmds, asyncQuery(m.cfg, q, opts, showExamples), m.spinner.Tick)
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(max(msg.Width-4, 10))
		m.viewport.SetWidth(max(msg.Width-4, 10))
		m.viewport.SetHeight(max(msg.Height-10, 3))
		m.viewport.SetContent(strings.Join(m.history, "\n\n"))

	case queryResultMsg:
		m.state = tuiStateInput
		prompt := m.stylePrompt.Render("howtfdoi> ") + m.styleHint.Render(msg.q)
		if msg.err != nil {
			m.err = msg.err
			m.lastResponse = nil // never execute a stale command from an earlier query
			m.history = append(m.history, prompt, m.styleError.Render("Error: "+msg.err.Error()))
		} else {
			// Store the response the user is shown so the execute path runs
			// exactly this command (never a re-queried variant)
			m.lastResponse = msg.resp

			// Save to history file
			history.Save(m.cfg, msg.q, msg.resp.FullText)

			// Build rendered entry
			parts := []string{prompt}
			switch {
			case msg.resp.Kind == response.Examples:
				parts = append(parts, response.RenderExamplesLipgloss(msg.resp.FullText, m.styleTitle, m.styleCommand, m.styleResponse))
			case msg.resp.Command != "":
				parts = append(parts, m.styleCommand.Render(msg.resp.Command))
				if msg.resp.Explanation != "" {
					parts = append(parts, m.styleResponse.Render(msg.resp.Explanation))
				}
				if safety.IsDangerous(msg.resp.Command) {
					parts = append(parts, m.styleError.Render("WARNING: This command may be dangerous!"))
				}
			default:
				parts = append(parts, m.styleResponse.Render(msg.resp.FullText))
			}

			// Copy to clipboard if requested
			if msg.opts.CopyToClipboard {
				if msg.resp.Command == "" {
					parts = append(parts, m.styleHint.Render("Nothing copied: -c needs a single command (not -e examples)."))
				} else if err := clipboard.WriteAll(msg.resp.Command); err != nil {
					parts = append(parts, m.styleError.Render("Could not copy to clipboard: "+err.Error()+termio.ClipboardHint()))
				} else {
					parts = append(parts, m.styleHint.Render("Copied to clipboard."))
				}
			}

			// Execute: ask for confirmation inside the TUI, then run with tea.Exec
			if msg.opts.Execute {
				switch err := safety.ValidateCommand(msg.resp.Command); {
				case msg.resp.Command == "":
					parts = append(parts, m.styleHint.Render("Nothing to execute: -x needs a single command (not -e examples)."))
				case err != nil:
					parts = append(parts, m.styleError.Render("Refusing to execute: "+err.Error()))
				default:
					m.pendingCommand = msg.resp.Command
					m.state = tuiStateConfirm
					parts = append(parts, m.styleWarn.Render("Run this command? [y/N]"))
				}
			}
			m.history = append(m.history, strings.Join(parts, "\n"))
		}

		m.refreshViewport()
		if m.state == tuiStateInput {
			cmds = append(cmds, textarea.Blink)
		}

	case execDoneMsg:
		if msg.err != nil {
			m.history = append(m.history, m.styleError.Render("Command failed: "+msg.err.Error()))
		} else {
			m.history = append(m.history, m.styleHint.Render("Command finished."))
		}
		m.refreshViewport()
		cmds = append(cmds, textarea.Blink)

	case spinner.TickMsg:
		if m.state == tuiStateLoading {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			cmds = append(cmds, cmd)
		}
	}

	// Update child components
	var taCmd, vpCmd tea.Cmd
	if m.state == tuiStateInput {
		m.textarea, taCmd = m.textarea.Update(msg)
		cmds = append(cmds, taCmd)
	}
	m.viewport, vpCmd = m.viewport.Update(msg)
	cmds = append(cmds, vpCmd)

	return m, tea.Batch(cmds...)
}

func (m tuiModel) View() tea.View {
	if m.width == 0 {
		return tea.NewView("Loading...")
	}

	hint := m.styleHint.Render("Flags: -c copy  -x execute  -e examples  |  Ctrl+D or 'exit' to quit")

	var statusLine string
	switch m.state {
	case tuiStateLoading:
		statusLine = m.spinner.View() + " " + m.styleHint.Render("Asking AI...")
	case tuiStateConfirm:
		statusLine = m.styleWarn.Render("Run ") + m.styleCommand.Render(m.pendingCommand) + m.styleWarn.Render(" ? [y/N]")
	default:
		statusLine = m.stylePrompt.Render("howtfdoi")
	}

	vpView := m.styleBorder.Width(m.width - 4).Render(m.viewport.View())
	taView := m.styleBorder.Width(m.width - 4).Render(m.textarea.View())

	content := lipgloss.JoinVertical(lipgloss.Left,
		vpView,
		"",
		statusLine,
		taView,
		hint,
	)
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

func Run(cfg config.Config) {
	m := newTUIModel(cfg)
	p := tea.NewProgram(m)

	if _, err := p.Run(); err != nil {
		color.Red("Error running interactive mode: %v", err)
		os.Exit(1)
	}

	fmt.Println("Goodbye!")
}
