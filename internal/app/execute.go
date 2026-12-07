package app

import (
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
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
)

// execution carries out the decisions, in three parts: the state repo's
// changes, pushed (publish); this Mac's own records (saveRecords); and the
// changes to this Mac (changeMac).
type execution struct {
	*Session
	decisions []decision
	upgrades  []component.Item
	// cs is the change set pushed, or nil when there was nothing to push, and
	// adopted are the items the state repo now has as they were decided.
	cs      *staterepo.ChangeSet
	adopted []component.Item
	// Which deployed files differed from their sources, and whether no apps
	// hook was pending, before the change set was written, which decides what
	// is brought in line after the push (converge).
	differing              map[string]bool
	differingErr, hooksErr error
	hooksCurrent           bool
	// overlays are this Mac's own files written, saved the items whose records
	// are, and undecided those whose file's edit by hand was declined.
	overlays         []string
	saved, undecided map[string]bool
	// settled are the items taken over, or skipped once Homebrew refused to.
	settled map[string]bool
	// restored are the components whose restores are made, changed those whose
	// other changes to this Mac are too, and changing whether any has begun.
	restored, changed map[component.Component]bool
	changing          bool
}

// execute carries out the decisions, upgrades being those brew bundle may
// make. It returns false when it stopped, having said why: for the state
// repo's changes not being pushed, with nothing on this Mac changed, or for
// one of this Mac's records that can't be written. Any later failure is
// recorded, and stops nothing but what needs it.
func (s *Session) execute(decisions []decision, upgrades []component.Item) bool {
	e := &execution{Session: s, decisions: decisions, upgrades: upgrades,
		saved: map[string]bool{}, undecided: map[string]bool{}, settled: map[string]bool{},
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
	e.printOverlays()
	return true
}

// printOverlays says which of this Mac's own files were written.
func (e *execution) printOverlays() {
	if len(e.overlays) > 0 {
		e.println("\nWritten on this Mac only: " + strings.Join(e.overlays, ", "))
		e.record("Written on this Mac only: " + strings.Join(e.overlays, ", "))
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
	e.differing, e.differingErr = dotfiles.Differing(env)
	e.hooksCurrent, e.hooksErr = apps.Current(env)
	var merged []component.Item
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
		e.adopted = merged
		if err := cs.Discard(); err != nil {
			e.warn(err.Error())
		}
		e.println("Nothing to commit: " + e.stateRepoName() + " already has these changes.")
		e.record("Nothing to commit.")
		return true
	}
	for _, c := range adopting {
		e.adopted = append(e.adopted, forAllMacs(e.decisions, c)...)
	}
	err = cs.Commit(staterepo.Commit{
		Message:  adoptMessage(e.adopted),
		Validate: validateStateFiles,
		Review:   adoptReview(cs),
		Resume:   "run macelium apply again",
	})
	if err != nil {
		e.stopUnpublished(err, cs)
		return false
	}
	if err := cs.Publish(nil); err != nil {
		stop := e.pushFailure(err)
		e.recordEnd("Stopped: " + stop.first)
		e.printStop(stop.first, stop.detail, "Your changes are committed in "+cs.Root+", but not pushed.",
			"Nothing else was changed. Run `macelium apply` to pick up from here.")
		return false
	}
	e.cs = cs
	e.recordPublished(cs)
	return true
}

// writeShared writes c's items for every Mac through cs, with an edit by hand
// for each it won't write line by line, and returns those it merged. An item
// that can't be written, or whose edit is declined, is an error.
func (e *execution) writeShared(c component.Component, cs *staterepo.ChangeSet) (merged []component.Item, err error) {
	var refused []component.Refusal
	if merging := chosen(e.decisions, c, component.MergeBoth); len(merging) > 0 {
		if merged, refused, err = c.(component.Merger).Merge(cs, e.env(), merging); err != nil {
			return nil, err
		}
	}
	if items := chosen(e.decisions, c, component.AdoptAll); len(items) > 0 {
		r, err := c.(component.Adopter).Adopt(e.executor(), cs, e.env(), items)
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
	still := func() []decided {
		return slices.DeleteFunc(e.cannotSkip(e.decisions, component.AdoptAll), func(r decided) bool { return filepath.IsAbs(r.Path) })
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
	e.printStop(first, detail, "Nothing on this Mac was changed. Run `macelium apply` to start again.")
}

// itemsOf returns c's among items.
func itemsOf(c component.Component, items []component.Item) []component.Item {
	return slices.DeleteFunc(slices.Clone(items), func(item component.Item) bool { return item.Component != c.Name() })
}

// saveRecords writes this Mac's own records: what it ignores, and the values
// it keeps for itself. A value the state repo's replaces goes now that the
// push is done. Its error is a file that could not be written.
func (e *execution) saveRecords() error {
	var ignoring []component.Ignored
	for _, d := range e.decisions {
		if d.choice == component.Ignore {
			ignoring = append(ignoring, d.item.Ignored)
		}
	}
	if len(ignoring) > 0 {
		e.ui().Step("Ignoring on this Mac")
		var err error
		if e.overlays, err = e.ignore(ignoring, e.overlays); err != nil {
			return err
		}
	}
	for _, d := range e.decisions {
		e.saved[d.item.Key] = e.saved[d.item.Key] || d.choice == component.Ignore
	}
	for _, c := range e.components {
		published := itemsOf(c, e.adopted)
		// First, since what follows can ignore an app again.
		if u, ok := c.(component.Unignorer); ok && len(published) > 0 {
			written, err := u.Unignore(e.env(), published)
			e.overlays = e.wrote(e.overlays, written)
			if err != nil {
				return err
			}
		}
		dropping := slices.DeleteFunc(slices.Clone(published), func(item component.Item) bool { return item.Override == nil })
		if err := e.dropOverrides(c, append(dropping, chosen(e.decisions, c, component.RestoreShared)...)); err != nil {
			return err
		}
		if err := e.adoptLocal(c, chosen(e.decisions, c, component.AdoptLocal)); err != nil {
			return err
		}
		// An app added, whose copy here is kept.
		var keeping []component.Item
		for _, d := range e.decisions {
			if d.c == c && d.added() != nil && d.afterAdding == component.AdoptLocal {
				keeping = append(keeping, *d.added())
			}
		}
		if err := e.adoptLocal(c, keeping); err != nil {
			return err
		}
		var err error
		if e.overlays, err = e.ignoreLeftovers(c, published, e.overlays); err != nil {
			return err
		}
	}
	return e.editLocal()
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
		e.overlays = e.wrote(e.overlays, []string{r.Path})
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

// dropOverrides removes this Mac's own values of c's items, so that the
// state repo's apply.
func (e *execution) dropOverrides(c component.Component, items []component.Item) error {
	o, ok := c.(component.Overrider)
	if !ok || len(items) == 0 {
		return nil
	}
	e.ui().Step("Removing this Mac's own values: " + c.Name())
	drop := func(items []component.Item) ([]component.Refusal, error) {
		written, refused, err := o.DropOverrides(e.executor(), e.env(), items)
		e.overlays = e.wrote(e.overlays, written)
		return refused, err
	}
	refused, err := drop(items)
	if err != nil {
		return err
	}
	for _, r := range refused {
		err := e.editByHand(overrideStays, r, func() (bool, error) {
			refused, err := drop([]component.Item{r.Item})
			return len(refused) > 0, err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// adoptLocal adopts c's items for this Mac only, and ignores what those that
// removed an app's entry leave on this Mac.
func (e *execution) adoptLocal(c component.Component, items []component.Item) error {
	a, ok := c.(component.LocalAdopter)
	if !ok || len(items) == 0 {
		return nil
	}
	e.ui().Step("Adopting for this Mac only: " + c.Name())
	adopt := func(items []component.Item) ([]component.Refusal, error) {
		written, refused, err := a.AdoptLocal(e.executor(), e.env(), items)
		e.overlays = e.wrote(e.overlays, written)
		return refused, err
	}
	refused, err := adopt(items)
	if err != nil {
		return err
	}
	for _, r := range refused {
		// The writer may not read the line edited by hand either, so the edit
		// counts whatever it says.
		err := e.editByHand(notAdopted, r, func() (bool, error) {
			_, err := adopt([]component.Item{r.Item})
			return false, err
		})
		if err != nil {
			return err
		}
	}
	items = slices.DeleteFunc(slices.Clone(items), func(item component.Item) bool { return e.undecided[item.Key] })
	if e.overlays, err = e.ignoreLeftovers(c, items, e.overlays); err != nil {
		return err
	}
	for _, item := range items {
		e.saved[item.Key] = true
	}
	return nil
}

// editLocal offers to edit by hand each of this Mac's own files that would
// still have brew bundle change an adopted item, and leaves one it still
// would undecided.
func (e *execution) editLocal() error {
	still := func() []decided {
		return slices.DeleteFunc(e.cannotSkip(e.decisions, component.AdoptAll, component.AdoptLocal), func(r decided) bool { return e.undecided[r.Item.Key] })
	}
	for _, r := range still() {
		if !filepath.IsAbs(r.Path) {
			continue
		}
		if err := e.editByHand(notAdopted, r.Refusal, func() (bool, error) { return false, nil }); err != nil {
			return err
		}
	}
	for _, r := range still() {
		e.leaveUndecided(r.Item)
	}
	return nil
}

// changeMac makes the changes to this Mac: the dotfiles the push changed,
// each component's restores, what its adopted items need, and the apps hooks
// the push changed. Its error is a record, of an app Homebrew refused to take
// over, that could not be written; any other failure is recorded.
func (e *execution) changeMac() error {
	e.changing = true
	e.converge()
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

// restore restores c's items chosen Restore or RestoreShared.
func (e *execution) restore(c component.Component) error {
	r, ok := c.(component.Restorer)
	if !ok {
		return nil
	}
	items := append(chosen(e.decisions, c, component.Restore), chosen(e.decisions, c, component.RestoreShared)...)
	items = slices.DeleteFunc(items, func(item component.Item) bool { return e.undecided[item.Key] })
	if t, ok := c.(component.TakerOver); ok {
		asked, err := e.takeOver(c, t, items)
		if err != nil {
			return err
		}
		items = slices.DeleteFunc(items, func(item component.Item) bool {
			return slices.ContainsFunc(asked, func(d decision) bool { return d.item.Key == item.Key })
		})
	}
	failedBefore := e.failedSteps()
	if err := r.Restore(e.executor(), e.env(), items); err != nil {
		e.println("Failed: " + err.Error())
		// A restore whose own steps list the failure is not listed again.
		if e.failedSteps() == failedBefore {
			e.recordFailure(sectionTitle(c), err.Error())
		}
	}
	return nil
}

// finishAdopting has c do what its adopted items need on this Mac
// (component.AdoptFinisher), and take over those to be taken over once they
// are listed, as was chosen at their question (component.Item's Added).
func (e *execution) finishAdopting(c component.Component) error {
	items := itemsOf(c, e.adopted)
	for _, item := range chosen(e.decisions, c, component.AdoptLocal) {
		if !e.undecided[item.Key] {
			items = append(items, item)
		}
	}
	if f, ok := c.(component.AdoptFinisher); ok && len(items) > 0 {
		f.FinishAdopting(e.executor(), e.env(), items)
	}
	t, ok := c.(component.TakerOver)
	if !ok {
		return nil
	}
	var replacing, unasked []component.Item
	for _, d := range e.decisions {
		added := d.added()
		if d.c != c || added == nil || !slices.ContainsFunc(items, func(item component.Item) bool { return item.Key == d.item.Key }) {
			continue
		}
		if added.Question == "" {
			unasked = append(unasked, *added)
		} else if d.afterAdding == component.Restore {
			replacing = append(replacing, *added)
		}
	}
	e.runTakeOver(t, replacing)
	_, err := e.takeOver(c, t, unasked)
	return err
}

// runTakeOver runs t over items, and returns those it refused.
func (e *execution) runTakeOver(t component.TakerOver, items []component.Item) (refused []component.Item) {
	installed, refused := t.TakeOver(e.executor(), items)
	for _, item := range installed {
		e.settled[item.Key] = true
	}
	return refused
}

// takeOver runs t, which is c, over items, and asks about each item it
// refused, then replaces those chosen Restore and ignores those chosen
// AdoptLocal. It returns what was chosen for each item asked about, one with
// no answer being skipped. Its error is an ignore that could not be recorded.
func (e *execution) takeOver(c component.Component, t component.TakerOver, items []component.Item) ([]decision, error) {
	refused := e.runTakeOver(t, items)
	var asked []decision
	for i, item := range refused {
		choice, ok := e.pickItem(entry{c, item}, i+1, len(refused))
		if !ok {
			choice = component.Skip
		}
		if choice == component.Skip {
			e.settled[item.Key] = true
		}
		asked = append(asked, decision{entry: entry{c, item}, choice: choice})
	}
	e.recordDecisions(asked)
	// The ignores first, so that one that can't be recorded stops the rest.
	if err := e.adoptLocal(c, chosen(asked, c, component.AdoptLocal)); err != nil {
		return nil, err
	}
	e.runTakeOver(t, chosen(asked, c, component.Restore))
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
	e.printOverlays()
	left := e.left()
	e.recordEnd("Stopped: "+first, fmt.Sprintf("Not run: %d", len(left)))
	e.printStop(first, detail, state)
	if len(left) > 0 {
		e.ui().Rule(fmt.Sprintf("Not run (%d)", len(left)))
		e.println(component.Indent(strings.Join(left, "\n")))
	}
	e.println("Run `macelium apply` again once that's fixed.")
}

// left names what is decided and not yet done on this Mac.
func (e *execution) left() []string {
	var names []string
	for _, d := range e.decisions {
		if d.choice == component.Skip || e.undecided[d.item.Key] || e.changed[d.c] {
			continue
		}
		// What is left of an item once it is adopted or ignored: an app to take
		// over, or a dotfile to write.
		_, isFile := d.c.(*dotfiles.Component)
		added := d.added()
		more := added != nil && d.afterAdding != component.Skip && !e.settled[added.Key] || isFile && d.choice != component.AdoptAll
		restored := e.restored[d.c] && (d.choice == component.Restore || d.choice == component.RestoreShared)
		done := d.choice == component.AdoptAll || e.saved[d.item.Key] || e.settled[d.item.Key] || restored
		if !done || more {
			names = append(names, e.displayName(d.entry))
		}
	}
	for _, c := range e.components {
		if e.restored[c] {
			continue
		}
		for _, name := range upgradeNames(itemsOf(c, e.upgrades)) {
			names = append(names, "Upgrade "+name)
		}
	}
	if e.cs == nil {
		return names
	}
	if !e.changing {
		targets, _ := e.toConverge()
		for _, target := range targets {
			names = append(names, "chezmoi apply "+e.tilde(target))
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
// published: each target chezmoi manages whose source the change set changed
// and whose live file matched its source before the change set was written.
// Any other, such as one whose edits the operator kept, shows as drift at the
// next plan.
func (e *execution) toConverge() ([]string, error) {
	targets, err := dotfiles.Deployed(e.env(), e.cs.Root, e.cs.Paths())
	if err != nil || len(targets) == 0 {
		return nil, err
	}
	if e.differingErr != nil {
		return nil, e.differingErr
	}
	return slices.DeleteFunc(targets, func(target string) bool { return e.differing[target] }), nil
}

// converge runs chezmoi apply --force on the files toConverge returns. No
// adopted item's restore runs: an adoption takes this Mac's own value.
func (e *execution) converge() {
	if e.cs == nil {
		return
	}
	const step = "Bringing this Mac's dotfiles in line with what was published"
	targets, err := e.toConverge()
	if err != nil {
		e.executor().FailedStep(step, err.Error())
		return
	}
	if len(targets) == 0 {
		return
	}
	e.ui().Step(step)
	if e.interactive("chezmoi", append([]string{"apply", "--force"}, append(targets, "--keep-going")...)...) != 0 {
		e.recordFailure(apps.FilesStep, "it failed on at least one of "+strings.Join(targets, ", "))
	}
}

// convergeHooks runs, after the push, the after-apply of each app whose
// hook, watches list or watched files the change set changed, and records
// the hooks as run, when none was pending before the change set was written.
// When one was, they stay pending, for the next plan to show as before.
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

// wrote says which of this Mac's files were written, and returns overlays
// with them.
func (s *Session) wrote(overlays, written []string) []string {
	for _, w := range written {
		if !slices.Contains(overlays, w) {
			overlays = append(overlays, w)
		}
		s.println("Wrote " + w)
	}
	return overlays
}

// adoptReview returns the review of an adoption: its target is the URL the
// remote pushes to as configured, its pushurl else its url, before any
// insteadOf rewrites it, and, on a forge, its visibility as the forge
// reports it. Off a forge, or when the forge can't say, it shows none and
// defaults to no.
func adoptReview(cs *staterepo.ChangeSet) *staterepo.Review {
	remote := pushURL(cs.Root, cs.Remote)
	r := &staterepo.Review{Target: remote, KnownOnly: true}
	if f, path := forgeOf(remote); f != nil {
		if repo, err := f.Lookup(path); err == nil {
			r.Visibility = repo.Visibility
		}
	}
	return r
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

// The lead-ins of offerEditor: an adoption not written, and an override
// that stays.
const (
	notAdopted    = "Not adopted"
	overrideStays = "Override not removed"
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
func adoptMessage(items []component.Item) string {
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	changes := "1 change"
	if len(items) != 1 {
		changes = strconv.Itoa(len(items)) + " changes"
	}
	keys := make([]string, len(items))
	for i, item := range items {
		keys[i] = item.Key
	}
	return "macelium: adopt " + changes + " from " + host + "\n\n" + strings.Join(keys, "\n")
}
