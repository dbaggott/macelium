package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// logsDir returns the folder of macelium's logs. The Homebrew formula's
// service names the drift log in it separately.
func (s *Session) logsDir() string {
	return filepath.Join(s.home, "Library/Logs/macelium")
}

func (s *Session) setupLog() string {
	return filepath.Join(s.logsDir(), "setup.log")
}

// loadSettings reads the settings lists, or returns why it can't.
func (s *Session) loadSettings() (*settings.List, string) {
	recorded, err := ignored.Keys(s.home)
	if err != nil {
		return nil, err.Error()
	}
	return settings.Load(s.stateSettings, settings.LocalList(s.home), recorded)
}

// checkFileVault says so, at once and among the warnings at the end, when
// FileVault is off. It says nothing when fdesetup fails or prints anything
// else.
func (s *Session) checkFileVault() {
	out, status := run.Output("fdesetup", "status")
	// Its first line only, as it may print more after it.
	if status != 0 || strings.SplitN(out, "\n", 2)[0] != "FileVault is Off." {
		return
	}
	fmt.Fprintf(s.Err, "\n%s\n%s\n%s\n",
		"FYI: Your macOS FileVault is off. Enabling it is generally considered a security",
		"best practice. If you want it, enable it through System Settings. Macelium will",
		"work either way, and you can enable it after this process completes.")
	s.warn("FileVault is off: enable it through System Settings → Privacy & Security → FileVault if you want it.")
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

// remaining returns the manual steps, those the machine shows undone first.
func (s *Session) remaining() []string {
	// The shell that ran the bootstrap started before chezmoi wrote its
	// config.
	steps := []string{"Run `exec zsh -l`, so this shell reads its new config."}
	if paths.Exists(s.stateSettings) {
		if l, _ := s.loadSettings(); l != nil {
			for _, note := range macos.SandboxNotes(s.home, l) {
				steps = append(steps, note+".")
			}
		}
	}
	steps = append(steps, "Open each newly installed app once, granting the permissions it asks for.")
	files, _ := filepath.Glob(filepath.Join(s.stateApps, "*", "manual-steps"))
	for _, f := range files {
		if !paths.IsFile(f) {
			continue
		}
		data, _ := os.ReadFile(f)
		for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
			if strings.TrimSpace(line) != "" {
				steps = append(steps, line)
			}
		}
	}
	return append(steps, "Enter license keys, and set login items.")
}

// findBrew puts Homebrew on PATH when it is installed but not there, as a
// new Mac's shell has it before its config does. It fails when there is no
// Homebrew.
func findBrew() bool {
	if run.Lookable("brew") {
		return true
	}
	for _, prefix := range []string{"/opt/homebrew", "/usr/local"} {
		if info, err := os.Stat(prefix + "/bin/brew"); err == nil && info.Mode()&0o111 != 0 {
			os.Setenv("HOMEBREW_PREFIX", prefix)
			os.Setenv("HOMEBREW_CELLAR", prefix+"/Cellar")
			repository := prefix
			if prefix == "/usr/local" {
				repository = prefix + "/Homebrew"
			}
			os.Setenv("HOMEBREW_REPOSITORY", repository)
			os.Setenv("PATH", prefix+"/bin:"+prefix+"/sbin:"+os.Getenv("PATH"))
			return true
		}
	}
	return false
}

// sameDir reports whether a and b are one directory, however each is
// written.
func sameDir(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// openCheckout takes the checkout as the state repo to set this Mac up
// from. It fails, having said why, without a terminal or Homebrew, with a
// chezmoi setup that is not macelium's, or with no state repo there.
func (s *Session) openCheckout(checkout string) bool {
	if !s.requireTerminal() {
		return false
	}
	if !findBrew() {
		s.printError("Homebrew is not installed: see https://brew.sh")
		return false
	}
	dir, err := filepath.Abs(checkout)
	if err == nil {
		dir, err = filepath.EvalSymlinks(dir)
	}
	if err != nil || !paths.IsDir(dir) {
		s.printError("no directory " + checkout)
		return false
	}
	if !s.refuseForeignChezmoi() {
		return false
	}
	s.useCheckout(dir)
	if s.repo == "" {
		s.printError(s.repoDetail)
		return false
	}
	return true
}

// connect connects this Mac to the state repo, through chezmoi's config and
// the checkout's guard hooks, changing none of this Mac's dotfiles, packages
// or settings. It fails, having said why, when chezmoi's config does not
// come to name the checkout; hooks it can't install are only recorded.
func (s *Session) connect() bool {
	s.printInitNotes()
	s.ui().Step("Connecting this Mac to " + s.stateRepoName())
	step := "Connect this Mac to " + s.stateRepoName()
	// The sync record is of the state repo this Mac was connected to: the
	// files another gave it were never in this one, so none is dropped from it.
	previous, err := chezmoiCheckout()
	another := err != nil || !sameDir(previous, s.repo)
	if s.interactive("chezmoi", "init", "--source", s.repo) != 0 {
		s.recordStep(step, "failed")
		s.printStopped("chezmoi init failed")
		return false
	}
	// Every chezmoi command from here on reads the source chezmoi's config
	// names, so another would overwrite this Mac's files with its own.
	if named, err := chezmoiCheckout(); err != nil || !sameDir(named, s.repo) {
		s.recordStep(step, "failed")
		s.printStopped("chezmoi's config does not name "+s.repo+" as its source",
			"Set `sourceDir = {{ .chezmoi.workingTree | quote }}` in the state repo's .chezmoi.toml.tmpl, then run macelium setup again.")
		return false
	}
	if another {
		if err := syncrecord.Forget(s.stateDir()); err != nil {
			s.recordStep(step, "failed")
			s.printStopped("could not delete the record of the state repo this Mac was connected to: " + err.Error())
			return false
		}
	}
	s.recordStep(step, "ok")
	s.connected = true
	// The hooks scan commits and pushes made by hand in the checkout. What
	// installing them prints is shown only when one was not installed.
	var out strings.Builder
	switch skipped, err := guard.NewComponent().Install(s.child(&out).executor(), s.env()); {
	case err != nil:
		s.recordFailure("Guard hooks", err.Error())
		s.println(out.String() + "Guard hooks failed: " + err.Error())
	case skipped:
		s.recordStep("Guard hooks", "skipped")
		s.printf("%s", out.String())
	}
	return true
}

// Bootstrap sets up this Mac from the checkout of an existing state repo: it
// reaches the repo, signing in to GitHub when pushing needs that, settles
// the changes never committed in it, connects this Mac to it, starts the drift check, then runs what resolve runs
// (reconcile). setup has offered a newer macelium already. A run that
// exits 0 ends by asking to allow notifications.
func (s *Session) Bootstrap(checkout string) int {
	status := s.endHistory(s.bootstrap(checkout))
	if status == 0 {
		s.askToNotify()
	}
	return status
}

func (s *Session) bootstrap(checkout string) int {
	s.selfOffered = true
	if !s.openCheckout(checkout) {
		return 1
	}
	// Setup checks it too, but the checks below read it again.
	if !s.requireIgnored() {
		return 1
	}
	if err := s.reachOrSignIn(); err != nil {
		return s.stopBefore(err)
	}
	// Before connecting, whose chezmoi init reads the checkout's files, and
	// recorded in setup's log.
	s.useStepLog(s.setupLog())
	s.runHeader = "macelium " + s.Version + " setup"
	if status, ok := s.settleUncommitted(); !ok {
		return status
	}
	s.checkFileVault()
	if !s.connect() {
		return 1
	}
	s.startDriftCheck()
	end := s.reconcile()
	if end.finished {
		return s.finishSetup()
	}
	if end.quit {
		s.println("This Mac is connected to " + s.stateRepoName() + ". Run `macelium resolve` to go on.")
		if s.failedSteps() > 0 {
			return 1
		}
	}
	return end.status
}

// failedSteps counts the steps that failed.
func (s *Session) failedSteps() int {
	n := 0
	for _, r := range s.stepResults {
		if r.result == "failed" {
			n++
		}
	}
	return n
}

// startDriftCheck starts macelium's drift check, through the state repo's
// entry for it. One it can't start is recorded, in place of an earlier try's
// failure, and the run goes on.
func (s *Session) startDriftCheck() {
	const step = "Starting macelium's drift check"
	s.stepResults = slices.DeleteFunc(s.stepResults, func(r stepResult) bool { return r.name == step })
	if !paths.Exists(s.stateBrewfile) {
		return
	}
	failed := s.failedSteps()
	started, err := brew.StartSelfService(s.executor(), s.env())
	s.driftCheckStarted = started
	if err != nil && s.failedSteps() == failed {
		s.recordFailure(step, err.Error())
	}
}

// finishSetup lists the manual steps and says how setup ended. A drift check
// not started yet is tried again, since the run may have brought what it needs.
func (s *Session) finishSetup() int {
	if !s.driftCheckStarted {
		s.startDriftCheck()
	}
	s.ui().Rule("Manual steps")
	for _, line := range s.remaining() {
		s.println("  - " + line)
	}
	s.printWarnings()
	s.println()
	if s.driftCheckStarted {
		s.println("macelium will check for drift in the background.")
	}
	if s.failedSteps() > 0 {
		s.printFailures()
		return 1
	}
	s.printOutcome("Setup complete")
	return 0
}
