package app

import "github.com/dbaggott/macelium/internal/component/macos"

// Settings writes the macOS settings that differ from the list, the state
// repo's unless file names another, without asking. With the state repo's,
// it leaves those adopted for every Mac whose pull request is pending.
func (s *Session) Settings(file string) int {
	m := macos.NewComponent()
	m.File = file
	if file == "" {
		s.findCheckout()
		m.Leave = s.pendingKeys()
	}
	if err := m.Write(s.executor(), s.env(), true); err != nil {
		s.printStopped(err.Error())
		return 1
	}
	s.printWarnings()
	switch {
	case m.Skipped():
		s.printOutcome("No settings list in the state repo")
	case m.Written():
		s.printOutcome("macOS settings applied")
	default:
		s.printOutcome("No macOS settings differ")
	}
	return 0
}
