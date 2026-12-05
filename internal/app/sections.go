package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
)

// apply goes through what differs a section at a time: one per component
// with items to decide, each with its own choice to use the state repo's
// version of all of them, go through each, or skip them. An item with no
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
	for _, c := range s.checkTable() {
		for _, item := range c.Items {
			if item.Kind == component.Outdated {
				items = append(items, item)
			}
		}
	}
	return items
}

// overview returns apply's one line of what differs: each section's count,
// the silent installs and the upgrades, then each Summarizer's sentence.
func (s *Session) overview(secs []section, silent []entry, upgrades int) string {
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
	if s.env().Color {
		s.println("\033[1m" + rule(title) + "\033[0m")
		return
	}
	s.println(rule(title))
}

// describe returns an item's short name and how it differs, from its
// component's Describer, or false when it has none.
func (s *Session) describe(e entry) (name, status string, ok bool) {
	if d, isD := e.c.(component.Describer); isD {
		return d.Describe(s.env(), e.item)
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

// diffs returns each dotfile target's diff, read once per apply; when
// chezmoi diff fails, it warns, and items show no diff.
func (s *Session) diffs() map[string]dotfiles.FileDiff {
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

// diffOf returns an item's diff, when it is for a dotfile target with one.
func (s *Session) diffOf(e entry) (dotfiles.FileDiff, bool) {
	if e.item.Target == "" {
		return dotfiles.FileDiff{}, false
	}
	d, ok := s.diffs()[e.item.Target]
	return d, ok && len(d.Lines) > 0
}

// countsPhrase says what the repo's version of a target changes, or "" for
// none, as for a script.
func countsPhrase(e entry, d dotfiles.FileDiff, ok bool) string {
	if !ok || strings.HasPrefix(e.item.Summary, " R") {
		return ""
	}
	return fmt.Sprintf("repo version: +%d −%d", d.Added, d.Removed)
}

// listLine is an entry's line in its section's list.
func (s *Session) listLine(e entry) []string {
	if name, status, ok := s.describe(e); ok {
		d, has := s.diffOf(e)
		cols := []string{name, status}
		if counts := countsPhrase(e, d, has); counts != "" {
			cols = append(cols, counts)
		}
		return cols
	}
	return []string{e.item.Summary}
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
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		var b strings.Builder
		for j, cell := range r {
			b.WriteString(cell)
			if j < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[j]-utf8.RuneCountInString(cell)+3))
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
		decisions = append(decisions, decision{e, component.Restore})
	}
	return decisions, 0, true
}

// decideSection lists a section's items, then asks whether to use the
// repo's version of each that has a safe one, adopt this Mac's version of
// each that can be adopted for all Macs without removing anything shared,
// go through each, or skip them all. An item in neither set offered is
// asked about on its own unless the section is skipped, and one with
// nothing to choose is skipped without asking. With neither set, it goes
// straight through the items.
func (s *Session) decideSection(sec section) ([]decision, bool) {
	var restorable, adoptable, askable []entry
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
	for _, line := range columns(rows) {
		s.println("  " + line)
	}
	var decisions []decision
	for _, e := range sec.entries {
		if len(e.choices()) == 1 {
			decisions = append(decisions, decision{e, component.Skip})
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
		if len(restorable) > 0 {
			label := bulkLabel("Use "+s.stateRepoName()+"'s version", len(restorable), len(askable))
			options = append(options, option{term.Choice{Label: label, Key: 'r', Color: repoColor}, entry.restorable, component.Restore})
		}
		if len(adoptable) > 0 {
			label := bulkLabel("Adopt this Mac's version into "+s.stateRepoName(), len(adoptable), len(askable))
			options = append(options, option{term.Choice{Label: label, Key: 'm', Color: macColor}, entry.adoptable, component.AdoptAll})
		}
		options = append(options,
			option{choice: term.Choice{Label: "Go through each", Key: 'e'}, in: func(entry) bool { return false }},
			option{choice: term.Choice{Label: "Skip these for now", Key: 's'}, in: func(entry) bool { return true }, as: component.Skip})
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
				decisions = append(decisions, decision{e, options[i].as})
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
		decisions = append(decisions, decision{e, choice})
	}
	return decisions, true
}

// bulkLabel is a section's bulk choice, lead, for n of the askable items:
// all of them, the only one, or n of them and the others one at a time.
func bulkLabel(lead string, n, askable int) string {
	switch {
	case n < askable:
		return fmt.Sprintf("%s for %d, and go through the other %d", lead, n, askable-n)
	case n == 1:
		return lead + " for it"
	}
	return lead + " for all " + strconv.Itoa(n)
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

// The colors of a diff's two sides: yellow for this Mac's lines, blue for
// the repo's, a pair that stays apart for red-green color blindness.
const (
	macColor  = "\033[33m"
	repoColor = "\033[94m"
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

// colorDiffLine colors a diff line: the repo's lines blue, this Mac's
// yellow, and a hunk's header grey.
func colorDiffLine(line string, color bool) string {
	if !color {
		return line
	}
	switch {
	case strings.HasPrefix(line, "+"):
		return colorSide("+", line, color)
	case strings.HasPrefix(line, "-"):
		return colorSide("-", line, color)
	case strings.HasPrefix(line, "@@"):
		return "\033[90m" + line + "\033[0m"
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
	if described {
		heading += name + " · " + status
	} else {
		heading += sectionTitle(e.c)
	}
	// A second blank line sets an item apart from the long diff that may
	// end the one before it.
	s.println()
	s.printRule(heading)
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
	truncated := false
	if hasDiff {
		truncated = s.printDiff(d, diffLimit)
	}
	choices := e.choices()
	menu := term.Menu{Default: term.NoDefault}
	for i, r := range choices {
		label := itemChoiceLabel(e, r)
		if r == component.Restore && item.Destructive {
			label += " (removes it)"
		}
		if r == component.Restore && item.RestoreByDefault {
			menu.Default = i
		}
		menu.Choices = append(menu.Choices, term.Choice{Label: label, Key: choiceKey(r)[0], Color: sideColor(r)})
	}
	for {
		m := menu
		if truncated {
			m.Choices = append(slices.Clone(menu.Choices), term.Choice{Label: "Show the whole diff", Key: 'd', Color: term.Dim})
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
		s.printDiff(d, 0)
		truncated = false
	}
}

// sideColor is the color of the side a choice keeps: the repo's for a
// restore, this Mac's for an adoption, and none for a skip.
func sideColor(r component.Resolution) string {
	switch r {
	case component.Restore, component.RestoreShared:
		return repoColor
	case component.AdoptAll, component.AdoptLocal:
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

// askUpgrades lists the upgrades and asks whether to run them, defaulting
// to no. ok is false at end-of-file, having said the run stopped.
func (s *Session) askUpgrades(items []component.Item) (yes, ok bool) {
	s.printRule(fmt.Sprintf("Homebrew upgrades (%d)", len(items)))
	var kinds []string
	names := map[string][]string{}
	for _, item := range items {
		kind, name := "other", item.Summary
		if parts := strings.SplitN(item.Key, ":", 3); len(parts) == 3 {
			kind, name = parts[1], parts[2]
		}
		if _, seen := names[kind]; !seen {
			kinds = append(kinds, kind)
		}
		names[kind] = append(names[kind], name)
	}
	rows := make([][]string, len(kinds))
	for i, kind := range kinds {
		rows[i] = []string{upgradeKindLabel(kind) + ":", strings.Join(names[kind], ", ")}
	}
	for _, line := range columns(rows) {
		s.println("  " + line)
	}
	return s.askYes("Run them?", false)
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

// The go-ahead summary's groups, in order.
const (
	groupRestore       = "Use the repo's version"
	groupRestoreLocal  = "Use this Mac's override value"
	groupRestoreShared = "Use the shared repo value, removing the override"
	groupAdoptAll      = "Keep and adopt"
	groupAdoptAllOver  = "Keep and adopt, removing the override"
	groupAdoptLocal    = "Keep on this Mac only"
	groupAdoptOverride = "Keep on this Mac only, as its override"
	groupInstall       = "Install"
	groupUpgrade       = "Upgrade"
	groupSkip          = "Skip for now"
)

var groupOrder = []string{groupRestore, groupRestoreLocal, groupRestoreShared, groupAdoptAll, groupAdoptAllOver, groupAdoptLocal, groupAdoptOverride, groupInstall, groupUpgrade, groupSkip}

// groupOf names the go-ahead summary's group of a decision: a restore its
// component names under the group it names.
func groupOf(d decision) string {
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

// printReady prints the go-ahead summary: each decision under its group,
// with the adoptions for every Mac marked as committing to the state repo,
// then the upgrades, when they run.
func (s *Session) printReady(decisions []decision, upgrades int) {
	order, byGroup := grouped(decisions)
	groups := map[string][]string{}
	for g, ds := range byGroup {
		for _, d := range ds {
			groups[g] = append(groups[g], s.displayName(d.entry))
		}
	}
	if upgrades > 0 {
		phrase := "1 Homebrew package"
		if upgrades > 1 {
			phrase = strconv.Itoa(upgrades) + " Homebrew packages"
		}
		groups[groupUpgrade] = []string{phrase}
	}
	var rows [][]string
	for _, g := range order {
		for i, name := range groups[g] {
			label := ""
			if i == 0 {
				label = g
			}
			if i == 0 && (g == groupAdoptAll || g == groupAdoptAllOver) {
				name += "   " + s.commitsTo()
			}
			rows = append(rows, []string{label, name})
		}
	}
	s.printRule("Ready to apply")
	for _, line := range columns(rows) {
		s.println("  " + line)
	}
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
		lines = append(lines, g+":")
		for _, d := range groups[g] {
			lines = append(lines, "  "+string(d.choice)+": "+itemRef(d.item))
		}
	}
	s.record(lines...)
}

// recordUpgrades records the answer to the upgrades' question, with each
// upgrade's component and key.
func (s *Session) recordUpgrades(items []component.Item, yes bool) {
	lines := []string{fmt.Sprintf("Homebrew upgrades (%d), run them? %s", len(items), yesNo(yes))}
	for _, item := range items {
		lines = append(lines, itemRef(item))
	}
	s.record(lines...)
}

func yesNo(yes bool) string {
	if yes {
		return "yes"
	}
	return "no"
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
	name := filepath.Base(s.repo)
	if s.publish == staterepo.PR {
		return "(a pull request to " + name + ")"
	}
	return "(commits to " + name + ")"
}
