package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// apply decides first and executes after: it goes through the items a
// section at a time (sections.go), shows the decisions and asks once to go
// ahead, then writes this Mac's overlays, restores the items chosen Restore,
// and commits the adoptions for every Mac in one change set.

// entry is an item apply triages, with the component that found it.
type entry struct {
	c    component.Component
	item component.Item
}

// decision is what was chosen for an entry, and, when that adds it, at its
// Added's question, or "" when it has none.
type decision struct {
	entry
	choice      component.Resolution
	afterAdding component.Resolution
}

// added returns the item that d's becomes once it is listed, or nil when d
// does not add it, or nothing follows.
func (d decision) added() *component.Item {
	if d.item.Added == nil || d.choice != component.AdoptAll && d.choice != component.AdoptLocal {
		return nil
	}
	return addedItem(d.item, d.choice == component.AdoptLocal)
}

// addedItem returns the item that item, one with an Added, becomes once it is
// listed: in this Mac's overlay when local.
func addedItem(item component.Item, local bool) *component.Item {
	added := *item.Added
	added.Local = local
	return &added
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

// restorable reports whether a section's "update this Mac from the state
// repo" chooses e: its item is decided, not one to ask about alone, and
// not overridden, whose restore would keep its override's value rather
// than the repo's, and its component can make the restore.
func (e entry) restorable() bool {
	return e.item.Decided() && !e.item.Alone && e.item.Override == nil && slices.Contains(e.choices(), component.Restore)
}

// adoptable reports whether a section's "update the state repo from this
// Mac" chooses e: it can be adopted for all Macs, is not one to ask about alone,
// is not overridden, and its adoption removes no declaration from the state
// repo for every Mac, as a missing item's would, nor is to be made alone for
// another reason.
func (e entry) adoptable() bool {
	return e.item.Kind != component.Missing && !e.item.AdoptAlone && e.item.Override == nil && !e.item.Alone &&
		slices.Contains(e.choices(), component.AdoptAll)
}

// ignorable reports whether a section's "ignore on this Mac" chooses e: it
// is new, offers Ignore, and is not one to ask about alone.
func (e entry) ignorable() bool {
	return isNew(e.item) && !e.item.Alone && slices.Contains(e.choices(), component.Ignore)
}

// choiceOrder is the order the choices are listed in.
var choiceOrder = []component.Resolution{component.MergeBoth, component.Restore, component.RestoreShared, component.AdoptAll, component.AdoptLocal, component.Ignore, component.Skip}

// questionOrder is choiceOrder for an item with a question of its own, whose
// choices for this Mac come before the one for every Mac.
var questionOrder = []component.Resolution{component.Restore, component.AdoptLocal, component.AdoptAll, component.Skip}

// choiceKey is the key a choice is listed under, naming the version it
// keeps: r for the state repo's, whatever it is called, m for this Mac's,
// for every Mac, l for this Mac's, on this Mac only, o for the override's,
// b for both sides' edits, i to ignore, and s to skip. overridden says
// whether the item is one this Mac's overlay overrides, whose Restore keeps the
// override's value and whose RestoreShared the repo's.
func choiceKey(r component.Resolution, overridden bool) string {
	switch r {
	case component.Restore:
		if overridden {
			return "o"
		}
		return "r"
	case component.RestoreShared:
		return "r"
	case component.AdoptAll:
		return "m"
	case component.AdoptLocal:
		return "l"
	case component.MergeBoth:
		return "b"
	case component.Ignore:
		return "i"
	}
	return "s"
}

// choiceLabel says which way a choice goes, naming where it lands first,
// with repo the state repo's name.
func choiceLabel(r component.Resolution, repo string) string {
	switch r {
	case component.AdoptAll:
		return "Update " + repo + " from this Mac"
	case component.AdoptLocal:
		return "Keep this Mac's version on this Mac only"
	case component.Restore:
		return "Update this Mac from " + repo
	case component.RestoreShared:
		return "Update this Mac from " + repo + " (removes this Mac's override)"
	case component.MergeBoth:
		return "Merge both"
	}
	return "Skip for now"
}

// overlayName is the file this Mac's overlay adds a noun's items to.
func overlayName(n component.Noun) string {
	if n == component.Setting {
		return "macos.local.sh"
	}
	return "Brewfile.local"
}

// isNew reports whether an item is one this Mac has and nothing lists,
// whose adoption adds it.
func isNew(item component.Item) bool {
	return item.Kind == component.Unlisted && item.Noun != ""
}

// ignores reports whether making r for item ignores it on this Mac: Ignore,
// or the AdoptLocal of a missing item the state repo lists, or of one whose
// app this Mac keeps its own copy of.
func ignores(item component.Item, r component.Resolution) bool {
	return r == component.Ignore || r == component.AdoptLocal && removes(item) && (!item.Local || item.Replace != "")
}

// removes reports whether an item is a missing one whose adoption is worded
// as removing or ignoring it. One this Mac's overlay overrides keeps the
// override's words, unless it asks whether to replace an app.
func removes(item component.Item) bool {
	return item.Kind == component.Missing && item.Noun != "" && !overrideWords(item)
}

// overrideWords reports whether an item's choices are worded as those of one
// this Mac's overlay overrides.
func overrideWords(item component.Item) bool {
	return item.Override != nil && item.Replace == ""
}

// itemChoiceLabel is choiceLabel for an entry: in its component's words for
// a restore it names; saying whether it adds, ignores or removes an item
// with a noun; and, for an item this Mac's overlay overrides, saying which
// value it updates this Mac from and what it does to the override.
func itemChoiceLabel(e entry, r component.Resolution, repo string) string {
	item := e.item
	if !e.labels(r) && r == component.Restore {
		choice, _ := e.c.(component.RestoreNamer).RestoreName(item)
		return choice
	}
	if !e.labels(r) {
		return e.c.(component.SkipNamer).SkipName(item)
	}
	this := "this " + string(item.Noun)
	switch {
	case r == component.Restore && item.Replace != "":
		return item.Replace
	case r == component.AdoptLocal && item.Replace != "":
		return "Keep your copy, and ignore " + this + " on this Mac"
	case ignores(item, r):
		return "Ignore " + this + " on this Mac"
	case r == component.AdoptAll && isNew(item):
		return "Add " + this + " to " + repo
	case r == component.AdoptLocal && isNew(item):
		return "Add " + this + " to " + overlayName(item.Noun) + " (this Mac only)"
	case r == component.AdoptAll && removes(item):
		return "Remove " + this + " from " + repo
	case r == component.AdoptLocal && removes(item):
		return "Remove " + this + " from " + overlayName(item.Noun)
	case !overrideWords(item):
		return choiceLabel(r, repo)
	}
	switch r {
	case component.AdoptAll:
		return "Update " + repo + " from this Mac (removes this Mac's override)"
	case component.AdoptLocal:
		return "Keep this Mac's value on this Mac only (replaces its override)"
	case component.Restore:
		return "Update this Mac from its override"
	}
	return choiceLabel(r, repo)
}

// labels reports whether r's label for e is apply's own, rather than its
// component's words.
func (e entry) labels(r component.Resolution) bool {
	_, restore := e.c.(component.RestoreNamer)
	_, skip := e.c.(component.SkipNamer)
	return (!restore || r != component.Restore) && (!skip || r != component.Skip)
}

// choices returns the choices an entry offers that its component can make:
// only Skip for a blocked item.
func (e entry) choices() []component.Resolution {
	if e.item.Blocked {
		return []component.Resolution{component.Skip}
	}
	order := choiceOrder
	if e.item.Question != "" {
		order = questionOrder
	}
	var out []component.Resolution
	for _, r := range order {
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
		case component.MergeBoth:
			_, adopts := e.c.(component.Adopter)
			if _, ok := e.c.(component.Merger); !ok || !adopts {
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

// sourceSuffix names where a value came from, after it, or nothing when
// that is unknown, as for an app's local value.
func sourceSuffix(source string) string {
	if source == "" {
		return ""
	}
	return " (" + source + ")"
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
// item is adopted for this Mac only, whose edit would be for every Mac.
func noEdit(r decided) bool {
	return r.Path == "" || !filepath.IsAbs(r.Path) && r.choice == component.AdoptLocal
}

// refusalLine returns a refusal on one line: its item, then why.
func refusalLine(r component.Refusal) string {
	return strings.TrimSuffix(r.Item.Summary, ".") + " — " + r.Why
}

// recordRefusals records refusals under heading, each as its item's choice,
// component and key, then why.
func (s *Session) recordRefusals(heading string, refused []decided) {
	lines := []string{heading}
	for _, r := range refused {
		lines = append(lines, string(r.choice)+": "+itemRef(r.Item)+" — "+r.Why)
	}
	s.record(lines...)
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

// forAllMacs returns the items c was chosen to adopt for every Mac: those
// chosen AdoptAll, then those chosen MergeBoth, whose merge it adopts.
func forAllMacs(decisions []decision, c component.Component) []component.Item {
	return append(chosen(decisions, c, component.AdoptAll), chosen(decisions, c, component.MergeBoth)...)
}

// prepareRestores readies every component for what runs next, upgrade
// being whether brew bundle may upgrade.
func (s *Session) prepareRestores(upgrade bool) {
	for _, c := range s.components {
		if p, ok := c.(component.Preparer); ok {
			p.PrepareRestore(upgrade)
		}
	}
}
