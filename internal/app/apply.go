package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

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

// upgradeSelf upgrades macelium through u, then replaces this process with
// the upgraded command's apply, which plans and asks again, so what gets
// applied is what the version applying it showed. It returns, having
// changed nothing else, only when the upgrade fails. MACELIUM_UPGRADED_FROM
// stops the new apply doing the same again.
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

// Apply prints the plan, asks, then brings this Mac in line with the state
// repo.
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
		s.printError(s.repoDetail)
		return 1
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
				s.printError(s.repoDetail)
				return 1
			}
		}
	}
	s.withSpinner("Comparing this machine with the state repo", func() { s.runChecks(true, component.Machine) })
	s.printPlan()
	if s.failedChecks() != "" {
		s.println("No changes made.")
		return 1
	}
	t := s.tally()
	if t.change+t.upgrade == 0 {
		return 0
	}
	var scope []string
	if t.change > 0 {
		scope = append(scope, fmt.Sprintf("%d to change", t.change))
	}
	if t.upgrade > 0 {
		scope = append(scope, fmt.Sprintf("%d to upgrade", t.upgrade))
	}
	s.println()
	if s.confirm("Apply the "+strings.Join(scope, " and ")+"?", false) != 0 {
		s.println("No changes made.")
		return 0
	}
	if upgradedFrom == "" {
		for _, c := range s.components {
			if u, ok := c.(component.SelfUpgrader); ok && u.UpgradesSelf() {
				s.upgradeSelf(u)
				return 1
			}
		}
	}
	for _, c := range s.components {
		if p, ok := c.(component.Preparer); ok {
			p.PrepareRestore()
		}
	}
	s.useStepLog(s.applyLog())
	env := s.env()
	for _, c := range s.components {
		r, ok := c.(component.Restorer)
		if !ok {
			continue
		}
		if err := r.Restore(x, env, restorable(c)); err != nil {
			s.printStopped(err.Error())
			return 1
		}
	}
	s.printWarnings()
	s.println()
	s.printOutcome("Apply complete")
	return 0
}
