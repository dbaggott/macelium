package app

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// stopError is a problem found before the go-ahead, which stops the run: its
// first line, the tool's own error, or "", and the fix, or "".
type stopError struct{ first, detail, fix string }

func (e *stopError) Error() string { return e.first }

// nothingChanged says what a run that stopped before changing this Mac left:
// nothing changed, beyond connecting it and what was chosen for the
// checkout's commits.
func (s *Session) nothingChanged() string {
	if s.connected {
		return "This Mac is connected to " + s.stateRepoName() + ". Nothing else was changed."
	}
	if s.checkoutMoved {
		return "Nothing else was changed."
	}
	return "Nothing was changed."
}

// runAgain says which command goes on from here: resolve, or setup until it
// has connected this Mac, "again" when it is the one running.
func (s *Session) runAgain() string {
	if s.connected {
		return "Run `macelium resolve`"
	}
	return "Run `macelium " + s.Sub + "` again"
}

// stopBefore says the run stopped for a problem found before the go-ahead,
// and returns its exit status. The log, which anyone on this Mac can read,
// gets no tool's own error.
func (s *Session) stopBefore(err error) int {
	last := s.nothingChanged() + " " + s.runAgain() + " once that's fixed."
	var blocked *blockedError
	if errors.As(err, &blocked) {
		s.stopBlocked(blocked, last)
		return 1
	}
	stop := &stopError{first: err.Error()}
	errors.As(err, &stop)
	s.recordEnd("Stopped: " + stop.first)
	s.printStop(stop.first, stop.detail, stop.fix, last)
	return 1
}

// printStop prints, after the warnings, why the run stopped, the error
// indented under it, then each of lines that is not "".
func (s *Session) printStop(first, detail string, lines ...string) {
	s.printWarnings()
	fmt.Fprintln(s.Err, "\nstopped: "+first)
	if detail = strings.TrimSpace(detail); detail != "" {
		fmt.Fprintln(s.Err, component.Indent(detail))
	}
	for _, line := range lines {
		if line != "" {
			fmt.Fprintln(s.Err, line)
		}
	}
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
func (s *Session) printFailures() {
	var failed []string
	for _, r := range s.stepResults {
		if r.result == "failed" {
			failed = append(failed, strings.TrimSuffix(r.name+": "+r.why, ": "))
		}
	}
	s.ui().Rule(fmt.Sprintf("Failed (%d)", len(failed)))
	s.println(component.Indent(strings.Join(failed, "\n")))
	if len(s.notRun) > 0 {
		s.ui().Rule(fmt.Sprintf("Not run, because something they need failed (%d)", len(s.notRun)))
		s.println(component.Indent(strings.Join(s.notRun, "\n")))
	}
	s.println("\nEverything else is done. Run `macelium resolve` to try again.")
	var notRun []string
	for _, name := range s.notRun {
		notRun = append(notRun, "Not run: "+name)
	}
	s.recordEnd(fmt.Sprintf("Outcome: %d failed.", len(failed)), notRun...)
}

// tilde shortens a path under the home directory.
func (s *Session) tilde(path string) string {
	if rest, ok := strings.CutPrefix(path, s.home+"/"); ok {
		return "~/" + rest
	}
	return path
}

// unwritten names the file an error could not write, and returns the error
// under it.
func (s *Session) unwritten(err error) (first, detail string) {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return "couldn't write " + s.tilde(pe.Path), err.Error()
	}
	return "couldn't save what this Mac keeps for itself", err.Error()
}
