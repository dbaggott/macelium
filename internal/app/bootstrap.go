package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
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
func (r *Run) checkFileVault() {
	out, status := run.Output("fdesetup", "status")
	// Its first line only, as it may print more after it.
	if status != 0 || strings.SplitN(out, "\n", 2)[0] != "FileVault is Off." {
		return
	}
	fmt.Fprintf(r.Err, "\n%s\n%s\n%s\n",
		"FYI: Your macOS FileVault is off. Enabling it is generally considered a security",
		"best practice. If you want it, enable it through System Settings. Macelium will",
		"work either way, and you can enable it after this process completes.")
	r.warn("FileVault is off: enable it through System Settings → Privacy & Security → FileVault if you want it.")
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
func (r *Run) connect() bool {
	r.printInitNotes()
	r.ui().Step("Connecting this Mac to " + r.stateRepoName())
	step := "Connect this Mac to " + r.stateRepoName()
	if chezmoi.Init(r.interactive, "--source", r.repo) != 0 {
		r.recordStep(step, "failed")
		r.printStopped("chezmoi init failed")
		return false
	}
	// Every chezmoi command from here on reads the source chezmoi's config
	// names, so another would overwrite this Mac's files with its own.
	if named, err := chezmoiCheckout(); err != nil || !sameDir(named, r.repo) {
		r.recordStep(step, "failed")
		r.printStopped("chezmoi's config does not name "+r.repo+" as its source",
			"Set `sourceDir = {{ .chezmoi.workingTree | quote }}` in the state repo's .chezmoi.toml.tmpl, then run macelium setup again.")
		return false
	}
	r.recordStep(step, "ok")
	r.connected = true
	// The hooks scan commits and pushes made by hand in the checkout. What
	// installing them prints is shown only when one was not installed.
	var out strings.Builder
	switch skipped, err := guard.NewComponent().Install(r.child(&out).executor(), r.env()); {
	case err != nil:
		r.recordFailure("Guard hooks", err.Error())
		r.println(out.String() + "Guard hooks failed: " + err.Error())
	case skipped:
		r.recordStep("Guard hooks", "skipped")
		r.printf("%s", out.String())
	}
	return true
}

// Bootstrap sets up this Mac from the checkout of an existing state repo: it
// reaches the repo, signing in to GitHub when pushing needs that, settles
// the changes never committed in it, connects this Mac to it, starts the drift check, then runs what resolve runs
// (reconcile). setup has offered a newer macelium already. A run that
// exits 0 ends by asking to allow notifications.
func (s *Session) Bootstrap(checkout string) int {
	r := s.newRun()
	status := r.endHistory(r.bootstrap(checkout))
	if status == 0 {
		r.askToNotify()
	}
	return status
}

func (r *Run) bootstrap(checkout string) int {
	r.selfOffered = true
	if !r.openCheckout(checkout) {
		return 1
	}
	// Setup checks it too, but the checks below read it again.
	if !r.requireIgnored() {
		return 1
	}
	if err := r.reachOrSignIn(); err != nil {
		return r.stopBefore(err)
	}
	// Before connecting, whose chezmoi init reads the checkout's files, and
	// recorded in setup's log.
	r.useStepLog(r.setupLog())
	r.runHeader = "macelium " + r.Version + " setup"
	if status, ok := r.settleUncommitted(); !ok {
		return status
	}
	r.checkFileVault()
	if !r.connect() {
		return 1
	}
	r.startDriftCheck()
	end := r.reconcile()
	if end.finished {
		return r.finishSetup()
	}
	if end.quit {
		r.println("This Mac is connected to " + r.stateRepoName() + ". Run `macelium resolve` to go on.")
		if r.failedSteps() > 0 {
			return 1
		}
	}
	return end.status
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

// startDriftCheck starts macelium's drift check, through the state repo's
// entry for it. One it can't start is recorded, in place of an earlier try's
// failure, and the run goes on.
func (r *Run) startDriftCheck() {
	const step = "Starting macelium's drift check"
	r.stepResults = slices.DeleteFunc(r.stepResults, func(res stepResult) bool { return res.name == step })
	if !paths.Exists(r.stateBrewfile) {
		return
	}
	failed := r.failedSteps()
	started, err := brew.StartSelfService(r.executor(), r.env())
	r.driftCheckStarted = started
	if err != nil && r.failedSteps() == failed {
		r.recordFailure(step, err.Error())
	}
}

// finishSetup lists the manual steps and says how setup ended. A drift check
// not started yet is tried again, since the run may have brought what it needs.
func (r *Run) finishSetup() int {
	if !r.driftCheckStarted {
		r.startDriftCheck()
	}
	r.ui().Rule("Manual steps")
	for _, line := range r.remaining() {
		r.println("  - " + line)
	}
	r.printWarnings()
	r.println()
	if r.driftCheckStarted {
		r.println("macelium will check for drift in the background.")
	}
	if r.failedSteps() > 0 {
		r.printFailures()
		return 1
	}
	r.printOutcome("Setup complete")
	return 0
}
