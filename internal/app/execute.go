package app

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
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
	"github.com/dbaggott/macelium/internal/wording"
)

// execution carries out the decisions, in three parts: the state repo's
// changes, pushed (publish); this Mac's own records (saveRecords); and the
// changes to this Mac (changeMac).
type execution struct {
	*Run
	// decisions are those decided but the upgrades, and upgrades the upgrades
	// to run.
	decisions, upgrades []component.Decision
	// cs is the change set pushed, or nil when there was nothing to push, and
	// published are the keys of the items the state repo now has as they were
	// decided.
	cs        *staterepo.ChangeSet
	published map[string]bool
	// Whether no apps hook was pending before the change set was written, which
	// decides which run after the push (convergeHooks).
	hooksErr     error
	hooksCurrent bool
	// localFiles are this Mac's own files written, saved the items whose records
	// are, and leftOut those that go on to no later step: left undecided once
	// their file's edit by hand was declined, or written nothing of (leaveOut).
	localFiles     []string
	saved, leftOut map[string]bool
	// settled are the items taken over, or skipped once Homebrew refused to.
	settled map[string]bool
	// restored are the components whose restores are made, changed those whose
	// other changes to this Mac are too, and changing whether any has begun.
	restored, changed map[component.Component]bool
	changing          bool
}

// apply is Apply: it works out the steps of Reconcile's decisions, which is
// all it takes of how they were made, and carries them out. With nothing
// decided, it writes only the sync record. It stops, with its result absent,
// for the state repo's changes not being pushed, with nothing on this Mac
// changed, or for one of this Mac's records that can't be written. Any later
// failure is recorded, and stops nothing but what needs it.
func (r *Run) apply() {
	if r.decisions == nil {
		return
	}
	r.applied = r.carryOut(*r.decisions)
}

// carryOut carries out decisions, reporting whether it went on to the end.
func (r *Run) carryOut(decisions []component.Decision) bool {
	decisions, upgrades := splitUpgrades(decisions)
	e := &execution{Run: r, decisions: only(decisions, decided), upgrades: only(upgrades, decided),
		published: map[string]bool{}, saved: map[string]bool{}, leftOut: map[string]bool{}, settled: map[string]bool{},
		restored: map[component.Component]bool{}, changed: map[component.Component]bool{}}
	if len(e.decisions)+len(e.upgrades) > 0 {
		r.history.Applying()
	}
	if !e.publish() {
		return false
	}
	// Whatever is changed from here on, this Mac's files are checked against
	// the state repo as it now is.
	defer r.recordSync()
	r.prepareRestores(upgrades)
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
		e.println(wording.Fill("\nWritten on this {machine} only: ") + strings.Join(e.localFiles, ", "))
		e.record(wording.Fill("Written on this {machine} only: ") + strings.Join(e.localFiles, ", "))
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
	e.hooksCurrent, e.hooksErr = apps.Current(env)
	var merged []component.Decision
	for _, c := range adopting {
		e.ui().Step("Adopting for all machines: " + c.Name())
		m, err := e.writeShared(c, cs)
		if err != nil {
			e.stopUnpublished(err, cs)
			return false
		}
		merged = append(merged, m...)
	}
	writing := only(e.decisions, func(d component.Decision) bool { return d.WritesRepo() && !e.leftOut[d.Key] })
	if len(cs.Paths()) == 0 {
		// A merge that is the state repo's file as it is still goes to this Mac.
		e.markPublished(merged)
		if err := cs.Discard(); err != nil {
			e.warn(err.Error())
		}
		// What was left out says itself how it ended.
		if len(writing) > 0 {
			e.println("Nothing to commit: " + e.stateRepoName() + " already has these changes.")
			e.record("Nothing to commit.")
		}
		return true
	}
	review := adoptReview(cs)
	if files := e.dotfiles(); files != nil {
		review.Notes = files.NowForOneOS()
	}
	err = cs.Commit(staterepo.Commit{
		Message:  adoptMessage(writing),
		Validate: validateStateFiles,
		Review:   review,
		Resume:   "run macelium resolve again",
	})
	if err != nil {
		e.stopUnpublished(err, cs)
		return false
	}
	if err := cs.Publish(nil); err != nil {
		stop := e.pushFailure(err)
		e.recordEnd("Stopped: " + stop.first)
		e.stopShowing(stop.first, stop.detail, "Your changes are committed in "+cs.Root+", but not pushed.",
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
// for each it won't write line by line, and returns the merges it wrote as
// resolved. An item the writer left out (component.Leaving) is left out of
// every later step, as it ended; any other it refused ends as editByHand
// ends it. Its error is the writer's, or an editor that failed.
func (e *execution) writeShared(c component.Component, cs *staterepo.ChangeSet) (merged []component.Decision, err error) {
	writing := only(of(c, e.decisions), component.Decision.WritesRepo)
	if len(writing) == 0 {
		return nil, nil
	}
	refused, err := c.(component.Adopter).Adopt(e.executor(), cs, e.env(), writing)
	if err != nil {
		return nil, err
	}
	// A merge refused is not one written, even once edited by hand.
	unmerged := map[string]bool{}
	for _, r := range refused {
		unmerged[r.Item.Key] = true
		if r.Left != component.NotLeft {
			e.printf("%s: %s\n  %s.\n", notAdopted, r.Item.Summary, r.Why)
			if r.Left == component.LeftFailed {
				e.executor().Failed("Adopt "+e.displayName(r.Item), r.Why)
				e.leaveOut(r.Item)
			} else {
				e.leaveUndecided(r.Item)
			}
			continue
		}
		// The edit is the write: the writer is not run again on it.
		if err := e.editByHand(notAdopted, r, cs, func() (bool, error) { return false, nil }); err != nil {
			return nil, err
		}
	}
	return only(writing, func(d component.Decision) bool {
		return d.Outcome.Repo == component.RepoMerged && !unmerged[d.Key]
	}), nil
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
	// The log, which anyone on this Mac can read, gets no item's values.
	if committed := (*staterepo.CommittedError)(nil); errors.As(err, &committed) {
		e.recordEnd("Stopped: a writer committed to the state repo")
		next := "Run `macelium resolve` to push it, or undo it with git."
		if committed.Pushed || len(committed.Commits) == 0 {
			next = "Run `macelium resolve` to start again."
		}
		e.stopShowing(first, detail, wording.Fill("macelium made no commit of its own, and nothing on this {machine} was changed. ")+next)
		return
	}
	first = "nothing was committed: " + first
	e.recordEnd("Stopped: nothing was committed")
	e.stopShowing(first, detail, wording.Fill("Nothing on this {machine} was changed. Run `macelium resolve` to start again."))
}

// written returns c's decisions that can go on to this Mac: those the state
// repo has as they were decided, or that leave it as it is, less those left
// left out since.
func (e *execution) written(c component.Component) []component.Decision {
	return only(of(c, e.decisions), func(d component.Decision) bool {
		return (e.published[d.Key] || !d.WritesRepo()) && !e.leftOut[d.Key]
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
	return e.protectIgnored()
}

// keepLines saves what this Mac's version of a file has to keep in its .local
// file, before the state repo's version replaces it.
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
			written, err := files.KeepLines(e.history, e.env(), d.Target)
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
var recordSteps = map[component.MacAnswer]wording.Phrase{
	component.MacFollow: "Removing this {machine}'s own values: ",
	component.MacLocal:  "Saving for this {machine} only: ",
	component.MacIgnore: "Ignoring on this {machine}: ",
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
		e.ui().Step(wording.Fill(recordSteps[answer]) + c.Name())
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
		err := e.editByHand(lead, r, nil, func() (bool, error) {
			e.localFiles = e.wrote(e.localFiles, []string{r.Path})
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
		e.saved[d.Key] = !e.leftOut[d.Key]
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

// editByHand ends an item a writer refused, on either write path: it offers
// to edit by hand the file r names, in cs, or on this Mac when cs is nil, then
// runs again, which writes r's item and reports whether it still refuses it.
// An item whose edit is declined, that has none, or that is still refused is
// left undecided, and the run goes on. Its error is an editor that failed, or
// again's.
func (e *execution) editByHand(lead string, r component.Refusal, cs *staterepo.ChangeSet, again func() (refused bool, err error)) error {
	ran, err := e.offerEditor(lead, r, cs)
	if err != nil {
		return err
	}
	if ran {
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
	if !e.leaveOut(item) {
		return
	}
	e.record("Left undecided: " + itemRef(item))
	e.warn("left undecided: " + item.Summary)
}

// leaveOut keeps item out of every later step, reporting whether it was not
// already.
func (e *execution) leaveOut(item component.Item) bool {
	if e.leftOut[item.Key] {
		return false
	}
	e.leftOut[item.Key] = true
	for _, c := range e.components {
		if w, ok := c.(component.Withholder); ok && c.Name() == item.Component {
			w.Withhold([]component.Item{item})
		}
	}
	return true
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

// restore makes c's decisions that change what this Mac has, and runs its
// upgrades.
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
	restoring = append(restoring, of(c, e.upgrades)...)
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
		installed, refused := t.TakeOver(e.executor(), e.env(), items)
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
	state := wording.Fill("Nothing was installed or changed on this {machine} after that.")
	switch {
	case e.changing:
		state = wording.Fill("What was installed or changed on this {machine} before that stays. Nothing was after it.")
	case e.cs != nil:
		state = e.stateRepoName() + wording.Fill(" is pushed, but nothing was installed or changed on this {machine} after that.")
	}
	e.printLocalFiles()
	left := e.left()
	e.recordEnd("Stopped: "+first, fmt.Sprintf("Not run: %d", len(left)))
	e.stopShowing(first, detail, state)
	if len(left) > 0 {
		e.stopWith(1, stopLine{kind: rule, text: fmt.Sprintf("Not run (%d)", len(left))})
		e.stopWith(1, outLines(component.Indent(strings.Join(left, "\n")))...)
	}
	e.stopWith(1, outLines("Run `macelium resolve` again once that's fixed.")...)
}

func (e *execution) dotfiles() *dotfiles.Component {
	for _, c := range e.components {
		if f, ok := c.(*dotfiles.Component); ok {
			return f
		}
	}
	return nil
}

func (e *execution) replaces(d component.Decision) bool {
	if f := e.dotfiles(); f != nil {
		return f.Replaces(d)
	}
	return dotfiles.Replaces(d)
}

// left names what is decided and not yet done on this Mac.
func (e *execution) left() []string {
	var names []string
	for _, d := range e.decisions {
		c := e.componentOf(d.Item)
		if e.leftOut[d.Key] || e.changed[c] || e.changing && e.replaces(d) {
			continue
		}
		done := e.saved[d.Key]
		switch {
		case d.Restores():
			done = e.restored[c] || e.settled[d.Key]
		case d.Outcome.Mac == component.MacFollow, d.Outcome.Mac == component.MacAsIs:
			done = done || e.published[d.Key]
		}
		// What is left once an item is adopted: an app to take over, or a
		// dotfile to write.
		more := d.TakesOver() && !e.settled[d.Key] || e.replaces(d)
		if !done || more {
			names = append(names, e.displayName(d.Item))
		}
	}
	for _, c := range e.components {
		if e.restored[c] {
			continue
		}
		var items []component.Item
		for _, d := range of(c, e.upgrades) {
			items = append(items, d.Item)
		}
		for _, name := range upgradeNames(items) {
			names = append(names, "Upgrade "+name)
		}
	}
	if e.cs == nil {
		return names
	}
	if files, replacing := e.files(); files != nil && !e.changing {
		plan, _, _, _ := files.ToWrite(e.env(), replacing)
		for _, target := range plan.Targets() {
			if !slices.ContainsFunc(replacing, func(d component.Decision) bool { return d.Target == target }) {
				names = append(names, dotfiles.FileStep(e.env(), target))
			}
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

// files returns the dotfiles component, or nil, and the decisions, the apps'
// among them, that replace a file on this Mac.
func (e *execution) files() (files *dotfiles.Component, replacing []component.Decision) {
	files = e.dotfiles()
	for _, c := range e.components {
		replacing = append(replacing, only(e.written(c), e.replaces)...)
	}
	return files, replacing
}

// recordSync checks the sync record's fact of this Mac's files and writes it
// (dotfiles.RecordSync), warning when it can't.
func (r *Run) recordSync() {
	if r.files() == nil {
		return
	}
	if err := dotfiles.RecordSync(r.env()); err != nil {
		r.warn("could not record which files are as last synced: " + err.Error())
	}
}

// writeFiles writes every file that is to change, then runs chezmoi's scripts.
func (e *execution) writeFiles() {
	files, replacing := e.files()
	if files == nil {
		return
	}
	e.unwrittenFiles = files.WriteFiles(e.executor(), e.env(), replacing)
	maps.Copy(e.unwrittenFiles, files.RunScripts(e.executor(), e.env(), e.written(files)))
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
func adoptReview(cs *staterepo.ChangeSet) *staterepo.Review { return reviewOf(cs.Root, cs.Remote) }

// reviewOf returns the review of a commit in the checkout at root pushed to
// remote, as adoptReview describes it.
func reviewOf(root, remote string) *staterepo.Review {
	url := pushURL(root, remote)
	return &staterepo.Review{Target: run.HideCredentials(url), KnownOnly: true, Visibility: visibility(url)}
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
// when the file is in the state repo. It reports whether the editor ran, and
// fails when it did and exited non-zero.
func (s *Session) offerEditor(lead string, r component.Refusal, cs *staterepo.ChangeSet) (bool, error) {
	refusal := lead + ": " + itemRef(r.Item) + " — " + r.Why
	if r.Path == "" {
		s.printf("%s: %s\n  %s.\n", lead, r.Item.Summary, r.Why)
		s.record(refusal)
		return false, nil
	}
	s.printf("%s: %s\n  %s, so macelium won't edit it line by line.\n", lead, r.Item.Summary, r.Why)
	path := r.Path
	if cs != nil {
		path = filepath.Join(cs.Root, r.Path)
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
		_, err = cs.Run(func(root string) error { return edit(filepath.Join(root, r.Path)) })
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
	s.recordPushed(cs.Root)
	s.record("Published: commit " + s.history.Repo.After + " pushed to " + cs.Remote + "/" + cs.Branch)
}

// recordPushed records, in the run's record, the commit the run pushed the
// checkout at root to.
func (s *Session) recordPushed(root string) { s.history.Repo.After = head(root) }

// head returns the commit the checkout at root is at, or "".
func head(root string) string {
	out, _ := run.Output("git", "-C", root, "rev-parse", "-q", "--verify", "HEAD")
	return strings.TrimSpace(out)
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
