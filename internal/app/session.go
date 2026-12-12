// Package app is macelium's commands: setup, diff and resolve, over a state
// repo and this Mac.
package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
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
	// shared is the state repo's settings for every Mac, once read
	// (sharedSettings).
	shared *sharedLayer
	// The parts of the state repo the manifest names, each an absolute path
	// that may not exist. A missing one skips its part.
	stateBrewfile, stateSettings, stateApps, stateInitNotes string

	// An instance of each registered component, in registry order.
	components []component.Component
	// Set on the scheduled check's run, which no one watches.
	unattended bool
	// watched is set on the runs someone watches as they go, those of the
	// commands that run the phases but the scheduled check, which show a
	// phase's messages as they are raised. A warning raised while a spinner
	// turns is held until the spinner stops, a warning's lines each.
	watched      bool
	spinning     bool
	heldWarnings [][]string
	// public is whether the state repo is public, once asked (isPublic).
	public *bool

	// The log a logged step's output goes to.
	stepLog string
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

// child returns a copy of the run writing to w, as a subshell would run:
// what it sets stays its own.
func (r *Run) child(w io.Writer) *Run {
	s := *r.Session
	s.Out, s.Err = w, w
	c := *r
	c.Session = &s
	c.warnings = slices.Clone(r.warnings)
	c.stepResults = slices.Clone(r.stepResults)
	c.stop = nil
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
func (r *Run) endHistory(status int) int {
	if copies := r.endRecord(status); copies.Files > 0 {
		r.println("\n" + r.ui().Paint("(Run `macelium history` to see or recover replaced files.)", ui.Dim))
	}
	return status
}

// endRecord ends the run's record with how the run ended, and returns the
// copies it kept, which the step log names.
func (r *Run) endRecord(status int) history.Copies {
	end := history.Status{State: history.Finished}
	for _, res := range r.stepResults {
		if res.result == "failed" {
			end.State = history.Failed
			end.Failed = append(end.Failed, res.name)
		}
	}
	if r.stopped != "" || status != 0 && end.State == history.Finished {
		end.State, end.Reason = history.Stopped, r.stopped
	}
	copies, err := r.history.End(end)
	if err != nil {
		fmt.Fprintln(r.Err, "Warning: could not record what the run changed: "+err.Error())
	}
	if copies.Files > 0 {
		r.record(fmt.Sprintf("Copies kept: %d replaced or removed files, in %s", copies.Files, r.tilde(copies.Folder)))
	}
	return copies
}

func (s *Session) printf(format string, a ...any) { fmt.Fprintf(s.Out, format, a...) }
func (s *Session) println(a ...any)               { fmt.Fprintln(s.Out, a...) }

// say shows a phase's message on stdout, on a run someone watches.
func (s *Session) say(a ...any) {
	if s.watched {
		fmt.Fprintln(s.Out, a...)
	}
}

// warn takes warnings, a line each, into the report, showing each on a run
// someone watches. One already given, such as resolve's settings step
// repeating the diff's, is given once.
func (r *Run) warn(lines string) {
	var added []string
	for _, line := range strings.Split(lines, "\n") {
		if line == "" || slices.Contains(r.warnings, line) {
			continue
		}
		r.warnings = append(r.warnings, line)
		added = append(added, line)
	}
	if len(added) > 0 {
		r.showWarning(added)
	}
}

// showWarning shows a warning's lines as it is raised, to stderr, on a run
// someone watches, once no spinner turns.
func (s *Session) showWarning(lines []string) {
	switch {
	case !s.watched:
	case s.spinning:
		s.heldWarnings = append(s.heldWarnings, lines)
	default:
		fmt.Fprintln(s.Err)
		for _, line := range lines {
			fmt.Fprintln(s.Err, s.ui().Warning(line))
		}
	}
}

// printWarnings recaps the warnings, after a blank line, to stderr.
func (r *Run) printWarnings() { writeWarnings(r.Err, r.warnings) }

// printOutcome prints how a command ended with the warnings' count, as the
// last line but any about notifications.
func (r *Run) printOutcome(outcome string) {
	line := outcome + "."
	switch n := len(r.warnings); n {
	case 0:
	case 1:
		line = outcome + ", with 1 warning."
	default:
		line = fmt.Sprintf("%s, with %d warnings.", outcome, n)
	}
	r.println(line)
	r.recordEnd("Outcome: " + line)
}

// ui prints to the session's output all but plain text.
func (s *Session) ui() ui.Printer {
	f := s.outFile()
	return ui.New(s.Out, f != nil && term.IsTerminal(f))
}

// printError prints a message to stderr, naming the command.
func (s *Session) printError(msg string) {
	fmt.Fprintln(s.Err, s.errorLine(msg))
}

// errorLine is an error message naming the command.
func (s *Session) errorLine(msg string) string {
	name := "macelium"
	if s.Sub != "" {
		name += " " + s.Sub
	}
	return name + ": " + msg
}

// stopFor records that the run stopped for why, ending it, after the
// warnings, with why, then any detail lines.
func (r *Run) stopFor(why string, details ...string) {
	r.recordEnd("Stopped: "+why, details...)
	lines := []stopLine{errLine("\nstopped: " + why)}
	for _, line := range details {
		lines = append(lines, errLine(line))
	}
	r.stopWith(1, lines...)
}

// stopUnanswered records that the run stopped at a question that got no
// answer, as Esc gives it none.
func (r *Run) stopUnanswered() {
	r.stopFor("no answer")
	r.stop.quit, r.stop.unanswered = true, true
}

// unanswered reports whether a question stopped the run, getting no answer.
func (r *Run) unanswered() bool { return r.stop != nil && r.stop.unanswered }

// refuse records that the command refused to go on, for msg, which names the
// command, then any more lines.
func (r *Run) refuse(msg string, more ...string) {
	lines := []stopLine{errLine(r.errorLine(msg))}
	for _, line := range more {
		lines = append(lines, errLine(line))
	}
	r.stopWith(1, lines...)
}

// endWith records that the run ended, with status, before it changed this
// Mac, with lines to stdout: the operator chose to stop, or nothing was to be
// done.
func (r *Run) endWith(status int, lines ...string) {
	r.stopWith(status, outLines(lines...)...)
}

// interactive reports whether stdin and stdout are a terminal, where
// someone can answer a question.
func interactive() bool {
	return term.IsTerminal(os.Stdin) && term.IsTerminal(os.Stdout)
}

// requireTerminal fails, having recorded why, unless stdin and stdout are a
// terminal.
func (r *Run) requireTerminal() bool {
	if interactive() {
		return true
	}
	r.refuse("needs a terminal for its prompts")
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

// withSpinner runs fn while a spinner labelled label turns, on a terminal,
// then shows the warnings fn raised.
func (s *Session) withSpinner(label string, fn func()) {
	f := s.outFile()
	if f == nil {
		fn()
		return
	}
	s.spinning = true
	term.WithSpinner(f, label, fn)
	s.spinning = false
	for _, lines := range s.heldWarnings {
		s.showWarning(lines)
	}
	s.heldWarnings = nil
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
