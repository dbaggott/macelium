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
	status := s.endHistory(s.resolve())
	if status == 0 {
		s.askToNotify()
	}
	return status
}

// resolveArgv is what the upgraded macelium runs after resolve upgrades it.
var resolveArgv = []string{"resolve"}

func (s *Session) resolve() int {
	if !s.requireTerminal() {
		return 1
	}
	s.useStepLog(s.resolveLog())
	s.runHeader = "macelium " + s.Version + " resolve"
	if from := s.upgradedFrom(); from != "" {
		s.runHeader += ", upgraded from " + from
	}
	s.findCheckout()
	if s.manifestFailed {
		return s.refuseManifest(resolveArgv)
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
	if days, ok := s.historyDays(); !ok {
		s.warn("could not delete old copies of replaced files: how many days to keep them can't be read")
	} else if err := history.Prune(s.stateDir(), time.Now(), days); err != nil {
		s.warn("could not delete old copies of replaced files: " + err.Error())
	}
	end := s.reconcile()
	switch {
	case !end.finished && end.status == 0 && s.failedSteps() > 0:
		// Before the go-ahead, only chezmoi init can have failed.
		s.println("chezmoi init failed. Run `macelium resolve` to try it again.")
		return 1
	case !end.finished:
		return end.status
	case s.failedSteps() > 0:
		s.printWarnings()
		s.printFailures()
		return 1
	case end.nothing:
		return end.status
	}
	s.printWarnings()
	s.println()
	s.printOutcome("Changes applied")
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
func (s *Session) reconcile() ending {
	if status, ok := s.settleUncommitted(); !ok {
		return ending{status: status, quit: s.unanswered}
	}
	if status, ok, _ := s.settleUnpushed(""); !ok {
		return ending{status: status, quit: s.unanswered}
	}
	if err := s.updateCheckout(); err != nil {
		return ending{status: s.stopBefore(err)}
	}
	if s.manifestFailed {
		return ending{status: s.refuseManifest(resolveArgv)}
	}
	if !s.selfOffered {
		if status, stop := s.offerSelfUpgrade("", resolveArgv); stop {
			return ending{status: status}
		}
	}
	if !s.offerConfig() {
		return ending{status: 1, quit: true}
	}
	s.withSpinner("Comparing this machine with the state repo", func() { s.runChecks(true, component.Machine) })
	_, warnings := s.diffSections()
	if err := s.failedCheck(s.components); err != nil {
		for _, w := range warnings {
			s.warn(w)
		}
		return ending{status: s.stopBefore(err)}
	}
	if !s.anyDiffers(warnings) {
		return ending{finished: true, nothing: true}
	}
	decisions, status, ok := s.triage()
	if !ok {
		return ending{status: status, quit: status == 0 || s.unanswered}
	}
	if !s.execute(decisions) {
		return ending{status: 1}
	}
	return ending{finished: true}
}

// offerConfig offers chezmoi init when chezmoi's config is from an older
// config template, since a new config changes what other files should hold.
// Declined or failed, the run goes on with the old one. It returns false with
// no answer, having said the run stopped.
func (s *Session) offerConfig() bool {
	i := slices.IndexFunc(s.components, func(c component.Component) bool { _, ok := c.(*dotfiles.Component); return ok })
	if i < 0 || !dotfiles.ConfigStale() {
		return true
	}
	const question = "Regenerate chezmoi's config?"
	s.println("\nchezmoi's config is from an older config template. A new one can change what\nother files should be. `chezmoi init` regenerates it, and can ask questions.")
	answer, ok := s.pickOrStop(yesNo(question, "Regenerate it", "Not now", 0))
	if !ok {
		return false
	}
	s.record(question + " " + answerWord(answer))
	s.components[i].(*dotfiles.Component).LeaveConfig()
	if answer != 0 {
		return true
	}
	s.ui().Step("chezmoi init")
	// The config file, whatever its format. chezmoi's state file beside it is
	// not configuration.
	configs, _ := filepath.Glob(filepath.Join(s.chezmoiConfigDir(), "chezmoi.*"))
	var changes []history.Change
	for _, c := range configs {
		changes = append(changes, history.Change{Path: c, Effect: history.Replace, By: "chezmoi-config", Why: history.Asked})
	}
	if err := s.history.Save(changes...).Err(); err != nil {
		s.recordFailure("chezmoi init", err.Error()+". Files were compared using the old config")
		return true
	}
	if chezmoi.Init(s.interactive) != 0 {
		s.recordFailure("chezmoi init", "it failed, so files were compared using the old config")
		return true
	}
	s.checkoutMoved = true
	return true
}

// settleUnpushed asks what to do with the commits the upstream lacks, if
// any: push them, replayed on top of any it gained, undo them, or stop. made
// is the commit of changes made by hand this run just made, or "". When it
// is the only one, it is pushed with no question. With made, commits that
// can't be replayed, or a stop before the push, return what made is to be
// taken back for, with nothing said but a question's going unanswered. ok
// is false when the run stops, with its exit status.
func (s *Session) settleUnpushed(made string) (status int, ok bool, back *takeBack) {
	u, err := staterepo.FindUnpushed(s.repo)
	if err != nil {
		return s.stopBefore(&stopError{first: "couldn't read " + s.stateRepoName() + "'s commits", detail: err.Error()}), false, nil
	}
	n := len(u.Commits)
	if n == 0 {
		return 0, true, nil
	}
	if made != "" && n == 1 {
		status, ok, err := s.pushUnpushed(u)
		if err != nil {
			return 1, false, &takeBack{err: err}
		}
		return status, ok, nil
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
		if !ok && made != "" {
			return 1, false, &takeBack{others: true}
		}
		if !ok {
			return 1, false, nil
		}
		s.record("Commits never pushed: " + choices[i].Label)
		switch choices[i].Key {
		case 'p':
			status, ok, err := s.pushUnpushed(u)
			if err != nil && made != "" {
				return 1, false, &takeBack{err: err, others: true}
			}
			if err != nil {
				s.println("\nCouldn't put " + them + " on top of " + s.stateRepoName() + "'s newer commits, so nothing was changed:")
				s.println(component.Indent(err.Error()) + "\n")
				choices = choices[1:]
				continue
			}
			return status, ok, nil
		case 'u':
			if err := u.Undo(); err != nil {
				return s.stopBefore(&stopError{first: "couldn't undo " + them, detail: err.Error()}), false, nil
			}
			for _, c := range u.Commits {
				s.println("Undid " + c.ID)
				s.record("Undid " + c.ID)
			}
			s.useMovedCheckout()
			return 0, true, nil
		}
		if made != "" {
			return 1, false, &takeBack{others: true}
		}
		s.println(s.nothingChanged())
		s.recordEnd("Outcome: no changes made.")
		return 1, false, nil
	}
}

// pushUnpushed replays the commits never pushed on top of any the upstream
// gained, and pushes them. When they can't be replayed, it leaves them as
// they were and returns git's error, having said nothing. ok is false when
// the run stops, with its exit status.
func (s *Session) pushUnpushed(u *staterepo.Unpushed) (status int, ok bool, conflict error) {
	if err := u.Replay(); err != nil {
		return 1, false, err
	}
	s.checkoutMoved = true
	if err := u.Push(s.changeSetUI(), s.stateRepoName(), "run `macelium resolve` again"); err != nil {
		return s.stopBefore(s.pushFailure(err)), false, nil
	}
	s.recordPushed(s.repo)
	// The fetch that found them predates the push.
	s.runChecks(true, component.Checkout)
	s.useMovedCheckout()
	return 0, true, nil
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
			return &stopError{first: s.stateRepoName() + " has newer commits", fix: "resolve needs them, so that it compares this Mac with the latest."}
		case err != nil:
			return &stopError{"couldn't pull " + s.stateRepoName(), err.Error(), "Commit or discard your changes in " + s.repo + "."}
		}
		if changed {
			s.useMovedCheckout()
		}
	}
	return nil
}

// anyDiffers says in a line what differs, then the warnings, and reports
// whether there is anything to decide or run.
func (s *Session) anyDiffers(warnings []string) bool {
	secs, jobs, silent := sections(s.triageItems())
	upgrades := s.upgradeItems()
	s.readDiffs(secs)
	differs := len(secs)+len(jobs)+len(silent)+len(upgrades) > 0
	line := s.overview(secs, jobs, silent, len(upgrades))
	s.println()
	switch {
	case differs:
		s.println(line)
	case line != "":
		s.println("Nothing to resolve. " + line)
	default:
		s.println(noChangesLine)
	}
	s.printDiffWarnings(warnings)
	return differs
}

// triage is Reconcile: it goes through what the checks found a section at a
// time, then the jobs (sections.go), asks about the upgrades, checks that the
// decisions can be carried out, and asks to go ahead. It returns a decision for
// each item and job. ok is false when nothing is to run, with status the exit
// status, having said why.
func (s *Session) triage() (decisions []component.Decision, status int, ok bool) {
	items := s.triageItems()
	decisions, status, ok = s.decide(sections(items))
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
	if items := s.upgradeItems(); len(items) > 0 {
		var answer string
		if upgrades, answer, ok = s.askUpgrades(items); !ok {
			return nil, 1, false
		}
		s.recordUpgrades(upgrades, answer)
	}
	if decisions, ok = s.checkAppManagement(decisions); !ok {
		return nil, 1, false
	}
	s.recordDecisions(decisions)
	all := append(decisions, upgrades...)
	if !slices.ContainsFunc(all, func(d component.Decision) bool { return !d.Undecided() }) {
		s.println("\nNo changes made.")
		s.recordEnd("Outcome: no changes made.")
		return nil, 0, false
	}
	// A skipped item a restore would still change, or an adopted one no edit
	// can stop it changing, stops before anything runs.
	refused := s.cannotSkip(decisions, component.Decision.Undecided)
	for _, r := range s.cannotSkip(decisions, keeps) {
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
		s.println("brew bundle cannot be kept from them. Choose to install them, or edit the Brewfile yourself, then run macelium resolve again.")
		s.printStopped("no changes made")
		return nil, 1, false
	}
	if err := s.uncommitted(decisions); err != nil {
		return nil, s.stopBefore(err), false
	}
	s.printReady(all)
	// With nothing highlighted, an Enter typed ahead, as after an answering
	// letter, cannot go ahead before the summary is read.
	if answer := s.confirmAs("Go ahead?", "Go ahead", "Stop, change nothing", term.NoDefault); answer != 0 {
		s.record("Go ahead? " + answerWord(answer))
		s.println("No changes made.")
		s.recordEnd("Outcome: no changes made.")
		return nil, 0, false
	}
	s.record("Go ahead? yes")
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
