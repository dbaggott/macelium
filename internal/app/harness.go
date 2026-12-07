//go:build harness

package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
)

// The test build's stand-ins for what setup runs, with
// MACELIUM_HARNESS_STUB_SETUP set: each records its call, and whether stdin
// is a terminal, in $STUB_LOG; the bootstrap and the end of a capture take
// $STUB_MACELIUM_STATUS as their status, and the capture writes a repo with macelium.conf and nothing committed, as the
// real one does.
func init() {
	if os.Getenv("MACELIUM_HARNESS_STUB_SETUP") == "" {
		return
	}
	// Unset, it is 0.
	stubStatus := func() (status int) {
		_, _ = fmt.Sscan(os.Getenv("STUB_MACELIUM_STATUS"), &status)
		return status
	}
	bootstrapCheckout = func(s *Session, checkout string) int {
		stubLog("Setting up this Mac from " + checkout)
		return stubStatus()
	}
	finishCapture = func(s *Session, checkout string) bool {
		stubLog("Finishing the capture in " + checkout)
		return stubStatus() == 0
	}
	captureMac = func(s *Session, visibility, path string) (string, string, bool) {
		stubLog(captureHeading(visibility == "PUBLIC", path))
		ok := os.MkdirAll(path, 0o755) == nil &&
			os.WriteFile(filepath.Join(path, "macelium.conf"), []byte("contract 1\n"), 0o644) == nil &&
			exec.Command("git", "init", "-q", "-b", "main", path).Run() == nil
		return "", "", ok
	}
}

// The test build's app check timeout, MACELIUM_HARNESS_APP_CHECK_TIMEOUT
// when set, a duration as time.ParseDuration reads it.
func init() {
	if d, err := time.ParseDuration(os.Getenv("MACELIUM_HARNESS_APP_CHECK_TIMEOUT")); err == nil {
		apps.CheckTimeout = d
	}
}

// The test build's PAM file for Touch ID for sudo,
// MACELIUM_HARNESS_SUDO_LOCAL when set.
func init() {
	if path := os.Getenv("MACELIUM_HARNESS_SUDO_LOCAL"); path != "" {
		macos.SudoLocal = path
	}
}

// The test build's folder that casks install apps in,
// MACELIUM_HARNESS_APPLICATIONS when set.
func init() {
	if path := os.Getenv("MACELIUM_HARNESS_APPLICATIONS"); path != "" {
		brew.Applications = path
	}
}

func stubLog(line string) {
	tty := "no"
	if term.IsTerminal(os.Stdin) {
		tty = "yes"
	}
	f, err := os.OpenFile(os.Getenv("STUB_LOG"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s tty=%s\n", line, tty)
}

// HarnessCapture runs setup's capture step on its own: it captures this
// Mac into a new state repo at path and commits it, with no review, since
// nothing is pushed. visibility is the repo's, as staterepo.Review has it.
func HarnessCapture(version, visibility, path string) int {
	s := NewSession("setup", version)
	if !run.Lookable("gitleaks") {
		s.printError("needs gitleaks to scan the state repo for secrets: brew install gitleaks")
		return 1
	}
	s.repoName = filepath.Base(path)
	name, email, ok := captureMac(s, visibility, path)
	if !ok {
		return 1
	}
	_, err := s.commitCapture(path, &staterepo.Author{Name: name, Email: email}, nil,
		"run macelium setup to commit and push it")
	switch {
	case errors.Is(err, staterepo.ErrFound):
		s.printError("gitleaks found what look like secrets in " + path + ", so nothing was committed")
		return 1
	case err != nil:
		s.printError("committing " + path + " failed: " + err.Error())
		return 1
	}
	s.printf("\nState repo: %s, with one commit and no remote.\n", path)
	return 0
}

// HarnessBootstrap runs setup's last step on its own: it sets this Mac up
// from the checkout.
func HarnessBootstrap(version, checkout string) int {
	return NewSession("setup", version).Bootstrap(checkout)
}

// HarnessFinishCapture runs the end of setup's capture on its own, for a
// checkout that files, paths under the home directory, were captured into
// as they are now.
func HarnessFinishCapture(version, checkout string, files []string) int {
	s := NewSession("setup", version)
	s.capturedFiles = map[string]string{}
	for _, rel := range files {
		s.capturedFiles[rel] = dotfiles.ReadTrimmed(filepath.Join(s.home, rel))
	}
	u := &setup{Session: s, path: checkout, captured: len(files) > 0}
	u.name = "me/state"
	return u.endCapture()
}

// HarnessLoggedStep runs argv as a logged step named name, with its log at
// log and a tick of tick, and returns its exit status and how it recorded
// the step, as "<name>\t<result>".
func HarnessLoggedStep(name, log string, tick time.Duration, argv []string) (int, string) {
	s := NewSession("", "")
	s.tick = tick
	s.useStepLog(log)
	status := s.runLoggedStep(name, command(argv...))
	var results []string
	for _, r := range s.stepResults {
		results = append(results, r.name+"\t"+r.result)
	}
	return status, strings.Join(results, "\n")
}

// HarnessInstallGuard installs the guard hooks into the checkout at repo,
// as bootstrap does, for the tests' state repos, which no bootstrap makes.
func HarnessInstallGuard(repo string) error {
	s := NewSession("", "")
	_, err := guard.NewComponent().Install(s.executor(), &component.Env{Repo: repo})
	return err
}
