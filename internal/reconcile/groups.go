package reconcile

import (
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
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
}

const skip = 's'

// Changed is the letter of the group's answer that keeps, of each file only
// one side changed since the last sync, that side's version.
const Changed = 'k'

// GroupOf returns an item's group. One that has drifted from what is saved for
// this Mac only is asked about alone, since neither side's answer is the one
// saved, and so is one with nothing to choose, or with lines that look like
// secrets.
func GroupOf(item component.Item) Group {
	c := item.Compared
	switch {
	case item.Kind == component.Pending:
		return Jobs
	case item.Pattern != "" && c != nil && c.Repo == nil:
		return Matched
	case c == nil, item.Alone, item.Several != nil, item.Question != "", isLocal(c), len(Offers(item)) == 1, len(item.Secrets) > 0:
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
// out an item whose saving removes something there, and keeping on this Mac
// only leaves out a file, where that can mean moving lines out of it. A file
// edited on this Mac is left out unless only this Mac is known to have changed
// it, since either side's version could lose the other's edits.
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
	return d, ok && (key != 'm' || !item.AdoptAlone) && (key != 'l' || !isFile(item))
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

// Mergeable counts the items that offer to merge both sides' edits.
func Mergeable(items []component.Item) int {
	n := 0
	for _, item := range items {
		if slices.ContainsFunc(Offers(item), func(d component.Decision) bool { return d.Outcome == Merge }) {
			n++
		}
	}
	return n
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
		return "On this Mac, not in " + repo
	case ByHand:
		return "Apps you installed yourself"
	case OnlyRepo:
		return "In " + repo + ", not on this Mac"
	case Jobs:
		return "To run on this Mac"
	}
	return "Different on this Mac"
}

// GroupLabel is the words of the group's answer under key, for n of its total
// items, which are two or more. supply is how this Mac gets them (Supply).
func (g Group) GroupLabel(key byte, repo string, n, total int, supply string) string {
	what, them := "all "+strconv.Itoa(n), "them"
	switch {
	case n < total:
		what = strconv.Itoa(n)
	case n == 2:
		what = "both"
	}
	if n == 1 {
		them = "it"
	}
	var label string
	switch {
	case key == 'i':
		label = "Ignore " + what + " on this Mac"
	case g == Jobs:
		label = "Run " + what
	case g == ByHand && key == 'l':
		label = "Let Homebrew manage " + what + ", on this Mac only"
	case key == 'l':
		label = "Keep " + what + " on this Mac only"
	case g == ByHand:
		label = "Add " + what + " to " + repo + ", and let Homebrew manage " + them
	case g == OnlyMac:
		label = "Add " + what + " to " + repo
	case key == 'm':
		label = "Update " + what + " in " + repo + " from this Mac"
	case g == OnlyRepo && supply == Installs:
		label = "Install " + what
	case g == OnlyRepo && supply == AddsToMac:
		label = "Add " + what + " to this Mac"
	default:
		label = "Update " + what + " on this Mac from " + repo
	}
	return label + TheRest(n, total)
}

// ChangedLabel is the words of the group's answer Changed, for total items of
// which it updates inRepo in the state repo and onMac on this Mac. Either is 0
// when none of that side's changes can be kept without asking.
func ChangedLabel(repo string, inRepo, onMac, total int) string {
	switch {
	case inRepo == 0:
		return Different.GroupLabel('r', repo, onMac, total, "")
	case onMac == 0:
		return Different.GroupLabel('m', repo, inRepo, total, "")
	}
	return "Update each from the side that changed: " + strconv.Itoa(inRepo) + " in " + repo + ", " +
		strconv.Itoa(onMac) + " on this Mac" + TheRest(inRepo+onMac, total)
}

// TheRest ends the words of an answer for n of total items with what happens
// to the others.
func TheRest(n, total int) string {
	if n == total {
		return ""
	}
	return ", then ask about the other " + strconv.Itoa(total-n)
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
			hint = "update this Mac"
		case key == 'm' && g == OnlyRepo:
			hint, label = "remove", "remove from "+repo
		case key == 'm' && g == Different:
			hint = "update " + repo
		case key == 'm':
			hint, label = "add", "add to "+repo
		case key == 'l':
			hint = "this Mac only"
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
