package app

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/machine"
	"github.com/dbaggott/macelium/internal/runlock"
	"github.com/dbaggott/macelium/internal/term"
)

// selfUpgrader returns the component through which macelium upgrades
// itself, or nil when no component does.
func (s *Session) selfUpgrader() component.SelfUpgrader {
	for _, c := range s.components {
		if u, ok := c.(component.SelfUpgrader); ok {
			return u
		}
	}
	return nil
}

// checkSelf updates what is known of new releases, then reads macelium's
// own, returning why the update failed and why the read did.
func (s *Session) checkSelf(u component.SelfUpgrader) (release component.Release, updateFailed string, err error) {
	s.withSpinner("Checking for a newer macelium", func() {
		updateFailed = u.UpdateReleases()
		release, err = u.SelfRelease()
	})
	if release.Installed == "" {
		release.Installed = s.Version
	}
	return release, updateFailed, err
}

// availableLine names the newer release, and the pin that holds macelium
// back from it.
func availableLine(r component.Release) string {
	line := fmt.Sprintf("macelium %s → %s available", r.Installed, r.Newer)
	if r.Pinned {
		line += ", pinned; consider upgrading"
	}
	return line
}

// upgradedFrom returns the version this run's command upgraded macelium
// from before running it again, or "". After an upgrade it says so, and
// settles that this run offers no other.
func (s *Session) upgradedFrom() string {
	from := os.Getenv("MACELIUM_UPGRADED_FROM")
	if from != "" {
		s.printf("\nUpgraded macelium to %s.\n\n", s.Version)
		s.selfOffered = true
	}
	return from
}

// offerNewer is the self-upgrade of a command that can go on without it:
// with macelium outdated and not pinned, and stdin and stdout a terminal, it
// asks what resolve asks (askSelfUpgrade), argv the command to run again;
// otherwise it names a newer macelium and goes on. A failed check warns and
// goes on. After a self-upgrade it asks nothing.
func (s *Session) offerNewer(argv ...string) selfAnswer {
	if s.upgradedFrom() != "" {
		return selfProceed
	}
	u := s.selfUpgrader()
	if u == nil {
		return selfProceed
	}
	release, _, err := s.checkSelf(u)
	switch {
	case err != nil:
		s.warn("could not check for a newer macelium: " + err.Error())
		return selfProceed
	case release.Newer == "":
		return selfProceed
	case release.Pinned || !interactive():
		s.println(availableLine(release))
		return selfProceed
	}
	return s.askSelfUpgrade(u, release, argv, "")
}

// diffSelfUpgrade is diff's part of the self-upgrade, before it compares
// this Mac with the state repo. It reports whether diff stops, with its exit
// status.
func (s *Session) diffSelfUpgrade() (int, bool) {
	switch s.offerNewer("diff") {
	case selfProceed:
		return 0, false
	case selfExit:
		s.println("Stopped before comparing this Mac with the state repo.")
	}
	return 1, true
}

// setupSelfUpgrade is setup's, before its first question, args being
// setup's. install.sh, which has just upgraded macelium, has it skipped with
// MACELIUM_SKIP_SELF_UPGRADE, and so does a Mac with no Homebrew. It reports
// whether setup stops, with its exit status.
func (s *Session) setupSelfUpgrade(args []string) (int, bool) {
	s.selfOffered = true
	if os.Getenv("MACELIUM_SKIP_SELF_UPGRADE") != "" || !findBrew() {
		return 0, false
	}
	switch s.offerNewer(append([]string{"setup"}, args...)...) {
	case selfProceed:
		return 0, false
	case selfExit:
		s.println("No changes made.")
		return 0, true
	}
	return 1, true
}

// refuseManifest stops a command on the manifest's refusal, as
// refuseContract does.
func (s *Session) refuseManifest(argv []string) int {
	return s.refuseContract(s.repoDetail, s.newerContract, argv)
}

// RefuseMachineContract stops a command that reads or writes this Mac's own
// files, before it does, when the contract they are written to can't be
// read, as refuseContract does. It reports whether the command stops, with
// its exit status.
func (s *Session) RefuseMachineContract(argv []string) (int, bool) {
	if _, err := machine.ReadContract(s.home); err != nil {
		return s.refuseContract(err.Error(), errors.As(err, new(machine.NewerContractError)), argv), true
	}
	return 0, false
}

// refuseContract stops a command on refusal, a contract's. One refused for
// being newer than this macelium reads is first offered, on a terminal, the
// upgrade that would read it, after which the upgraded macelium runs argv,
// unless this run has settled that already.
func (s *Session) refuseContract(refusal string, newer bool, argv []string) int {
	if s.selfOffered || !newer || !interactive() {
		s.printError(refusal)
		return 1
	}
	status, _ := s.offerSelfUpgrade(refusal, argv)
	return status
}

// offerSelfUpgrade is resolve's self-upgrade step, before it compares this
// Mac with the state repo, and that of a command refusing a contract. With
// macelium outdated and not pinned, it asks whether to upgrade it, which
// replaces this process with the upgraded macelium running argv, to go on
// without upgrading it, holding it back from this run's upgrades, or to
// stop. Pinned, it names the newer release and goes on. A failed check warns
// and goes on.
//
// refusal is a contract's refusal, when this macelium can't read the state
// repo or this Mac's own files: then only the upgrade goes on, and with none
// to offer, the command stops with the refusal.
//
// It reports whether the command stops, with its exit status.
func (s *Session) offerSelfUpgrade(refusal string, argv []string) (int, bool) {
	s.selfOffered = true
	u := s.selfUpgrader()
	if u == nil {
		if refusal != "" {
			s.printError(refusal)
			return 1, true
		}
		return 0, false
	}
	release, updateFailed, err := s.checkSelf(u)
	stop := func(why string) (int, bool) {
		s.printError(refusal)
		fmt.Fprintln(s.Err, why)
		return 1, true
	}
	switch {
	case err != nil && refusal != "":
		return stop("No newer macelium is known to be available: the check for one failed: " + err.Error())
	case err != nil:
		s.warn("could not check for a newer macelium: " + err.Error())
		return 0, false
	case release.Newer == "" && refusal != "" && updateFailed != "":
		return stop("No newer macelium is available as of Homebrew's last update: brew update failed: " + updateFailed)
	case release.Newer == "" && refusal != "":
		return stop("No newer macelium is available.")
	case release.Newer == "":
		return 0, false
	case release.Pinned && refusal != "":
		return stop(fmt.Sprintf("macelium %s → %s is available, but macelium is pinned. Unpin it (`brew unpin macelium`, and remove `pin: true` from its Brewfile entry if it has one), then run macelium %s again.", release.Installed, release.Newer, shellWords(argv)))
	case release.Pinned:
		s.println(availableLine(release) + ".")
		return 0, false
	}

	switch s.askSelfUpgrade(u, release, argv, refusal) {
	case selfProceed:
		return 0, false
	case selfExit:
		s.println("No changes made.")
		s.recordEnd("Outcome: no changes made.")
		return 0, true
	}
	return 1, true
}

// shellWords returns argv as the shell would take it back.
func shellWords(argv []string) string {
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = shellQuote(arg)
	}
	return strings.Join(quoted, " ")
}

// selfAnswer is how the self-upgrade's question was answered.
type selfAnswer int

const (
	// selfProceed goes on without upgrading, macelium held back.
	selfProceed selfAnswer = iota
	// selfStopped is no answer, or an upgrade that failed, having said why.
	selfStopped
	selfExit
)

// askSelfUpgrade asks whether to upgrade macelium to release, which
// replaces this process with the upgraded macelium run with argv, to go on without
// upgrading it, holding it back from this run's upgrades, or to exit. With
// refusal, a contract's refusal, it offers no going on.
func (s *Session) askSelfUpgrade(u component.SelfUpgrader, release component.Release, argv []string, refusal string) selfAnswer {
	const upgrade, keep = "Upgrade macelium, then proceed", "Proceed without upgrading"
	choices := []term.Choice{{Label: upgrade, Key: 'u'}, {Label: keep, Key: 'p'}, {Label: "Exit", Key: 'x'}}
	if refusal != "" {
		s.printError(refusal)
		choices = slices.Delete(choices, 1, 2)
	}
	n, ok := s.pickOrStop(term.Menu{Question: availableLine(release) + ".", Choices: choices})
	if !ok {
		return selfStopped
	}
	answer := choices[n].Label
	s.record("Self-upgrade: " + availableLine(release) + ". Answer: " + answer)
	switch answer {
	case upgrade:
		s.upgradeSelf(u, argv)
		return selfStopped
	case keep:
		u.HoldSelfBack()
		return selfProceed
	}
	return selfExit
}

// upgradeSelf upgrades macelium through u, then replaces this process with
// the upgraded macelium run with argv. It returns, having changed nothing
// else, only when the upgrade fails. MACELIUM_UPGRADED_FROM stops the new
// command offering the upgrade again.
func (s *Session) upgradeSelf(u component.SelfUpgrader, argv []string) {
	upgraded, why := u.UpgradeSelf(s.executor())
	if upgraded == "" {
		if why != "" {
			s.printStopped(why)
		}
		return
	}
	os.Setenv("MACELIUM_UPGRADED_FROM", s.Version)
	// The exec releases macelium's lock, whose descriptor closes on exec, and
	// the upgraded run takes it as its own, so it must not read itself as
	// started by the holder.
	_ = os.Unsetenv(runlock.HolderVar)
	err := syscall.Exec(upgraded, append([]string{upgraded}, argv...), os.Environ())
	s.printStopped("could not run the upgraded macelium: " + err.Error())
}
