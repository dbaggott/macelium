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
	"github.com/dbaggott/macelium/internal/staterepo"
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

// Apply reaches the state repo this Mac is connected to, then brings the two
// in line (reconcile).
func (s *Session) Apply() int {
	if !s.requireTerminal() {
		return 1
	}
	s.useStepLog(s.applyLog())
	s.runHeader = "macelium " + s.Version + " apply"
	if from := os.Getenv("MACELIUM_UPGRADED_FROM"); from != "" {
		s.printf("\nUpgraded macelium to %s.\n\n", s.Version)
		s.runHeader += ", upgraded from " + from
		s.selfOffered = true
	}
	s.findCheckout()
	if s.manifestFailed {
		return s.refuseManifest()
	}
	if s.repo == "" {
		return s.refuseMissingCheckout()
	}
	if !s.requireIgnored() {
		return 1
	}
	if err := s.reachRepo(); err != nil {
		return s.stopBefore(err)
	}
	end := s.reconcile()
	switch {
	case !end.finished || end.nothing:
		return end.status
	case s.failedSteps() > 0:
		s.printWarnings()
		s.printFailures()
		return 1
	}
	s.printWarnings()
	s.println()
	s.printOutcome("Apply complete")
	return 0
}

// ending is how reconcile ended: finished is false when it stopped, or the
// operator did, with its exit status, having said why; nothing is a Mac with
// nothing to decide or run; and decisions are those it carried out.
type ending struct {
	finished, nothing bool
	status            int
	decisions         []decision
}

// reconcile brings this Mac and the state repo, once reached, in line. It
// settles the commits never pushed and those the checkout lacks, and offers
// a newer macelium, then compares the two and goes through what differs
// (triage). Nothing else changes before the go-ahead, and any problem found
// before it stops the run. Then it carries out the decisions (execute).
func (s *Session) reconcile() ending {
	if status, ok := s.settleUnpushed(); !ok {
		return ending{status: status}
	}
	if err := s.updateCheckout(); err != nil {
		return ending{status: s.stopBefore(err)}
	}
	if s.manifestFailed {
		return ending{status: s.refuseManifest()}
	}
	if !s.selfOffered {
		if status, stop := s.offerSelfUpgrade(""); stop {
			return ending{status: status}
		}
	}
	s.withSpinner("Comparing this machine with the state repo", func() { s.runChecks(true, component.Machine) })
	_, warnings := s.planSections()
	if err := s.failedCheck(s.components); err != nil {
		for _, w := range warnings {
			s.warn(w)
		}
		return ending{status: s.stopBefore(err)}
	}
	t, status, ok := s.triage(s.triageEntries(), warnings)
	if !ok {
		return ending{finished: t.nothing, nothing: t.nothing, status: status}
	}
	if t.upgrade() && len(t.heldBack) > 0 {
		s.holdBack(t.heldBack)
	}
	if !s.execute(t.decisions, t.upgrades) {
		return ending{status: 1}
	}
	return ending{finished: true, decisions: t.decisions}
}

// settleUnpushed asks what to do with the commits the upstream lacks, if
// any: push them, replayed on top of any it gained, undo them, or stop. ok is
// false when the run stops, with its exit status.
func (s *Session) settleUnpushed() (status int, ok bool) {
	u, err := staterepo.FindUnpushed(s.repo)
	if err != nil {
		return s.stopBefore(&stopError{first: "couldn't read " + s.stateRepoName() + "'s commits", detail: err.Error()}), false
	}
	n := len(u.Commits)
	if n == 0 {
		return 0, true
	}
	commits, were, them := "1 commit", "was", "it"
	if n > 1 {
		commits, were, them = fmt.Sprintf("%d commits", n), "were", "them"
	}
	s.printf("\n%s has %s that %s never pushed:\n", s.stateRepoName(), commits, were)
	for _, c := range u.Commits {
		s.println("  " + c.Line)
	}
	s.println()
	push := term.Choice{Label: "Push " + them + ", and go on", Key: 'p'}
	undo := term.Choice{Label: "Undo " + them + ", and go on", Key: 'u'}
	choices := []term.Choice{push}
	if u.Undoable {
		choices = append(choices, undo)
	}
	choices = append(choices, term.Choice{Label: "Stop here", Key: 'x'})
	for {
		i, ok := s.pickOrStop(term.Menu{Choices: choices, Default: term.NoDefault})
		if !ok {
			return 1, false
		}
		s.record("Commits never pushed: " + choices[i].Label)
		switch choices[i].Key {
		case 'p':
			if err := u.Replay(); err != nil {
				s.println("\nCouldn't put " + them + " on top of " + s.stateRepoName() + "'s newer commits, so nothing was changed:")
				s.println(component.Indent(err.Error()) + "\n")
				choices = choices[1:]
				continue
			}
			s.checkoutMoved = true
			if err := u.Push(s.changeSetUI(), s.stateRepoName(), "run `macelium apply` again"); err != nil {
				return s.stopBefore(s.pushFailure(err)), false
			}
			// The fetch that found them predates the push.
			s.runChecks(true, component.Checkout)
			s.useMovedCheckout()
			return 0, true
		case 'u':
			if err := u.Undo(); err != nil {
				return s.stopBefore(&stopError{first: "couldn't undo " + them, detail: err.Error()}), false
			}
			for _, c := range u.Commits {
				s.println("Undid " + c.ID)
				s.record("Undid " + c.ID)
			}
			s.useMovedCheckout()
			return 0, true
		}
		s.println(s.nothingChanged())
		s.recordEnd("Outcome: no changes made.")
		return 1, false
	}
}

// useMovedCheckout loads the manifest again, which what moved the checkout
// may have changed.
func (s *Session) useMovedCheckout() {
	s.checkoutMoved = true
	s.useCheckout(s.repo)
}

// pushFailure is the problem a push that failed is.
func (s *Session) pushFailure(err error) *stopError {
	detail := err.Error()
	var pe *staterepo.PushError
	if errors.As(err, &pe) {
		detail = strings.TrimSpace(pe.Output + strings.TrimPrefix(detail, pe.Error()))
	}
	return &stopError{first: "couldn't push to " + s.stateRepoName(), detail: detail}
}

// updateCheckout offers each Updater's update of the checkout, loading the
// manifest again after one that changed it. A declined one is a problem, as
// one that failed is.
func (s *Session) updateCheckout() error {
	env := s.env()
	env.RepoName = s.stateRepoName()
	for _, c := range s.components {
		u, ok := c.(component.Updater)
		if !ok {
			continue
		}
		changed, err := u.Update(s.executor(), env)
		switch {
		case errors.Is(err, component.ErrDeclined):
			return &stopError{first: s.stateRepoName() + " has newer commits", fix: "apply needs them, so that it compares this Mac with the latest."}
		case err != nil:
			return &stopError{"couldn't pull " + s.stateRepoName(), err.Error(), "Commit or discard your changes in " + s.repo + "."}
		}
		if changed {
			s.useMovedCheckout()
		}
	}
	return nil
}

// triaged is what triage's questions decided: an entry's decisions, and
// the upgrades chosen and held back.
type triaged struct {
	decisions          []decision
	upgrades, heldBack []component.Item
	// nothing is a Mac with nothing to decide or run.
	nothing bool
}

// upgrade reports whether brew bundle may upgrade: some upgrade was chosen.
func (t triaged) upgrade() bool { return len(t.upgrades) > 0 }

// triage says in a line what differs, goes through it a section at a time
// (sections.go), asks about the upgrades, checks that the decisions can be
// carried out, and asks to go ahead.
// ok is false when nothing is to run, with status the exit status, having
// said why.
func (s *Session) triage(entries []entry, warnings []string) (t triaged, status int, ok bool) {
	secs, silent := sections(entries)
	upgrades := s.upgradeItems()
	s.readDiffs(secs)
	differs := len(secs)+len(silent)+len(upgrades) > 0
	line := s.overview(secs, silent, len(upgrades))
	s.println()
	switch {
	case differs:
		s.println(line)
	case line != "":
		s.println("Nothing to apply. " + line)
	default:
		s.println(noChangesLine)
	}
	s.printPlanWarnings(warnings)
	if !differs {
		t.nothing = true
		return t, 0, false
	}
	decisions, status, ok := s.decide(secs, silent)
	if !ok {
		return t, status, false
	}
	if len(upgrades) > 0 {
		var answer string
		if t.upgrades, t.heldBack, answer, ok = s.askUpgrades(upgrades); !ok {
			return t, 1, false
		}
		s.recordUpgrades(upgrades, answer, t.upgrades, t.heldBack)
	}
	if decisions, ok = s.checkAppManagement(decisions); !ok {
		return t, 1, false
	}
	s.recordDecisions(decisions)
	t.decisions = decisions
	changes := t.upgrade()
	for _, d := range decisions {
		changes = changes || d.choice != component.Skip
	}
	if !changes {
		s.println("\nNo changes made.")
		s.recordEnd("Outcome: no changes made.")
		return t, 0, false
	}
	// A skipped item a restore would still change, or an adopted one no edit
	// can stop it changing, stops before anything runs.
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
		return t, 1, false
	}
	if err := s.uncommitted(decisions); err != nil {
		return t, s.stopBefore(err), false
	}
	s.printReady(decisions, t.upgrades, t.heldBack)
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

// touches returns the components with something to write in the state repo
// for decisions, and the paths they write, relative to the checkout.
func (s *Session) touches(decisions []decision) (adopting []component.Component, paths []string) {
	for _, c := range s.components {
		if a, ok := c.(component.Adopter); ok {
			if items := forAllMacs(decisions, c); len(items) > 0 {
				adopting = append(adopting, c)
				paths = append(paths, a.Touches(s.env(), items)...)
			}
		}
	}
	return adopting, paths
}

// uncommitted returns the problem that uncommitted changes to what decisions
// would write in the state repo are, or nil with none.
func (s *Session) uncommitted(decisions []decision) error {
	_, paths := s.touches(decisions)
	dirty, err := staterepo.Uncommitted(s.repo, paths)
	if err != nil || len(dirty) == 0 {
		return err
	}
	has := " has"
	if len(dirty) > 1 {
		has = " have"
	}
	return &stopError{first: strings.Join(dirty, ", ") + has + " uncommitted changes", fix: "Commit or discard them in " + s.repo + "."}
}
