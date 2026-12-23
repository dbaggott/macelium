package reconcile

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/wording"
)

// Group is which question asks about an item.
type Group int

const (
	// Alone is an item with a question to itself.
	Alone Group = iota
	// OnlyMac is what this Mac has and the state repo lacks, but for ByHand's.
	OnlyMac
	// ByHand is the apps installed by hand that nothing lists.
	ByHand
	// OnlyRepo is what the state repo has and this Mac lacks.
	OnlyRepo
	Different
	// Jobs are what to run, from every section.
	Jobs
	// Matched is the files the state repo lacks that a catalog pattern took
	// in, asked about a pattern at a time (Item.Pattern).
	Matched
)

// SectionGroups are the groups a section asks about, in order.
var SectionGroups = []Group{OnlyMac, ByHand, OnlyRepo, Different}

// groupKeys are the letters (Key) of the answers a group's rows can each have,
// the one a row starts at first unless the group's start at skip, and of those
// that answer for the whole group.
var groupKeys = map[Group]struct {
	each, all  string
	startsSkip bool
}{
	OnlyMac:   {each: "mlu", all: "ml"},
	ByHand:    {each: "mli", all: "mli"},
	OnlyRepo:  {each: "rim", all: "ri"},
	Different: {each: "rml", all: "krm", startsSkip: true},
	Jobs:      {each: "r", all: "r"},
	Matched:   {each: "mi", all: "mi"},
}

const skip = 's'

// Changed is the letter of the group's answer that keeps, of each file only
// one side changed since the last sync, that side's version.
const Changed = 'k'

// GroupOf returns an item's group. One that has drifted from what is saved for
// this Mac only is asked about alone, since neither side's answer is the one
// saved, and so is one with nothing to choose, with lines that look like
// secrets, or with lines to move to a file for one OS.
func GroupOf(item component.Item) Group {
	c := item.Compared
	switch {
	case item.Kind == component.Pending:
		return Jobs
	case item.Pattern != "" && c != nil && c.Repo == nil:
		return Matched
	case c == nil, item.Alone, item.Several != nil, item.Question != "", isLocal(c), len(Offers(item)) == 1, len(item.Secrets) > 0, item.Moves != nil:
		return Alone
	case c.Repo == nil && c.Mac.ByHand:
		return ByHand
	case c.Repo == nil:
		return OnlyMac
	case lacks(c):
		return OnlyRepo
	}
	return Different
}

// Self is macelium's own formula, which is always shared.
const Self = "dbaggott/tap/macelium"

// isSelf reports whether an item is macelium's formula, or its pin. A Brewfile
// may name it without its tap.
func isSelf(item component.Item) bool {
	for _, kind := range []string{"formula", "formula-pin"} {
		if name, ok := strings.CutPrefix(item.Key, "brew:"+kind+":"); ok && (name == Self || name == "macelium") {
			return true
		}
	}
	return false
}

// keepsShared reports whether an outcome leaves macelium's own package shared.
func keepsShared(c *component.Compared, o component.Outcome) bool {
	return o == Share || o == Recorded || o == Follow && c.Repo != nil
}

// Pick returns the decision an item offers under key.
func Pick(item component.Item, key byte) (component.Decision, bool) {
	for _, d := range Offers(item) {
		if Key(d) == key {
			return d, true
		}
	}
	return component.Decision{}, false
}

// Covers returns what the group's answer under key decides for an item, or
// false for one it leaves to be asked about. Saving in the state repo leaves
// out an item whose saving removes something there or that has lines that look
// like secrets, and keeping on this Mac only leaves out a file, where that can
// mean moving lines out of it. A file edited on this Mac is left out unless
// only this Mac is known to have changed it, since either side's version could
// lose the other's edits.
func Covers(item component.Item, key byte) (component.Decision, bool) {
	if key == Changed {
		side, ok := changedSide(item)
		if !ok {
			return component.Decision{}, false
		}
		key = side
	}
	if key != skip && GroupOf(item) == Different {
		switch item.Compared.Mac.Changed {
		case component.ChangedBoth, component.ChangedHereAtLeast:
			return component.Decision{}, false
		}
	}
	d, ok := Pick(item, key)
	return d, ok && (key != 'm' || !item.AdoptAlone && len(item.Secrets) == 0) && (key != 'l' || !isFile(item))
}

// changedSide returns the letter of the answer that keeps the version of the
// one side that changed an item since the last sync, whether or not the item
// offers it, or false when both did or it isn't known.
func changedSide(item component.Item) (byte, bool) {
	if c := item.Compared; c != nil && c.Mac != nil {
		switch c.Mac.Changed {
		case component.ChangedHere:
			return 'm', true
		case component.ChangedInRepo:
			return 'r', true
		}
	}
	return 0, false
}

// changedBy reports whether changedSide is key for any of items.
func changedBy(items []component.Item, key byte) bool {
	return slices.ContainsFunc(items, func(item component.Item) bool { side, ok := changedSide(item); return ok && side == key })
}

// SidesKept counts the items whose state repo's version the group's answer
// Changed updates, and those it updates on this Mac.
func SidesKept(items []component.Item) (inRepo, onMac int) {
	for _, item := range items {
		if d, ok := Covers(item, Changed); ok {
			if Key(d) == 'm' {
				inRepo++
			} else {
				onMac++
			}
		}
	}
	return inRepo, onMac
}

// GroupAnswers returns the letters of the answers for the whole group that
// cover any of items. Changed stands in for updating either side when the
// items' changes go both ways, and the state repo isn't updated over its own
// changes.
func (g Group) GroupAnswers(items []component.Item) []byte {
	var keys []byte
	here, there := changedBy(items, 'm'), changedBy(items, 'r')
	for _, key := range []byte(groupKeys[g].all) {
		if g == Different && ((here && there) != (key == Changed) || key == 'm' && there) {
			continue
		}
		if slices.ContainsFunc(items, func(item component.Item) bool { _, ok := Covers(item, key); return ok }) {
			keys = append(keys, key)
		}
	}
	return keys
}

// Row returns the letters of the answers an item's row can have, and the one
// it starts at.
func (g Group) Row(item component.Item) (allowed string, start byte) {
	keys := groupKeys[g]
	if isSelf(item) {
		keys.each, keys.startsSkip = keys.each[:1], false
	} else {
		allowed = string(skip)
	}
	for _, key := range []byte(keys.each) {
		if _, ok := Pick(item, key); ok {
			allowed += string(key)
		}
	}
	if _, ok := Covers(item, keys.each[0]); ok && !keys.startsSkip {
		return allowed, keys.each[0]
	}
	return allowed, skip
}

// Heading is the group's heading, with repo the state repo's name.
func (g Group) Heading(repo string) string {
	switch g {
	case OnlyMac:
		return wording.Fill("On this {machine}, not in ") + repo
	case ByHand:
		return "Apps you installed yourself"
	case OnlyRepo:
		return "In " + repo + wording.Fill(", not on this {machine}")
	case Jobs:
		return wording.Fill("To run on this {machine}")
	}
	return wording.Fill("Different on this {machine}")
}

// Split is the items an answer covers and the rest, by the names their list
// shows, with what one of them, and several, are called.
type Split struct {
	Covered, Rest []string
	One, Many     string
}

// Label is the words of an answer for the items s splits, from words, which
// takes what to call those it covers and how many they are: "it", "both" or
// all of them, and else those it covers then the rest, named when that fits in
// width, and else those it covers counted.
func (s Split) Label(width int, words func(what string, n int) string) string {
	n := len(s.Covered)
	switch {
	case len(s.Rest) > 0:
	case n == 1:
		return words("it", n)
	case n == 2:
		return words("both", n)
	default:
		return words("all "+strconv.Itoa(n), n)
	}
	named := words(names(s.Covered), n) + ", then decide " + names(s.Rest)
	if utf8.RuneCountInString(named) <= width {
		return named
	}
	return words(s.count(n), n) + ", then decide the rest"
}

// count is n of s's items, with what they are called.
func (s Split) count(n int) string {
	if n == 1 {
		return "1 " + s.One
	}
	return strconv.Itoa(n) + " " + s.Many
}

// names lists items' names, the last after "and".
func names(items []string) string { return component.And(strings.Join(items, ", ")) }

// GroupLabel is the words of the group's answer under key, for the items s
// splits, two or more, in width where it can be (Split.Label). supply is how
// this Mac gets them (Supply).
func (g Group) GroupLabel(key byte, repo string, s Split, supply string, width int) string {
	return s.Label(width, func(what string, n int) string {
		them := "them"
		if n == 1 {
			them = "it"
		}
		switch {
		case key == 'i':
			return "Ignore " + what + wording.Fill(" on this {machine}")
		case g == Jobs:
			return "Run " + what
		case g == ByHand && key == 'l':
			return "Let Homebrew manage " + what + wording.Fill(", on this {machine} only")
		case key == 'l':
			return "Keep " + what + wording.Fill(" on this {machine} only")
		case g == ByHand:
			return "Add " + what + " to " + repo + ", and let Homebrew manage " + them
		case g == OnlyMac, g == Matched:
			return "Add " + what + " to " + repo
		case key == 'm':
			return "Update " + what + " in " + repo + wording.Fill(" from this {machine}")
		case g == OnlyRepo && supply == Installs:
			return "Install " + what
		case g == OnlyRepo && supply == AddsToMac:
			return "Add " + what + wording.Fill(" to this {machine}")
		}
		return "Update " + what + " from " + repo
	})
}

// ChangedLabel is the words of the group's answer Changed, for the items s
// splits, of which it updates inRepo in the state repo and onMac on this Mac,
// in width where it can be. Either is 0 when none of that side's changes can be
// kept without asking.
func ChangedLabel(repo string, inRepo, onMac int, s Split, width int) string {
	switch {
	case inRepo == 0:
		return Different.GroupLabel('r', repo, s, "", width)
	case onMac == 0:
		return Different.GroupLabel('m', repo, s, "", width)
	}
	return s.Label(width, func(string, int) string {
		return "Update each from the side that changed: " + strconv.Itoa(inRepo) + " in " + repo + ", " + strconv.Itoa(onMac) + wording.Fill(" on this {machine}")
	})
}

// RowAnswer is an answer in a group's list: its letter, its words in the
// hint, and those on a row.
type RowAnswer struct {
	Key         byte
	Hint, Label string
}

// RowAnswers returns the answers in a group's list, as GroupLabel has them.
func (g Group) RowAnswers(repo, supply string) []RowAnswer {
	var out []RowAnswer
	for _, key := range []byte(groupKeys[g].each) {
		var hint, label string
		switch {
		case g == Jobs:
			hint = "run"
		case key == 'r' && g == OnlyRepo && supply == Installs:
			hint = "install"
		case key == 'r':
			hint = wording.Fill("update this {machine}")
		case key == 'm' && g == OnlyRepo:
			hint, label = "remove", "remove from "+repo
		case key == 'm' && g == Different:
			hint = "update " + repo
		case key == 'm':
			hint, label = "add", "add to "+repo
		case key == 'l':
			hint = wording.Fill("this {machine} only")
		case key == 'u':
			hint = "uninstall"
		case key == 'i':
			hint = "ignore"
		}
		if label == "" {
			label = hint
		}
		out = append(out, RowAnswer{key, hint, label})
	}
	return append(out, RowAnswer{skip, "skip", "skip for now"})
}

// Name is an item as its group's list names it. What the heading already says
// of a package or tool this Mac lacks is left out.
func (g Group) Name(item component.Item) string {
	if g == OnlyRepo {
		name, _, _ := strings.Cut(item.Summary, " needs to be ")
		if item.Noun == component.Tool {
			name = strings.TrimSuffix(name, " not installed")
		}
		return name
	}
	return item.Summary
}
