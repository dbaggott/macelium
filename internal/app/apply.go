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

// Apply offers a newer macelium first (selfupgrade.go), then prints the
// plan, asks what to do about each item, and carries out the decisions
// (triage.go).
func (s *Session) Apply() int {
	if !s.requireTerminal() {
		return 1
	}
	upgradedFrom := os.Getenv("MACELIUM_UPGRADED_FROM")
	if upgradedFrom != "" {
		s.printf("\nmacelium was upgraded from %s to %s, and plans again.\n\n", upgradedFrom, s.Version)
	}
	s.findCheckout()
	if s.manifestFailed {
		return s.refuseManifest(upgradedFrom)
	}
	s.withSpinner("Fetching the state repo", func() { s.runChecks(true, component.Checkout) })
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
	s.settlePending(true, true)
	s.printPlan()
	if s.failedChecks() != "" {
		s.println("No changes made.")
		return 1
	}
	entries := s.triageEntries()
	upgrades := s.tally().upgrade
	if len(entries)+upgrades == 0 {
		return 0
	}
	var decisions []decision
	if len(entries) == 0 {
		s.println()
		if s.confirm(fmt.Sprintf("Apply the %d to upgrade?", upgrades), false) != 0 {
			s.println("No changes made.")
			return 0
		}
	} else {
		var asked, scoped, ok bool
		var status int
		if decisions, asked, scoped, status, ok = s.decide(entries, upgrades); !ok {
			return status
		}
		changes := false
		for _, d := range decisions {
			changes = changes || d.choice != component.Skip
		}
		if !changes && upgrades == 0 {
			s.println("\nNo changes made.")
			return 0
		}
		// A skipped item a restore would still change, or an adopted one no
		// edit can stop it changing, stops apply before anything runs.
		refused := s.cannotSkip(decisions, component.Skip)
		for _, r := range s.cannotSkip(decisions, component.AdoptAll, component.AdoptLocal) {
			if s.noEdit(r) {
				refused = append(refused, r)
			}
		}
		if len(refused) > 0 {
			lines := make([]string, len(refused))
			for i, r := range refused {
				lines[i] = refusalLine(r.Refusal)
			}
			s.println("\nA restore would still change these, which were skipped, or adopted with no edit that can stop it:")
			s.println(component.Indent(strings.Join(lines, "\n")))
			s.println("brew bundle cannot be kept from them. Choose Restore for them, or edit the Brewfile yourself, then run macelium apply again.")
			s.printStopped("no changes made")
			return 1
		}
		// Restoring all, with nothing else to decide, was the go-ahead. With
		// no question asked at all, only upgrades are left to make.
		switch {
		case asked:
			s.printDecisions(decisions, upgrades)
			s.println()
			if s.confirm("Go ahead?", true) != 0 {
				s.println("No changes made.")
				return 0
			}
		case !scoped:
			s.println()
			if s.confirm(fmt.Sprintf("Apply the %d to upgrade?", upgrades), false) != 0 {
				s.println("No changes made.")
				return 0
			}
		}
	}
	return s.execute(decisions)
}
