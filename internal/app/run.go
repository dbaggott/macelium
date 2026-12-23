package app

import (
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/gitdiff"
)

// Run is one run of a command, which each of its phases gets: what each phase
// produced for the next, and the run's report. A phase reads its input from
// the run and adds its result. A result is absent, nil or false, until its
// phase produces it, and a phase with no result to pass on leaves it absent,
// recording why in the report, so that a phase whose input is absent does
// nothing. ARCHITECTURE.md describes the phases.
type Run struct {
	*Session
	report

	// argv is the command line the upgraded macelium runs, after the run
	// upgrades it.
	argv []string

	// checkout is the checkout the run works from, once found: PreFlight's,
	// for diff and resolve, or setup's finding the state repo's.
	checkout *string
	// current is Connect's result, or diff's fetch's: what the state repo
	// holds now is known, and for Connect, this Mac is connected to the
	// checkout, which holds it.
	current bool
	// tended is what Tend did, for Finish and the drift log: tended,
	// skipped:<why>, or failed. No phase reads it.
	tended string
	// checked is Inspect's: this Mac's checks ran.
	checked bool
	// differences is Compare's: what differs, to decide.
	differences *differences
	// decisions is Reconcile's: the decisions given the go-ahead.
	decisions *[]component.Decision
	// applied is Apply's: the decisions were carried out.
	applied bool

	// connected is set once this run has connected this Mac to the state repo,
	// and checkoutMoved once it has pulled, pushed or undone commits, or
	// regenerated chezmoi's config, for what a stop says was changed.
	connected, checkoutMoved bool
	// noSelfUpgrade is set when the run offers no newer macelium: it is the
	// upgraded macelium's run, or its command offers none.
	noSelfUpgrade bool
	// upgrader is the platform's, once selfUpgrader has made it.
	upgrader component.SelfUpgrader
	// selfCheck is the run's check for a newer macelium, once made.
	selfCheck *selfCheck
	// atExit is how the run ends when the operator exits at the
	// self-upgrade's question, which is its command's to say.
	atExit exitEnding
	// driftCheckStarted is set once setup has started macelium's drift check.
	driftCheckStarted bool
	// machineRefusal is why the scheduled check's run can't read this Mac's own
	// files, and configError the bad lines of this Mac's settings file, or why
	// it could not be read, for its log line and notification.
	machineRefusal error
	configError    string
	// fetchFailingSince is when the scheduled check's fetches began failing
	// without a break, and fetchFailingFor how long they had been failing at
	// its start, both zero while the fetch works, for its notification and
	// whether it records the check.
	fetchFailingSince time.Time
	fetchFailingFor   time.Duration
	// fileDiffs is each dotfile target's diff, read once a run.
	fileDiffs map[string]gitdiff.File
}

// report is what a run tells at its end: the warnings, each step and how it
// ended, the steps not run because one they need failed, and why the run
// stopped, once it has.
type report struct {
	// warnings needs the operator's attention but stops nothing, a line
	// each.
	warnings    []string
	stepResults []stepResult
	notRun      []string
	// stopped is the log's reason for the stop, for the run's record.
	stopped string
	// stop is why the run stopped, once it has, as Finish says it.
	stop *stop
}

// stop is why a run stopped: the lines Finish ends the run with, and its exit
// status. quit is the operator stopping at a question, or choosing nothing,
// and unanswered a question going unanswered.
type stop struct {
	lines            []stopLine
	status           int
	quit, unanswered bool
}

// stopLine is a line a stop ends the run with: text, to where its kind
// says.
type stopLine struct {
	kind lineKind
	text string
}

// lineKind is what a stop's line is: text to stdout or stderr, or a rule
// titled text.
type lineKind int

const (
	toOut lineKind = iota
	toErr
	rule
)

// didNotStart is the exit status of a command the gate stopped (Gate), and
// of a run of setup, diff or resolve that stopped before Connect had its
// input, the checkout, whatever stopped it.
const didNotStart = 3

// newRun starts a run of the session's command.
func (s *Session) newRun() *Run { return &Run{Session: s, atExit: noChangesMade} }

// stopping reports whether the run has stopped.
func (r *Run) stopping() bool { return r.stop != nil }

// stopWith records that the run stopped, with its exit status, adding lines
// to those of any stop recorded already.
func (r *Run) stopWith(status int, lines ...stopLine) {
	if r.stop == nil {
		r.stop = &stop{}
	}
	r.stop.status = status
	r.stop.lines = append(r.stop.lines, lines...)
}

// outLines and errLine are a stop's lines, to stdout and stderr.
func outLines(lines ...string) []stopLine {
	var l []stopLine
	for _, line := range lines {
		l = append(l, stopLine{kind: toOut, text: line})
	}
	return l
}

func errLine(text string) stopLine { return stopLine{kind: toErr, text: text} }

// printStop ends a run that stopped, if it did, with the recap of its
// warnings, then the lines of its stop.
func (r *Run) printStop() {
	if r.stop == nil {
		return
	}
	r.printWarnings()
	r.printStopLines()
}

// printStopLines prints the lines of the run's stop, if it stopped.
func (r *Run) printStopLines() {
	if r.stop == nil {
		return
	}
	for _, l := range r.stop.lines {
		switch l.kind {
		case toErr:
			fmt.Fprintln(r.Err, l.text)
		case rule:
			r.ui().Rule(l.text)
		default:
			fmt.Fprintln(r.Out, l.text)
		}
	}
}

// writeWarnings writes each warning, after a blank line, to w.
func writeWarnings(w io.Writer, warnings []string) {
	if len(warnings) == 0 {
		return
	}
	fmt.Fprintln(w)
	for _, line := range warnings {
		fmt.Fprintf(w, "Warning: %s\n", line)
	}
}

// chosen is what Reconcile's result came to: nothing to decide, every item
// skipped, or something decided.
type chosen int

const (
	nothingToDecide chosen = iota
	nothingChosen
	changesChosen
)

// chosen tells apart the endings of a run whose decisions were applied.
func (r *Run) chosen() chosen {
	switch {
	case len(*r.decisions) == 0:
		return nothingToDecide
	case !slices.ContainsFunc(*r.decisions, decided):
		return nothingChosen
	}
	return changesChosen
}

// decided reports whether d is decided, which a skipped item is not.
func decided(d component.Decision) bool { return !d.Undecided() }

// unexplained is a run that ends with a phase's result absent and no stop
// recorded for it, which every phase that leaves its result absent records.
func unexplained(command string) {
	panic("macelium " + command + ": a phase left its result absent and recorded no stop")
}

// ended is how a command outside the phases ends, given its status: with the
// lines of its stop, if a question it asked stopped it, and that stop's exit
// status. Such a command prints its warnings itself, so its stop recaps none.
func (r *Run) ended(status int) int {
	if r.stop == nil {
		return status
	}
	r.printStopLines()
	return r.stop.status
}
