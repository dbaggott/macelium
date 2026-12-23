package app

import (
	"io"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/platform"
)

// updateAnnounced brings what the scheduled check announced in line with what
// this run, which someone watched, found. inLine is whether it ended with
// nothing left to say.
func (r *Run) updateAnnounced(inLine bool) {
	if warning := platform.Current().Drift.Update(inLine, r.found); warning != "" {
		r.ui().Warn(warning)
	}
}

// found returns what this machine now differs by, or false for a run that
// stopped before it compared.
func (r *Run) found() (f platform.Finding, known bool) {
	if r.differences == nil {
		return f, false
	}
	now := r
	if r.decisions != nil && r.chosen() == changesChosen {
		// Apply changed what was compared, and may have failed on some of it.
		now = r.child(io.Discard)
		now.watched = false
		now.runChecks(true, component.Machine)
		now.differences = &differences{items: now.triageItems()}
	}
	return now.finding(time.Now()), true
}

// noteNotificationsOff says so when the user has turned announcements off.
func (s *Session) noteNotificationsOff() {
	if note := platform.Current().Drift.OffNote(); note != "" {
		s.ui().Note(note)
	}
}

// askToNotify has the OS ask whether to allow announcements, when it never has,
// and says when they are off.
func (s *Session) askToNotify() {
	note, warning := platform.Current().Drift.Ask()
	if warning != "" {
		s.ui().Warn(warning)
	}
	if note != "" {
		s.ui().Note(note)
	}
}
