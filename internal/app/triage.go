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

// apply decides first and executes after. It asks whether to restore every
// item that has a non-destructive restore or to go through each; asks about
// every other item on its own either way; shows the decisions and asks once
// to go ahead; then writes this Mac's overlays, restores the items chosen
// Restore, and commits the adoptions for every Mac in one change set.

// entry is an item apply triages, with the component that found it.
type entry struct {
	c    component.Component
	item component.Item
}

// decision is what was chosen for an entry.
type decision struct {
	entry
	choice component.Resolution
}

// triageEntries returns the items apply triages, in registry order: all
// but the commits the checkout lacks, which apply offers to pull first, and
// the upgrades, which run as part of brew bundle.
func (s *Session) triageEntries() []entry {
	var entries []entry
	for _, c := range s.components {
		for _, check := range c.Checks() {
			for _, item := range check.Items {
				if item.Kind != component.Behind && item.Kind != component.Outdated {
					entries = append(entries, entry{c, item})
				}
			}
		}
	}
	return entries
}

// restorable reports whether restoring all chooses e: its item is decided,
// and its component can make the restore.
func (e entry) restorable() bool {
	return e.item.Decided() && slices.Contains(e.choices(), component.Restore)
}

// choiceOrder is the order the choices are listed in.
var choiceOrder = []component.Resolution{component.AdoptAll, component.AdoptLocal, component.Restore, component.RestoreShared, component.Skip}

func choiceLabel(r component.Resolution) string {
	switch r {
	case component.AdoptAll:
		return "Adopt for all Macs"
	case component.AdoptLocal:
		return "Adopt for this Mac only"
	case component.Restore:
		return "Restore this Mac"
	case component.RestoreShared:
		return "Restore the shared value, removing this Mac's override"
	}
	return "Skip"
}

// itemChoiceLabel is choiceLabel for an item, which names the values an
// item this Mac's overlay overrides has: this Mac's, the local one and the
// shared one.
func itemChoiceLabel(item component.Item, r component.Resolution) string {
	if item.Override == nil {
		return choiceLabel(r)
	}
	switch r {
	case component.AdoptAll:
		return "Keep this Mac's value, for all Macs, removing the override"
	case component.AdoptLocal:
		return "Keep this Mac's value, for this Mac only"
	case component.Restore:
		return "Restore the local value"
	}
	return choiceLabel(r)
}

// choices returns the choices an entry offers that its component can make.
func (e entry) choices() []component.Resolution {
	var out []component.Resolution
	for _, r := range choiceOrder {
		if !e.item.Offers(r) {
			continue
		}
		switch r {
		case component.AdoptAll:
			if _, ok := e.c.(component.Adopter); !ok {
				continue
			}
		case component.AdoptLocal:
			if _, ok := e.c.(component.LocalAdopter); !ok {
				continue
			}
		case component.Restore:
			if _, ok := e.c.(component.Restorer); !ok {
				continue
			}
		case component.RestoreShared:
			_, restores := e.c.(component.Restorer)
			if _, ok := e.c.(component.Overrider); !ok || !restores {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// The answers to apply's first question.
type scope int

const (
	scopeNone scope = iota
	scopeAll
	scopeEach
)

// askScope asks whether to restore all n, go through each, or make no
// change, naming the upgrades, which run either way unless no change is
// made. An empty reply restores all; no reply makes no change.
func (s *Session) askScope(n, upgrades int) scope {
	s.println("  y: restore all of them, then decide on the rest one at a time")
	s.println("  e: go through each item")
	s.println("  n: make no changes")
	switch {
	case upgrades == 1:
		s.println("The 1 upgrade runs with y or e.")
	case upgrades > 1:
		s.printf("The %d upgrades run with y or e.\n", upgrades)
	}
	for {
		answer, ok := s.prompt(fmt.Sprintf("Restore all %d to match the repo, or go through each? [Y/e/n] ", n))
		if !ok {
			s.println()
			return scopeNone
		}
		switch strings.ToLower(answer) {
		case "", "y", "yes":
			return scopeAll
		case "e", "each":
			return scopeEach
		case "n", "no":
			return scopeNone
		}
	}
}

func upgradesPhrase(n int) string {
	if n == 1 {
		return "1 upgrade"
	}
	return strconv.Itoa(n) + " upgrades"
}

// askItem asks what to do about an entry, the nth of total, offering its
// choices, and returns the one chosen and whether it asked. An entry with
// only Skip is skipped without asking.
func (s *Session) askItem(e entry, n, total int) (choice component.Resolution, asked, ok bool) {
	item := e.item
	s.printf("\n(%d of %d) %s: %s\n", n, total, e.c.Name(), item.Summary)
	switch {
	case item.Override != nil:
		s.println("  This Mac: " + item.Current)
		s.println("  Local:    " + item.Declared + sourceSuffix(item.Source))
		if item.Override.Source != "" {
			s.println("  Shared:   " + item.Override.Shared + " (" + item.Override.Source + ")")
		} else {
			s.println("  Shared:   not declared")
		}
	case item.Current != "" || item.Declared != "":
		line := "  " + item.Current + " → " + item.Declared
		if item.Source != "" {
			line += " (" + item.Source + ")"
		}
		s.println(line)
	}
	choices := e.choices()
	if len(choices) == 1 {
		s.println("  Skipped: macelium has nothing to do about it.")
		return component.Skip, false, true
	}
	def := len(choices)
	numbers := make([]string, len(choices))
	for i, r := range choices {
		label := itemChoiceLabel(item, r)
		if r == component.Restore && item.Destructive {
			label += " (removes it)"
		} else if r == component.Restore && !item.Prompts {
			def = i + 1
		}
		numbers[i] = strconv.Itoa(i + 1)
		s.printf("  %d) %s\n", i+1, label)
	}
	question := "Choose " + strings.Join(numbers[:len(numbers)-1], ", ") + " or " + numbers[len(numbers)-1]
	for {
		answer, ok := s.ask(question, strconv.Itoa(def))
		if !ok {
			return "", true, false
		}
		if i, err := strconv.Atoi(answer); err == nil && i >= 1 && i <= len(choices) {
			return choices[i-1], true, true
		}
	}
}

// sourceSuffix names where a value came from, after it, or nothing when
// that is unknown, as for an app's local value.
func sourceSuffix(source string) string {
	if source == "" {
		return ""
	}
	return " (" + source + ")"
}

// decide asks about every entry, naming the upgrades, and returns the
// decisions, and whether it asked about any one item and whether it asked
// the scope question. ok is false when apply is to make no change, with
// status its exit status.
func (s *Session) decide(entries []entry, upgrades int) (decisions []decision, asked, scoped bool, status int, ok bool) {
	n := 0
	for _, e := range entries {
		if e.restorable() {
			n++
		}
	}
	each := true
	if n > 0 {
		scoped = true
		s.println()
		switch s.askScope(n, upgrades) {
		case scopeNone:
			s.println("No changes made.")
			return nil, false, scoped, 0, false
		case scopeAll:
			each = false
		}
	}
	var ask []entry
	for _, e := range entries {
		if !each && e.restorable() {
			decisions = append(decisions, decision{e, component.Restore})
		} else {
			ask = append(ask, e)
		}
	}
	for i, e := range ask {
		choice, prompted, ok := s.askItem(e, i+1, len(ask))
		if !ok {
			return nil, false, scoped, 1, false
		}
		decisions = append(decisions, decision{e, choice})
		asked = asked || prompted
	}
	return decisions, asked, scoped, 0, true
}

// printDecisions prints the decisions grouped by choice, then the
// upgrades.
func (s *Session) printDecisions(decisions []decision, upgrades int) {
	s.println("\nDecisions:")
	for _, r := range choiceOrder {
		var lines []string
		for _, d := range decisions {
			if d.choice == r {
				lines = append(lines, d.c.Name()+": "+d.item.Summary)
			}
		}
		if len(lines) > 0 {
			s.printf("  %s (%d):\n", choiceLabel(r), len(lines))
			s.println(component.Indent(component.Indent(strings.Join(lines, "\n"))))
		}
	}
	if upgrades > 0 {
		s.printf("  And the %s the plan lists.\n", upgradesPhrase(upgrades))
	}
}

// cannotSkip returns the refusals of the components that say a restore
// would still change an item chosen one of choices, with each item's
// decision.
func (s *Session) cannotSkip(decisions []decision, choices ...component.Resolution) []decided {
	env := s.env()
	var out []decided
	for _, c := range s.components {
		sc, ok := c.(component.SkipChecker)
		if !ok {
			continue
		}
		choice := map[string]component.Resolution{}
		var items []component.Item
		for _, d := range decisions {
			if d.c == c && slices.Contains(choices, d.choice) {
				items = append(items, d.item)
				choice[d.item.Key] = d.choice
			}
		}
		if len(items) == 0 {
			continue
		}
		for _, r := range sc.CannotSkip(env, items) {
			out = append(out, decided{r, choice[r.Item.Key]})
		}
	}
	return out
}

// decided is a refusal with the choice made for its item.
type decided struct {
	component.Refusal
	choice component.Resolution
}

// noEdit reports whether no edit by hand can resolve a refusal of an
// adopted item: it names no file; or the file is the state repo's, and the
// item is adopted for this Mac only, whose edit would be for every Mac, or
// the adoption publishes by pr, whose edit is in a worktree that no restore
// on this Mac reads.
func (s *Session) noEdit(r decided) bool {
	shared := r.Path != "" && !filepath.IsAbs(r.Path)
	return r.Path == "" || shared && (r.choice == component.AdoptLocal || s.publish == staterepo.PR)
}

// refusalLine returns a refusal on one line: its item, then why.
func refusalLine(r component.Refusal) string {
	return strings.TrimSuffix(r.Item.Summary, ".") + " — " + r.Why
}

// editKey names an edit by hand: the item it was for, and the file, as the
// refusal named it.
func editKey(r component.Refusal) string { return r.Item.Key + "\x00" + r.Path }

// editUnskippable offers, for each item adopted that a restore would still
// change, to edit the file that lists it so: through cs for the state
// repo's, directly for this Mac's own. An item adopted for this Mac only
// from the state repo's file has no edit for this Mac alone. It then checks
// again, and returns the edits made, by editKey, and this Mac's files
// edited. apply stops before the go-ahead on a refusal with no edit
// (noEdit), so one reaching here is one the files changed into since. When an item still cannot be left out, or an editor fails, it
// puts this Mac's files back as they were and returns ok false, having said
// why.
func (s *Session) editUnskippable(decisions []decision, cs *staterepo.ChangeSet) (edited map[string]bool, overlays []string, ok bool) {
	refused := s.cannotSkip(decisions, component.AdoptAll, component.AdoptLocal)
	if len(refused) == 0 {
		return nil, nil, true
	}
	edited = map[string]bool{}
	originals := map[string][]byte{}
	restore := func() {
		for path, data := range originals {
			if err := os.WriteFile(path, data, 0o600); err != nil {
				s.warn("could not put back " + path + ": " + err.Error())
			}
		}
	}
	for _, r := range refused {
		var ran bool
		var err error
		switch {
		case s.noEdit(r):
			r.Path = ""
			_, err = s.offerEditor(notAdopted, r.Refusal, "", nil)
		case filepath.IsAbs(r.Path):
			if _, saved := originals[r.Path]; !saved {
				data, rerr := os.ReadFile(r.Path)
				if rerr != nil {
					err = rerr
					break
				}
				originals[r.Path] = data
			}
			if ran, err = s.offerEditor(notAdopted, r.Refusal, filepath.Dir(r.Path), nil); ran && !slices.Contains(overlays, r.Path) {
				overlays = append(overlays, r.Path)
			}
		default:
			ran, err = s.offerEditor(notAdopted, r.Refusal, cs.Root, cs)
		}
		if err != nil {
			restore()
			s.println(err.Error())
			return nil, nil, false
		}
		if ran {
			edited[editKey(r.Refusal)] = true
		}
	}
	still := s.cannotSkip(decisions, component.AdoptAll, component.AdoptLocal)
	if len(still) == 0 {
		return edited, overlays, true
	}
	restore()
	lines := make([]string, len(still))
	for i, r := range still {
		lines[i] = refusalLine(r.Refusal)
	}
	s.println("\nbrew bundle would still install these, which were adopted, so nothing is restored and this Mac's files are as they were:")
	s.println(component.Indent(strings.Join(lines, "\n")))
	return nil, nil, false
}

// chosen returns the items each component was chosen r for.
func chosen(decisions []decision, c component.Component, r component.Resolution) []component.Item {
	var items []component.Item
	for _, d := range decisions {
		if d.c == c && d.choice == r {
			items = append(items, d.item)
		}
	}
	return items
}

// execute carries out the decisions: this Mac's overlay writes, the
// restores in registry order, then one change set for every adoption for
// every Mac, after whose push the dotfiles it changed are brought in line. It returns apply's exit status.
func (s *Session) execute(decisions []decision) int {
	x := s.executor()
	env := s.env()
	var adopting []component.Component
	var touches []string
	for _, c := range s.components {
		if a, ok := c.(component.Adopter); ok {
			if items := chosen(decisions, c, component.AdoptAll); len(items) > 0 {
				adopting = append(adopting, c)
				touches = append(touches, a.Touches(env, items)...)
			}
		}
	}
	// The change set's preconditions come first, so a checkout that cannot
	// take the adoptions stops apply before anything changes.
	var cs *staterepo.ChangeSet
	if len(adopting) > 0 {
		open := staterepo.Open
		if s.publish == staterepo.PR {
			open = staterepo.OpenPR
		}
		var err error
		if cs, err = open(s.changeSetUI(), s.repo, touches); err != nil {
			s.printStopped(err.Error())
			return 1
		}
		// The pull request goes to the repo the branch is pushed to, not
		// the one gh would pick from the checkout's remotes. Only a
		// github.com URL names it as gh takes it: an ssh host alias or an
		// insteadOf shorthand is left to gh, which resolves those itself.
		if host, path, ok := parseGitURL(pushURL(cs)); ok && cs.Mode == staterepo.PR && strings.EqualFold(host, "github.com") {
			cs.PRRepo = "github.com/" + path
		}
		defer func() {
			if err := cs.Close(); err != nil {
				s.printError(err.Error())
			}
		}()
	}
	// An adopted item a restore would still change gets its edit by hand
	// first, so the restores never install what was adopted away.
	edited, overlays, ok := s.editUnskippable(decisions, cs)
	if !ok {
		why := "no changes restored"
		if cs != nil {
			if err := cs.Discard(); err != nil {
				why += "; " + err.Error()
			}
		}
		s.stopKeeping(why, overlays)
		return 1
	}
	for _, c := range s.components {
		if p, ok := c.(component.Preparer); ok {
			p.PrepareRestore()
		}
	}
	s.useStepLog(s.applyLog())

	// 1. This Mac's overlays.
	for _, c := range s.components {
		a, ok := c.(component.LocalAdopter)
		items := chosen(decisions, c, component.AdoptLocal)
		if !ok || len(items) == 0 {
			continue
		}
		s.heading("Adopting for this Mac only: " + c.Name())
		written, refused, err := a.AdoptLocal(x, env, items)
		overlays = s.wrote(overlays, written)
		for _, r := range refused {
			if edited[editKey(r)] {
				continue
			}
			if _, eerr := s.offerEditor(notAdopted, r, filepath.Dir(r.Path), nil); eerr != nil {
				s.warn(eerr.Error())
			}
		}
		if err != nil {
			s.stopKeeping(err.Error(), overlays)
			return 1
		}
	}

	// The overrides of the items chosen RestoreShared go before the
	// restores, which then restore the state repo's values. An item whose
	// override stays is not restored, since its restore would restore the
	// override's value.
	kept := map[string]bool{}
	for _, c := range s.components {
		o, ok := c.(component.Overrider)
		items := chosen(decisions, c, component.RestoreShared)
		if !ok || len(items) == 0 {
			continue
		}
		s.heading("Removing this Mac's overrides: " + c.Name())
		written, refused, err := o.DropOverrides(x, env, items)
		overlays = s.wrote(overlays, written)
		for _, r := range refused {
			ran, eerr := s.offerEditor(overrideStays, r, filepath.Dir(r.Path), nil)
			if eerr != nil {
				s.warn(eerr.Error())
			}
			// An edit by hand counts once the override is gone: dropping
			// it again then changes nothing and refuses nothing.
			if ran && eerr == nil {
				var again []component.Refusal
				var w []string
				w, again, eerr = o.DropOverrides(x, env, []component.Item{r.Item})
				overlays = s.wrote(overlays, w)
				ran = len(again) == 0 && eerr == nil
			}
			if !ran {
				kept[r.Item.Key] = true
				s.warn("restored nothing for " + r.Item.Summary + ", since this Mac's override of it stays")
			}
		}
		if err != nil {
			s.stopKeeping(err.Error(), overlays)
			return 1
		}
	}

	// 2. The restores, each of only the items chosen Restore or
	// RestoreShared.
	for _, c := range s.components {
		r, ok := c.(component.Restorer)
		if !ok {
			continue
		}
		items := chosen(decisions, c, component.Restore)
		for _, item := range chosen(decisions, c, component.RestoreShared) {
			if !kept[item.Key] {
				items = append(items, item)
			}
		}
		if err := r.Restore(x, env, items); err != nil {
			s.stopKeeping(err.Error(), overlays)
			return 1
		}
	}

	// 3. One change set for every adoption for every Mac.
	if cs != nil {
		if overlays, ok = s.adopt(cs, decisions, adopting, overlays, edited); !ok {
			return 1
		}
	}
	if len(overlays) > 0 {
		s.println("\nWritten on this Mac only: " + strings.Join(overlays, ", "))
	}
	s.printWarnings()
	s.println()
	s.printOutcome("Apply complete")
	return 0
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

// adopt writes the adoptions for every Mac through cs, then commits and
// pushes them, and once they are pushed removes this Mac's overrides of
// the items adopted and brings the dotfiles the push changed in line
// (converge), returning overlays with the files that wrote. In PR mode it
// records the items as awaiting the pull request instead, which holds the
// override removal until it merges. An item
// edited for by hand already, which the writer then finds nothing to do
// for, counts as adopted. On a stop it reverts what the change set's
// writers changed, says why, and returns false, with no override removed.
func (s *Session) adopt(cs *staterepo.ChangeSet, decisions []decision, adopting []component.Component, overlays []string, edited map[string]bool) ([]string, bool) {
	env := s.env()
	var adopted []component.Item
	fail := func(why string) ([]string, bool) {
		if err := cs.Discard(); err != nil {
			why += "; " + err.Error()
		}
		s.stopKeeping(why, overlays)
		return overlays, false
	}
	// Which deployed files match their sources, before any writer runs, is
	// what the convergence after the push goes by.
	differing, recordErr := dotfiles.Differing(env)
	hooksCurrent, hooksErr := apps.Current(env)
	for _, c := range adopting {
		items := chosen(decisions, c, component.AdoptAll)
		s.heading("Adopting for all Macs: " + c.Name())
		refused, err := c.(component.Adopter).Adopt(s.executor(), cs, env, items)
		if err != nil {
			return fail(err.Error())
		}
		out := map[string]bool{}
		for _, r := range refused {
			if edited[editKey(r)] {
				continue
			}
			ran, err := s.offerEditor(notAdopted, r, cs.Root, cs)
			if err != nil {
				return fail(err.Error())
			}
			if !ran {
				out[r.Item.Key] = true
			}
		}
		for _, item := range items {
			if !out[item.Key] {
				adopted = append(adopted, item)
			}
		}
	}
	if len(cs.Paths()) == 0 || len(adopted) == 0 {
		if err := cs.Discard(); err != nil {
			s.warn(err.Error())
		}
		s.println("Nothing to commit: no adoption for all Macs was written.")
		return overlays, true
	}
	err := cs.Commit(staterepo.Commit{
		Message:  adoptMessage(adopted),
		Validate: validateStateFiles,
		Review:   adoptReview(cs),
		Resume:   "run macelium apply again",
	})
	if err != nil {
		moved := errors.Is(err, staterepo.ErrMoveToOverlay)
		why := "nothing was committed: " + err.Error()
		if derr := cs.Discard(); derr != nil {
			why += "; " + derr.Error()
		}
		if moved {
			overlays = s.adoptLocallyInstead(decisions, adopted, overlays)
		}
		s.stopKeeping(why, overlays)
		return overlays, false
	}
	if err := cs.Publish(nil); err != nil {
		why := "committed in " + cs.Where() + ", but not pushed: " + err.Error()
		if cs.Pushed() {
			why = err.Error() + "; until the branch merges, what it adopts shows as drift, which a restore would undo on this Mac"
		}
		s.stopKeeping(why, overlays)
		return overlays, false
	}
	if cs.Mode == staterepo.PR {
		// The overrides go, and the deployed files catch up as drift, once
		// the pull request merges (pending.go).
		if err := s.recordPending(cs.PRURL, adopting, adopted); err != nil {
			s.warn("could not record what " + cs.PRURL + " adopts as awaiting it: " + err.Error() + "; until it merges, what it adopts shows as drift, which a restore would undo on this Mac")
		} else {
			s.println("\nUntil " + cs.PRURL + " merges, plan lists what it adopts as awaiting it, and apply leaves that as it is on this Mac.")
		}
		return overlays, true
	}
	overlays = s.dropAdoptedOverrides(adopting, adopted, overlays)
	s.converge(cs, differing, recordErr)
	s.convergeHooks(cs, hooksCurrent, hooksErr)
	return overlays, true
}

// converge brings this Mac's deployed files in line with what was just
// published: chezmoi apply --force on each target chezmoi manages whose
// source the change set changed and whose live file matched its source
// before the writers ran, differing being those that did not. Any other
// changed target, such as one whose edits the operator kept, is not forced
// and shows as drift at the next plan. No adopted item's restore runs: an
// adoption takes this Mac's own value. A failure is a warning, with nothing
// rolled back, and what it left shows again at the next plan.
func (s *Session) converge(cs *staterepo.ChangeSet, differing map[string]bool, recordErr error) {
	const later = ", so this Mac's dotfiles that differ from what was published show at the next plan"
	targets, err := dotfiles.Deployed(s.env(), cs.Root, cs.Paths())
	if err != nil {
		s.warn("could not find the dotfiles the adoption changed: " + err.Error() + later)
		return
	}
	if len(targets) == 0 {
		return
	}
	if recordErr != nil {
		s.warn("could not tell which dotfiles matched their sources before the adoption: " + recordErr.Error() + later)
		return
	}
	var force []string
	for _, target := range targets {
		if !differing[target] {
			force = append(force, target)
		}
	}
	if len(force) == 0 {
		return
	}
	s.heading("Bringing this Mac's dotfiles in line with what was published")
	if s.interactive("chezmoi", append([]string{"apply", "--force"}, force...)...) != 0 {
		s.warn("chezmoi apply failed on " + strings.Join(force, ", ") + later)
	}
}

// convergeHooks runs, after the push, the after-apply of each app whose
// hook, watches list or watched files the change set changed, and records
// the hooks as run, when none was pending before the writers ran (current).
// When one was, they stay pending, for the next plan to show as before. A
// failure is a warning, with nothing rolled back.
func (s *Session) convergeHooks(cs *staterepo.ChangeSet, current bool, err error) {
	const later = ", so the apps hooks show as pending at the next plan"
	if err != nil {
		s.warn("could not tell whether the apps hooks had run before the adoption: " + err.Error() + later)
		return
	}
	if !current {
		return
	}
	if err := apps.Converge(s.executor(), s.env(), cs.Paths()); err != nil {
		s.warn(err.Error() + later)
	}
}

// dropAdoptedOverrides removes this Mac's overrides of the items adopted
// for every Mac, now that the state repo has their values, and returns
// overlays with the files that wrote. One it cannot remove is reported,
// naming it, with nothing rolled back, since the adoption is published: the
// item shows again at the next plan.
func (s *Session) dropAdoptedOverrides(adopting []component.Component, adopted []component.Item, overlays []string) []string {
	env := s.env()
	for _, c := range adopting {
		o, ok := c.(component.Overrider)
		if !ok {
			continue
		}
		var items []component.Item
		for _, item := range adopted {
			if item.Component == c.Name() && item.Override != nil {
				items = append(items, item)
			}
		}
		if len(items) == 0 {
			continue
		}
		s.heading("Removing this Mac's overrides: " + c.Name())
		written, refused, err := o.DropOverrides(s.executor(), env, items)
		overlays = s.wrote(overlays, written)
		stays := func(item component.Item, why string) {
			s.warn("adopted for all Macs, but this Mac's override of " + item.Summary + " stays: " + why + ", so it shows again at the next plan")
		}
		for _, r := range refused {
			stays(r.Item, r.Why)
		}
		if err != nil {
			s.warn("could not remove this Mac's overrides of what was adopted for all Macs: " + err.Error() + "; they show again at the next plan")
		}
	}
	return overlays
}

// adoptReview returns the review of an adoption: its target is the URL the
// remote pushes to as configured, its pushurl else its url, before any
// insteadOf rewrites it, and, on github.com, its visibility as gh reports
// it. Off GitHub, or when gh fails, it shows none and defaults to no.
func adoptReview(cs *staterepo.ChangeSet) *staterepo.Review {
	remote := pushURL(cs)
	r := &staterepo.Review{Target: remote, KnownOnly: true}
	if host, path, ok := parseGitURL(remote); ok && strings.EqualFold(host, "github.com") {
		// The host, as gh otherwise takes GH_HOST's.
		if v, status := run.Output("gh", "repo", "view", "github.com/"+path, "--json", "visibility", "--jq", ".visibility"); status == 0 {
			r.Visibility = strings.ToUpper(strings.TrimSpace(v))
		}
	}
	return r
}

// pushURL returns the URL cs's remote pushes to as configured, its pushurl
// else its url, before any insteadOf rewrites it, or the remote's name when
// it has neither.
func pushURL(cs *staterepo.ChangeSet) string {
	remote, _ := run.Output("git", "-C", cs.Root, "config", "--get", "remote."+cs.Remote+".pushurl")
	if remote == "" {
		remote, _ = run.Output("git", "-C", cs.Root, "config", "--get", "remote."+cs.Remote+".url")
	}
	if remote == "" {
		remote = cs.Remote
	}
	return remote
}

// adoptLocallyInstead offers, for each adopted item that offers it, to
// adopt it for this Mac only instead, and returns the overlays with those
// it wrote.
func (s *Session) adoptLocallyInstead(decisions []decision, adopted []component.Item, overlays []string) []string {
	env := s.env()
	for _, c := range s.components {
		a, ok := c.(component.LocalAdopter)
		if !ok {
			continue
		}
		var items []component.Item
		for _, d := range decisions {
			if d.c != c || d.choice != component.AdoptAll || !d.item.Offers(component.AdoptLocal) {
				continue
			}
			for _, it := range adopted {
				if it.Key == d.item.Key && s.confirm("Adopt "+c.Name()+": "+it.Summary+" for this Mac only instead?", true) == 0 {
					items = append(items, it)
				}
			}
		}
		if len(items) == 0 {
			continue
		}
		written, refused, err := a.AdoptLocal(s.executor(), env, items)
		overlays = append(overlays, written...)
		for _, r := range refused {
			if _, eerr := s.offerEditor(notAdopted, r, filepath.Dir(r.Path), nil); eerr != nil {
				s.warn(eerr.Error())
			}
		}
		if err != nil {
			s.warn(err.Error())
		}
	}
	return overlays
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
	if r.Path == "" {
		s.printf("%s: %s\n  %s.\n", lead, r.Item.Summary, r.Why)
		return false, nil
	}
	s.printf("%s: %s\n  %s, so macelium won't edit it line by line.\n", lead, r.Item.Summary, r.Why)
	path := r.Path
	if cs != nil {
		path = filepath.Join(root, r.Path)
	}
	if s.confirm("Open "+path+" in your editor to make the change yourself?", false) != 0 {
		return false, nil
	}
	edit := func(path string) error {
		argv := run.EditArgv(path)
		if s.interactive(argv[0], argv[1:]...) != 0 {
			return errors.New("the editor failed on " + path)
		}
		return nil
	}
	if cs != nil {
		return true, cs.Run(func(root string) error { return edit(filepath.Join(root, r.Path)) })
	}
	return true, edit(path)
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

// stopKeeping says the command stopped, for why, after listing the overlay
// files written on this Mac, which stay as chosen.
func (s *Session) stopKeeping(why string, overlays []string) {
	if len(overlays) > 0 {
		s.println("\nKept on this Mac, as chosen: " + strings.Join(overlays, ", "))
	}
	s.printStopped(why)
}
