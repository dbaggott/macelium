//go:build harness

package app

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/term"
)

// The test build's stand-in for setup's bootstrap, with
// MACELIUM_HARNESS_STUB_SETUP set: it records its call, and whether stdin is a
// terminal, in $STUB_LOG, and takes $STUB_MACELIUM_STATUS as its status.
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

// HarnessBootstrap runs setup's last step on its own: it sets this Mac up
// from the checkout.
func HarnessBootstrap(version, checkout string) int {
	return NewSession("setup", version).Bootstrap(checkout)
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

// HarnessRecordSync records which of this Mac's files are as the state repo
// gives them, as a run of resolve that found nothing to do would, for the
// tests to start from a Mac that was synced.
func HarnessRecordSync() error {
	checkout, err := chezmoiCheckout()
	if err != nil {
		return err
	}
	s := NewSession("", "")
	env := s.env()
	env.Repo = checkout
	return dotfiles.RecordSync(env)
}
