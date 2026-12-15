package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
)

func (s *Session) resolveLog() string {
	return filepath.Join(s.logsDir(), "resolve.log")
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

// Resolve brings this Mac and the state repo it is connected to in line: its
// list of phases.
func (s *Session) Resolve() int {
	r := s.newRun()
	r.argv = []string{"resolve"}
	r.watched = true
	r.resolvePreFlight()
	r.connect(existingConnection)
	r.tend()
	r.inspect()
	r.compare()
	r.reconcile()
	r.apply()
	return r.finishResolve()
}

// resolvePreFlight is resolve's PreFlight: it needs a terminal, the checkout
// this Mac is connected to, with a manifest this macelium reads, offering a
// newer macelium as it finds it (findAndOffer), and what this Mac ignores,
// readable. It deletes the history's old copies of replaced files that are
// past keeping. Its result is the checkout.
func (r *Run) resolvePreFlight() {
	if !r.requireTerminal() {
		return
	}
	r.useStepLog(r.resolveLog())
	r.runHeader = "macelium " + r.Version + " resolve"
	if from := r.upgradedFrom(); from != "" {
		r.runHeader += ", upgraded from " + from
	}
	if !r.findAndOffer(func() bool { return r.offerSelfUpgrade("") }) {
		return
	}
	if !r.requireIgnored() {
		return
	}
	if days, ok := r.historyDays(); !ok {
		r.warn("could not delete old copies of replaced files: how many days to keep them can't be read")
	} else if err := history.Prune(r.stateDir(), time.Now(), days); err != nil {
		r.warn("could not delete old copies of replaced files: " + err.Error())
	}
	checkout := r.repo
	r.checkout = &checkout
}

// findAndOffer finds the checkout this Mac is connected to, and offers a
// newer macelium through offer, which reports whether the run stops, before
// it acts on anything that could fail for want of one. A Mac never set up
// is refused with no offer, which setup makes, and a manifest written to a
// newer contract with the contract's own offer, which offers no going on. It
// reports whether the run goes on.
func (r *Run) findAndOffer(offer func() bool) bool {
	r.findCheckout()
	switch {
	case r.neverSetUp():
		r.refuseMissingCheckout()
		return false
	case !r.noSelfUpgrade && !r.newerContract && offer():
		return false
	case r.manifestFailed:
		r.refuseManifest()
		return false
	case r.repo == "":
		r.refuseMissingCheckout()
		return false
	}
	return true
}

// finishResolve is resolve's Finish: it ends the run from what each phase
// produced, or why one produced nothing, and ends the run's record. A run
// that exits 0 ends by asking to allow notifications.
func (r *Run) finishResolve() int {
	if r.shouldClearNotifications() {
		if failure := clearNotifications(); failure != "" {
			r.warn("could not clear notifications: " + failure)
		}
	}
	status := r.endHistory(r.resolveEnding())
	if status == 0 {
		r.askToNotify()
	}
	return status
}

// shouldClearNotifications reports whether resolve completed every decision
// without failures, leaving no differences for the next scheduled check.
func (r *Run) shouldClearNotifications() bool {
	if r.stopping() || r.decisions == nil || r.failedSteps() > 0 {
		return false
	}
	return !slices.ContainsFunc(*r.decisions, func(d component.Decision) bool { return !decided(d) })
}

// resolveEnding prints resolve's closing lines, after the recap of the
// warnings, and returns its exit status.
func (r *Run) resolveEnding() int {
	r.printStop()
	switch {
	case r.stopping() && r.checkout == nil:
		return didNotStart
	case r.stopping() && r.stop.status == 0 && r.failedSteps() > 0:
		return r.chezmoiInitFailed()
	case r.stopping():
		return r.stop.status
	case !r.applied:
		unexplained(r.Sub)
	}
	r.printWarnings()
	switch {
	case r.chosen() == nothingChosen && r.failedSteps() > 0:
		r.printNothingChosen()
		return r.chezmoiInitFailed()
	case r.chosen() == nothingChosen:
		r.printNothingChosen()
		return 0
	case r.failedSteps() > 0:
		r.printFailures()
		return 1
	case r.chosen() == nothingToDecide:
		// Compare said so.
		return 0
	}
	r.println()
	r.printOutcome("Changes applied")
	return 0
}

// chezmoiInitFailed ends a run that changed nothing on this Mac, but for a
// step that failed: stopped before the go-ahead, or with nothing decided,
// only chezmoi init can have. It lists the failure, with why.
func (r *Run) chezmoiInitFailed() int {
	r.listFailures()
	r.println("\nRun `macelium resolve` to try it again.")
	return 1
}

// printNothingChosen ends a run in which every item was skipped.
func (r *Run) printNothingChosen() {
	r.println("\nNo changes made.")
	r.recordEnd("Outcome: no changes made.")
}

// connection is what a command gives Connect: a checkout to connect this
// Mac to, as setup gives it, the one this Mac is connected to already, as
// resolve finds it, or that one only read, as diff does, which asks nothing
// and changes none of the user's setup.
type connection int

const (
	newConnection connection = iota
	existingConnection
	readOnlyConnection
)

// connect is Connect: it connects this Mac to a current checkout of the
// state repo. It reaches the repo, signing in to GitHub when pushing needs
// that and the connection is new, settles the changes never committed,
// connects this Mac when the connection is new, settles the commits never
// pushed and pulls those the checkout lacks, and offers to regenerate a stale
// chezmoi config. On a read-only connection it only fetches, settles
// nothing, fast-forwards the checkout where it can, and warns of a stale
// chezmoi config. Its input is the checkout, and its result that the
// checkout is current.
func (r *Run) connect(c connection) {
	if r.checkout == nil {
		return
	}
	if c == readOnlyConnection {
		r.withSpinner("Fetching the state repo", func() { r.runChecks(true, component.Checkout) })
	} else if !r.reachToChange(c) {
		return
	}
	if c == newConnection && !r.connectThisMac() {
		return
	}
	if c != readOnlyConnection {
		if ok, _ := r.settleUnpushed(""); !ok {
			return
		}
	}
	if err := r.updateCheckout(c); err != nil {
		r.stopBefore(err)
		return
	}
	if r.manifestFailed {
		r.refuseManifest()
		return
	}
	if c == readOnlyConnection {
		r.warnConfigStale()
	} else if !r.offerConfig() {
		return
	}
	r.current = true
}

// reachToChange reaches the repo to change it, signing in to GitHub when
// pushing needs that and the connection is new, and settles the changes
// never committed. It reports whether the run goes on.
func (r *Run) reachToChange(c connection) bool {
	reach := r.reachRepo
	if c == newConnection {
		reach = r.reachOrSignIn
	}
	if err := reach(); err != nil {
		r.stopBefore(err)
		return false
	}
	return r.settleUncommitted()
}

// inspect is Inspect: it runs this Mac's checks against the current
// checkout.
func (r *Run) inspect() {
	if !r.current {
		return
	}
	r.withSpinner("Comparing this machine with the state repo", func() { r.runChecks(true, component.Machine) })
	r.checked = true
}

// differences is Compare's result: the components' own sections, the items
// that differ, to decide, the upgrades, and the checks that failed, which
// leave the comparison incomplete.
type differences struct {
	listed          []component.Section
	items, upgrades []component.Item
	failed          error
}

// compare is Compare: it compares this Mac with the state repo, from the
// checks, says in a line what differs and what it couldn't check, then warns
// of what the comparison found, and passes on what differs, which may be
// nothing, and the checks that failed.
func (r *Run) compare() {
	if !r.checked {
		return
	}
	listed, warnings := r.diffSections()
	d := &differences{listed: listed, items: r.triageItems(), upgrades: r.upgradeItems(), failed: r.failedCheck(r.components)}
	r.printOverview(d)
	for _, w := range warnings {
		r.warn(w)
	}
	r.differences = d
}

// warnConfigStale warns, on a run that can't regenerate it, of chezmoi's
// config being from an older config template.
func (r *Run) warnConfigStale() {
	if slices.ContainsFunc(r.components, func(c component.Component) bool { _, ok := c.(*dotfiles.Component); return ok }) && dotfiles.ConfigStale() {
		r.warn("chezmoi's config is from an older config template, so the files are compared using it: `macelium resolve` offers to regenerate it")
	}
}

// offerConfig offers chezmoi init when chezmoi's config is from an older
// config template, since a new config changes what other files should hold.
// Declined or failed, the run goes on with the old one. It returns false with
// no answer, having said the run stopped.
func (r *Run) offerConfig() bool {
	i := slices.IndexFunc(r.components, func(c component.Component) bool { _, ok := c.(*dotfiles.Component); return ok })
	if i < 0 || !dotfiles.ConfigStale() {
		return true
	}
	const question = "Regenerate chezmoi's config?"
	r.println("\nchezmoi's config is from an older config template. A new one can change what\nother files should be. `chezmoi init` regenerates it, and can ask questions.")
	answer, ok := r.pickOrStop(yesNo(question, "Regenerate it", "Not now", 0))
	if !ok {
		return false
	}
	r.record(question + " " + answerWord(answer))
	r.components[i].(*dotfiles.Component).LeaveConfig()
	if answer != 0 {
		return true
	}
	r.ui().Step("chezmoi init")
	// The config file, whatever its format. chezmoi's state file beside it is
	// not configuration.
	configs, _ := filepath.Glob(filepath.Join(r.chezmoiConfigDir(), "chezmoi.*"))
	var changes []history.Change
	for _, c := range configs {
		changes = append(changes, history.Change{Path: c, Effect: history.Replace, By: "chezmoi-config", Why: history.Asked})
	}
	if err := r.history.Save(changes...).Err(); err != nil {
		r.recordFailure("chezmoi init", err.Error()+". Files were compared using the old config")
		return true
	}
	if chezmoi.Init(r.interactive) != 0 {
		r.recordFailure("chezmoi init", "it failed, so files were compared using the old config")
		return true
	}
	r.checkoutMoved = true
	return true
}

// settleUnpushed asks what to do with the commits the upstream lacks, if
// any: push them, replayed on top of any it gained, undo them, or stop. made
// is the commit of changes made by hand this run just made, or "". When it
// is the only one, it is pushed with no question. With made, commits that
// can't be replayed, or a stop before the push, return what made is to be
// taken back for, with no stop recorded but a question's going unanswered.
// ok is false when the run stops.
func (r *Run) settleUnpushed(made string) (ok bool, back *takeBack) {
	u, err := staterepo.FindUnpushed(r.repo)
	if err != nil {
		r.stopBefore(&stopError{first: "couldn't read " + r.stateRepoName() + "'s commits", detail: err.Error()})
		return false, nil
	}
	n := len(u.Commits)
	if n == 0 {
		return true, nil
	}
	if made != "" && n == 1 {
		ok, err := r.pushUnpushed(u)
		if err != nil {
			return false, &takeBack{err: err}
		}
		return ok, nil
	}
	commits, were, them := "1 commit", "was", "it"
	if n > 1 {
		commits, were, them = fmt.Sprintf("%d commits", n), "were", "them"
	}
	r.printf("\n%s has %s that %s never pushed:\n", r.stateRepoName(), commits, were)
	for _, c := range u.Commits {
		r.println("  " + c.Line)
	}
	r.println()
	push := term.Choice{Label: "Push " + them + ", and go on", Key: 'p'}
	undo := term.Choice{Label: "Undo " + them + ", and go on", Key: 'u'}
	choices := []term.Choice{push}
	if u.Undoable {
		choices = append(choices, undo)
	}
	choices = append(choices, term.Choice{Label: "Stop here", Key: 'x'})
	for {
		i, ok := r.pickOrStop(term.Menu{Choices: choices, Default: term.NoDefault})
		if !ok && made != "" {
			return false, &takeBack{others: true}
		}
		if !ok {
			return false, nil
		}
		r.record("Commits never pushed: " + choices[i].Label)
		switch choices[i].Key {
		case 'p':
			ok, err := r.pushUnpushed(u)
			if err != nil && made != "" {
				return false, &takeBack{err: err, others: true}
			}
			if err != nil {
				r.println("\nCouldn't put " + them + " on top of " + r.stateRepoName() + "'s newer commits, so nothing was changed:")
				r.println(component.Indent(err.Error()) + "\n")
				choices = choices[1:]
				continue
			}
			return ok, nil
		case 'u':
			if err := u.Undo(); err != nil {
				r.stopBefore(&stopError{first: "couldn't undo " + them, detail: err.Error()})
				return false, nil
			}
			for _, c := range u.Commits {
				r.println("Undid " + c.ID)
				r.record("Undid " + c.ID)
			}
			r.useMovedCheckout()
			return true, nil
		}
		if made != "" {
			return false, &takeBack{others: true}
		}
		r.recordEnd("Outcome: no changes made.")
		r.endWith(1, r.nothingChanged())
		return false, nil
	}
}

// pushUnpushed replays the commits never pushed on top of any the upstream
// gained, and pushes them. When they can't be replayed, it leaves them as
// they were and returns git's error, with no stop recorded. ok is false when
// the run stops.
func (r *Run) pushUnpushed(u *staterepo.Unpushed) (ok bool, conflict error) {
	if err := u.Replay(); err != nil {
		return false, err
	}
	r.checkoutMoved = true
	if err := u.Push(r.changeSetUI(), r.stateRepoName(), "run `macelium resolve` again"); err != nil {
		r.stopBefore(r.pushFailure(err))
		return false, nil
	}
	r.recordPushed(r.repo)
	// The fetch that found them predates the push.
	r.runChecks(true, component.Checkout)
	r.useMovedCheckout()
	return true, nil
}

// useMovedCheckout loads the manifest again, which what moved the checkout
// may have changed.
func (r *Run) useMovedCheckout() {
	r.checkoutMoved = true
	r.useCheckout(r.repo)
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
// one that failed is. On a read-only connection it updates the checkout
// without asking, and one that fails is a warning: the commits stay listed.
func (r *Run) updateCheckout(conn connection) error {
	env := r.env()
	env.RepoName = r.stateRepoName()
	for _, c := range r.components {
		u, ok := c.(component.Updater)
		if !ok {
			continue
		}
		changed, err := u.Update(r.executor(), env, conn != readOnlyConnection)
		switch {
		case err != nil && conn == readOnlyConnection:
			r.warn("could not bring " + r.stateRepoName() + "'s checkout up to date, so it is compared as it is: " + err.Error())
		case errors.Is(err, component.ErrDeclined):
			return &stopError{first: r.stateRepoName() + " has newer commits", fix: "resolve needs them, so that it compares this Mac with the latest."}
		case err != nil:
			return &stopError{"couldn't pull " + r.stateRepoName(), err.Error(), "Commit or discard your changes in " + r.repo + "."}
		}
		if changed {
			r.useMovedCheckout()
		}
	}
	return nil
}

// printOverview says in a line what couldn't be checked, if anything, and
// what differs, or that nothing does.
func (r *Run) printOverview(d *differences) {
	secs, _, _ := sections(d.items)
	r.readDiffs(secs)
	r.say()
	r.say(r.overviewLine(d))
}

// overviewLine says what couldn't be checked, if anything, and what
// differs, or that nothing does.
func (r *Run) overviewLine(d *differences) string {
	line := r.overviewOf(d)
	switch failed := r.couldNotCheck(); {
	case failed != "":
		return strings.TrimSpace(failed + " " + line)
	case line != "":
		return line
	}
	return noChangesLine
}

// overviewOf says in a line what differs, or is "" when nothing does.
func (s *Session) overviewOf(d *differences) string {
	secs, jobs, silent := sections(d.items)
	return s.overview(secs, jobs, silent, len(d.upgrades))
}

// reconcile is Reconcile: it stops on a comparison a failed check left
// incomplete, then goes through what differs a section at a time, then the
// jobs (sections.go), asks about the upgrades, checks that the
// decisions can be carried out, and asks to go ahead. Its input is Compare's
// result, and its result a decision for each item, job and upgrade, given the
// go-ahead. With nothing to decide its result is empty, and with every item
// skipped it holds no decided item and asks no go-ahead. A stop, the go-ahead
// withheld included, leaves it absent.
func (r *Run) reconcile() {
	if r.differences == nil {
		return
	}
	if r.differences.failed != nil {
		r.stopBefore(r.differences.failed)
		return
	}
	items := r.differences.items
	decisions, ok := r.decide(sections(items))
	if !ok {
		return
	}
	// Apply works in the order the checks found the items, whatever order the
	// screens asked in.
	at := map[string]int{}
	for i, item := range items {
		at[itemRef(item)] = i
	}
	slices.SortStableFunc(decisions, func(a, b component.Decision) int { return at[itemRef(a.Item)] - at[itemRef(b.Item)] })
	var upgrades []component.Decision
	if items := r.differences.upgrades; len(items) > 0 {
		var answer string
		if upgrades, answer, ok = r.askUpgrades(items); !ok {
			return
		}
		r.recordUpgrades(upgrades, answer)
	}
	if decisions, ok = r.checkAppManagement(decisions); !ok {
		return
	}
	r.recordDecisions(decisions)
	all := append(decisions, upgrades...)
	if !slices.ContainsFunc(all, decided) {
		r.decisions = &all
		return
	}
	// A decision a restore can't carry out on its own stops before anything
	// runs.
	if refused := r.cannotRestore(all); len(refused) > 0 {
		lines := make([]string, len(refused))
		for i, ref := range refused {
			lines[i] = refusalLine(ref.Refusal)
		}
		const heading = "These can't be installed or upgraded on their own:"
		r.recordRefusals(heading, refused)
		r.endWith(1, "\n"+heading,
			component.Indent(strings.Join(lines, "\n")),
			"Give each a line of its own in the Brewfile, or skip it, then run macelium resolve again.")
		r.stopFor("no changes made")
		return
	}
	if err := r.uncommitted(decisions); err != nil {
		r.stopBefore(err)
		return
	}
	r.printReady(all)
	// With nothing highlighted, an Enter typed ahead, as after an answering
	// letter, cannot go ahead before the summary is read.
	if answer := r.confirmAs("Go ahead?", "Go ahead", "Stop, change nothing", term.NoDefault); answer != 0 {
		r.record("Go ahead? " + answerWord(answer))
		r.recordEnd("Outcome: no changes made.")
		r.chooseNothing("No changes made.")
		return
	}
	r.record("Go ahead? yes")
	r.decisions = &all
}

// chooseNothing records that the operator chose nothing to change, which ends
// the run with line.
func (r *Run) chooseNothing(line string) {
	r.endWith(0, line)
	r.stop.quit = true
}

// touches returns the components with something to write in the state repo
// for decisions, and the paths they write, relative to the checkout.
func (s *Session) touches(decisions []component.Decision) (adopting []component.Component, paths []string) {
	for _, c := range s.components {
		if a, ok := c.(component.Adopter); ok {
			if writing := only(of(c, decisions), component.Decision.WritesRepo); len(writing) > 0 {
				adopting = append(adopting, c)
				paths = append(paths, a.Touches(s.env(), writing)...)
			}
		}
	}
	return adopting, paths
}

// uncommitted returns the problem that uncommitted changes to what decisions
// would write in the state repo are, or nil with none.
func (s *Session) uncommitted(decisions []component.Decision) error {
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
