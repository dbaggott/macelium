package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/wording"
)

// logsDir returns the folder of macelium's logs.
func (s *Session) logsDir() string {
	return filepath.Join(s.home, platform.Current().Logs)
}

func (s *Session) setupLog() string {
	return filepath.Join(s.logsDir(), "setup.log")
}

// notePlatform says what the platform has to say of connecting the machine, at
// once and among the warnings at the end.
func (r *Run) notePlatform() {
	lines, warning := platform.Current().ConnectNote()
	if len(lines) > 0 {
		fmt.Fprintf(r.Err, "\n%s\n", strings.Join(lines, "\n"))
	}
	r.warn(warning)
}

// printInitNotes prints the state repo's notes on chezmoi init's questions,
// before chezmoi asks them on a machine that has no chezmoi config yet.
func (s *Session) printInitNotes() {
	if s.stateInitNotes == "" || !paths.IsFile(s.stateInitNotes) || s.chezmoiConfigFile() != "" {
		return
	}
	data, _ := os.ReadFile(s.stateInitNotes)
	s.printf("%s", data)
}

// sameDir reports whether a and b are one directory, however each is
// written.
func sameDir(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// connectThisMac is Connect's step for a new connection: it says what the
// platform has to say first (notePlatform), then connects this Mac to the state
// repo, through chezmoi's config and the checkout's guard hooks, changing none
// of this Mac's dotfiles, packages or settings, and starts the drift check. It
// fails, having recorded why, when chezmoi's config does not come to name
// the checkout; hooks it can't install, or a drift check it can't start, are
// only recorded.
func (r *Run) connectThisMac() bool {
	r.notePlatform()
	r.printInitNotes()
	r.ui().Step(wording.Fill("Connecting this {machine} to ") + r.stateRepoName())
	step := wording.Fill("Connect this {machine} to ") + r.stateRepoName()
	if chezmoi.Init(r.interactive, "--source", r.repo) != 0 {
		r.recordStep(step, "failed")
		r.stopFor("chezmoi init failed")
		return false
	}
	// Every chezmoi command from here on reads the source chezmoi's config
	// names, so another would overwrite this Mac's files with its own.
	if named, err := chezmoiCheckout(); err != nil || !sameDir(named, r.repo) {
		r.recordStep(step, "failed")
		r.stopFor("chezmoi's config does not name "+r.repo+" as its source",
			"Set `sourceDir = {{ .chezmoi.workingTree | quote }}` in the state repo's .chezmoi.toml.tmpl, then run macelium setup again.")
		return false
	}
	r.recordStep(step, "ok")
	r.connected = true
	// The hooks scan commits and pushes made by hand in the checkout. What
	// installing them prints is shown only when one was not installed.
	var out strings.Builder
	switch skipped, err := guard.New(platform.Current().GuardPath).Install(r.child(&out).executor(), r.env()); {
	case err != nil:
		r.recordFailure("Guard hooks", err.Error())
		r.println(out.String() + "Guard hooks failed: " + err.Error())
	case skipped:
		r.recordStep("Guard hooks", "skipped")
		r.printf("%s", out.String())
	}
	r.startDriftCheck()
	return true
}

// failedSteps counts the steps that failed.
func (r *Run) failedSteps() int {
	n := 0
	for _, res := range r.stepResults {
		if res.result == "failed" {
			n++
		}
	}
	return n
}

// startDriftCheck starts macelium's drift check, where the platform has one to
// start. One it can't start is recorded, in place of an earlier try's
// failure, and the run goes on.
func (r *Run) startDriftCheck() {
	const step = "Starting macelium's drift check"
	r.stepResults = slices.DeleteFunc(r.stepResults, func(res stepResult) bool { return res.name == step })
	failed := r.failedSteps()
	started, err := platform.Current().StartDriftCheck(r.executor(), r.env())
	r.driftCheckStarted = started
	if err != nil && r.failedSteps() == failed {
		r.recordFailure(step, err.Error())
	}
}
