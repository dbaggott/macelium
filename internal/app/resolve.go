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

// Resolve reaches the state repo this Mac is connected to, then brings the two
// in line (reconcile). A run that exits 0 ends by asking to allow
// notifications.
func (s *Session) Resolve() int {
	r := s.newRun()
	status := r.endHistory(r.resolve())
	if status == 0 {
		r.askToNotify()
	}
	return status
}

// resolveArgv is what the upgraded macelium runs after resolve upgrades it.
var resolveArgv = []string{"resolve"}

func (r *Run) resolve() int {
	if !r.requireTerminal() {
		return 1
	}
	r.useStepLog(r.resolveLog())
	r.runHeader = "macelium " + r.Version + " resolve"
	if from := r.upgradedFrom(); from != "" {
		r.runHeader += ", upgraded from " + from
	}
	r.findCheckout()
	if r.manifestFailed {
		return r.refuseManifest(resolveArgv)
	}
	if r.repo == "" {
		return r.refuseMissingCheckout()
	}
	if !r.requireIgnored() {
		return 1
	}
	if err := r.reachRepo(); err != nil {
		return r.stopBefore(err)
	}
	if days, ok := r.historyDays(); !ok {
		r.warn("could not delete old copies of replaced files: how many days to keep them can't be read")
	} else if err := history.Prune(r.stateDir(), time.Now(), days); err != nil {
		r.warn("could not delete old copies of replaced files: " + err.Error())
	}
	end := r.reconcile()
	switch {
	case !end.finished && end.status == 0 && r.failedSteps() > 0:
		// Before the go-ahead, only chezmoi init can have failed.
		r.println("chezmoi init failed. Run `macelium resolve` to try it again.")
		return 1
	case !end.finished:
		return end.status
	case r.failedSteps() > 0:
		r.printWarnings()
		r.printFailures()
		return 1
	case end.nothing:
		return end.status
	}
	r.printWarnings()
	r.println()
	r.printOutcome("Changes applied")
	return 0
}

// ending is how reconcile ended: finished is false when it stopped, or the
// operator did, with its exit status, having said why; quit is the
// operator stopping at a question, or choosing nothing; nothing is a Mac with
// nothing to decide or run.
type ending struct {
	finished, quit, nothing bool
	status                  int
}

// reconcile brings this Mac and the state repo, once reached, in line. It
// settles the changes never committed, the commits never pushed and those
// the checkout lacks, offers a newer macelium and to regenerate a stale
// chezmoi config, then compares the two and goes through what differs
// (triage). Nothing else changes before the go-ahead, and any problem found
// before it stops the run. Then it carries out the decisions (execute).
func (r *Run) reconcile() ending {
	if status, ok := r.settleUncommitted(); !ok {
		return ending{status: status, quit: r.unanswered}
	}
	if status, ok, _ := r.settleUnpushed(""); !ok {
		return ending{status: status, quit: r.unanswered}
	}
	if err := r.updateCheckout(); err != nil {
		return ending{status: r.stopBefore(err)}
	}
	if r.manifestFailed {
		return ending{status: r.refuseManifest(resolveArgv)}
	}
	if !r.selfOffered {
		if status, stop := r.offerSelfUpgrade("", resolveArgv); stop {
			return ending{status: status}
		}
	}
	if !r.offerConfig() {
		return ending{status: 1, quit: true}
	}
	r.withSpinner("Comparing this machine with the state repo", func() { r.runChecks(true, component.Machine) })
	_, warnings := r.diffSections()
	if err := r.failedCheck(r.components); err != nil {
		for _, w := range warnings {
			r.warn(w)
		}
		return ending{status: r.stopBefore(err)}
	}
	if !r.anyDiffers(warnings) {
		return ending{finished: true, nothing: true}
	}
	decisions, status, ok := r.triage()
	if !ok {
		return ending{status: status, quit: status == 0 || r.unanswered}
	}
	if !r.execute(decisions) {
		return ending{status: 1}
	}
	return ending{finished: true}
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
// taken back for, with nothing said but a question's going unanswered. ok
// is false when the run stops, with its exit status.
func (r *Run) settleUnpushed(made string) (status int, ok bool, back *takeBack) {
	u, err := staterepo.FindUnpushed(r.repo)
	if err != nil {
		return r.stopBefore(&stopError{first: "couldn't read " + r.stateRepoName() + "'s commits", detail: err.Error()}), false, nil
	}
	n := len(u.Commits)
	if n == 0 {
		return 0, true, nil
	}
	if made != "" && n == 1 {
		status, ok, err := r.pushUnpushed(u)
		if err != nil {
			return 1, false, &takeBack{err: err}
		}
		return status, ok, nil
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
			return 1, false, &takeBack{others: true}
		}
		if !ok {
			return 1, false, nil
		}
		r.record("Commits never pushed: " + choices[i].Label)
		switch choices[i].Key {
		case 'p':
			status, ok, err := r.pushUnpushed(u)
			if err != nil && made != "" {
				return 1, false, &takeBack{err: err, others: true}
			}
			if err != nil {
				r.println("\nCouldn't put " + them + " on top of " + r.stateRepoName() + "'s newer commits, so nothing was changed:")
				r.println(component.Indent(err.Error()) + "\n")
				choices = choices[1:]
				continue
			}
			return status, ok, nil
		case 'u':
			if err := u.Undo(); err != nil {
				return r.stopBefore(&stopError{first: "couldn't undo " + them, detail: err.Error()}), false, nil
			}
			for _, c := range u.Commits {
				r.println("Undid " + c.ID)
				r.record("Undid " + c.ID)
			}
			r.useMovedCheckout()
			return 0, true, nil
		}
		if made != "" {
			return 1, false, &takeBack{others: true}
		}
		r.println(r.nothingChanged())
		r.recordEnd("Outcome: no changes made.")
		return 1, false, nil
	}
}

// pushUnpushed replays the commits never pushed on top of any the upstream
// gained, and pushes them. When they can't be replayed, it leaves them as
// they were and returns git's error, having said nothing. ok is false when
// the run stops, with its exit status.
func (r *Run) pushUnpushed(u *staterepo.Unpushed) (status int, ok bool, conflict error) {
	if err := u.Replay(); err != nil {
		return 1, false, err
	}
	r.checkoutMoved = true
	if err := u.Push(r.changeSetUI(), r.stateRepoName(), "run `macelium resolve` again"); err != nil {
		return r.stopBefore(r.pushFailure(err)), false, nil
	}
	r.recordPushed(r.repo)
	// The fetch that found them predates the push.
	r.runChecks(true, component.Checkout)
	r.useMovedCheckout()
	return 0, true, nil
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
// one that failed is.
func (r *Run) updateCheckout() error {
	env := r.env()
	env.RepoName = r.stateRepoName()
	for _, c := range r.components {
		u, ok := c.(component.Updater)
		if !ok {
			continue
		}
		changed, err := u.Update(r.executor(), env)
		switch {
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

// anyDiffers says in a line what differs, then the warnings, and reports
// whether there is anything to decide or run.
func (r *Run) anyDiffers(warnings []string) bool {
	secs, jobs, silent := sections(r.triageItems())
	upgrades := r.upgradeItems()
	r.readDiffs(secs)
	differs := len(secs)+len(jobs)+len(silent)+len(upgrades) > 0
	line := r.overview(secs, jobs, silent, len(upgrades))
	r.println()
	switch {
	case differs:
		r.println(line)
	case line != "":
		r.println("Nothing to resolve. " + line)
	default:
		r.println(noChangesLine)
	}
	r.printDiffWarnings(warnings)
	return differs
}

// triage is Reconcile: it goes through what the checks found a section at a
// time, then the jobs (sections.go), asks about the upgrades, checks that the
// decisions can be carried out, and asks to go ahead. It returns a decision for
// each item and job. ok is false when nothing is to run, with status the exit
// status, having said why.
func (r *Run) triage() (decisions []component.Decision, status int, ok bool) {
	items := r.triageItems()
	decisions, status, ok = r.decide(sections(items))
	if !ok {
		return nil, status, false
	}
	// Apply works in the order the checks found the items, whatever order the
	// screens asked in.
	at := map[string]int{}
	for i, item := range items {
		at[itemRef(item)] = i
	}
	slices.SortStableFunc(decisions, func(a, b component.Decision) int { return at[itemRef(a.Item)] - at[itemRef(b.Item)] })
	var upgrades []component.Decision
	if items := r.upgradeItems(); len(items) > 0 {
		var answer string
		if upgrades, answer, ok = r.askUpgrades(items); !ok {
			return nil, 1, false
		}
		r.recordUpgrades(upgrades, answer)
	}
	if decisions, ok = r.checkAppManagement(decisions); !ok {
		return nil, 1, false
	}
	r.recordDecisions(decisions)
	all := append(decisions, upgrades...)
	if !slices.ContainsFunc(all, func(d component.Decision) bool { return !d.Undecided() }) {
		r.println("\nNo changes made.")
		r.recordEnd("Outcome: no changes made.")
		return nil, 0, false
	}
	// A skipped item a restore would still change, or an adopted one no edit
	// can stop it changing, stops before anything runs.
	refused := r.cannotSkip(decisions, component.Decision.Undecided)
	for _, ref := range r.cannotSkip(decisions, keeps) {
		if noEdit(ref) {
			refused = append(refused, ref)
		}
	}
	if len(refused) > 0 {
		lines := make([]string, len(refused))
		for i, ref := range refused {
			lines[i] = refusalLine(ref.Refusal)
		}
		r.recordRefusals("A restore would still change these, which were skipped, or adopted with no edit that can stop it:", refused)
		r.println("\nA restore would still change these, which were skipped, or adopted with no edit that can stop it:")
		r.println(component.Indent(strings.Join(lines, "\n")))
		r.println("brew bundle cannot be kept from them. Choose to install them, or edit the Brewfile yourself, then run macelium resolve again.")
		r.printStopped("no changes made")
		return nil, 1, false
	}
	if err := r.uncommitted(decisions); err != nil {
		return nil, r.stopBefore(err), false
	}
	r.printReady(all)
	// With nothing highlighted, an Enter typed ahead, as after an answering
	// letter, cannot go ahead before the summary is read.
	if answer := r.confirmAs("Go ahead?", "Go ahead", "Stop, change nothing", term.NoDefault); answer != 0 {
		r.record("Go ahead? " + answerWord(answer))
		r.println("No changes made.")
		r.recordEnd("Outcome: no changes made.")
		return nil, 0, false
	}
	r.record("Go ahead? yes")
	return all, 0, true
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
