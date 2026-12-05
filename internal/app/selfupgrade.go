package app

import (
	"fmt"
	"os"
	"strconv"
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

// noteSelfUpgrade is plan's part of the self-upgrade: it names a newer
// macelium, asking nothing.
func (s *Session) noteSelfUpgrade() {
	u := s.selfUpgrader()
	if u == nil {
		return
	}
	release, _, err := s.checkSelf(u)
	switch {
	case err != nil:
		s.warn("could not check for a newer macelium: " + err.Error())
	case release.Newer != "":
		s.println(availableLine(release))
	}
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

	upgrade, keep := "Upgrade macelium, then proceed", "Proceed without upgrading"
	choices := []string{upgrade, keep, "Exit"}
	if refusal != "" {
		s.printError(refusal)
		choices = []string{upgrade, "Exit"}
	}
	s.println()
	answer, ok := s.choose(availableLine(release)+".", "1", choices...)
	if !ok {
		return 1, true
	}
	n, _ := strconv.Atoi(answer)
	s.record("Self-upgrade: " + availableLine(release) + ". Answer: " + choices[n-1])
	switch choices[n-1] {
	case upgrade:
		s.upgradeSelf(u)
		return 1, true
	case keep:
		u.HoldSelfBack()
		return 0, false
	}
	s.println("No changes made.")
	s.recordEnd("Outcome: no changes made.")
	return 0, true
}

// upgradeSelf upgrades macelium through u, then replaces this process with
// the upgraded command's apply, which compares this Mac with the state repo
// itself. It returns, having changed nothing else, only when the upgrade
// fails. MACELIUM_UPGRADED_FROM stops the new apply offering the upgrade
// again.
func (s *Session) upgradeSelf(u component.SelfUpgrader) {
	upgraded, why := u.UpgradeSelf(s.executor())
	if upgraded == "" {
		if why != "" {
			s.printStopped(why)
		}
		return
	}
	os.Setenv("MACELIUM_UPGRADED_FROM", s.Version)
	err := syscall.Exec(upgraded, []string{upgraded, "apply"}, os.Environ())
	s.printStopped("could not run the upgraded macelium: " + err.Error())
}
