package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// resolve goes through what differs a section at a time, one per component with
// items to decide. Each group of a section (reconcile.Group) has a question of
// its own, with one answer for the whole group, or a list to decide each. A
// group's only item, and one in no group, is asked its own question. The jobs, then the upgrades,
// are a question each. A silent item, such as a missing guard hook, is never
// asked about. Nothing runs until the go-ahead.

// section is a component's items that resolve asks about together.
type section struct {
	component string
	items     []component.Item
}

// sectionNames are each built-in component's section title, and the
// singular and plural of what its items are, for the overview line.
var sectionNames = map[string]struct{ title, one, many string }{
	"dotfiles": {"Files", "file", "files"},
	"brew":     {"Homebrew", "Homebrew item", "Homebrew items"},
	"repo":     {"State repo", "state repo item", "state repo items"},
	"mise":     {"mise", "mise tool", "mise tools"},
	"macos":    {"macOS settings", "macOS setting", "macOS settings"},
	"apps":     {"Apps", "app item", "app items"},
	"guard":    {"Guard hooks", "guard hook", "guard hooks"},
}

func sectionTitle(component string) string {
	if n, ok := sectionNames[component]; ok {
		return n.title
	}
	return component
}

// nouns returns what one of a component's items, and several, are called.
func nouns(component string) (one, many string) {
	if names, ok := sectionNames[component]; ok {
		return names.one, names.many
	}
	return component + " item", component + " items"
}

// itemsPhrase counts n of a component's items, as the overview line does.
func itemsPhrase(component string, n int) string {
	one, many := nouns(component)
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// sections returns the items resolve asks about, a section per component in
// registry order, the jobs, and the silent items, which it does not ask about.
func sections(items []component.Item) (secs []section, jobs, silent []component.Item) {
	byComponent := map[string]int{}
	for _, item := range items {
		if item.Silent {
			silent = append(silent, item)
			continue
		}
		if reconcile.GroupOf(item) == reconcile.Jobs {
			jobs = append(jobs, item)
			continue
		}
		i, ok := byComponent[item.Component]
		if !ok {
			i = len(secs)
			byComponent[item.Component] = i
			secs = append(secs, section{component: item.Component})
		}
		secs[i].items = append(secs[i].items, item)
	}
	return secs, jobs, silent
}

// upgradeItems returns the upgrades the checks found, which run as part of
// brew bundle.
func (s *Session) upgradeItems() []component.Item {
	var items []component.Item
	for _, c := range s.components {
		for _, check := range c.Checks() {
			for _, item := range check.Items {
				if item.Kind == component.Outdated {
					items = append(items, item)
				}
			}
		}
	}
	return items
}

// overview returns resolve's one line of what differs: each section's count,
// the silent installs, the jobs and the upgrades, then each Summarizer's
// sentence.
func (s *Session) overview(secs []section, jobs, silent []component.Item, upgrades int) string {
	var parts []string
	for _, sec := range secs {
		verb := " differ"
		if len(sec.items) == 1 {
			verb = " differs"
		}
		parts = append(parts, itemsPhrase(sec.component, len(sec.items))+verb)
	}
	installs := map[string]int{}
	var order []string
	for _, item := range silent {
		if installs[item.Component] == 0 {
			order = append(order, item.Component)
		}
		installs[item.Component]++
	}
	for _, c := range order {
		if installs[c] == 1 {
			parts = append(parts, itemsPhrase(c, 1)+" needs installing")
		} else {
			parts = append(parts, itemsPhrase(c, installs[c])+" need installing")
		}
	}
	switch n := len(jobs); {
	case n == 1:
		parts = append(parts, "1 job to run")
	case n > 1:
		parts = append(parts, strconv.Itoa(n)+" jobs to run")
	}
	switch {
	case upgrades == 1:
		parts = append(parts, "1 Homebrew upgrade")
	case upgrades > 1:
		parts = append(parts, strconv.Itoa(upgrades)+" Homebrew upgrades")
	}
	line := strings.Join(parts, " · ")
	if line != "" {
		line += "."
	}
	for _, c := range s.components {
		if sum, ok := c.(component.Summarizer); ok {
			line += sum.Summary()
		}
	}
	return strings.TrimSpace(line)
}

// printItemRule prints an item's heading, with a warning's sign in color. The
// status comes painted: it is what names the state repo.
func (s *Session) printItemRule(title string) {
	p := s.ui()
	p.Rule(strings.Replace(title, ui.WarnSign, p.PaintIn(ui.WarnSign, ui.Bold+ui.Mac, ui.Bold), 1))
}

// repoNameWidth is the most of the state repo's name a column shows.
const repoNameWidth = 24

// shownRepoName is the state repo's name as a column shows it: cut to
// repoNameWidth, ending in … when cut.
func (s *Session) shownRepoName() string {
	name := s.stateRepoName()
	if utf8.RuneCountInString(name) <= repoNameWidth {
		return name
	}
	return term.Cut(name, repoNameWidth-1) + "…"
}

// paintRepo draws the state repo's name, its last occurrence in text, in
// its color, going back to outer after it. The last, since the name ends the
// status that names it, which callers pass on its own rather than as part of a
// heading, where a path may hold the same word.
func (s *Session) paintRepo(p ui.Printer, text, outer string) string {
	for _, name := range []string{s.stateRepoName(), s.shownRepoName()} {
		if i := strings.LastIndex(text, name); i >= 0 {
			return text[:i] + p.PaintIn(name, ui.Repo, outer) + text[i+len(name):]
		}
	}
	return text
}

// itemHeading is an item's heading: its name, then its status, the state repo's
// name in color there alone, and a warning's sign before a status that warns.
func (s *Session) itemHeading(p ui.Printer, name, status string) string {
	if status == dotfiles.BothSides || strings.HasSuffix(status, dotfiles.ChangedSince) {
		return name + " · " + ui.WarnSign + " " + s.paintRepo(p, status, ui.Bold)
	}
	return name + " · " + s.paintRepo(p, status, ui.Bold)
}

// describe returns an item's short name and how it differs, from its
// component's Describer, or false when it has none.
func (s *Session) describe(item component.Item) (name, status string, ok bool) {
	if d, isD := s.componentOf(item).(component.Describer); isD {
		env := s.env()
		env.RepoName = s.shownRepoName()
		return d.Describe(env, item)
	}
	return "", "", false
}

// displayName names an item on one line: its short name, else its
// component and summary, or a tool's name, as its version can be either side's.
func (s *Session) displayName(item component.Item) string {
	if name, _, ok := s.describe(item); ok {
		return name
	}
	if item.Noun == component.Tool {
		return item.Component + ": " + item.Title
	}
	return item.Component + ": " + item.Summary
}

// diffs returns each dotfile target's diff, read once per run, by the
// dotfiles check when it diffed them. Items show no diff when that check
// failed, which says why, or when chezmoi diff fails here, which warns.
func (r *Run) diffs() map[string]gitdiff.File {
	if r.fileDiffs == nil {
		for _, c := range r.components {
			if d, ok := c.(*dotfiles.Component); ok {
				if diffs, settled := d.FileDiffs(); settled {
					r.fileDiffs = diffs
				}
			}
		}
	}
	if r.fileDiffs == nil {
		d, err := dotfiles.Diffs(r.env())
		if err != nil {
			r.warn("could not show the dotfiles' diffs: " + err.Error())
			d = map[string]gitdiff.File{}
		}
		r.fileDiffs = d
	}
	return r.fileDiffs
}

// readDiffs reads the diffs when any section lists a dotfile target, before
// the warnings print, so that a chezmoi diff that fails is one of them.
func (r *Run) readDiffs(secs []section) {
	for _, sec := range secs {
		for _, item := range sec.items {
			if item.Target != "" {
				r.diffs()
				return
			}
		}
	}
}

// diffOf returns an item's diff, when it is for a dotfile target with one: a
// linked folder's own is where its link points, which its screen does not show.
func (r *Run) diffOf(item component.Item) (gitdiff.File, bool) {
	if item.Target == "" || item.LinkedFolder {
		return gitdiff.File{}, false
	}
	d, ok := r.diffs()[item.Target]
	return d, ok && len(d.Header)+len(d.Lines) > 0
}

// sidesOf returns how a file whose two versions each have changes the other
// lacks merges, when its component could compare them.
func (s *Session) sidesOf(item component.Item) (dotfiles.Sides, bool) {
	d, ok := s.componentOf(item).(*dotfiles.Component)
	if !ok || item.Target == "" {
		return dotfiles.Sides{}, false
	}
	return d.Sides(item.Target)
}

// sidesPhrase counts each side's changes since the last sync, each in its
// side's color.
func (s *Session) sidesPhrase(sides dotfiles.Sides) string {
	return s.sidePhrase(true, sides.Mac) + " · " + s.sidePhrase(false, sides.Repo)
}

// sidePhrase counts one side's changes since the last sync, this Mac's
// when mac is true and else the state repo's, in that side's color.
func (s *Session) sidePhrase(mac bool, d gitdiff.File) string {
	side, sgr := s.shownRepoName(), ui.Repo
	if mac {
		side, sgr = "this Mac", ui.Mac
	}
	return s.ui().Paint(fmt.Sprintf("%s +%d −%d", side, d.Added, d.Removed), sgr)
}

// countsPhrase counts the changes since the last sync of a dotfile target:
// each side's, for a file edited on both sides with a current base; the
// one side's its status names, from its diff; "no last-synced copy",
// dim, for a file edited on both sides without a base; and "" for a status
// that names no single side, or no diff to count.
func (r *Run) countsPhrase(item component.Item, status string) string {
	if sides, ok := r.sidesOf(item); ok && sides.Based {
		return r.sidesPhrase(sides)
	}
	if status == dotfiles.BothSides {
		return r.ui().Paint("no last-synced copy", ui.Dim)
	}
	if mac, change, ok := r.sideChange(item); ok {
		return r.sidePhrase(mac, change)
	}
	return ""
}

// sideChange returns what the one side that changed a dotfile since the last
// sync changed, mac true for this Mac (dotfiles.Component.SideChange).
func (r *Run) sideChange(item component.Item) (mac bool, change gitdiff.File, ok bool) {
	d, has := r.diffOf(item)
	dc, isDotfiles := r.componentOf(item).(*dotfiles.Component)
	if !has || !isDotfiles {
		return false, gitdiff.File{}, false
	}
	return dc.SideChange(item, d)
}

// listLine is an item's line in its section's list: its name, its status,
// a file edited on both sides marked as a warning, and its counts.
func (r *Run) listLine(item component.Item) []string {
	if name, status, ok := r.describe(item); ok {
		counts := r.countsPhrase(item, status)
		if status == dotfiles.BothSides {
			status = r.ui().Warning(status)
		} else {
			status = r.paintRepo(r.ui(), status, "")
		}
		cols := []string{name, status}
		if counts != "" {
			cols = append(cols, counts)
		}
		return cols
	}
	return []string{item.Summary}
}

// decide goes through each section, then the jobs, then decides the silent
// items without asking. ok is false when resolve is to stop, with status its exit
// status.
func (r *Run) decide(secs []section, jobs, silent []component.Item) (decisions []component.Decision, ok bool) {
	for _, sec := range secs {
		d, ok := r.decideSection(sec)
		if !ok {
			return nil, false
		}
		decisions = append(decisions, d...)
	}
	if len(jobs) > 0 {
		if len(jobs) == 1 {
			r.printJobsHead(jobs)
		} else {
			r.printJobs(jobs)
		}
		d, ok := r.askGroup(reconcile.Jobs, jobs)
		if !ok {
			return nil, false
		}
		decisions = append(decisions, d...)
	}
	for _, item := range silent {
		d, _ := reconcile.Update(item)
		d.Item = item
		decisions = append(decisions, d)
	}
	return decisions, true
}

// decideSection asks about each of a section's groups in turn, listing one
// with several items, then
// about the items asked about on their own.
func (r *Run) decideSection(sec section) ([]component.Decision, bool) {
	r.printSectionHead(sec)
	var decisions []component.Decision
	for _, g := range reconcile.SectionGroups {
		if items := sec.in(g); len(items) > 0 {
			if len(items) == 1 {
				r.printGroupHead(g, items)
			} else {
				r.printGroup(g, items)
			}
			d, ok := r.askGroup(g, items)
			if !ok {
				return nil, false
			}
			decisions = append(decisions, d...)
		}
	}
	for _, items := range sec.byPattern() {
		r.printPatternGroup(items)
		d, ok := r.askPattern(items)
		if !ok {
			return nil, false
		}
		decisions = append(decisions, d...)
	}
	r.printAlone(sec)
	var ask []component.Item
	for _, item := range sec.in(reconcile.Alone) {
		if len(reconcile.Offers(item)) == 1 {
			decisions = append(decisions, component.Decision{Item: item})
		} else {
			ask = append(ask, item)
		}
	}
	d, ok := r.askEach(ask)
	return append(decisions, d...), ok
}

// in returns the section's items in a group.
func (sec section) in(g reconcile.Group) []component.Item {
	return slices.DeleteFunc(slices.Clone(sec.items), func(item component.Item) bool { return reconcile.GroupOf(item) != g })
}

// byPattern returns the section's files that catalog patterns took in, a list
// for each pattern, in the order the patterns first come.
func (sec section) byPattern() [][]component.Item {
	var groups [][]component.Item
	for _, item := range sec.in(reconcile.Matched) {
		at := slices.IndexFunc(groups, func(g []component.Item) bool { return g[0].Pattern == item.Pattern })
		if at < 0 {
			groups = append(groups, nil)
			at = len(groups) - 1
		}
		groups[at] = append(groups[at], item)
	}
	return groups
}

// printPatternGroup prints the heading of the files a catalog pattern took
// in, and the files.
func (r *Run) printPatternGroup(items []component.Item) {
	heading := fmt.Sprintf("New files %s matches (%d)", items[0].Pattern, len(items))
	r.println("\n" + r.ui().Strong(heading))
	r.printNumbered(items, r.listLine)
	r.printGroupLinkNote(items)
}

// askPattern asks for one answer for the files a catalog pattern took in: to
// add them, to ignore the pattern on this Mac, which takes in every file it
// matches, shared ones and later ones too, to decide each, or to skip them all.
func (r *Run) askPattern(items []component.Item) ([]component.Decision, bool) {
	pattern := items[0].Pattern
	// A file with lines that look like secrets, or a question once added, is
	// asked about on its own.
	adding := func(item component.Item) (component.Decision, bool) {
		d, ok := reconcile.Covers(item, 'm')
		return d, ok && len(item.Secrets) == 0 && item.AddedQuestion == ""
	}
	menu := term.Menu{Default: term.NoDefault}
	split := r.split(items, func(item component.Item) bool { _, ok := adding(item); return ok })
	if len(split.Covered) > 0 {
		label := split.Label(labelWidth(), func(what string, _ int) string { return "Add " + what + " to " + r.stateRepoName() })
		menu.Choices = append(menu.Choices, r.choice(label, 'm'))
	}
	if slices.ContainsFunc(items, func(item component.Item) bool { _, ok := reconcile.Pick(item, 'i'); return ok }) {
		menu.Choices = append(menu.Choices, r.choice("Ignore all "+pattern+" matches on this Mac, shared ones too", 'i'))
	}
	if len(items) > 1 {
		menu.Choices = append(menu.Choices, decideEach)
	}
	menu.Choices = append(menu.Choices, term.Choice{Label: "Skip for now", Key: 's'})
	i, ok := r.pickOrStop(menu)
	if !ok {
		return nil, false
	}
	var decisions []component.Decision
	var rest []component.Item
	switch key := menu.Choices[i].Key; key {
	case decideEach.Key:
		return r.askEach(items)
	case 'i':
		record := ignored.Pattern(strings.TrimPrefix(pattern, "~/"))
		for _, item := range items {
			d, ok := reconcile.Pick(item, 'i')
			if !ok {
				decisions = append(decisions, component.Decision{Item: item})
				continue
			}
			compared, mac := *d.Compared, *d.Compared.Mac
			mac.Ignore = record
			compared.Mac = &mac
			d.Compared = &compared
			decisions = append(decisions, d)
		}
		return decisions, true
	case 'm':
		for _, item := range items {
			if d, ok := adding(item); ok {
				decisions = append(decisions, d)
			} else {
				rest = append(rest, item)
			}
		}
	default:
		for _, item := range items {
			decisions = append(decisions, component.Decision{Item: item})
		}
	}
	d, ok := r.askEach(rest)
	return append(decisions, d...), ok
}

// split splits items, a group's, into those an answer covers and the rest,
// named as their list names them.
func (r *Run) split(items []component.Item, covers func(component.Item) bool) reconcile.Split {
	var s reconcile.Split
	s.One, s.Many = nouns(items[0].Component)
	for _, item := range items {
		name := reconcile.GroupOf(item).Name(item)
		if described, _, ok := r.describe(item); ok {
			name = described
		}
		if covers(item) {
			s.Covered = append(s.Covered, name)
		} else {
			s.Rest = append(s.Rest, name)
		}
	}
	return s
}

// labelWidth is how wide a choice's label can be: a choice's line has four
// spaces before its label, and two and its letter after it.
func labelWidth() int {
	_, cols := term.Size()
	return cols - 8
}

// askGroup asks for one answer for a group's items, or to decide each, or skip
// them all. An answer decides the items it covers, and the rest are asked
// about one at a time. A group's only item is asked its own question.
func (r *Run) askGroup(g reconcile.Group, items []component.Item) ([]component.Decision, bool) {
	if len(items) == 1 {
		d, ok := r.askItem(items[0], reconcile.Offers(items[0]), place{n: 1, total: 1, lone: true})
		return []component.Decision{d}, ok
	}
	keys := g.GroupAnswers(items)
	menu := term.Menu{Default: term.NoDefault}
	for _, key := range keys {
		split := r.split(items, func(item component.Item) bool { _, ok := reconcile.Covers(item, key); return ok })
		label := g.GroupLabel(key, r.stateRepoName(), split, reconcile.Supply(items), labelWidth())
		if key == reconcile.Changed {
			inRepo, onMac := reconcile.SidesKept(items)
			label = reconcile.ChangedLabel(r.stateRepoName(), inRepo, onMac, split, labelWidth())
		}
		menu.Choices = append(menu.Choices, r.choice(label, key))
	}
	menu.Choices = append(menu.Choices, decideEach, term.Choice{Label: "Skip for now", Key: 's'})
	i, ok := r.pickOrStop(menu)
	if !ok {
		return nil, false
	}
	if menu.Choices[i].Key == decideEach.Key {
		return r.decideRows(g, items)
	}
	var decisions []component.Decision
	var rest []component.Item
	for _, item := range items {
		if d, ok := reconcile.Covers(item, menu.Choices[i].Key); ok {
			decisions = append(decisions, d)
		} else {
			rest = append(rest, item)
		}
	}
	d, ok := r.askEach(rest)
	return append(decisions, d...), ok
}

// decideRows asks for an answer for each of a group's items, in one list, but
// for a file or a script, which has a screen of its own, with its diff.
func (r *Run) decideRows(g reconcile.Group, items []component.Item) ([]component.Decision, bool) {
	var rows, screens []component.Item
	for _, item := range items {
		if item.Target != "" {
			screens = append(screens, item)
		} else {
			rows = append(rows, item)
		}
	}
	var decisions []component.Decision
	if len(rows) > 0 {
		var list term.AnswerList
		offered := ""
		for _, item := range rows {
			allowed, start := g.Row(item)
			offered += allowed
			list.Rows = append(list.Rows, term.AnswerRow{Item: g.Name(item), Allowed: allowed, Start: start})
		}
		for _, a := range g.RowAnswers(r.shownRepoName(), reconcile.Supply(rows)) {
			if strings.IndexByte(offered, a.Key) >= 0 {
				list.Answers = append(list.Answers, term.Answer{Key: a.Key, Hint: a.Hint, Label: a.Label, Color: sideColor(a.Key)})
			}
		}
		answers, ok := r.each(list)
		if !ok {
			r.stopUnanswered()
			return nil, false
		}
		for i, item := range rows {
			d, _ := reconcile.Pick(item, answers[i])
			decisions = append(decisions, d)
		}
	}
	d, ok := r.askEach(screens)
	return append(decisions, d...), ok
}

// askEach asks about items one at a time, and about what is under a linked
// folder after the folder.
func (r *Run) askEach(items []component.Item) ([]component.Decision, bool) {
	var decisions []component.Decision
	for i, item := range items {
		d, ok := r.askItem(item, reconcile.Offers(item), place{n: i + 1, total: len(items)})
		if !ok {
			return nil, false
		}
		if item, choices, asks := reconcile.OnceAdded(d); asks {
			if d, ok = r.askItem(item, choices, place{n: i + 1, total: len(items)}); !ok {
				return nil, false
			}
		}
		if d.Each {
			each, ok := r.askEach(d.Several.Items)
			if !ok {
				return nil, false
			}
			decisions = append(decisions, each...)
			continue
		}
		decisions = append(decisions, d)
		if !d.LinkedFolder {
			continue
		}
		// What is under a linked folder is asked about once it is adopted,
		// and else left undecided.
		if !reconcile.AdoptsFolder(d) {
			for _, in := range component.Under(r.differences.items, d.Item) {
				decisions = append(decisions, component.Decision{Item: in})
			}
			continue
		}
		inside, ok := r.askEach(slices.DeleteFunc(component.Under(r.differences.items, d.Item), func(in component.Item) bool { return in.In != d.Target }))
		if !ok {
			return nil, false
		}
		decisions = append(decisions, inside...)
	}
	return decisions, true
}

// printSection prints a section as resolve lists it: its heading, its groups,
// and the items in none.
func (r *Run) printSection(sec section) {
	r.printSectionHead(sec)
	for _, g := range reconcile.SectionGroups {
		if items := sec.in(g); len(items) > 0 {
			r.printGroup(g, items)
		}
	}
	for _, items := range sec.byPattern() {
		r.printPatternGroup(items)
	}
	r.printAlone(sec)
}

// printSectionHead prints a section's rule, and how many of its items need no
// decision, by how this Mac treats them. The guard hooks, which are no shared
// state, have no counts.
func (s *Session) printSectionHead(sec section) {
	s.ui().Rule(sectionTitle(sec.component))
	counts := map[component.Treatment]int{}
	for _, c := range s.components {
		if c.Name() != sec.component || c.Name() == "guard" {
			continue
		}
		for _, check := range c.Checks() {
			for _, item := range check.Compared {
				if item.Reconciled {
					counts[item.Treatment()]++
				}
			}
		}
	}
	var parts []string
	for _, t := range []struct {
		as    component.Treatment
		words string
	}{{component.AsShared, "shared"}, {component.AsLocal, "on this Mac only"}, {component.AsIgnored, "ignored"}} {
		if n := counts[t.as]; n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+t.words)
		}
	}
	if len(parts) > 0 {
		s.println("  " + strings.Join(parts, " · "))
	}
}

// printGroupHead prints a group's heading, after a blank line.
func (s *Session) printGroupHead(g reconcile.Group, items []component.Item) {
	heading := fmt.Sprintf("%s (%d)", g.Heading(s.stateRepoName()), len(items))
	s.println("\n" + s.ui().Strong(heading))
}

// printGroup prints a group's heading and its items.
func (r *Run) printGroup(g reconcile.Group, items []component.Item) {
	r.printGroupHead(g, items)
	r.printNumbered(items, func(item component.Item) []string {
		if _, _, described := r.describe(item); described {
			return r.listLine(item)
		}
		return []string{g.Name(item)}
	})
	r.printGroupLinkNote(items)
}

// printGroupLinkNote says how many of a group's files are symlinks that
// answering it adopts, and how many of those lead into /nix/store.
func (s *Session) printGroupLinkNote(items []component.Item) {
	files := s.files()
	if files == nil {
		return
	}
	n, store := 0, 0
	for _, item := range items {
		if note, ok := files.LinkNote(item.Target); ok && !note.Removes && note.Target != "" {
			n++
			if note.NixStore {
				store++
			}
		}
	}
	switch n {
	case 0:
	case 1:
		s.println("  1 is a symlink: any choice but Ignore or Skip adopts it, putting a regular file in its place.")
	default:
		s.println(fmt.Sprintf("  %d are symlinks: any choice but Ignore or Skip adopts them, putting regular files in their place.", n))
	}
	if store > 0 {
		s.println("  " + nixStoreNote(store, n))
	}
}

// printAlone prints a section's items in no group, after a blank line: each
// marked as asked on its own, or as skipped when it has nothing to choose, and
// under a linked folder what is in it, unless the section lists that itself.
func (r *Run) printAlone(sec section) {
	items := sec.in(reconcile.Alone)
	if len(items) == 0 {
		return
	}
	r.println()
	// resolve leaves what is under a linked folder out of its sections.
	asked := !slices.ContainsFunc(sec.items, func(item component.Item) bool { return item.In != "" })
	var rows [][]string
	for i, item := range items {
		cols := r.listLine(item)
		if len(reconcile.Offers(item)) == 1 {
			// Its summary says why there is nothing to choose, and what to
			// do instead.
			cols = []string{item.Summary + " (skipped)"}
		} else {
			cols[len(cols)-1] += " (asked on its own)"
		}
		rows = append(rows, append([]string{fmt.Sprintf("%d.", i+1)}, cols...))
		// What is under a linked folder, which resolve asks about with it,
		// under it.
		if item.LinkedFolder && asked && r.differences != nil {
			for _, in := range component.Under(r.differences.items, item) {
				cols := r.listLine(in)
				cols[0] = "  " + cols[0]
				rows = append(rows, append([]string{""}, cols...))
			}
		}
	}
	r.ui().Rows(rows)
}

// printNumbered prints a numbered row of columns for each item.
func (s *Session) printNumbered(items []component.Item, cols func(component.Item) []string) {
	rows := make([][]string, len(items))
	for i, item := range items {
		rows[i] = append([]string{fmt.Sprintf("%d.", i+1)}, cols(item)...)
	}
	s.ui().Rows(rows)
}

func (s *Session) printJobsHead(jobs []component.Item) {
	s.ui().Rule(fmt.Sprintf("%s (%d)", reconcile.Jobs.Heading(s.stateRepoName()), len(jobs)))
}

// printJobs prints the jobs' rule and their list. resolve asks about them after
// it; diff prints only it.
func (r *Run) printJobs(jobs []component.Item) {
	r.printJobsHead(jobs)
	r.printNumbered(jobs, r.listLine)
}

// printSilent prints the silent items, which resolve installs without
// asking, under a rule of their own, in a section's row style.
func (r *Run) printSilent(silent []component.Item) {
	r.ui().Rule(fmt.Sprintf("Installed without asking (%d)", len(silent)))
	r.printNumbered(silent, r.listLine)
}

// choice is a choice labelled label under key, in the color of the side it
// keeps, with where it lands in bold and a warning's sign in color.
func (s *Session) choice(label string, key byte) term.Choice {
	c := term.Choice{Label: label, Key: key, Color: sideColor(key)}
	bold := func(texts ...string) {
		for _, text := range texts {
			c.Marks = append(c.Marks, term.Mark{Text: text, Bold: true})
		}
	}
	switch key {
	case 'r', 'o', 'i':
		bold("this Mac")
	case 'm', 'a', 'b':
		bold(s.stateRepoName())
	case reconcile.Changed:
		bold(s.stateRepoName(), "this Mac")
	case 'l':
		bold("Brewfile.local", "macos.local.sh", "config.local.toml", "this Mac only")
		bold(dotfiles.LocalFiles()...)
	}
	c.Marks = append(c.Marks, term.Mark{Text: ui.WarnSign, Bold: true, Color: ui.Mac})
	return c
}

// pickOrStop asks a menu's question, and with no answer says the run
// stopped.
func (r *Run) pickOrStop(m term.Menu) (int, bool) {
	i, ok := r.pick(m)
	if !ok {
		r.stopUnanswered()
	}
	return i, ok
}

// printSides prints what each side of a file changed since the last sync,
// at most limit lines of each when limit is not 0, and reports whether it
// left any out.
func (s *Session) printSides(sides dotfiles.Sides, limit int) bool {
	cut := s.printSide(true, sides.Mac, limit)
	s.println()
	return s.printSide(false, sides.Repo, limit) || cut
}

// printSide prints what one side of a file changed since the last sync, this
// Mac's when mac is true and else the state repo's, as printSides does.
func (s *Session) printSide(mac bool, change gitdiff.File, limit int) bool {
	heading, sgr := "Changed in "+s.stateRepoName(), ui.Repo
	if mac {
		heading, sgr = "Changed on this Mac", ui.Mac
	}
	p := s.ui()
	s.println("  " + p.Paint(heading, ui.Bold+sgr))
	return p.SideDiff(change, sgr, limit)
}

// wholeDiffChoice is offered beside a question's answers when the diff
// above it was cut short.
var wholeDiffChoice = term.Choice{Label: "Show the whole diff", Key: 'd', Color: ui.Dim}

// place is where an item's question comes: the nth of total asked in turn,
// and lone for a group's only item, under the group's heading.
type place struct {
	n, total int
	lone     bool
}

// askItem shows an item, asked at its place, with its diff when it has one,
// and asks which of choices to make, returning the one chosen. ok is
// false at end-of-file, having said the run stopped.
func (r *Run) askItem(item component.Item, choices []component.Decision, at place) (d component.Decision, ok bool) {
	d, ok = r.pickItem(item, choices, at)
	if !ok {
		r.stopUnanswered()
	}
	return d, ok
}

// pickItem is askItem, saying nothing at end-of-file.
func (r *Run) pickItem(item component.Item, choices []component.Decision, at place) (chosen component.Decision, ok bool) {
	name, status, described := r.describe(item)
	heading := item.Title
	if described {
		heading = r.itemHeading(r.ui(), name, status)
	}
	named := heading != ""
	if !named {
		heading = sectionTitle(item.Component)
	}
	if at.total > 1 || !named {
		heading = fmt.Sprintf("%d of %d · ", at.n, at.total) + heading
	}
	if !at.lone {
		// A second blank line sets an item apart from the long diff that may
		// end the one before it.
		r.println()
	}
	if named || !at.lone {
		r.printItemRule(heading)
	}
	// A described dotfile's heading says what its summary, chezmoi's status
	// line, would.
	d, hasDiff := r.diffOf(item)
	switch {
	case item.Question != "":
		r.println("  " + item.Question)
		if item.Replace == "" && item.InsteadOf != nil {
			r.printValues(item)
		}
	case !described:
		switch {
		case named:
		case at.lone:
			r.println("  " + reconcile.GroupOf(item).Name(item))
		default:
			r.println("  " + item.Summary)
		}
		if item.Description != "" {
			r.println("  " + item.Description)
		}
		// Of something without a value, they say what the group's heading does.
		if !at.lone || len(reconcile.Values(item, r.shownRepoName())) > 0 {
			r.printValues(item)
		}
	case item.Target == "":
		r.println("  " + item.Summary)
		// Values that only repeat the heading's status are left out.
		if status != item.Current {
			r.printValues(item)
		}
	}
	// A file edited on both sides with a last-synced copy shows what each side
	// changed since the last sync. One that a single side changed shows that
	// change.
	sides, merges := r.sidesOf(item)
	hasSides := merges && sides.Based
	mac, change, oneSide := r.sideChange(item)
	printDiff := func(limit int) bool {
		switch {
		case hasSides:
			return r.printSides(sides, limit)
		case oneSide:
			return r.printSide(mac, change, limit)
		case hasDiff:
			return r.ui().SidesDiff(d, r.stateRepoName(), limit)
		}
		return false
	}
	truncated := printDiff(ui.DiffLimit)
	switch {
	case !merges || !sides.Overlap:
	case sides.Conflicts == 1:
		r.println()
		r.println("  1 edit conflicts.")
	default:
		r.println()
		r.println(fmt.Sprintf("  %d edits conflict.", sides.Conflicts))
	}
	r.printInside(item)
	r.printNewFile(item)
	r.printDropped(item)
	r.printSecrets(item)
	r.printAdding(item)
	r.printTaking(item)
	r.printLinkNote(item)
	menu := term.Menu{Default: term.NoDefault}
	for i, choice := range choices {
		if item.RestoreByDefault && choice.Outcome == reconcile.Follow {
			menu.Default = i
		}
		c := r.choice(reconcile.Label(choice, r.stateRepoName(), labelWidth()), reconcile.Key(choice))
		if item.FollowLabel != "" {
			c.Marks = nil
		}
		menu.Choices = append(menu.Choices, c)
	}
	for {
		m := menu
		if truncated {
			m.Choices = append(slices.Clone(m.Choices), wholeDiffChoice)
		}
		i, ok := r.pick(m)
		if !ok {
			return chosen, false
		}
		if i >= len(choices) {
			r.println()
			truncated = printDiff(0)
			continue
		}
		if choices[i].Outcome != reconcile.Merge {
			return choices[i], true
		}
		switch merged, end := r.mergeFile(choices[i]); end {
		case mergeAccepted:
			return merged, true
		case mergeStopped:
			return chosen, false
		}
		r.println()
	}
}

// sideColor is the color of the side whose version the choice under key keeps
// (reconcile.Key): the repo's for r and u, this Mac's for what it has or has
// saved, and none for a skip, an ignore, a merge or reconcile.Changed, which
// keep both.
func sideColor(key byte) string {
	switch key {
	case 'r', 'u':
		return ui.Repo
	case 'o', 'm', 'a', 'l':
		return ui.Mac
	}
	return ""
}

// stateRepoName returns what the state repo is called: the last part of
// the URL its checkout fetches from, or else the checkout's directory name,
// or "state" with no checkout.
func (s *Session) stateRepoName() string {
	if s.repoName != "" {
		return s.repoName
	}
	if s.repo == "" {
		return "state"
	}
	url, _ := run.Output("git", "-C", s.repo, "ls-remote", "--get-url")
	url = strings.TrimSpace(url)
	switch _, path, ok := parseGitURL(url); {
	case ok:
		s.repoName = path[strings.LastIndex(path, "/")+1:]
	case url != "" && url != "origin":
		s.repoName = strings.TrimSuffix(filepath.Base(strings.TrimSuffix(url, "/")), ".git")
	default:
		s.repoName = filepath.Base(s.repo)
	}
	return s.repoName
}

// printValues prints an item's values: for something with a value, this Mac's,
// then each saved one with its file, and for any other this Mac's and the
// declared one.
func (s *Session) printValues(item component.Item) {
	if values := reconcile.Values(item, s.shownRepoName()); len(values) > 0 {
		rows := make([][]string, len(values))
		for i, v := range values {
			rows[i] = []string{v.Where, v.Value}
			if v.Source != "" {
				rows[i] = append(rows[i], "("+s.fileName(v.Source)+")")
			}
		}
		for _, line := range ui.Columns(rows) {
			s.println("  " + line)
		}
		return
	}
	if item.Current == "" && item.Declared == "" {
		return
	}
	line := "  " + item.Current + " → " + item.Declared
	if item.Source != "" {
		line += " (" + item.Source + ")"
	}
	s.println(line)
}

// fileName names a file: from the state repo's root for one in it, and else
// without its directory.
func (s *Session) fileName(path string) string {
	if rel, ok := strings.CutPrefix(path, s.repo+"/"); ok && s.repo != "" {
		return rel
	}
	return filepath.Base(path)
}

// decideEach is the choice to answer for each item.
var decideEach = term.Choice{Label: "Decide each", Key: 'e'}

// askUpgrades lists the upgrades (printUpgrades) and asks whether to run them, defaulting
// to upgrading them all, or which of several to run, in a checklist. It
// returns whether to run each, those unchecked that run anyway marked so
// (markUpgradedAnyway), and the label of the choice made. ok is false at end-of-file, having said the run stopped.
func (r *Run) askUpgrades(items []component.Item) (decisions []component.Decision, answer string, ok bool) {
	r.printUpgrades(items)
	upgrade := "Upgrade all " + strconv.Itoa(len(items))
	if len(items) == 1 {
		upgrade = "Upgrade it"
	}
	choices := []term.Choice{{Label: upgrade, Key: 'u'}, {Label: "Skip for now", Key: 's'}}
	if len(items) > 1 {
		choices = slices.Insert(choices, 1, decideEach)
	}
	menu := term.Menu{Default: 0, Choices: choices}
	i, ok := r.pickOrStop(menu)
	if !ok {
		return nil, "", false
	}
	answer = menu.Choices[i].Label
	run := slices.Repeat([]bool{answer == upgrade}, len(items))
	if answer == decideEach.Label {
		if run, ok = r.checkOrStop(term.Checklist{Items: checklistRows(items)}); !ok {
			return nil, "", false
		}
	}
	for j, item := range items {
		decisions = append(decisions, component.Decision{Item: item, Run: run[j]})
	}
	if answer == decideEach.Label {
		r.markUpgradedAnyway(decisions)
	}
	return decisions, answer, true
}

// anywayNote follows the name of an upgrade held back that runs anyway in
// the go-ahead summary and the log.
const anywayNote = "(Homebrew upgrades it with the others)"

// markUpgradedAnyway marks the upgrades held back among decisions that the
// components that hold them back make anyway with the ones that run
// (Decision.Anyway). When one can't tell, it warns that some may be.
func (s *Session) markUpgradedAnyway(decisions []component.Decision) {
	for _, c := range s.components {
		h, ok := c.(component.UpgradeHolder)
		if !ok {
			continue
		}
		var upgrading, held []component.Item
		for _, d := range of(c, decisions) {
			if d.Run {
				upgrading = append(upgrading, d.Item)
			} else {
				held = append(held, d.Item)
			}
		}
		var anyway []component.Item
		var err error
		s.withSpinner("Checking what the chosen upgrades bring with them", func() { anyway, err = h.UpgradedAnyway(upgrading, held) })
		if err != nil {
			s.ui().Warn("Couldn't tell which upgrades you held back run anyway, so one may: " + detailLine(err.Error()))
			continue
		}
		for _, item := range anyway {
			for i := range decisions {
				if itemRef(decisions[i].Item) == itemRef(item) {
					decisions[i].Anyway = true
				}
			}
		}
	}
}

// printUpgrades prints the upgrades' rule and their list, a line each with
// its versions when brew reports them, under their kind. resolve asks about
// them after it; diff prints only it.
func (s *Session) printUpgrades(items []component.Item) {
	s.ui().Rule(fmt.Sprintf("Homebrew upgrades (%d)", len(items)))
	rows := make([]packageRow, len(items))
	for i, item := range items {
		kind, name, versions := upgradeRow(item)
		name = packageName(s.ui(), kind, name)
		if item.Note != "" {
			name += " (" + s.ui().Warning(item.Note) + ")"
		}
		rows[i] = packageRow{kind, []string{name}}
		if versions != "" {
			rows[i].cells = append(rows[i].cells, versions)
		}
	}
	s.printByKind(rows)
}

// packageRow is a Homebrew package as printByKind lists it: its kind, as
// an item's key has it, and its line's columns.
type packageRow struct {
	kind  string
	cells []string
}

// printByKind lists packages, a line each under their kind.
func (s *Session) printByKind(rows []packageRow) {
	var kinds []string
	cells := map[string][][]string{}
	for _, r := range rows {
		if _, seen := cells[r.kind]; !seen {
			kinds = append(kinds, r.kind)
		}
		cells[r.kind] = append(cells[r.kind], r.cells)
	}
	for _, kind := range kinds {
		s.println("  " + packageKindLabel(kind) + ":")
		for _, line := range ui.Columns(cells[kind]) {
			s.println("    " + line)
		}
	}
}

// packageName is a package's name as p draws it in a list: one named with
// its tap has the tap after its short name.
func packageName(p ui.Printer, kind, name string) string {
	if tap, short, tapped := cutLast(name, "/"); tapped && kind != "tap" {
		return short + " " + p.Paint("("+tap+")", ui.Dim)
	}
	return name
}

// upgradeRow returns an upgrade's kind and name, as its key gives them, and
// its versions, or "" when brew reports none.
func upgradeRow(item component.Item) (kind, name, versions string) {
	kind, name = "other", item.Summary
	if parts := strings.SplitN(item.Key, ":", 3); len(parts) == 3 {
		kind, name = parts[1], parts[2]
	}
	if item.Current != brew.Installed {
		versions = item.Current + " → " + item.Declared
	}
	return kind, name, versions
}

// checklistRows are the upgrades as the checklist shows them, a row each
// with its name, a tap's formula's tap after its short name, its note, and
// its versions.
func checklistRows(items []component.Item) []string {
	cells := make([][]string, len(items))
	for i, item := range items {
		kind, name, versions := upgradeRow(item)
		name = packageName(ui.Printer{}, kind, name)
		if item.Note != "" {
			name += " (" + ui.WarnSign + " " + item.Note + ")"
		}
		cells[i] = []string{name, versions}
	}
	// A versions column no upgrade fills would only add space.
	if !slices.ContainsFunc(cells, func(c []string) bool { return c[1] != "" }) {
		for i, c := range cells {
			cells[i] = c[:1]
		}
	}
	return checklistColumns(cells)
}

// checklistColumns lines up a checklist's rows, with no spaces at their
// ends.
func checklistColumns(cells [][]string) []string {
	rows := ui.Columns(cells)
	for i, row := range rows {
		rows[i] = strings.TrimRight(row, " ")
	}
	return rows
}

// checkOrStop asks a checklist's question, saying the run stopped when it
// has no answer.
func (r *Run) checkOrStop(c term.Checklist) ([]bool, bool) {
	checked, ok := r.check(c)
	if !ok {
		r.stopUnanswered()
	}
	return checked, ok
}

// cutLast slices s around the last sep in it, reporting whether there was
// one.
func cutLast(s, sep string) (before, after string, found bool) {
	if i := strings.LastIndex(s, sep); i >= 0 {
		return s[:i], s[i+len(sep):], true
	}
	return "", s, false
}

func packageKindLabel(kind string) string {
	switch kind {
	case "tap":
		return "Taps"
	case "cask":
		return "Casks"
	case "formula":
		return "Formulae"
	}
	return kind
}

// groupLabel is a heading of the go-ahead summary as it and the log name it.
func (s *Session) groupLabel(g string) string {
	return strings.ReplaceAll(g, "{repo}", s.shownRepoName())
}

// printReady prints the go-ahead summary: each group as a heading, with
// its decisions under it a line each, each file edited on both sides
// saying whose edits on this Mac it loses, then the upgrades, when they
// run: when some are held back, their names wrapped under Upgrade and Hold
// back, one held back that runs anyway under Upgrade with anywayNote, and
// otherwise their count, on Upgrade's line. A heading says where its
// group's commits go when its label does not.
func (s *Session) printReady(decisions []component.Decision) {
	upgrades, held := readyUpgrades(decisions)
	decisions, _ = splitUpgrades(decisions)
	headings := map[string]string{}
	groups := map[string][]string{}
	for g, ds := range grouped(decisions) {
		for _, d := range ds {
			name := s.displayName(d.Item)
			if loses := s.loses(d); loses != "" {
				name += " " + s.ui().Warning(loses)
			}
			if d.WithSecrets {
				name += " " + s.ui().Warning("includes "+staterepo.SecretsPhrase(len(d.Secrets)))
			}
			groups[g] = append(groups[g], name)
		}
	}
	_, cols := term.Size()
	switch {
	case len(upgrades) > 0 && (len(held) > 0 || slices.ContainsFunc(upgrades, runsAnyway)):
		headings[reconcile.Upgrades] = reconcile.Upgrades + " " + strconv.Itoa(len(upgrades))
		if len(held) > 0 {
			headings[reconcile.HoldsBack] = reconcile.HoldsBack + " " + strconv.Itoa(len(held))
		}
		var items []component.Item
		for _, d := range append(slices.Clone(upgrades), held...) {
			items = append(items, d.Item)
		}
		names := upgradeNames(items)
		for i, d := range upgrades {
			if d.Anyway {
				names[i] += " " + anywayNote
			}
		}
		// A spare column, since some terminals wrap a line that fills them.
		groups[reconcile.Upgrades] = wrapNames(names[:len(upgrades)], cols-5)
		groups[reconcile.HoldsBack] = wrapNames(names[len(upgrades):], cols-5)
	case len(upgrades) == 1:
		headings[reconcile.Upgrades] = reconcile.Upgrades + " 1 Homebrew package"
	case len(upgrades) > 1:
		headings[reconcile.Upgrades] = reconcile.Upgrades + " " + strconv.Itoa(len(upgrades)) + " Homebrew packages"
	}
	s.ui().Rule("Ready to apply")
	for _, g := range reconcile.HeadingOrder {
		heading := headings[g]
		if heading == "" && len(groups[g]) == 0 {
			continue
		}
		if heading == "" {
			heading = s.paintRepo(s.ui(), s.groupLabel(g), "")
		}
		if g == reconcile.Merges {
			heading += " " + s.commitsTo()
		}
		s.println("  " + heading)
		for _, line := range groups[g] {
			s.println("    " + line)
		}
	}
}

// printPasswordNote says which of decisions will ask for the password, and
// that they run first.
func (s *Session) printPasswordNote(decisions []component.Decision) {
	for _, c := range s.components {
		p, ok := c.(component.PasswordAsker)
		if !ok {
			continue
		}
		asking := p.AsksPassword(only(of(c, decisions), component.Decision.Restores))
		if len(asking) == 0 {
			continue
		}
		s.println("  Homebrew may ask for your password for these, so they go before its other installs and upgrades:")
		_, cols := term.Size()
		for _, line := range wrapNames(upgradeNames(asking), cols-5) {
			s.println("    " + line)
		}
	}
}

// readyUpgrades returns the upgrades among decisions that run, with those
// held back that run anyway, and, when any runs, the rest, held back.
func readyUpgrades(decisions []component.Decision) (upgrades, held []component.Decision) {
	for _, d := range decisions {
		switch {
		case d.Kind != component.Outdated:
		case d.Run || d.Anyway:
			upgrades = append(upgrades, d)
		default:
			held = append(held, d)
		}
	}
	if len(upgrades) == 0 {
		held = nil
	}
	return upgrades, held
}

// runsAnyway reports whether d is an upgrade held back that runs anyway.
func runsAnyway(d component.Decision) bool { return d.Anyway }

// upgradeNames are the upgrades' names, as their keys give them, a tap's
// formula by its short name unless another of them shares it.
func upgradeNames(items []component.Item) []string {
	names := make([]string, len(items))
	shorts := map[string]int{}
	for i, item := range items {
		_, names[i], _ = upgradeRow(item)
		_, short, _ := cutLast(names[i], "/")
		shorts[short]++
	}
	for i, name := range names {
		if _, short, tapped := cutLast(name, "/"); tapped && shorts[short] == 1 {
			names[i] = short
		}
	}
	return names
}

// wrapNames joins names with commas into lines of at most width runes,
// putting a name longer than width on a line of its own.
func wrapNames(names []string, width int) []string {
	var lines []string
	line := ""
	for i, name := range names {
		if i < len(names)-1 {
			name += ","
		}
		switch {
		case line == "":
			line = name
		case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(name) <= width:
			line += " " + name
		default:
			lines = append(lines, line)
			line = name
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// loses says that a decision overwrites this Mac's edits of a file changed on
// both sides, or is "". Edits in the state repo go unmentioned: its history
// keeps them.
func (s *Session) loses(d component.Decision) string {
	c := d.Compared
	if c == nil || !slices.Contains(c.Costs(d.Outcome.Repo, d.Outcome.Mac), component.CostMacEdits) || c.Mac.Changed != component.ChangedBoth {
		return ""
	}
	return string(component.CostMacEdits)
}

// grouped returns each of the go-ahead summary's headings with its decisions.
func grouped(decisions []component.Decision) map[string][]component.Decision {
	groups := map[string][]component.Decision{}
	for _, d := range decisions {
		for _, h := range reconcile.Headings(d) {
			groups[h] = append(groups[h], d)
		}
	}
	return groups
}

// recordDecisions records the decisions as the go-ahead summary groups
// them.
func (s *Session) recordDecisions(decisions []component.Decision) {
	if len(decisions) == 0 {
		return
	}
	groups := grouped(decisions)
	lines := []string{"Decisions:"}
	for _, g := range reconcile.HeadingOrder {
		if len(groups[g]) == 0 {
			continue
		}
		lines = append(lines, s.groupLabel(g)+":")
		for _, d := range groups[g] {
			lines = append(lines, "  "+decisionRef(d))
		}
	}
	s.record(lines...)
}

// recordUpgrades records the choice made at the upgrades' question, with
// each upgrade's component and key, and, when some were unchecked in the
// checklist, the upgrades run, those held back that run anyway among them
// with anywayNote, and those held back.
func (s *Session) recordUpgrades(decisions []component.Decision, answer string) {
	var run []component.Decision
	var held []component.Item
	for _, d := range decisions {
		switch {
		case d.Run || d.Anyway:
			run = append(run, d)
		case answer == decideEach.Label:
			held = append(held, d.Item)
		}
	}
	lines := []string{fmt.Sprintf("Homebrew upgrades (%d): %s", len(decisions), answer)}
	for _, d := range decisions {
		lines = append(lines, itemRef(d.Item))
	}
	if len(held) > 0 || slices.ContainsFunc(run, runsAnyway) {
		if len(run) > 0 {
			lines = append(lines, s.groupLabel(reconcile.Upgrades)+":")
		}
		for _, d := range run {
			line := "  " + itemRef(d.Item)
			if d.Anyway {
				line += " " + anywayNote
			}
			lines = append(lines, line)
		}
		if len(held) > 0 {
			lines = append(lines, s.groupLabel(reconcile.HoldsBack)+":")
		}
		for _, item := range held {
			lines = append(lines, "  "+itemRef(item))
		}
	}
	s.record(lines...)
}

// answerWord says what a confirm's status answered.
func answerWord(status int) string {
	switch status {
	case 0:
		return "yes"
	case 1:
		return "no"
	}
	return "no answer"
}

// commitsTo says where an adoption for every Mac goes.
func (s *Session) commitsTo() string {
	return "(commits to " + s.shownRepoName() + ")"
}
