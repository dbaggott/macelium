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
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, s.Out, s.Err
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) {
		fmt.Fprintf(s.Err, "%s: command not found\n", name)
	}
	return run.Status(err)
}

// Apply offers a newer macelium first (selfupgrade.go), then compares this
// Mac with the state repo, says in a line what differs, goes through it a
// section at a time (sections.go), asks about the upgrades, and once it has
// the go-ahead carries out the decisions (triage.go).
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
	x := s.executor()
	for _, c := range s.components {
		u, ok := c.(component.Updater)
		if !ok {
			continue
		}
		changed, ok := u.Update(x, s.env())
		if !ok {
			return 1
		}
		if changed {
			// The update may change the manifest.
			s.useCheckout(s.repo)
			if s.manifestFailed {
				return s.refuseManifest(upgradedFrom)
			}
		}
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
	secs, silent := sections(s.triageEntries())
	upgrades := s.upgradeItems()
	s.readDiffs(secs)
	work := len(secs)+len(silent)+len(upgrades) > 0
	line := s.overview(secs, silent, len(upgrades))
	s.println()
	switch {
	case work:
		s.println(line)
	case line != "":
		// Only a Summarizer's sentence, such as the commits the checkout lacks.
		s.println("Nothing to apply. " + line)
	default:
		s.println(noChangesLine)
	}
	s.printPlanWarnings(warnings)
	if !work {
		return 0
	}
	decisions, status, ok := s.decide(secs, silent)
	if !ok {
		return status
	}
	s.recordDecisions(decisions)
	var chosen, heldBack []component.Item
	if len(upgrades) > 0 {
		var answer string
		if chosen, heldBack, answer, ok = s.askUpgrades(upgrades); !ok {
			return 1
		}
		s.recordUpgrades(upgrades, answer, chosen, heldBack)
	}
	upgrade := len(chosen) > 0
	changes := upgrade
	for _, d := range decisions {
		changes = changes || d.choice != component.Skip
	}
	if !changes {
		s.println("\nNo changes made.")
		s.recordEnd("Outcome: no changes made.")
		return 0
	}
	// A skipped item a restore would still change, or an adopted one no edit
	// can stop it changing, stops apply before anything runs.
	refused := s.cannotSkip(decisions, component.Skip)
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
		s.println("brew bundle cannot be kept from them. Choose \"" + choiceLabel(component.Restore, s.stateRepoName()) + "\" for them, or edit the Brewfile yourself, then run macelium apply again.")
		s.printStopped("no changes made")
		return 1
	}
	s.printReady(decisions, chosen, heldBack)
	s.println()
	// With nothing highlighted, an Enter typed ahead, as after an answering
	// letter, cannot go ahead before the summary is read.
	if answer := s.confirmAs("Go ahead?", "Go ahead", "Stop, change nothing", term.NoDefault); answer != 0 {
		s.record("Go ahead? " + answerWord(answer))
		s.println("No changes made.")
		s.recordEnd("Outcome: no changes made.")
		return 0
	}
	s.record("Go ahead? yes")
	if upgrade && len(heldBack) > 0 {
		s.holdBack(heldBack)
	}
	return s.execute(decisions, upgrade)
}
