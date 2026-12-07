package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
)

func (s *Session) applyLog() string {
	return filepath.Join(s.home, "Library/Logs/macelium-apply.log")
}

// interactive runs a command on the terminal, which its prompts need, and
// returns its exit status.
func (s *Session) interactive(name string, args ...string) int {
	cmd := run.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, s.Out, s.Err
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		fmt.Fprintf(s.Err, "%s: command not found\n", name)
	}
	return run.Status(err)
}

// Apply offers a newer macelium first (selfupgrade.go), then compares this
// Mac with the state repo, and goes through what differs (triage). Once it
// has the go-ahead it carries out the decisions (triage.go).
func (s *Session) Apply() int {
	if !s.requireTerminal() {
		return 1
	}
	upgradedFrom := os.Getenv("MACELIUM_UPGRADED_FROM")
	s.useStepLog(s.applyLog())
	s.runHeader = "macelium " + s.Version + " apply"
	if upgradedFrom != "" {
		s.printf("\nUpgraded macelium to %s.\n\n", s.Version)
		s.runHeader += ", upgraded from " + upgradedFrom
	}
	s.findCheckout()
	if s.manifestFailed {
		return s.refuseManifest(upgradedFrom)
	}
	if s.repo == "" {
		return s.refuseMissingCheckout()
	}
	if !s.requireIgnored() {
		return 1
	}
	// A state repo that would refuse the push stops apply before anything
	// changes, whether or not this run adopts anything. The check says
	// nothing of itself, so it runs under the fetch's spinner.
	var blocked *blockedError
	s.withSpinner("Fetching the state repo", func() {
		if blocked = s.checkoutBlocked(); blocked == nil {
			s.runChecks(true, component.Checkout)
		}
	})
	if blocked != nil {
		s.stopBlocked(blocked, "Nothing was changed. Fix the repo, then run macelium apply again.")
		return 1
	}
	if !s.updateCheckout() {
		return 1
	}
	if s.manifestFailed {
		return s.refuseManifest(upgradedFrom)
	}
	if upgradedFrom == "" {
		if status, stop := s.offerSelfUpgrade(""); stop {
			return status
		}
	}
	s.withSpinner("Comparing this machine with the state repo", func() { s.runChecks(true, component.Machine) })
	_, warnings := s.planSections()
	if s.failedChecks() != "" {
		s.printFailedChecks()
		s.printPlanWarnings(warnings)
		s.println("\nNo changes made.")
		return 1
	}
	t, status, ok := s.triage(s.triageEntries(), warnings)
	if !ok {
		return status
	}
	if t.upgrade() && len(t.heldBack) > 0 {
		s.holdBack(t.heldBack)
	}
	if status := s.execute(t.decisions, t.upgrade()); status != 0 {
		return status
	}
	s.printWarnings()
	s.println()
	// A step whose failure stops apply has stopped it already.
	if n := s.failedSteps(); n > 0 {
		s.printf("Apply finished with %d failed: fix what is shown above, or in %s, and run `macelium apply` again.\n", n, s.stepLog)
		s.recordEnd(fmt.Sprintf("Outcome: %d failed.", n))
		return 1
	}
	s.printOutcome("Apply complete")
	return 0
}

// updateCheckout offers each Updater's update of the checkout, loading the
// manifest again after one that changed it. It fails when an update did.
func (s *Session) updateCheckout() bool {
	x := s.executor()
	for _, c := range s.components {
		u, ok := c.(component.Updater)
		if !ok {
			continue
		}
		changed, ok := u.Update(x, s.env())
		if !ok {
			return false
		}
		if changed {
			// The update may change the manifest.
			s.useCheckout(s.repo)
		}
	}
	return true
}

// triaged is what triage's questions decided: an entry's decisions, and
// the upgrades chosen and held back.
type triaged struct {
	decisions          []decision
	upgrades, heldBack []component.Item
	// nothing is a Mac with nothing to decide or run.
	nothing bool
	// changes is whether some decision or upgrade is to be carried out.
	// Without one, setup's go-ahead is for its second apps check alone.
	changes bool
}

// upgrade reports whether brew bundle may upgrade: some upgrade was chosen.
func (t triaged) upgrade() bool { return len(t.upgrades) > 0 }

// triage says in a line what differs, goes through it, a section at a time
// (sections.go) or as setup has it (setupDecide), asks about the upgrades,
// and asks to go ahead.
// ok is false when nothing is to run, with status the exit status, having
// said why.
func (s *Session) triage(entries []entry, warnings []string) (t triaged, status int, ok bool) {
	secs, silent := sections(entries)
	upgrades := s.upgradeItems()
	s.readDiffs(secs)
	differs := len(secs)+len(silent)+len(upgrades) > 0
	recheck := s.setup != nil && s.setup.recheckApps
	line := s.overview(secs, silent, len(upgrades))
	s.println()
	switch {
	case differs:
		s.println(line)
	case recheck:
		s.println(strings.TrimSpace("Nothing else to apply. " + line))
	case line != "":
		// Only a Summarizer's sentence, such as the commits the checkout lacks.
		s.println("Nothing to apply. " + line)
	default:
		s.println(noChangesLine)
	}
	s.printPlanWarnings(warnings)
	if !differs && !recheck {
		t.nothing = true
		return t, 0, false
	}
	var decisions []decision
	switch {
	case !differs:
		ok = true
	case s.setup != nil:
		decisions, status, ok = s.setupDecide(secs, silent)
	default:
		decisions, status, ok = s.decide(secs, silent)
	}
	if !ok {
		return t, status, false
	}
	s.recordDecisions(decisions)
	t.decisions = decisions
	if len(upgrades) > 0 {
		var answer string
		if t.upgrades, t.heldBack, answer, ok = s.askUpgrades(upgrades); !ok {
			return t, 1, false
		}
		s.recordUpgrades(upgrades, answer, t.upgrades, t.heldBack)
	}
	t.changes = t.upgrade()
	for _, d := range decisions {
		t.changes = t.changes || d.choice != component.Skip
	}
	if !t.changes && !recheck {
		s.println("\nNo changes made.")
		s.recordEnd("Outcome: no changes made.")
		return t, 0, false
	}
	// A skipped item a restore would still change, or an adopted one no edit
	// can stop it changing, stops before anything runs.
	var refused []decided
	if t.changes {
		refused = s.cannotSkip(decisions, component.Skip)
	}
	for _, r := range s.cannotSkip(decisions, component.AdoptAll, component.AdoptLocal) {
		if noEdit(r) {
			refused = append(refused, r)
		}
	}
	if len(refused) > 0 {
		lines := make([]string, len(refused))
		for i, r := range refused {
			lines[i] = refusalLine(r.Refusal)
		}
		s.recordRefusals("A restore would still change these, which were skipped, or adopted with no edit that can stop it:", refused)
		s.println("\nA restore would still change these, which were skipped, or adopted with no edit that can stop it:")
		s.println(component.Indent(strings.Join(lines, "\n")))
		s.println("brew bundle cannot be kept from them. Choose \"" + choiceLabel(component.Restore, s.stateRepoName()) + "\" for them, or edit the Brewfile yourself, then run macelium " + s.Sub + " again.")
		s.printStopped("no changes made")
		return t, 1, false
	}
	s.printReady(decisions, t.upgrades, t.heldBack)
	if recheck {
		s.println("  " + recheckAppsLine)
	}
	// With nothing highlighted, an Enter typed ahead, as after an answering
	// letter, cannot go ahead before the summary is read.
	if answer := s.confirmAs("Go ahead?", "Go ahead", "Stop, change nothing", term.NoDefault); answer != 0 {
		s.record("Go ahead? " + answerWord(answer))
		s.println("No changes made.")
		s.recordEnd("Outcome: no changes made.")
		return t, 0, false
	}
	s.record("Go ahead? yes")
	return t, 0, true
}
