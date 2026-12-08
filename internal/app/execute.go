package app

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
)

// execution carries out the decisions, in three parts: the state repo's
// changes, pushed (publish); this Mac's own records (saveRecords); and the
// changes to this Mac (changeMac).
type execution struct {
	*Session
	decisions []component.Decision
	upgrades  []component.Item
	// cs is the change set pushed, or nil when there was nothing to push, and
	// published are the keys of the items the state repo now has as they were
	// decided.
	cs        *staterepo.ChangeSet
	published map[string]bool
	// The deployed files, which of them differed from their sources, and
	// whether no apps hook was pending, before the change set was written,
	// which decides what is brought in line after the push (toConverge,
	// convergeHooks).
	live                   dotfiles.Live
	differing              map[string]bool
	differingErr, hooksErr error
	hooksCurrent           bool
	// localFiles are this Mac's own files written, saved the items whose records
	// are, and undecided those whose file's edit by hand was declined.
	localFiles       []string
	saved, undecided map[string]bool
	// settled are the items taken over, or skipped once Homebrew refused to.
	settled map[string]bool
	// restored are the components whose restores are made, changed those whose
	// other changes to this Mac are too, and changing whether any has begun.
	restored, changed map[component.Component]bool
	changing          bool
}

// execute is Apply: it works out the steps of decisions, which is all it takes
// of how they were made, and carries them out. It returns false when it
// stopped, having said why: for the state repo's changes not being pushed, with
// nothing on this Mac changed, or for one of this Mac's records that can't be
// written. Any later failure is recorded, and stops nothing but what needs it.
func (s *Session) execute(decisions []component.Decision) bool {
	decisions, upgrades, held := splitUpgrades(decisions)
	s.holdBack(held)
	e := &execution{Session: s, decisions: only(decisions, func(d component.Decision) bool { return !d.Undecided() }), upgrades: upgrades,
		published: map[string]bool{}, saved: map[string]bool{}, undecided: map[string]bool{}, settled: map[string]bool{},
		restored: map[component.Component]bool{}, changed: map[component.Component]bool{}}
	if !e.publish() {
		return false
	}
	s.prepareRestores(len(upgrades) > 0)
	err := e.saveRecords()
	if err == nil {
		err = e.changeMac()
	}
	if err != nil {
		e.stopUnsaved(err)
		return false
	}
	e.printLocalFiles()
	return true
}

// printLocalFiles says which of this Mac's own files were written.
func (e *execution) printLocalFiles() {
	if len(e.localFiles) > 0 {
		e.println("\nWritten on this Mac only: " + strings.Join(e.localFiles, ", "))
		e.record("Written on this Mac only: " + strings.Join(e.localFiles, ", "))
	}
}

// publish writes what is for every Mac through one change set, then commits
// and pushes it. On a stop, a decline or a failure it returns false, having
// said why, with nothing on this Mac changed.
func (e *execution) publish() bool {
	adopting, touches := e.touches(e.decisions)
	if len(adopting) == 0 {
		return true
	}
	env := e.env()
	cs, err := staterepo.Open(e.changeSetUI(), e.repo, touches)
	if err != nil {
		e.stopUnpublished(err, nil)
		return false
	}
	// The files before which of them differ, so that an edit made in between
	// shows as one.
	if e.live, e.differingErr = dotfiles.ReadLive(env); e.differingErr == nil {
		e.differing, e.differingErr = dotfiles.Differing(env)
	}
	if e.differingErr == nil {
		// A file being added is the component's own to write.
		for _, d := range e.decisions {
			if reconcile.IsNew(d.Item) && d.Target != "" {
				e.differing[d.Target] = true
			}
		}
	}
	e.hooksCurrent, e.hooksErr = apps.Current(env)
	var merged []component.Decision
	for _, c := range adopting {
		e.ui().Step("Adopting for all Macs: " + c.Name())
		m, err := e.writeShared(c, cs)
		if err != nil {
			e.stopUnpublished(err, cs)
			return false
		}
		merged = append(merged, m...)
	}
	if err := e.editShared(cs); err != nil {
		e.stopUnpublished(err, cs)
		return false
	}
	if len(cs.Paths()) == 0 {
		// A merge that is the state repo's file as it is still goes to this Mac.
		e.markPublished(merged)
		if err := cs.Discard(); err != nil {
			e.warn(err.Error())
		}
		e.println("Nothing to commit: " + e.stateRepoName() + " already has these changes.")
		e.record("Nothing to commit.")
		return true
	}
	writing := only(e.decisions, component.Decision.WritesRepo)
	err = cs.Commit(staterepo.Commit{
		Message:  adoptMessage(writing),
		Validate: validateStateFiles,
		Review:   adoptReview(cs),
		Resume:   "run macelium resolve again",
	})
	if err != nil {
		e.stopUnpublished(err, cs)
		return false
	}
	if err := cs.Publish(nil); err != nil {
		stop := e.pushFailure(err)
		e.recordEnd("Stopped: " + stop.first)
		e.printStop(stop.first, stop.detail, "Your changes are committed in "+cs.Root+", but not pushed.",
			"Nothing else was changed. Run `macelium resolve` to pick up from here.")
		return false
	}
	e.cs = cs
	e.markPublished(writing)
	e.recordPublished(cs)
	return true
}

func (e *execution) markPublished(decisions []component.Decision) {
	for _, d := range decisions {
		e.published[d.Key] = true
	}
}

// writeShared writes c's items for every Mac through cs, with an edit by hand
// for each it won't write line by line, and returns those it merged. An item
// that can't be written, or whose edit is declined, is an error.
func (e *execution) writeShared(c component.Component, cs *staterepo.ChangeSet) (merged []component.Decision, err error) {
	merges := func(d component.Decision) bool { return d.Outcome.Repo == component.RepoMerged }
	writing := only(of(c, e.decisions), component.Decision.WritesRepo)
	var refused []component.Refusal
	if merging := only(writing, merges); len(merging) > 0 {
		if merged, refused, err = c.(component.Merger).Merge(cs, e.env(), merging); err != nil {
			return nil, err
		}
	}
	if adopting := slices.DeleteFunc(writing, merges); len(adopting) > 0 {
		r, err := c.(component.Adopter).Adopt(e.executor(), cs, e.env(), adopting)
		if err != nil {
			return nil, err
		}
		refused = append(refused, r...)
	}
	for _, r := range refused {
		if ran, err := e.offerEditor(notAdopted, r, cs.Root, cs); err != nil {
			return nil, err
		} else if !ran {
			return nil, errors.New("not adopted: " + strings.TrimSuffix(r.Item.Summary, "."))
		}
	}
	return merged, nil
}

// editShared offers to edit by hand each state repo file that would still
// have brew bundle change an item adopted for every Mac, and fails when one
// still does.
func (e *execution) editShared(cs *staterepo.ChangeSet) error {
	adopted := func(d component.Decision) bool {
		return keeps(d) && d.WritesRepo() && d.Outcome.Repo != component.RepoMerged
	}
	still := func() []refusedDecision {
		return slices.DeleteFunc(e.cannotSkip(e.decisions, adopted), func(r refusedDecision) bool { return filepath.IsAbs(r.Path) })
	}
	for _, r := range still() {
		if _, err := e.offerEditor(notAdopted, r.Refusal, cs.Root, cs); err != nil {
			return err
		}
	}
	left := still()
	if len(left) == 0 {
		return nil
	}
	lines := make([]string, len(left))
	for i, r := range left {
		lines[i] = refusalLine(r.Refusal)
	}
	e.recordRefusals("brew bundle would still install these, which were adopted:", left)
	return errors.New("brew bundle would still install these, which were adopted:\n" + component.Indent(strings.Join(lines, "\n")))
}

// stopUnpublished discards what cs wrote, unless it is nil, and says the run
// stopped for err before the commit.
func (e *execution) stopUnpublished(err error, cs *staterepo.ChangeSet) {
	first, detail, _ := strings.Cut(err.Error(), "\n")
	if cs != nil {
		if derr := cs.Discard(); derr != nil {
			detail = strings.TrimSpace(detail + "\n" + derr.Error())
		}
	}
	first = "nothing was committed: " + first
	// The log, which anyone on this Mac can read, gets no item's values.
	e.recordEnd("Stopped: nothing was committed")
	e.printStop(first, detail, "Nothing on this Mac was changed. Run `macelium resolve` to start again.")
}

// written returns c's decisions that can go on to this Mac: those the state
// repo has as they were decided, or that leave it as it is, less those left
// undecided since.
func (e *execution) written(c component.Component) []component.Decision {
	return only(of(c, e.decisions), func(d component.Decision) bool {
		return (e.published[d.Key] || !d.WritesRepo()) && !e.undecided[d.Key]
	})
}

// saveRecords writes this Mac's own records: none for what follows the state
// repo, now that the push is done, and those of what is kept on this Mac only
// and of what is ignored. Its error is a file that could not be written.
func (e *execution) saveRecords() error {
	if err := e.keepLines(); err != nil {
		return err
	}
	for _, c := range e.components {
		for _, answer := range []component.MacAnswer{component.MacFollow, component.MacLocal, component.MacIgnore} {
			if err := e.saveRecordsOf(c, answer, e.written(c)); err != nil {
				return err
			}
		}
	}
	if err := e.protectIgnored(); err != nil {
		return err
	}
	return e.editLocal()
}

// keepLines saves what this Mac's .zshrc or .gitconfig has to keep in its
// .local file, before the state repo's version replaces it.
func (e *execution) keepLines() error {
	for _, c := range e.components {
		files, ok := c.(*dotfiles.Component)
		if !ok {
			continue
		}
		for _, d := range e.decisions {
			if d.Target == "" || d.Outcome != reconcile.Follow {
				continue
			}
			written, err := files.KeepLines(e.env(), d.Target)
			if err != nil {
				return err
			}
			if written != "" {
				e.localFiles = e.wrote(e.localFiles, []string{written})
			}
		}
	}
	return nil
}

// recordSteps are the steps that write each answer's records.
var recordSteps = map[component.MacAnswer]string{
	component.MacFollow: "Removing this Mac's own values: ",
	component.MacLocal:  "Saving for this Mac only: ",
	component.MacIgnore: "Ignoring on this Mac: ",
}

// saveRecordsOf writes the records of those of decisions, c's, with answer.
func (e *execution) saveRecordsOf(c component.Component, answer component.MacAnswer, decisions []component.Decision) error {
	decisions = only(decisions, func(d component.Decision) bool { return d.Outcome.Mac == answer })
	r, ok := c.(component.Recorder)
	if !ok || len(decisions) == 0 {
		return nil
	}
	// Most of what follows the state repo has no record to remove.
	if answer != component.MacFollow || slices.ContainsFunc(decisions, func(d component.Decision) bool { return d.Compared.Exception() != nil }) {
		e.ui().Step(recordSteps[answer] + c.Name())
	}
	record := func(decisions []component.Decision) ([]component.Refusal, error) {
		written, refused, err := r.Record(e.executor(), e.env(), decisions)
		e.localFiles = e.wrote(e.localFiles, written)
		return refused, err
	}
	refused, err := record(decisions)
	if err != nil {
		return err
	}
	lead := notSaved
	if answer == component.MacFollow {
		lead = notRemoved
	}
	for _, r := range refused {
		one := only(decisions, func(d component.Decision) bool { return d.Key == r.Item.Key })
		err := e.editByHand(lead, r, func() (bool, error) {
			refused, err := record(one)
			// The writer may not read a value's line edited by hand either, so
			// that edit counts whatever it says.
			return answer == component.MacFollow && len(refused) > 0, err
		})
		if err != nil {
			return err
		}
	}
	for _, d := range decisions {
		e.saved[d.Key] = !e.undecided[d.Key]
	}
	return nil
}

// protectIgnored has every component keep what it installs from here on off
// what this Mac ignores.
func (e *execution) protectIgnored() error {
	for _, c := range e.components {
		if p, ok := c.(component.IgnoredProtector); ok {
			if err := p.ProtectIgnored(e.env()); err != nil {
				return err
			}
		}
	}
	return nil
}

// editByHand offers to edit by hand this Mac's file that r names, then runs
// again, which writes r's item and reports whether it still refuses it. An
// item whose edit is declined, or that has none, is left undecided. Its
// error is an editor that failed, or again's.
func (e *execution) editByHand(lead string, r component.Refusal, again func() (refused bool, err error)) error {
	ran, err := e.offerEditor(lead, r, "", nil)
	if err != nil {
		return err
	}
	if ran {
		e.localFiles = e.wrote(e.localFiles, []string{r.Path})
		refused, err := again()
		if err != nil || !refused {
			return err
		}
	}
	e.leaveUndecided(r.Item)
	return nil
}

// leaveUndecided keeps item out of every later step, as a skipped one is.
func (e *execution) leaveUndecided(item component.Item) {
	if e.undecided[item.Key] {
		return
	}
	e.undecided[item.Key] = true
	for _, c := range e.components {
		if w, ok := c.(component.Withholder); ok && c.Name() == item.Component {
			w.Withhold([]component.Item{item})
		}
	}
	e.record("Left undecided: " + itemRef(item))
	e.warn("left undecided: " + item.Summary)
}

// editLocal offers to edit by hand each of this Mac's own files that would
// still have brew bundle change an item kept as this Mac has it, and leaves one it still
// would undecided.
func (e *execution) editLocal() error {
	still := func() []refusedDecision {
		return slices.DeleteFunc(e.cannotSkip(e.decisions, keeps), func(r refusedDecision) bool { return e.undecided[r.Item.Key] })
	}
	for _, r := range still() {
		if !filepath.IsAbs(r.Path) {
			continue
		}
		if err := e.editByHand(notSaved, r.Refusal, func() (bool, error) { return false, nil }); err != nil {
			return err
		}
	}
	for _, r := range still() {
		e.leaveUndecided(r.Item)
	}
	return nil
}

// changeMac makes the changes to this Mac: every file, each component's
// other restores, what its adopted items need, and the apps hooks
// the push changed. Its error is a record, of an app Homebrew refused to take
// over, that could not be written; any other failure is recorded.
func (e *execution) changeMac() error {
	e.changing = true
	e.writeFiles()
	for _, c := range e.components {
		if err := e.restore(c); err != nil {
			return err
		}
		e.restored[c] = true
		if err := e.finishAdopting(c); err != nil {
			return err
		}
		e.changed[c] = true
	}
	e.convergeHooks()
	return nil
}

// restore makes c's decisions that change what this Mac has.
func (e *execution) restore(c component.Component) error {
	r, ok := c.(component.Restorer)
	if !ok {
		return nil
	}
	restoring := only(e.written(c), component.Decision.Restores)
	if t, ok := c.(component.TakerOver); ok {
		asked, err := e.takeOver(c, t, restoring)
		if err != nil {
			return err
		}
		restoring = slices.DeleteFunc(restoring, func(d component.Decision) bool { return asked[d.Key] })
	}
	failedBefore := e.failedSteps()
	if err := r.Restore(e.executor(), e.env(), restoring); err != nil {
		e.println("Failed: " + err.Error())
		// A restore whose own steps list the failure is not listed again.
		if e.failedSteps() == failedBefore {
			e.recordFailure(sectionTitle(c.Name()), err.Error())
		}
	}
	return nil
}

// finishAdopting has c do what its adopted items need on this Mac
// (component.AdoptFinisher), and take over the apps installed by hand that are
// now listed.
func (e *execution) finishAdopting(c component.Component) error {
	adopted := only(e.written(c), func(d component.Decision) bool { return d.WritesRepo() || d.Outcome.Mac == component.MacLocal })
	if f, ok := c.(component.AdoptFinisher); ok && len(adopted) > 0 {
		f.FinishAdopting(e.executor(), e.env(), adopted)
	}
	t, ok := c.(component.TakerOver)
	if !ok {
		return nil
	}
	_, err := e.takeOver(c, t, only(adopted, component.Decision.TakesOver))
	return err
}

// takeOver runs t, which is c, over decisions' items, and asks about each that
// Homebrew refused to take over whether to replace it, ignore it, or leave it
// undecided, as with no answer. It returns the keys of those it asked about.
// Its error is an ignore that could not be recorded.
func (e *execution) takeOver(c component.Component, t component.TakerOver, decisions []component.Decision) (asked map[string]bool, err error) {
	run := func(decisions []component.Decision) (refused []component.Item) {
		items := make([]component.Item, len(decisions))
		for i, d := range decisions {
			items[i] = d.Item
		}
		installed, refused := t.TakeOver(e.executor(), items)
		for _, item := range installed {
			e.settled[item.Key] = true
		}
		return refused
	}
	refused := run(decisions)
	asked = map[string]bool{}
	var answers []component.Decision
	for i, item := range refused {
		d := only(decisions, func(d component.Decision) bool { return d.Key == item.Key })[0]
		answer, ok := e.pickItem(item, reconcile.ToReplace(d, item), place{n: i + 1, total: len(refused)})
		if !ok {
			answer = component.Decision{Item: item}
		}
		if answer.Undecided() {
			e.settled[item.Key] = true
		}
		asked[item.Key] = true
		answers = append(answers, answer)
	}
	e.recordDecisions(answers)
	// The ignores first, so that one that can't be recorded stops the rest.
	if err := e.saveRecordsOf(c, component.MacIgnore, answers); err != nil {
		return nil, err
	}
	ignores := func(d component.Decision) bool { return d.Outcome.Mac == component.MacIgnore }
	for _, d := range only(answers, ignores) {
		e.settled[d.Key] = true
		if err := e.protectIgnored(); err != nil {
			return nil, err
		}
	}
	run(only(answers, func(d component.Decision) bool { return !d.Undecided() && d.Outcome.Mac != component.MacIgnore }))
	return asked, nil
}

// stopUnsaved says the run stopped for err, one of this Mac's records that
// could not be written, and lists what was not run.
func (e *execution) stopUnsaved(err error) {
	first, detail := e.unwritten(err)
	state := "Nothing was installed or changed on this Mac after that."
	switch {
	case e.changing:
		state = "What was installed or changed on this Mac before that stays. Nothing was after it."
	case e.cs != nil:
		state = e.stateRepoName() + " is pushed, but nothing was installed or changed on this Mac after that."
	}
	e.printLocalFiles()
	left := e.left()
	e.recordEnd("Stopped: "+first, fmt.Sprintf("Not run: %d", len(left)))
	e.printStop(first, detail, state)
	if len(left) > 0 {
		e.ui().Rule(fmt.Sprintf("Not run (%d)", len(left)))
		e.println(component.Indent(strings.Join(left, "\n")))
	}
	e.println("Run `macelium resolve` again once that's fixed.")
}

// left names what is decided and not yet done on this Mac.
func (e *execution) left() []string {
	var names []string
	for _, d := range e.decisions {
		c := e.componentOf(d.Item)
		if e.undecided[d.Key] || e.changed[c] || e.changing && dotfiles.Writes(d) {
			continue
		}
		done := e.saved[d.Key]
		switch {
		case d.Restores():
			done = e.restored[c] || e.settled[d.Key]
		case d.Outcome.Mac == component.MacFollow:
			done = done || e.published[d.Key]
		}
		// What is left once an item is adopted: an app to take over, or a
		// dotfile to write.
		more := d.TakesOver() && !e.settled[d.Key] || dotfiles.Writes(d)
		if !done || more {
			names = append(names, e.displayName(d.Item))
		}
	}
	for _, c := range e.components {
		if e.restored[c] {
			continue
		}
		for _, name := range upgradeNames(slices.DeleteFunc(slices.Clone(e.upgrades), func(item component.Item) bool { return item.Component != c.Name() })) {
			names = append(names, "Upgrade "+name)
		}
	}
	if e.cs == nil {
		return names
	}
	if !e.changing {
		files, scripts, _ := e.toConverge()
		for _, f := range files {
			names = append(names, apps.FileStep(e.env(), f.Path))
		}
		for _, script := range scripts {
			names = append(names, apps.FileStep(e.env(), script))
		}
	}
	if e.hooksCurrent {
		hooks, _ := apps.Changed(e.env(), e.cs.Paths())
		for _, hook := range hooks {
			names = append(names, apps.HookName(hook))
		}
	}
	return names
}

// toConverge returns the deployed files to bring in line with what was just
// published, and the scripts to run for it: each target chezmoi manages, and
// this Mac does not ignore, whose source the change set changed and whose live
// file matched its source before the change set was written. Any other, such
// as one whose edits the operator kept, shows as drift at the next diff.
func (e *execution) toConverge() (files []dotfiles.Pushed, scripts []string, err error) {
	if e.cs == nil {
		return nil, nil, nil
	}
	targets, scripts, err := dotfiles.Deployed(e.env(), e.cs.Root, e.cs.Paths())
	if err != nil || len(targets)+len(scripts) == 0 {
		return nil, nil, err
	}
	if e.differingErr != nil {
		return nil, nil, e.differingErr
	}
	ignoring, err := apps.IgnoredFiles(e.env())
	if err != nil {
		return nil, nil, err
	}
	for _, target := range targets {
		if e.differing[target] || ignoring[target] {
			continue
		}
		if f, ok := e.live.Pushed(e.env(), target); ok {
			files = append(files, f)
		}
	}
	return files, slices.DeleteFunc(scripts, func(script string) bool { return e.differing[script] }), nil
}

// writeFiles writes every file, wherever its contents come from: chosen ones,
// the apps' among them, and those the push changed. It then runs the scripts
// the push changed. No adopted item's restore runs: an adoption takes this
// Mac's own value.
func (e *execution) writeFiles() {
	i := slices.IndexFunc(e.components, func(c component.Component) bool { _, ok := c.(*dotfiles.Component); return ok })
	if i < 0 {
		return
	}
	files := e.components[i].(*dotfiles.Component)
	files.RegenerateConfig(e.executor(), e.written(files))
	pushed, scripts, err := e.toConverge()
	if err != nil {
		e.executor().FailedStep("Bringing this Mac's dotfiles in line with what was published", err.Error())
	}
	var writing []component.Decision
	for _, c := range e.components {
		writing = append(writing, only(e.written(c), dotfiles.Writes)...)
	}
	files.WriteFiles(e.executor(), e.env(), writing, pushed)
	// Named as a file is, so that its failure holds the hooks that watch the
	// state repo's files.
	files.RunScripts(e.executor(), e.env(), apps.FilesStep+" ", scripts)
}

// convergeHooks runs, after the push, the after-apply of each app whose
// hook, watches list or watched files the change set changed, and records
// the hooks as run, when none was pending before the change set was written.
// When one was, they stay pending, for the next diff to show as before.
func (e *execution) convergeHooks() {
	if e.cs == nil {
		return
	}
	err := e.hooksErr
	if err == nil && e.hooksCurrent {
		err = apps.Converge(e.executor(), e.env(), e.cs.Paths())
	}
	if err != nil {
		e.executor().FailedStep("Apps hooks", err.Error())
	}
}

// wrote says which of this Mac's files were written, and returns localFiles
// with them.
func (s *Session) wrote(localFiles, written []string) []string {
	for _, w := range written {
		if !slices.Contains(localFiles, w) {
			localFiles = append(localFiles, w)
		}
		s.println("Wrote " + w)
	}
	return localFiles
}

// adoptReview returns the review of an adoption: its target is the URL the
// remote pushes to as configured, its pushurl else its url, before any
// insteadOf rewrites it, and, on a forge, its visibility as the forge
// reports it. Off a forge, or when the forge can't say, it shows none and
// defaults to no.
func adoptReview(cs *staterepo.ChangeSet) *staterepo.Review {
	remote := pushURL(cs.Root, cs.Remote)
	return &staterepo.Review{Target: remote, KnownOnly: true, Visibility: visibility(remote)}
}

// visibility returns the visibility of the repo at url as its forge reports
// it, or "" off a forge, or when the forge can't say.
func visibility(url string) string {
	if f, path := forgeOf(url); f != nil {
		if repo, err := f.Lookup(path); err == nil {
			return repo.Visibility
		}
	}
	return ""
}

// isPublic reports whether the state repo's forge says it is public, which it
// asks once a run.
func (s *Session) isPublic() bool {
	if s.public == nil {
		branch, _ := run.Output("git", "-C", s.repo, "symbolic-ref", "-q", "--short", "HEAD")
		remote, _ := run.Output("git", "-C", s.repo, "config", "--get", "branch."+branch+".remote")
		public := visibility(pushURL(s.repo, cmp.Or(remote, "origin"))) == "PUBLIC"
		s.public = &public
	}
	return *s.public
}

// pushURL returns the URL a checkout's remote pushes to as configured, its
// pushurl else its url, before any insteadOf rewrites it, or the remote's
// name when it has neither.
func pushURL(root, remote string) string {
	url, _ := run.Output("git", "-C", root, "config", "--get", "remote."+remote+".pushurl")
	if url == "" {
		url, _ = run.Output("git", "-C", root, "config", "--get", "remote."+remote+".url")
	}
	if url == "" {
		url = remote
	}
	return url
}

// The lead-ins of offerEditor: what was not written in the state repo, not
// saved for this Mac only, and not removed from this Mac's own files.
const (
	notAdopted = "Not adopted"
	notSaved   = "Not saved"
	notRemoved = "Not removed"
)

// offerEditor says what was not done, as lead, and why a writer refused an
// item, and, when it names a file, offers to open it in $EDITOR, through cs
// when the file is in the state repo, whose root is root. It reports
// whether the editor ran, and fails when it did and exited non-zero.
func (s *Session) offerEditor(lead string, r component.Refusal, root string, cs *staterepo.ChangeSet) (bool, error) {
	refusal := lead + ": " + itemRef(r.Item) + " — " + r.Why
	if r.Path == "" {
		s.printf("%s: %s\n  %s.\n", lead, r.Item.Summary, r.Why)
		s.record(refusal)
		return false, nil
	}
	s.printf("%s: %s\n  %s, so macelium won't edit it line by line.\n", lead, r.Item.Summary, r.Why)
	path := r.Path
	if cs != nil {
		path = filepath.Join(root, r.Path)
	}
	question := "Open " + path + " in your editor to make the change yourself?"
	answer := s.confirm(question, false)
	if answer != 0 {
		s.record(refusal, question+" "+answerWord(answer))
		return false, nil
	}
	edit := func(path string) error {
		argv := run.EditArgv(path)
		if s.interactive(argv[0], argv[1:]...) != 0 {
			return errors.New("the editor failed on " + path)
		}
		return nil
	}
	var err error
	if cs != nil {
		err = cs.Run(func(root string) error { return edit(filepath.Join(root, r.Path)) })
	} else {
		err = edit(path)
	}
	outcome := "edited"
	if err != nil {
		outcome = "failed: " + err.Error()
	}
	s.record(refusal, question+" yes", "Editor: "+outcome)
	return true, err
}

// recordPublished records the commit an adoption for every Mac published.
func (s *Session) recordPublished(cs *staterepo.ChangeSet) {
	head, _ := run.Output("git", "-C", cs.Root, "rev-parse", "HEAD")
	s.record("Published: commit " + strings.TrimSpace(head) + " pushed to " + cs.Remote + "/" + cs.Branch)
}

// adoptMessage is the commit message of an adoption: how many items, from
// which Mac, then each item's key on a line of its own.
func adoptMessage(decisions []component.Decision) string {
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	changes := "1 change"
	if len(decisions) != 1 {
		changes = strconv.Itoa(len(decisions)) + " changes"
	}
	keys := make([]string, len(decisions))
	for i, d := range decisions {
		keys[i] = d.Key
	}
	return "macelium: adopt " + changes + " from " + host + "\n\n" + strings.Join(keys, "\n")
}
