package app

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/wording"
)

// stopError is a problem found before the go-ahead, which stops the run: its
// first line, the tool's own error, or "", and the fix, or "".
type stopError struct{ first, detail, fix string }

func (e *stopError) Error() string { return e.first }

// nothingChanged says what a run that stopped before changing this Mac left:
// nothing changed, beyond connecting it and what was chosen for the
// checkout's commits.
func (r *Run) nothingChanged() string {
	if r.connected {
		return wording.Fill("This {machine} is connected to ") + r.stateRepoName() + ". Nothing else was changed."
	}
	if r.checkoutMoved {
		return "Nothing else was changed."
	}
	return "Nothing was changed."
}

// runAgain says which command goes on from here: resolve, or setup until it
// has connected this Mac, "again" when it is the one running.
func (r *Run) runAgain() string {
	if r.connected {
		return "Run `macelium resolve`"
	}
	return "Run `macelium " + r.Sub + "` again"
}

// stopBefore records that the run stopped for a problem found before the
// go-ahead. The log, which anyone on this Mac can read, gets no tool's own
// error.
func (r *Run) stopBefore(err error) {
	last := r.nothingChanged() + " " + r.runAgain() + " once that's fixed."
	var blocked *blockedError
	if errors.As(err, &blocked) {
		r.stopBlocked(blocked, last)
		return
	}
	stop := &stopError{first: err.Error()}
	errors.As(err, &stop)
	r.recordEnd("Stopped: " + stop.first)
	r.stopShowing(stop.first, stop.detail, stop.fix, last)
}

// stopShowing records that the run stopped, ending it, after the warnings,
// with why, first, the error indented under it, then each of lines that is
// not "".
func (r *Run) stopShowing(first, detail string, lines ...string) {
	shown := []stopLine{errLine("\nstopped: " + first)}
	if detail = strings.TrimSpace(detail); detail != "" {
		shown = append(shown, errLine(component.Indent(detail)))
	}
	for _, line := range lines {
		if line != "" {
			shown = append(shown, errLine(line))
		}
	}
	r.stopWith(1, shown...)
}

// failedCheck returns the problem the failed checks are, naming their
// sections, or nil when none failed. A check that failed only for another of
// its section's, or as another did, adds no error.
func (s *Session) failedCheck(components []component.Component) error {
	var titles, details []string
	for _, c := range components {
		shown := map[string]bool{}
		for _, check := range c.Checks() {
			if check.Result != component.Error || check.Advisory && len(shown) > 0 || shown[check.Detail] {
				continue
			}
			if len(shown) == 0 {
				titles = append(titles, sectionTitle(c.Name()))
			}
			shown[check.Detail] = true
			details = append(details, check.Detail)
		}
	}
	if len(titles) == 0 {
		return nil
	}
	return &stopError{first: "couldn't check " + strings.Join(titles, ", "), detail: strings.Join(details, "\n")}
}

// printFailures lists what failed and what was not run for it, then how to
// try again.
func (r *Run) printFailures() {
	failed := r.listFailures()
	r.println("\nEverything else is done. Run `macelium resolve` to try again.")
	var notRun []string
	for _, name := range r.notRun {
		notRun = append(notRun, "Not run: "+name)
	}
	r.recordEnd(fmt.Sprintf("Outcome: %d failed.", failed), notRun...)
}

// listFailures lists the steps that failed, with why, and what was not run
// for them, and returns how many failed.
func (r *Run) listFailures() int {
	var failed []string
	for _, res := range r.stepResults {
		if res.result == "failed" {
			failed = append(failed, strings.TrimSuffix(res.name+": "+res.why, ": "))
		}
	}
	r.ui().Rule(fmt.Sprintf("Failed (%d)", len(failed)))
	r.println(component.Indent(strings.Join(failed, "\n")))
	if len(r.notRun) > 0 {
		r.ui().Rule(fmt.Sprintf("Not run, because something they need failed (%d)", len(r.notRun)))
		r.println(component.Indent(strings.Join(r.notRun, "\n")))
	}
	return len(failed)
}

// tilde shortens a path under the home directory.
func (s *Session) tilde(path string) string {
	return component.Tilde(s.home, path)
}

// unwritten names the file an error could not write, and returns the error
// under it.
func (s *Session) unwritten(err error) (first, detail string) {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return "couldn't write " + s.tilde(pe.Path), err.Error()
	}
	return wording.Fill("couldn't save what this {machine} keeps for itself"), err.Error()
}
