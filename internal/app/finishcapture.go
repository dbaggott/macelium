package app

import (
	"path/filepath"
	"slices"

	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/run"
)

// FinishCapture connects this Mac to the state repo just pushed from it, so
// that apply finds it, then makes the files this run captured match it and
// starts macelium's drift check. It upgrades nothing and asks nothing of its
// own. It returns false when this Mac was not connected, having said why; a
// later step that fails is recorded, for apply to make good.
func (s *Session) FinishCapture(checkout string) bool {
	if !s.openCheckout(checkout) {
		return false
	}
	s.checkFileVault()
	if !s.connect() {
		return false
	}
	s.syncCaptured()
	failed := s.failedSteps()
	started, err := brew.StartSelfService(s.executor(), s.env())
	s.driftCheckStarted = started
	if err != nil && s.failedSteps() == failed {
		s.recordStep("Drift check", "failed")
		s.println("Could not start macelium's drift check: " + err.Error())
	}
	s.printWarnings()
	s.recordEnd("Outcome: capture finished.")
	return true
}

// syncCaptured writes the files this run captured as the state repo has
// them: loading their .local file, and without the secrets moved there. It
// leaves to apply, which asks, a file changed since it was captured.
func (s *Session) syncCaptured() {
	var targets, synced []string
	for rel, content := range s.capturedFiles {
		if on, why := dotfiles.TargetsOf(s.home, rel); why == "" && dotfiles.ReadTrimmed(filepath.Join(s.home, rel)) == content {
			targets = append(targets, on...)
			synced = append(synced, rel)
		}
	}
	if len(targets) == 0 {
		return
	}
	slices.Sort(targets)
	args := append([]string{"apply", "--force", "--recursive=false"}, targets...)
	if out, status := run.Capture(nil, "chezmoi", args...); status != 0 {
		s.recordStep("Captured files", "failed")
		s.println(run.Failure("chezmoi apply", out, status))
		return
	}
	for _, rel := range synced {
		delete(s.capturedFiles, rel)
	}
	s.syncedFiles = synced
}
