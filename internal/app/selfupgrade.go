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
	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/runlock"
	"github.com/dbaggott/macelium/internal/term"
)

// selfUpgrader returns what macelium upgrades itself through: a component,
// or else, in a release's build, the platform's. It is nil when there is
// neither.
func (r *Run) selfUpgrader() component.SelfUpgrader {
	for _, c := range r.components {
		if u, ok := c.(component.SelfUpgrader); ok {
			return u
		}
	}
	if r.upgrader == nil && releaseBuild() {
		if newUpgrader := platform.Current().SelfUpgrader; newUpgrader != nil {
			r.upgrader = newUpgrader(r.home, r.Version)
		}
	}
	return r.upgrader
}

// selfCheck is a check for a newer macelium: the release it read, why
// updating what is known of new releases failed, and why the read did.
type selfCheck struct {
	release      component.Release
	updateFailed string
	err          error
}

// checkSelf updates what is known of new releases, then reads macelium's
// own, returning why the update failed and why the read did. A run checks
// once, and a second offer reuses what the first found.
func (r *Run) checkSelf(u component.SelfUpgrader) (release component.Release, updateFailed string, err error) {
	if c := r.selfCheck; c != nil {
		return c.release, c.updateFailed, c.err
	}
	r.withSpinner("Checking for a newer macelium", func() {
		updateFailed = u.UpdateReleases()
		release, err = u.SelfRelease()
	})
	if release.Installed == "" {
		release.Installed = r.Version
	}
	r.selfCheck = &selfCheck{release: release, updateFailed: updateFailed, err: err}
	return release, updateFailed, err
}

// exitEnding is how a run ends when the operator exits at the
// self-upgrade's question: its exit status and closing line.
type exitEnding struct {
	status int
	line   string
}

// noChangesMade is the exit of a command that ends well having changed
// nothing, as resolve and setup do.
var noChangesMade = exitEnding{0, "No changes made."}

// endAtExit ends the run as the operator exiting at the self-upgrade's
// question ends it.
func (r *Run) endAtExit() {
	r.recordEnd("Outcome: no changes made.")
	r.endWith(r.atExit.status, r.atExit.line)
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
func (r *Run) upgradedFrom() string {
	from := os.Getenv("MACELIUM_UPGRADED_FROM")
	if from != "" {
		r.printf("\nUpgraded macelium to %s.\n\n", r.Version)
		r.noSelfUpgrade = true
	}
	return from
}

// offerNewer is the self-upgrade of a command that can go on without it:
// with macelium outdated and not pinned, and stdin and stdout a terminal, it
// asks what resolve asks (askSelfUpgrade), argv the command to run again;
// otherwise it names a newer macelium and goes on. A failed check warns and
// goes on. A run that offers no upgrade asks nothing.
func (r *Run) offerNewer(argv ...string) selfAnswer {
	if r.noSelfUpgrade {
		return selfProceed
	}
	u := r.selfUpgrader()
	if u == nil {
		return selfProceed
	}
	release, _, err := r.checkSelf(u)
	switch {
	case err != nil:
		r.warn("could not check for a newer macelium: " + err.Error())
		return selfProceed
	case release.Newer == "":
		return selfProceed
	case release.Pinned || !interactive():
		r.println(availableLine(release))
		return selfProceed
	}
	return r.askSelfUpgrade(u, release, argv, "")
}

// diffSelfUpgrade is diff's self-upgrade, in its PreFlight once it has found
// this Mac was set up. It reports whether diff stops.
func (r *Run) diffSelfUpgrade() bool {
	switch r.offerNewer(r.argv...) {
	case selfProceed:
		return false
	case selfExit:
		r.endAtExit()
		return true
	}
	r.stopWith(1)
	return true
}

// setupSelfUpgrade is setup's, before its first question, args being
// setup's. install.sh, which has just upgraded macelium, has it skipped with
// MACELIUM_SKIP_SELF_UPGRADE, and so does a machine that lacks what the
// platform needs. It reports whether setup stops.
func (r *Run) setupSelfUpgrade() bool {
	if os.Getenv("MACELIUM_SKIP_SELF_UPGRADE") != "" || platform.Current().Unmet() != "" {
		r.noSelfUpgrade = true
		return false
	}
	r.upgradedFrom()
	switch r.offerNewer(r.argv...) {
	case selfProceed:
		return false
	case selfExit:
		r.endAtExit()
		return true
	}
	r.stopWith(1)
	return true
}

// refuseManifest stops a command on the manifest's refusal, as
// refuseContract does.
func (r *Run) refuseManifest() {
	r.refuseContract(r.repoDetail, r.newerContract)
}

// Gate is what every command that reads or writes this Mac's own files
// passes before it starts: macelium's lock, when the command locks, then this
// Mac's contract (refuseMachineContract). A command it stops exits
// didNotStart, but for one that found another macelium running with no
// terminal, which exits lockBusy. It reports whether the command stops, with
// its exit status. An upgrade it offers runs argv.
func (s *Session) Gate(locks bool, argv []string) (int, bool) {
	if locks {
		if code, stop := s.LockRun(); stop {
			if code != lockBusy {
				code = didNotStart
			}
			return code, true
		}
	}
	if s.refuseMachineContract(argv) {
		return didNotStart, true
	}
	return 0, false
}

// refuseMachineContract stops a command that reads or writes this Mac's own
// files, before it does, when the contract they are written to can't be
// read, as refuseContract does, printing why. It reports whether the command
// stops.
func (s *Session) refuseMachineContract(argv []string) bool {
	r := s.newRun()
	r.argv = argv
	if _, err := machine.ReadContract(r.home); err != nil {
		r.refuseContract(err.Error(), errors.As(err, new(machine.NewerContractError)))
		r.ended(didNotStart)
		return true
	}
	return false
}

// refuseContract stops a command on refusal, a contract's. One refused for
// being newer than this macelium reads is first offered, on a terminal, the
// upgrade that would read it, after which the upgraded macelium runs the
// run's argv, unless the run offers no upgrade. Declining an earlier offer
// in the run does not settle this one, which offers no going on.
func (r *Run) refuseContract(refusal string, newer bool) {
	if r.noSelfUpgrade || !newer || !interactive() {
		r.refuse(refusal)
		return
	}
	r.offerSelfUpgrade(refusal)
}

// offerSelfUpgrade is resolve's self-upgrade, in its PreFlight once it has
// found this Mac was set up, and that of a command refusing a contract. With
// macelium outdated and not pinned, it asks whether to upgrade it, which
// replaces this process with the upgraded macelium running the run's argv, to go on
// without upgrading it, holding it back from this run's upgrades, or to
// stop. Pinned, it names the newer release and goes on. A failed check warns
// and goes on.
//
// refusal is a contract's refusal, when this macelium can't read the state
// repo or this Mac's own files: then only the upgrade goes on, and with none
// to offer, the command stops with the refusal.
//
// It reports whether the command stops.
func (r *Run) offerSelfUpgrade(refusal string) bool {
	u := r.selfUpgrader()
	if u == nil {
		if refusal != "" {
			r.refuse(refusal)
			return true
		}
		return false
	}
	release, updateFailed, err := r.checkSelf(u)
	stop := func(why string) bool {
		r.refuse(refusal, why)
		return true
	}
	switch {
	case err != nil && refusal != "":
		return stop("No newer macelium is known to be available: the check for one failed: " + err.Error())
	case err != nil:
		r.warn("could not check for a newer macelium: " + err.Error())
		return false
	case release.Newer == "" && refusal != "" && updateFailed != "":
		return stop("No newer macelium is available as of Homebrew's last update: brew update failed: " + updateFailed)
	case release.Newer == "" && refusal != "":
		return stop("No newer macelium is available.")
	case release.Newer == "":
		return false
	case release.Pinned && refusal != "":
		return stop(fmt.Sprintf("macelium %s → %s is available, but macelium is pinned. Unpin it (`brew unpin macelium`, and remove `pin: true` from its Brewfile entry if it has one), then run macelium %s again.", release.Installed, release.Newer, run.HideCredentials(shellWords(r.argv))))
	case release.Pinned:
		r.println(availableLine(release) + ".")
		return false
	}

	switch r.askSelfUpgrade(u, release, r.argv, refusal) {
	case selfProceed:
		return false
	case selfExit:
		r.endAtExit()
		return true
	}
	r.stopWith(1)
	return true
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
func (r *Run) askSelfUpgrade(u component.SelfUpgrader, release component.Release, argv []string, refusal string) selfAnswer {
	const upgrade, keep = "Upgrade macelium, then proceed", "Proceed without upgrading"
	choices := []term.Choice{{Label: upgrade, Key: 'u'}, {Label: keep, Key: 'p'}, {Label: "Exit", Key: 'x'}}
	if refusal != "" {
		r.printError(refusal)
		choices = slices.Delete(choices, 1, 2)
	}
	n, ok := r.pickOrStop(term.Menu{Question: availableLine(release) + ".", Choices: choices})
	if !ok {
		return selfStopped
	}
	answer := choices[n].Label
	r.record("Self-upgrade: " + availableLine(release) + ". Answer: " + answer)
	switch answer {
	case upgrade:
		r.upgradeSelf(u, argv)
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
func (r *Run) upgradeSelf(u component.SelfUpgrader, argv []string) {
	upgraded, why := u.UpgradeSelf(r.executor())
	if upgraded == "" {
		if why != "" {
			r.stopFor(why)
		}
		return
	}
	os.Setenv("MACELIUM_UPGRADED_FROM", r.Version)
	// The exec releases macelium's lock, whose descriptor closes on exec, and
	// the upgraded run takes it as its own, so it must not read itself as
	// started by the holder.
	_ = os.Unsetenv(runlock.HolderVar)
	err := syscall.Exec(upgraded, append([]string{upgraded}, argv...), os.Environ())
	r.stopFor("could not run the upgraded macelium: " + err.Error())
}
