package app

import "github.com/dbaggott/macelium/internal/platform"

// clearNotifications takes back what the scheduled check announced.
func (s *Session) clearNotifications() {
	if failure := platform.Current().Drift.Clear(); failure != "" {
		s.ui().Warn("Couldn't clear notifications: " + failure)
	}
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
