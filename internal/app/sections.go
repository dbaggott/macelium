package app

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
)

// apply goes through what differs a section at a time: one per component
// with items to decide, each with its own choice to update this Mac from
// the state repo for all of them, decide each separately, or skip them. An item with no
// safe restore is asked about on its own either way, and a silent one, such
// as a missing guard hook, is never asked about. An item's question has no
// default unless its item restores by default. The upgrades are a question
// of their own, and nothing runs until the go-ahead.

// section is a component's items that apply asks about together.
type section struct {
	title   string
	entries []entry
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

func sectionTitle(c component.Component) string {
	if n, ok := sectionNames[c.Name()]; ok {
		return n.title
	}
	return c.Name()
}

// itemsPhrase counts n of a component's items, as the overview line does.
func itemsPhrase(c component.Component, n int) string {
	one, many := c.Name()+" item", c.Name()+" items"
	if names, ok := sectionNames[c.Name()]; ok {
		one, many = names.one, names.many
	}
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// sections returns the entries apply asks about, a section per component in
// registry order, and the silent ones, which it does not.
func sections(entries []entry) (secs []section, silent []entry) {
	byComponent := map[component.Component]int{}
	for _, e := range entries {
		if e.item.Silent && slices.Contains(e.choices(), component.Restore) {
			silent = append(silent, e)
			continue
		}
		i, ok := byComponent[e.c]
		if !ok {
			i = len(secs)
			byComponent[e.c] = i
			secs = append(secs, section{title: sectionTitle(e.c)})
		}
		secs[i].entries = append(secs[i].entries, e)
	}
	return secs, silent
}

// upgradeItems returns the upgrades the checks found, which run as part of
// brew bundle.
func (s *Session) upgradeItems() []component.Item {
	var items []component.Item
	for _, c := range s.components {
		if s.leavesAlone(c) {
			continue
		}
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

// overview returns apply's one line of what differs: each section's count,
// the silent installs, setup's decisions made without asking, by their
// group, and the upgrades, then each Summarizer's sentence.
func (s *Session) overview(secs []section, silent []entry, auto []decision, upgrades int) string {
	var parts []string
	for _, sec := range secs {
		c := sec.entries[0].c
		verb := " differ"
		if len(sec.entries) == 1 {
			verb = " differs"
		}
		parts = append(parts, itemsPhrase(c, len(sec.entries))+verb)
	}
	installs := map[component.Component]int{}
	var order []component.Component
	for _, e := range silent {
		if installs[e.c] == 0 {
			order = append(order, e.c)
		}
		installs[e.c]++
	}
	for _, c := range order {
		if installs[c] == 1 {
			parts = append(parts, itemsPhrase(c, 1)+" needs installing")
		} else {
			parts = append(parts, itemsPhrase(c, installs[c])+" need installing")
		}
	}
	var autoGroups []string
	for _, d := range auto {
		if g := lowerFirst(s.groupLabel(groupOf(d))); !slices.Contains(autoGroups, g) {
			autoGroups = append(autoGroups, g)
		}
	}
	parts = append(parts, autoGroups...)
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

// rule returns a section's heading: its title on a horizontal rule.
func rule(title string) string {
	const width = 60
	n := max(3, width-utf8.RuneCountInString(title)-4)
	return "── " + title + " " + strings.Repeat("─", n)
}

// printRule prints a heading after a blank line, in bold when the output
// is a terminal.
func (s *Session) printRule(title string) {
	s.println()
	s.println(paint(rule(title), bold, s.env().Color))
}

// printItemRule prints an item's heading as printRule does, with the
// state repo's name in its color and a warning's sign in warnColor.
func (s *Session) printItemRule(title string) {
	s.println()
	line := rule(title)
	if s.env().Color {
		line = s.paintRepo(line, bold, true)
		line = strings.Replace(line, warnSign, warnColor+warnSign+reset+bold, 1)
		line = bold + line + reset
	}
	s.println(line)
}

const (
	bold  = "\033[1m"
	reset = "\033[0m"
	// warnColor draws a warning's sign, and nothing else, so that yellow
	// text still means this Mac's side.
	warnColor = bold + macColor
	// warnSign leads a warning, which shows on a terminal without color too.
	warnSign = "⚠"
)

// warning is text marked as a warning: warnSign before it, the sign alone
// in warnColor when color is true.
func warning(text string, color bool) string {
	return paint(warnSign, warnColor, color) + " " + text
}

// paint draws text in sgr when color is true.
func paint(text, sgr string, color bool) string {
	if !color || sgr == "" {
		return text
	}
	return sgr + text + reset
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
// its color when color is true, going back to outer after it. The last,
// since the name ends the text that names it, as an item's status ends its
// heading, after a path that may hold the same word.
func (s *Session) paintRepo(text, outer string, color bool) string {
	if !color {
		return text
	}
	for _, name := range []string{s.stateRepoName(), s.shownRepoName()} {
		if i := strings.LastIndex(text, name); i >= 0 {
			return text[:i] + repoColor + name + reset + outer + text[i+len(name):]
		}
	}
	return text
}

// bothSides reports whether an entry is a file edited on both sides.
func (s *Session) bothSides(e entry) bool {
	_, status, ok := s.describe(e)
	return ok && status == dotfiles.BothSides
}

// describe returns an item's short name and how it differs, from its
// component's Describer, or false when it has none.
func (s *Session) describe(e entry) (name, status string, ok bool) {
	if d, isD := e.c.(component.Describer); isD {
		env := s.env()
		env.RepoName = s.shownRepoName()
		return d.Describe(env, e.item)
	}
	return "", "", false
}

// displayName names an item on one line: its short name, else its
// component and summary.
func (s *Session) displayName(e entry) string {
	if name, _, ok := s.describe(e); ok {
		return name
	}
	return e.c.Name() + ": " + e.item.Summary
}

// diffs returns each dotfile target's diff, read once per run, by the
// dotfiles check when it diffed them. Items show no diff when that check
// failed, which says why, or when chezmoi diff fails here, which warns.
func (s *Session) diffs() map[string]dotfiles.FileDiff {
	if s.fileDiffs == nil {
		for _, c := range s.components {
			if d, ok := c.(*dotfiles.Component); ok {
				if diffs, settled := d.FileDiffs(); settled {
					s.fileDiffs = diffs
				}
			}
		}
	}
	if s.fileDiffs == nil {
		d, err := dotfiles.Diffs(s.env())
		if err != nil {
			s.warn("could not show the dotfiles' diffs: " + err.Error())
			d = map[string]dotfiles.FileDiff{}
		}
		s.fileDiffs = d
	}
	return s.fileDiffs
}

// readDiffs reads the diffs when any section lists a dotfile target, before
// the warnings print, so that a chezmoi diff that fails is one of them.
func (s *Session) readDiffs(secs []section) {
	for _, sec := range secs {
		for _, e := range sec.entries {
			if e.item.Target != "" {
				s.diffs()
				return
			}
		}
	}
}

// diffOf returns an item's diff, when it is for a dotfile target with one.
func (s *Session) diffOf(e entry) (dotfiles.FileDiff, bool) {
	if e.item.Target == "" {
		return dotfiles.FileDiff{}, false
	}
	d, ok := s.diffs()[e.item.Target]
	return d, ok && len(d.Lines) > 0
}

// sidesOf returns what each side of a file edited on both sides changed
// since the last sync, when its component could compare them.
func (s *Session) sidesOf(e entry) (dotfiles.Sides, bool) {
	d, ok := e.c.(*dotfiles.Component)
	if !ok || e.item.Target == "" {
		return dotfiles.Sides{}, false
	}
	return d.Sides(e.item.Target)
}

// sidesPhrase counts each side's changes since the last sync, each in its
// side's color.
func (s *Session) sidesPhrase(sides dotfiles.Sides) string {
	return s.sidePhrase(true, sides.Mac) + " · " + s.sidePhrase(false, sides.Repo)
}

// sidePhrase counts one side's changes since the last sync, this Mac's
// when mac is true and else the state repo's, in that side's color.
func (s *Session) sidePhrase(mac bool, d dotfiles.FileDiff) string {
	side, sgr := s.shownRepoName(), repoColor
	if mac {
		side, sgr = "this Mac", macColor
	}
	return paint(fmt.Sprintf("%s +%d −%d", side, d.Added, d.Removed), sgr, s.env().Color)
}

// countsPhrase counts the changes since the last sync of a dotfile target:
// each side's, for a file edited on both sides with a current base; the
// one side's its status names, from its diff; "no last-synced copy",
// dim, for a file edited on both sides without a base; and "" for a status
// that names no single side, or no diff to count.
func (s *Session) countsPhrase(e entry, status string) string {
	if sides, ok := s.sidesOf(e); ok {
		return s.sidesPhrase(sides)
	}
	if status == dotfiles.BothSides {
		return paint("no last-synced copy", term.Dim, s.env().Color)
	}
	d, has := s.diffOf(e)
	dc, isDotfiles := e.c.(*dotfiles.Component)
	if !has || !isDotfiles {
		return ""
	}
	if mac, change, ok := dc.SideChange(e.item, d); ok {
		return s.sidePhrase(mac, change)
	}
	return ""
}

// listLine is an entry's line in its section's list: its name, its status,
// a file edited on both sides marked as a warning, and its counts.
func (s *Session) listLine(e entry) []string {
	if name, status, ok := s.describe(e); ok {
		color := s.env().Color
		counts := s.countsPhrase(e, status)
		if status == dotfiles.BothSides {
			status = warning(status, color)
		} else {
			status = s.paintRepo(status, "", color)
		}
		cols := []string{name, status}
		if counts != "" {
			cols = append(cols, counts)
		}
		return cols
	}
	return []string{e.item.Summary}
}

// sgrSequence is an SGR escape sequence, which takes no room on the screen.
var sgrSequence = regexp.MustCompile("\033\\[[0-9;]*m")

// width is how many columns text takes on the screen.
func width(text string) int {
	return utf8.RuneCountInString(sgrSequence.ReplaceAllString(text, ""))
}

// columns lays rows out in aligned columns, three spaces apart, the last
// column of each row unpadded.
func columns(rows [][]string) []string {
	var widths []int
	for _, r := range rows {
		for i, cell := range r[:len(r)-1] {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], width(cell))
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		var b strings.Builder
		for j, cell := range r {
			b.WriteString(cell)
			if j < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[j]-width(cell)+3))
			}
		}
		out[i] = b.String()
	}
	return out
}

// decide goes through each section, then decides the silent entries
// Restore without asking. ok is false when apply is to stop, with status
// its exit status.
func (s *Session) decide(secs []section, silent []entry) (decisions []decision, status int, ok bool) {
	for _, sec := range secs {
		d, ok := s.decideSection(sec)
		if !ok {
			return nil, 1, false
		}
		decisions = append(decisions, d...)
	}
	for _, e := range silent {
		decisions = append(decisions, decision{entry: e, choice: component.Restore})
	}
	return decisions, 0, true
}

// decideSection lists a section's items, then asks whether to update this
// Mac from the state repo for each that has a safe restore, update the
// state repo from this Mac for each that can be adopted for all Macs
// without removing anything shared, decide each separately, or skip them
// all. An item in neither set offered is
// asked about on its own unless the section is skipped, and one with
// nothing to choose is skipped without asking. With neither set, it goes
// straight through the items.
func (s *Session) decideSection(sec section) ([]decision, bool) {
	restorable, adoptable, askable := sec.sets()
	bulk := len(restorable) > 0 || len(adoptable) > 0
	s.printSection(sec)
	var decisions []decision
	for _, e := range sec.entries {
		if len(e.choices()) == 1 {
			decisions = append(decisions, decision{entry: e, choice: component.Skip})
		}
	}
	ask := askable
	if bulk {
		// Each bulk choice decides its set, and goes through the rest.
		type option struct {
			choice term.Choice
			in     func(entry) bool
			as     component.Resolution
		}
		var options []option
		repo := s.stateRepoName()
		noun := itemNoun(sec.entries[0].c)
		if len(restorable) > 0 {
			label := bulkLabel(component.Restore, repo, noun, len(restorable), len(askable), s.anyBothSides(restorable))
			options = append(options, option{s.choice(label, component.Restore, false), entry.restorable, component.Restore})
		}
		if len(adoptable) > 0 {
			label := bulkLabel(component.AdoptAll, repo, noun, len(adoptable), len(askable), s.anyBothSides(adoptable))
			options = append(options, option{s.choice(label, component.AdoptAll, false), entry.adoptable, component.AdoptAll})
		}
		options = append(options,
			option{choice: term.Choice{Label: "Decide each separately", Key: 'e'}, in: func(entry) bool { return false }},
			option{choice: term.Choice{Label: "Skip for now", Key: 's'}, in: func(entry) bool { return true }, as: component.Skip})
		menu := term.Menu{Default: term.NoDefault}
		for _, o := range options {
			menu.Choices = append(menu.Choices, o.choice)
		}
		s.println()
		i, ok := s.pickOrStop(menu)
		if !ok {
			return nil, false
		}
		ask = nil
		for _, e := range askable {
			if options[i].in(e) {
				decisions = append(decisions, decision{entry: e, choice: options[i].as})
			} else {
				ask = append(ask, e)
			}
		}
	}
	for i, e := range ask {
		choice, ok := s.askItem(e, i+1, len(ask))
		if !ok {
			return nil, false
		}
		decisions = append(decisions, decision{entry: e, choice: choice})
	}
	return decisions, true
}

// sets returns a section's entries that its bulk choices can decide: those
// "update this Mac from the state repo" chooses, those "update the state
// repo from this Mac" chooses, and every one with a choice to make.
func (sec section) sets() (restorable, adoptable, askable []entry) {
	for _, e := range sec.entries {
		if len(e.choices()) == 1 {
			continue
		}
		askable = append(askable, e)
		if e.restorable() {
			restorable = append(restorable, e)
		}
		if e.adoptable() {
			adoptable = append(adoptable, e)
		}
	}
	return restorable, adoptable, askable
}

// printSection prints a section's rule and its list, a numbered row per
// item: one with nothing to choose marked skipped, and, when the section
// has a bulk choice, one it does not decide marked as asked on its own.
// apply asks about the section after it; plan prints only it.
func (s *Session) printSection(sec section) {
	restorable, adoptable, _ := sec.sets()
	bulk := len(restorable) > 0 || len(adoptable) > 0
	s.printRule(fmt.Sprintf("%s (%d)", sec.title, len(sec.entries)))
	rows := make([][]string, len(sec.entries))
	for i, e := range sec.entries {
		cols := s.listLine(e)
		switch {
		case len(e.choices()) == 1:
			// Its summary says why there is nothing to choose, and what to
			// do instead.
			cols = []string{e.item.Summary + " (skipped)"}
		case bulk && !e.restorable() && !e.adoptable():
			cols[len(cols)-1] += " (asked on its own)"
		}
		rows[i] = append([]string{fmt.Sprintf("%d.", i+1)}, cols...)
	}
	s.printRows(rows)
}

// printSilent prints the silent entries, which apply installs without
// asking, under a rule of their own, in a section's row style.
func (s *Session) printSilent(silent []entry) {
	s.printRule(fmt.Sprintf("Installed without asking (%d)", len(silent)))
	rows := make([][]string, len(silent))
	for i, e := range silent {
		rows[i] = append([]string{fmt.Sprintf("%d.", i+1)}, s.listLine(e)...)
	}
	s.printRows(rows)
}

// printRows prints a list's rows in aligned columns, indented.
func (s *Session) printRows(rows [][]string) {
	for _, line := range columns(rows) {
		s.println("  " + line)
	}
}

// noun is the singular and plural of what a section's items are.
type noun struct{ one, many string }

// itemNoun is what c's items are, as its section's choices name them.
func itemNoun(c component.Component) noun {
	if names, ok := sectionNames[c.Name()]; ok {
		return noun{names.one, names.many}
	}
	return noun{"item", "items"}
}

// bulkLabel is a section's choice to make r, Restore or AdoptAll, for n of
// its askable items: all of them, the only one, or n of them with the
// others one at a time, naming where they land and, when bothSides, that
// some is a file edited on both sides whose edits it loses. repo is the
// state repo's name.
func bulkLabel(r component.Resolution, repo string, items noun, n, askable int, bothSides bool) string {
	where := "on this Mac from " + repo
	if r == component.AdoptAll {
		where = "in " + repo + " from this Mac"
	}
	what := "all " + strconv.Itoa(n) + " " + items.many
	switch {
	case n < askable && n == 1:
		what = "1 " + items.one
	case n < askable:
		what = strconv.Itoa(n) + " " + items.many
	case n == 1:
		what = "this " + items.one
	}
	label := "Update " + what + " " + where
	if n < askable {
		label += ", and go through the other " + strconv.Itoa(askable-n)
	}
	if bothSides {
		label += " (" + warnSign + " " + losesEdits(r, repo) + ")"
	}
	return label
}

// anyBothSides reports whether any of entries is a file edited on both
// sides.
func (s *Session) anyBothSides(entries []entry) bool {
	return slices.ContainsFunc(entries, s.bothSides)
}

// choice is r's choice, labelled label: under r's key, in the color of the
// side it keeps, with where it lands in bold and a warning's sign in
// warnColor. overridden says whether its item is one this Mac's overlay
// overrides, whose Restore keeps the override's value.
func (s *Session) choice(label string, r component.Resolution, overridden bool) term.Choice {
	var marks []term.Mark
	switch r {
	case component.Restore, component.RestoreShared:
		marks = append(marks, term.Mark{Text: "this Mac", Bold: true})
	case component.AdoptAll:
		marks = append(marks, term.Mark{Text: s.stateRepoName(), Bold: true})
	case component.AdoptLocal:
		marks = append(marks, term.Mark{Text: "this Mac only", Bold: true})
	}
	marks = append(marks, term.Mark{Text: warnSign, Bold: true, Color: macColor})
	return term.Choice{Label: label, Key: choiceKey(r, overridden)[0], Color: sideColor(r, overridden), Marks: marks}
}

// pickOrStop asks a menu's question, and with no answer says the run
// stopped.
func (s *Session) pickOrStop(m term.Menu) (int, bool) {
	i, ok := s.pick(m)
	if !ok {
		s.printStopped("no answer")
	}
	return i, ok
}

// diffLimit is how many lines of a diff an item's screen shows before
// offering the rest.
const diffLimit = 30

// printDiff prints a diff's lines, at most limit of them when limit is not
// 0, in color when the output is a terminal, and reports whether it left
// any out.
func (s *Session) printDiff(d dotfiles.FileDiff, limit int) bool {
	color := s.env().Color
	lines := d.Lines
	more := 0
	if limit > 0 && len(lines) > limit {
		more = len(lines) - limit
		lines = lines[:limit]
	}
	// The gutter keeps a diff's lines apart from the headings and choices
	// around it. The side labels, before the first hunk, give way to a
	// legend saying whose lines are whose; a hunk's line that reads like one
	// is the file's.
	inHunk := false
	for _, line := range lines {
		inHunk = inHunk || strings.HasPrefix(line, "@@")
		switch {
		case !inHunk && line == "+++ repo":
			continue
		case !inHunk && line == "--- this Mac":
			line = colorSide("-", "- only on this Mac", color) + "   " + colorSide("+", "+ only in "+s.stateRepoName(), color)
		case strings.HasPrefix(line, "@@"):
			line = paint(hunkLocation(line), grey, color)
		default:
			line = colorDiffLine(line, color)
		}
		s.println("  │ " + line)
	}
	if more > 0 {
		s.printf("  │ … %d more lines\n", more)
	}
	return more > 0
}

// printSideDiff prints what one side changed since the last sync, under
// title, its changed lines in sgr, at most limit of them when limit is not
// 0, and reports whether it left any out.
func (s *Session) printSideDiff(title, sgr string, d dotfiles.FileDiff, limit int) bool {
	color := s.env().Color
	s.println("  " + paint(title, bold+sgr, color))
	lines := d.Lines
	more := 0
	if limit > 0 && len(lines) > limit {
		more = len(lines) - limit
		lines = lines[:limit]
	}
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "@@"):
			line = paint(hunkLocation(line), grey, color)
		case strings.HasPrefix(line, "+"), strings.HasPrefix(line, "-"):
			line = paint(line, sgr, color)
		}
		s.println("  │ " + line)
	}
	if more > 0 {
		s.printf("  │ … %d more lines\n", more)
	}
	return more > 0
}

// printSides prints what each side of a file changed since the last sync,
// at most limit lines of each when limit is not 0, and reports whether it
// left any out.
func (s *Session) printSides(sides dotfiles.Sides, limit int) bool {
	cut := s.printSideDiff("Changed on this Mac", macColor, sides.Mac, limit)
	s.println()
	return s.printSideDiff("Changed in "+s.stateRepoName(), repoColor, sides.Repo, limit) || cut
}

// hunkHeader is a hunk's header in a git diff: the start of its lines on
// each side, then what chezmoi names as the hunk's context.
var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$`)

// hunkLocation says where a hunk is, in place of its header: the line it
// starts at in the state repo's version, or in this Mac's when the state
// repo's has none, and its context, when the header gives one.
func hunkLocation(header string) string {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return header
	}
	start := m[2]
	if start == "0" {
		start = m[1]
	}
	loc := "line " + start
	if context := strings.TrimSpace(m[3]); context != "" {
		loc += " · in " + context
	}
	return loc
}

// The colors of a diff's two sides: yellow for this Mac's lines, blue for
// the repo's, a pair that stays apart for red-green color blindness, and
// grey for what is neither.
const (
	macColor  = "\033[33m"
	repoColor = "\033[94m"
	grey      = "\033[90m"
)

// colorSide colors text in the color of the side, - for this Mac's or +
// for the repo's, when color is true.
func colorSide(side, text string, color bool) string {
	if !color {
		return text
	}
	if side == "+" {
		return repoColor + text + "\033[0m"
	}
	return macColor + text + "\033[0m"
}

// colorDiffLine colors a diff line: the repo's lines blue and this Mac's
// yellow.
func colorDiffLine(line string, color bool) string {
	if !color {
		return line
	}
	switch {
	case strings.HasPrefix(line, "+"):
		return colorSide("+", line, color)
	case strings.HasPrefix(line, "-"):
		return colorSide("-", line, color)
	}
	return line
}

// askItem shows an entry, the nth of total, with its diff when it has one,
// and asks which of its choices to make, returning the one chosen. ok is
// false at end-of-file, having said the run stopped.
func (s *Session) askItem(e entry, n, total int) (choice component.Resolution, ok bool) {
	item := e.item
	heading := fmt.Sprintf("%d of %d · ", n, total)
	name, status, described := s.describe(e)
	switch {
	case status == dotfiles.BothSides:
		heading += name + " · " + warning(status, false)
	case described:
		heading += name + " · " + status
	default:
		heading += sectionTitle(e.c)
	}
	// A second blank line sets an item apart from the long diff that may
	// end the one before it.
	s.println()
	s.printItemRule(heading)
	// A described dotfile's heading says what its summary, chezmoi's status
	// line, would.
	d, hasDiff := s.diffOf(e)
	switch {
	case !described:
		s.println("  " + item.Summary)
		s.printValues(item)
	case item.Target == "":
		s.println("  " + item.Summary)
		// Values that only repeat the heading's status are left out.
		if status != item.Current {
			s.printValues(item)
		}
	}
	// A file edited on both sides whose sides can be compared shows what
	// each changed since the last sync, and the two copies on request.
	sides, hasSides := s.sidesOf(e)
	truncated := false
	switch {
	case hasSides:
		truncated = s.printSides(sides, diffLimit)
		if sides.Overlap {
			s.println()
			s.println("  Edits overlap; choose one side.")
		}
	case hasDiff:
		truncated = s.printDiff(d, diffLimit)
	}
	choices := e.choices()
	menu := term.Menu{Default: term.NoDefault}
	for i, r := range choices {
		label := itemChoiceLabel(e, r, s.stateRepoName())
		if r == component.Restore && item.Destructive {
			label += " (removes it)"
		}
		if r == component.Restore && item.RestoreByDefault {
			menu.Default = i
		}
		c := s.choice(label, r, item.Override != nil)
		if !e.labels(r) {
			c.Marks = nil
		}
		menu.Choices = append(menu.Choices, c)
	}
	const (
		wholeDiff = iota
		copies
	)
	for {
		m := menu
		var extras []int
		if truncated {
			m.Choices = append(slices.Clone(m.Choices), term.Choice{Label: "Show the whole diff", Key: 'd', Color: term.Dim})
			extras = append(extras, wholeDiff)
		}
		if hasSides && hasDiff {
			m.Choices = append(slices.Clone(m.Choices), term.Choice{Label: "Compare the two copies", Key: 'c', Color: term.Dim})
			extras = append(extras, copies)
		}
		s.println()
		i, ok := s.pickOrStop(m)
		if !ok {
			return "", false
		}
		if i < len(choices) {
			return choices[i], true
		}
		s.println()
		switch {
		case extras[i-len(choices)] == copies:
			s.printDiff(d, 0)
		case hasSides:
			s.printSides(sides, 0)
			truncated = false
		default:
			s.printDiff(d, 0)
			truncated = false
		}
	}
}

// sideColor is the color of the side whose version a choice keeps: the
// repo's for a restore, this Mac's for an adoption or for restoring an
// overridden item to its override's value, and none for a skip or a
// merge, which keeps both. overridden is as for choiceKey.
func sideColor(r component.Resolution, overridden bool) string {
	switch {
	case r == component.Restore && overridden:
		return macColor
	case r == component.Restore, r == component.RestoreShared:
		return repoColor
	case r == component.AdoptAll, r == component.AdoptLocal:
		return macColor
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

// printValues prints an item's values: this Mac's and the declared one,
// or, for an overridden item, this Mac's, the local and the shared ones.
func (s *Session) printValues(item component.Item) {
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
}

// askUpgrades lists the upgrades (printUpgrades) and asks whether to run them, defaulting
// to upgrading them all, or which of them to run, in a checklist. It
// returns the upgrades to run and those unchecked in the checklist, and the
// label of the choice made. ok is false at end-of-file, having said the run stopped.
func (s *Session) askUpgrades(items []component.Item) (chosen, held []component.Item, answer string, ok bool) {
	s.printUpgrades(items)
	upgrade := "Upgrade all " + strconv.Itoa(len(items))
	if len(items) == 1 {
		upgrade = "Upgrade it"
	}
	choose := term.Choice{Label: "Decide each separately", Key: 'e'}
	choices := []term.Choice{{Label: upgrade, Key: 'u'}, {Label: "Skip for now", Key: 's'}}
	// A checklist whose every row stays checked would choose nothing.
	if slices.ContainsFunc(items, s.canHoldBack) {
		choices = slices.Insert(choices, 1, choose)
	}
	menu := term.Menu{Default: 0, Choices: choices}
	s.println()
	i, ok := s.pickOrStop(menu)
	if !ok {
		return nil, nil, "", false
	}
	answer = menu.Choices[i].Label
	switch answer {
	case upgrade:
		return items, nil, answer, true
	case "Skip for now":
		return nil, nil, answer, true
	}
	labels, locked := s.checklistRows(items)
	checked, ok := s.checkOrStop(term.Checklist{Items: labels, Locked: locked})
	if !ok {
		return nil, nil, "", false
	}
	for j, item := range items {
		if checked[j] {
			chosen = append(chosen, item)
		} else {
			held = append(held, item)
		}
	}
	return chosen, held, answer, true
}

// printUpgrades prints the upgrades' rule and their list, a line each with
// its versions when brew reports them, under their kind. apply asks about
// them after it; plan prints only it.
func (s *Session) printUpgrades(items []component.Item) {
	s.printRule(fmt.Sprintf("Homebrew upgrades (%d)", len(items)))
	color := s.env().Color
	var kinds []string
	rows := map[string][][]string{}
	for _, item := range items {
		kind, name, versions := upgradeRow(item)
		if _, seen := rows[kind]; !seen {
			kinds = append(kinds, kind)
		}
		// A tap's formula is named in full, its tap after its short name.
		if tap, short, tapped := cutLast(name, "/"); tapped {
			name = short + " " + paint("("+tap+")", term.Dim, color)
		}
		if item.Note != "" {
			name += " (" + warning(item.Note, color) + ")"
		}
		row := []string{name}
		if versions != "" {
			row = append(row, versions)
		}
		rows[kind] = append(rows[kind], row)
	}
	for _, kind := range kinds {
		s.println("  " + upgradeKindLabel(kind) + ":")
		for _, line := range columns(rows[kind]) {
			s.println("    " + line)
		}
	}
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
// its versions, and which of them no component can hold back, which stay
// checked, marked so.
func (s *Session) checklistRows(items []component.Item) (rows []string, locked []bool) {
	cells := make([][]string, len(items))
	locked = make([]bool, len(items))
	for i, item := range items {
		_, name, versions := upgradeRow(item)
		if tap, short, tapped := cutLast(name, "/"); tapped {
			name = short + " (" + tap + ")"
		}
		if item.Note != "" {
			name += " (" + warnSign + " " + item.Note + ")"
		}
		cells[i] = []string{name, versions, ""}
		if !s.canHoldBack(item) {
			locked[i] = true
			cells[i][2] = "(can't hold back)"
		}
	}
	// A versions column no upgrade fills would only add space.
	if !slices.ContainsFunc(cells, func(c []string) bool { return c[1] != "" }) {
		for i, c := range cells {
			cells[i] = []string{c[0], c[2]}
		}
	}
	rows = columns(cells)
	for i, row := range rows {
		rows[i] = strings.TrimRight(row, " ")
	}
	return rows, locked
}

// canHoldBack reports whether the component that found an upgrade can hold
// it back while the rest run.
func (s *Session) canHoldBack(item component.Item) bool {
	for _, c := range s.components {
		if h, ok := c.(component.UpgradeHolder); ok && c.Name() == item.Component {
			return h.CanHoldBack(item)
		}
	}
	return false
}

// checkOrStop asks a checklist's question, saying the run stopped when it
// has no answer.
func (s *Session) checkOrStop(c term.Checklist) ([]bool, bool) {
	checked, ok := s.check(c)
	if !ok {
		s.printStopped("no answer")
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

func upgradeKindLabel(kind string) string {
	switch kind {
	case "cask":
		return "Casks"
	case "formula":
		return "Formulae"
	}
	return kind
}

// The go-ahead summary's groups, in order, in the menus' words, {repo}
// standing for the state repo's name (groupLabel).
const (
	groupRestore       = "Update this Mac from {repo}"
	groupRestoreLocal  = "Update this Mac from its override"
	groupRestoreShared = "Update this Mac from {repo} (removes the override)"
	groupAdoptAll      = "Update {repo} from this Mac"
	groupAdoptAllOver  = "Update {repo} from this Mac (removes the override)"
	groupMergeBoth     = "Merge both"
	groupAdoptLocal    = "Keep this Mac's version on this Mac only"
	groupAdoptOverride = "Keep on this Mac only (replaces the override)"
	groupInstall       = "Install"
	groupUpgrade       = "Upgrade"
	groupHoldBack      = "Hold back"
	groupSkip          = "Skip for now"
)

// groupLabel is a group as the summary and the log name it.
func (s *Session) groupLabel(g string) string {
	return strings.ReplaceAll(g, "{repo}", s.shownRepoName())
}

var groupOrder = []string{groupRestore, groupRestoreLocal, groupRestoreShared, groupAdoptAll, groupAdoptAllOver, groupMergeBoth, groupAdoptLocal, groupAdoptOverride, groupInstall, groupUpgrade, groupHoldBack, groupSkip}

// groupOf names the go-ahead summary's group of a decision: the one setup
// gave it, else a restore its component names under the group it names.
func groupOf(d decision) string {
	if d.group != "" {
		return d.group
	}
	overridden := d.item.Override != nil
	switch d.choice {
	case component.Restore:
		if n, ok := d.c.(component.RestoreNamer); ok {
			_, group := n.RestoreName(d.item)
			return group
		}
		switch {
		case d.item.Silent:
			return groupInstall
		case overridden:
			return groupRestoreLocal
		}
		return groupRestore
	case component.RestoreShared:
		return groupRestoreShared
	case component.MergeBoth:
		return groupMergeBoth
	case component.AdoptAll:
		if overridden {
			return groupAdoptAllOver
		}
		return groupAdoptAll
	case component.AdoptLocal:
		if overridden {
			return groupAdoptOverride
		}
		return groupAdoptLocal
	}
	return groupSkip
}

// printReady prints the go-ahead summary: each group as a heading, with
// its decisions under it a line each, each file edited on both sides
// saying whose edits on this Mac it loses, then the upgrades, when they
// run: when some are held back, their names wrapped under Upgrade and Hold
// back, and otherwise their count, on Upgrade's line. A heading says where
// its group's commits go when its label does not.
func (s *Session) printReady(decisions []decision, upgrades, held []component.Item) {
	color := s.env().Color
	order, byGroup := grouped(decisions)
	headings := map[string]string{}
	groups := map[string][]string{}
	for g, ds := range byGroup {
		for _, d := range ds {
			name := s.displayName(d.entry)
			if loses := s.loses(d); loses != "" {
				name += " " + warning(loses, color)
			}
			groups[g] = append(groups[g], name)
		}
	}
	_, cols := term.Size()
	switch {
	case len(upgrades) > 0 && len(held) > 0:
		headings[groupUpgrade] = groupUpgrade + " " + strconv.Itoa(len(upgrades))
		headings[groupHoldBack] = groupHoldBack + " " + strconv.Itoa(len(held))
		// A spare column, since some terminals wrap a line that fills them.
		names := upgradeNames(append(slices.Clone(upgrades), held...))
		groups[groupUpgrade] = wrapNames(names[:len(upgrades)], cols-5)
		groups[groupHoldBack] = wrapNames(names[len(upgrades):], cols-5)
	case len(upgrades) == 1:
		headings[groupUpgrade] = groupUpgrade + " 1 Homebrew package"
	case len(upgrades) > 1:
		headings[groupUpgrade] = groupUpgrade + " " + strconv.Itoa(len(upgrades)) + " Homebrew packages"
	}
	s.printRule("Ready to apply")
	for _, g := range order {
		heading := headings[g]
		if heading == "" && len(groups[g]) == 0 {
			continue
		}
		if heading == "" {
			heading = s.paintRepo(s.groupLabel(g), "", color)
		}
		if g == groupMergeBoth {
			heading += " " + s.commitsTo()
		}
		s.println("  " + heading)
		for _, line := range groups[g] {
			s.println("    " + line)
		}
	}
}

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

// holdBack has the components that can hold back some of their upgrades
// hold back theirs among held.
func (s *Session) holdBack(held []component.Item) {
	for _, c := range s.components {
		if h, ok := c.(component.UpgradeHolder); ok {
			var mine []component.Item
			for _, item := range held {
				if item.Component == c.Name() {
					mine = append(mine, item)
				}
			}
			h.HoldBack(mine)
		}
	}
}

// loses says whose edits a decision overwrites, for a file edited on both
// sides, or "" for none. Edits in the state repo go unmentioned: its history
// keeps them, and the choice that overwrites them already warned.
func (s *Session) loses(d decision) string {
	if !s.bothSides(d.entry) || d.choice == component.AdoptAll {
		return ""
	}
	return losesEdits(d.choice, s.shownRepoName())
}

// losesEdits says whose edits r overwrites in a file edited on both sides,
// with repo the state repo's name, or "" for a choice that keeps both.
func losesEdits(r component.Resolution, repo string) string {
	switch r {
	case component.Restore:
		return "loses edits on this Mac"
	case component.AdoptAll:
		return "loses edits in " + repo
	}
	return ""
}

// grouped returns the go-ahead summary's groups in order, and each one's
// decisions. A group a component names goes before Skip, in the order the
// decisions first name it.
func grouped(decisions []decision) (order []string, groups map[string][]decision) {
	groups = map[string][]decision{}
	order = slices.Clone(groupOrder[:len(groupOrder)-1])
	for _, d := range decisions {
		g := groupOf(d)
		if !slices.Contains(groupOrder, g) && !slices.Contains(order, g) {
			order = append(order, g)
		}
		groups[g] = append(groups[g], d)
	}
	return append(order, groupSkip), groups
}

// recordDecisions records the decisions as the go-ahead summary groups
// them, each as its choice, then its item's component and key.
func (s *Session) recordDecisions(decisions []decision) {
	if len(decisions) == 0 {
		return
	}
	order, groups := grouped(decisions)
	lines := []string{"Decisions:"}
	for _, g := range order {
		if len(groups[g]) == 0 {
			continue
		}
		lines = append(lines, s.groupLabel(g)+":")
		for _, d := range groups[g] {
			lines = append(lines, "  "+string(d.choice)+": "+itemRef(d.item))
		}
	}
	s.record(lines...)
}

// recordUpgrades records the choice made at the upgrades' question, with
// each upgrade's component and key, and, when some were unchecked in the
// checklist, the upgrades run and those held back.
func (s *Session) recordUpgrades(items []component.Item, answer string, run, held []component.Item) {
	lines := []string{fmt.Sprintf("Homebrew upgrades (%d): %s", len(items), answer)}
	for _, item := range items {
		lines = append(lines, itemRef(item))
	}
	if len(held) > 0 {
		if len(run) > 0 {
			lines = append(lines, s.groupLabel(groupUpgrade)+":")
		}
		for _, item := range run {
			lines = append(lines, "  "+itemRef(item))
		}
		lines = append(lines, s.groupLabel(groupHoldBack)+":")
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
