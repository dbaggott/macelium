// Package app is macelium's commands: setup, diff and resolve, over a state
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
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// KnownContract is the newest manifest contract this macelium reads:
// dotfiles.PatternContract, the first whose catalog takes patterns.
const KnownContract = dotfiles.PatternContract

// Session is one run of a command: where it writes, the state repo it
// found, its components, and the warnings it gives at its end.
type Session struct {
	// The command being run, which its messages name.
	Sub     string
	Version string
	Out     io.Writer
	Err     io.Writer

	home string

	// history is the run's record of what it saved before changing it.
	history *history.Record

	// stopped is why the run stopped, once it has.
	stopped string

	// warnings needs the operator's attention but stops nothing, a line
	// each, which each command prints at its end.
	warnings []string

	// The checkout, once its manifest loads, or why it was not found; and
	// whether the manifest refused, which stops diff and resolve before any
	// check, and whether for being written to a newer contract or for not
	// existing. missingSource is a checkout not found because the source
	// directory chezmoi names does not exist.
	repo, repoDetail string
	missingSource    bool
	// repoName is stateRepoName's answer, once it has been worked out.
	repoName                                       string
	manifestFailed, newerContract, missingManifest bool
	// machineRefusal is why diff --notify's run can't read this Mac's own
	// files, for its log line and notification.
	machineRefusal error
	// shared is the state repo's settings for every Mac, once read
	// (sharedSettings).
	shared *sharedLayer
	// The parts of the state repo the manifest names, each an absolute path
	// that may not exist. A missing one skips its part.
	stateBrewfile, stateSettings, stateApps, stateInitNotes string
	// Each dotfile target's diff, once resolve has read them.
	fileDiffs map[string]gitdiff.File

	// An instance of each registered component, in registry order.
	components []component.Component
	// Set on diff --notify's run, which no one watches.
	unattended bool
	// connected is set once this run has connected this Mac to the state repo,
	// checkoutMoved once it has pulled, pushed or undone commits, or regenerated
	// chezmoi's config, and selfOffered once it has settled whether to upgrade macelium.
	connected, checkoutMoved, selfOffered bool
	// public is whether the state repo is public, once asked (isPublic).
	public *bool
	// unanswered is set once a question got no answer, which stops the run.
	unanswered bool
	// driftCheckStarted is set once setup has started macelium's drift check.
	driftCheckStarted bool
	// The bad lines of this Mac's settings file, or why it could not be
	// read, for diff --notify's log line.
	configError string

	// The log a logged step's output goes to, each step and how it ended, and
	// the steps not run because one they need failed.
	stepLog     string
	stepResults []stepResult
	notRun      []string
	// The files not written, as component.Env has them.
	unwrittenFiles map[string]bool
	// The header of the run that records to the step log (record), and
	// whether it has been written.
	runHeader      string
	headerRecorded bool
	// How long a logged step's status waits between updates.
	tick time.Duration

	// pick asks a question with a fixed set of answers on the terminal,
	// which hasTerminal says there is, check asks which of a checklist's
	// items to take, each asks for an answer for each of a list's rows, and
	// prompt asks for a reply. Tests replace them.
	pick        func(m term.Menu) (int, bool)
	check       func(c term.Checklist) ([]bool, bool)
	each        func(l term.AnswerList) ([]byte, bool)
	prompt      func(question string) (string, bool)
	hasTerminal func() bool
}

// stepResult is a step and how it ended, with why it failed.
type stepResult struct{ name, result, why string }

// NewSession returns a session for the command sub, writing to stdout and
// stderr.
func NewSession(sub, version string) *Session {
	home := os.Getenv("HOME")
	rec := history.New(home, stateDir(home))
	rec.Command, rec.Version = sub, version
	s := &Session{
		Sub: sub, Version: version, Out: os.Stdout, Err: os.Stderr,
		home: home, history: rec, tick: 5 * time.Second,
		pick: term.Select, check: term.SelectMany, each: term.SelectEach, prompt: term.Prompt, hasTerminal: term.Usable,
		components: newComponents(),
	}
	rec.Days = s.historyDays
	return s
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

func (s *Session) stateDir() string { return stateDir(s.home) }

func stateDir(home string) string { return filepath.Join(home, ".local/state/macelium") }

// withArgs adds args to the command the run's record names.
func (s *Session) withArgs(args []string) {
	s.history.Command = strings.Join(append([]string{s.Sub}, args...), " ")
}

// endHistory ends the run's record with how the run ended, points at the
// history when the run kept copies, and returns status. Every command that
// can change a file in the home folder ends through it, or, when it says what
// it did itself, through endRecord.
func (s *Session) endHistory(status int) int {
	if copies := s.endRecord(status); copies.Files > 0 {
		s.println("\n" + s.ui().Paint("(Run `macelium history` to see or recover replaced files.)", ui.Dim))
	}
	return status
}

// endRecord ends the run's record with how the run ended, and returns the
// copies it kept, which the step log names.
func (s *Session) endRecord(status int) history.Copies {
	end := history.Status{State: history.Finished}
	for _, r := range s.stepResults {
		if r.result == "failed" {
			end.State = history.Failed
			end.Failed = append(end.Failed, r.name)
		}
	}
	if s.stopped != "" || status != 0 && end.State == history.Finished {
		end.State, end.Reason = history.Stopped, s.stopped
	}
	copies, err := s.history.End(end)
	if err != nil {
		fmt.Fprintln(s.Err, "Warning: could not record what the run changed: "+err.Error())
	}
	if copies.Files > 0 {
		s.record(fmt.Sprintf("Copies kept: %d replaced or removed files, in %s", copies.Files, s.tilde(copies.Folder)))
	}
	return copies
}

func (s *Session) printf(format string, a ...any) { fmt.Fprintf(s.Out, format, a...) }
func (s *Session) println(a ...any)               { fmt.Fprintln(s.Out, a...) }

// warn takes warnings, a line each. One already given, such as resolve's
// settings step repeating the diff's, is given once.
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

// printOutcome prints how a command ended with the warnings' count, as the
// last line but any about notifications.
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

// ui prints to the session's output all but plain text.
func (s *Session) ui() ui.Printer {
	f := s.outFile()
	return ui.New(s.Out, f != nil && term.IsTerminal(f))
}

// printError prints a message to stderr, naming the command.
func (s *Session) printError(msg string) {
	name := "macelium"
	if s.Sub != "" {
		name += " " + s.Sub
	}
	fmt.Fprintf(s.Err, "%s: %s\n", name, msg)
}

// printStopped prints why the command stopped, after the warnings, then
// any detail lines, which end the run's output.
func (s *Session) printStopped(why string, details ...string) {
	s.recordEnd("Stopped: "+why, details...)
	s.printWarnings()
	fmt.Fprint(s.Err, "\n")
	fmt.Fprintln(s.Err, "stopped: "+why)
	for _, line := range details {
		fmt.Fprintln(s.Err, line)
	}
}

// stopUnanswered says the run stopped at a question that got no answer, as
// Esc gives it none.
func (s *Session) stopUnanswered() {
	s.unanswered = true
	s.printStopped("no answer")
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
