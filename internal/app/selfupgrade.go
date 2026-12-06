package app

import (
	"fmt"
	"os"
	"syscall"

	"github.com/dbaggott/macelium/internal/component"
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

// planSelfUpgrade is plan's part of the self-upgrade, before it compares
// this Mac with the state repo. With macelium outdated and not pinned, and
// stdin and stdout a terminal, it asks what apply asks (askSelfUpgrade);
// otherwise it names a newer macelium and goes on. A failed check warns
// and goes on. After a self-upgrade it asks nothing.
//
// It reports whether plan stops, with its exit status.
func (s *Session) planSelfUpgrade() (int, bool) {
	if os.Getenv("MACELIUM_UPGRADED_FROM") != "" {
		s.printf("\nUpgraded macelium to %s.\n\n", s.Version)
		return 0, false
	}
	u := s.selfUpgrader()
	if u == nil {
		return 0, false
	}
	release, _, err := s.checkSelf(u)
	switch {
	case err != nil:
		s.warn("could not check for a newer macelium: " + err.Error())
		return 0, false
	case release.Newer == "":
		return 0, false
	case release.Pinned || !interactive():
		s.println(availableLine(release))
		return 0, false
	}
	switch s.askSelfUpgrade(u, release, "plan", "") {
	case selfProceed:
		return 0, false
	case selfExit:
		s.println("Stopped before comparing this Mac with the state repo.")
	}
	return 1, true
}

// refuseManifest stops apply on the manifest's refusal. A manifest written
// to a newer contract than this macelium reads is first offered the
// upgrade that would read it, unless this apply is the upgraded one.
func (s *Session) refuseManifest(upgradedFrom string) int {
	if upgradedFrom != "" || !s.newerContract {
		s.printError(s.repoDetail)
		return 1
	}
	status, _ := s.offerSelfUpgrade(s.repoDetail)
	return status
}

// offerSelfUpgrade is apply's self-upgrade step, before it compares this
// Mac with the state repo. With macelium outdated and not pinned, it asks
// whether to upgrade it, which replaces this process with the upgraded
// apply, to go on without upgrading it, holding it back from this run's
// upgrades, or to stop. Pinned, it names the newer release and goes on. A
// failed check warns and goes on.
//
// refusal is the manifest's refusal for its contract, when this macelium
// cannot read the state repo: then only the upgrade goes on, and with none
// to offer, apply stops with the refusal.
//
// It reports whether apply stops, with its exit status.
func (s *Session) offerSelfUpgrade(refusal string) (int, bool) {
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
		return stop(fmt.Sprintf("macelium %s → %s is available, but macelium is pinned. Unpin it (`brew unpin macelium`, and remove `pin: true` from its Brewfile entry if it has one), then run macelium apply again.", release.Installed, release.Newer))
	case release.Pinned:
		s.println(availableLine(release) + ".")
		return 0, false
	}

	switch s.askSelfUpgrade(u, release, "apply", refusal) {
	case selfProceed:
		return 0, false
	case selfExit:
		s.println("No changes made.")
		s.recordEnd("Outcome: no changes made.")
		return 0, true
	}
	return 1, true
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
// replaces this process with the upgraded macelium's cmd, to go on without
// upgrading it, holding it back from this run's upgrades, or to exit. With
// refusal, the manifest's refusal, it offers no going on.
func (s *Session) askSelfUpgrade(u component.SelfUpgrader, release component.Release, cmd, refusal string) selfAnswer {
	upgrade, keep := "Upgrade macelium, then proceed", "Proceed without upgrading"
	choices := []string{upgrade, keep, "Exit"}
	if refusal != "" {
		s.printError(refusal)
		choices = []string{upgrade, "Exit"}
	}
	s.println()
	n, ok := s.choose(availableLine(release)+".", 0, choices...)
	if !ok {
		return selfStopped
	}
	s.record("Self-upgrade: " + availableLine(release) + ". Answer: " + choices[n])
	switch choices[n] {
	case upgrade:
		s.upgradeSelf(u, cmd)
		return selfStopped
	case keep:
		u.HoldSelfBack()
		return selfProceed
	}
	return selfExit
}

// upgradeSelf upgrades macelium through u, then replaces this process with
// the upgraded macelium's cmd, which compares this Mac with the state repo
// itself. It returns, having changed nothing else, only when the upgrade
// fails. MACELIUM_UPGRADED_FROM stops the new command offering the upgrade
// again.
func (s *Session) upgradeSelf(u component.SelfUpgrader, cmd string) {
	upgraded, why := u.UpgradeSelf(s.executor())
	if upgraded == "" {
		if why != "" {
			s.printStopped(why)
		}
		return
	}
	os.Setenv("MACELIUM_UPGRADED_FROM", s.Version)
	err := syscall.Exec(upgraded, []string{upgraded, cmd}, os.Environ())
	s.printStopped("could not run the upgraded macelium: " + err.Error())
}
