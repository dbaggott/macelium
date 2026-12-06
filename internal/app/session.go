// Package app is macelium's commands: setup, plan and apply, over a state
// repo and this Mac.
package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/term"
)

// KnownContract is the newest manifest contract this macelium reads.
// Contract 2 adds the publish declaration. A manifest that declares
// nothing newer is written to contract 1, which any macelium reads.
const (
	KnownContract = 2
	baseContract  = 1
)

// Session is one run of a command: where it writes, the state repo it
// found, its components, and the warnings it gives at its end.
type Session struct {
	// The command being run, which its messages name.
	Sub     string
	Version string
	Out     io.Writer
	Err     io.Writer

	home string

	// warnings needs the operator's attention but stops nothing, a line
	// each, which each command prints at its end.
	warnings []string

	// The checkout, once its manifest loads, or why it was not found; and
	// whether the manifest refused, which stops plan and apply before any
	// check, and whether for being written to a newer contract.
	repo, repoDetail string
	// repoName is stateRepoName's answer, once it has been worked out.
	repoName                      string
	manifestFailed, newerContract bool
	// The parts of the state repo the manifest names, each an absolute path
	// that may not exist. A missing one skips its part.
	stateBrewfile, stateSettings, stateApps, stateInitNotes string
	// How an adoption for every Mac publishes, as the manifest's publish
	// declares: staterepo.Push or staterepo.PR.
	publish string
	// The items held out of what the checks found, by key, and the pull
	// request each awaits (pending.go).
	awaiting map[string]string
	// Each dotfile target's diff, once apply has read them.
	fileDiffs map[string]dotfiles.FileDiff

	// An instance of each registered component, in registry order.
	components []component.Component
	// Set on the plan a bootstrap runs at its end, and on plan --notify's,
	// which no one watches.
	afterBootstrap, unattended bool
	// The bad lines of this Mac's settings file, or why it could not be
	// read, for plan --notify's log line.
	configError string

	// The log a logged step's output goes to, and each step and how it
	// ended.
	stepLog     string
	stepResults []stepResult
	// The header of the run that records to the step log (record), and
	// whether it has been written.
	runHeader      string
	headerRecorded bool
	// How long a logged step's status waits between updates.
	tick time.Duration

	// pick asks a question with a fixed set of answers on the terminal,
	// which hasTerminal says there is, check asks which of a checklist's
	// items to take, and prompt asks for a reply. Tests replace them.
	pick        func(m term.Menu) (int, bool)
	check       func(c term.Checklist) ([]bool, bool)
	prompt      func(question string) (string, bool)
	hasTerminal func() bool
}

type stepResult struct{ name, result string }

// NewSession returns a session for the command sub, writing to stdout and
// stderr.
func NewSession(sub, version string) *Session {
	return &Session{
		Sub: sub, Version: version, Out: os.Stdout, Err: os.Stderr,
		home: os.Getenv("HOME"), tick: 5 * time.Second,
		pick: term.Select, check: term.SelectMany, prompt: term.Prompt, hasTerminal: term.Usable,
		components: newComponents(),
	}
}

// child returns a copy of the session writing to w, as a subshell would
// run: what it sets stays its own.
func (s *Session) child(w io.Writer) *Session {
	c := *s
	c.Out, c.Err = w, w
	c.warnings = append([]string(nil), s.warnings...)
	c.stepResults = append([]stepResult(nil), s.stepResults...)
	return &c
}

func (s *Session) stateDir() string {
	return filepath.Join(s.home, ".local/state/macelium")
}

func (s *Session) printf(format string, a ...any) { fmt.Fprintf(s.Out, format, a...) }
func (s *Session) println(a ...any)               { fmt.Fprintln(s.Out, a...) }

// warn takes warnings, a line each. One already given, such as apply's
// settings step repeating the plan's, is given once.
func (s *Session) warn(lines string) {
	for _, line := range strings.Split(lines, "\n") {
		if line == "" {
			continue
		}
		dup := false
		for _, w := range s.warnings {
			if w == line {
				dup = true
				break
			}
		}
		if !dup {
			s.warnings = append(s.warnings, line)
		}
	}
}

// printWarnings prints each warning, after a blank line, to stderr.
func (s *Session) printWarnings() {
	if len(s.warnings) == 0 {
		return
	}
	fmt.Fprintln(s.Err)
	for _, w := range s.warnings {
		fmt.Fprintf(s.Err, "Warning: %s\n", w)
	}
}

// printOutcome prints how a command ended with the warnings' count, as its
// last line.
func (s *Session) printOutcome(outcome string) {
	line := outcome + "."
	switch n := len(s.warnings); n {
	case 0:
	case 1:
		line = outcome + ", with 1 warning."
	default:
		line = fmt.Sprintf("%s, with %d warnings.", outcome, n)
	}
	s.println(line)
	s.recordEnd("Outcome: " + line)
}

// heading prints a step's or a section's name as a heading.
func (s *Session) heading(name string) {
	s.printf("\n==> %s\n", name)
}

// printError prints a message to stderr, naming the command.
func (s *Session) printError(msg string) {
	name := "macelium"
	if s.Sub != "" {
		name += " " + s.Sub
	}
	fmt.Fprintf(s.Err, "%s: %s\n", name, msg)
}

// printStopped prints why the command stopped, after the warnings, as its
// last line.
func (s *Session) printStopped(why string) {
	s.recordEnd("Stopped: " + why)
	s.printWarnings()
	fmt.Fprint(s.Err, "\n")
	s.printError("stopped: " + why)
}

// interactive reports whether stdin and stdout are a terminal, where
// someone can answer a question.
func interactive() bool {
	return term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout)
}

// requireTerminal fails, having said why, unless stdin and stdout are a
// terminal.
func (s *Session) requireTerminal() bool {
	if interactive() {
		return true
	}
	s.printError("needs a terminal for its prompts")
	return false
}

// outFile returns the file the session writes to, when it writes to one,
// for what draws on a terminal.
func (s *Session) outFile() *os.File {
	if f, ok := s.Out.(*os.File); ok {
		return f
	}
	return nil
}

func (s *Session) withSpinner(label string, fn func()) {
	if f := s.outFile(); f != nil {
		term.WithSpinner(f, label, fn)
		return
	}
	fn()
}

// detailLine returns a detail on one line, for the log: its first line,
// then its last when it has more.
func detailLine(detail string) string {
	lines := strings.Split(detail, "\n")
	first, last := lines[0], lines[len(lines)-1]
	if first == last {
		return first
	}
	return first + " " + last
}

func timestamp() string {
	return time.Now().Format("2006-01-02T15:04:05-0700")
}
