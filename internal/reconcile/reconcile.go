// Package reconcile is which outcomes apply's screens offer for an item, of
// those Compare allows, and the words for each.
package reconcile

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
)

// The outcomes the screens offer.
var (
	// Follow has this Mac follow the state repo as it is.
	Follow = component.Outcome{Repo: component.RepoAsIs, Mac: component.MacFollow}
	// Recorded goes back to the version saved for this Mac only.
	Recorded = component.Outcome{Repo: component.RepoAsIs, Mac: component.MacRecorded}
	// Share saves this Mac's version in the state repo.
	Share = component.Outcome{Repo: component.RepoMacVersion, Mac: component.MacFollow}
	// ShareIgnored does too, with this Mac keeping its own copy of an app.
	ShareIgnored = component.Outcome{Repo: component.RepoMacVersion, Mac: component.MacIgnore}
	// Local keeps this Mac's version on this Mac only.
	Local  = component.Outcome{Repo: component.RepoAsIs, Mac: component.MacLocal}
	Ignore = component.Outcome{Repo: component.RepoAsIs, Mac: component.MacIgnore}
	Remove = component.Outcome{Repo: component.RepoRemove, Mac: component.MacFollow}
	// RemoveIgnored removes an app from the state repo with a copy of it here.
	RemoveIgnored = component.Outcome{Repo: component.RepoRemove, Mac: component.MacIgnore}
	Merge         = component.Outcome{Repo: component.RepoMerged, Mac: component.MacFollow}
)

// The orders the choices are listed in: of an item with a value, of one with a
// question of its own, and of any other.
var (
	valueOrder    = []component.Outcome{Merge, Recorded, Follow, Local, Share, Remove, RemoveIgnored, Ignore}
	questionOrder = []component.Outcome{Recorded, Follow, Ignore, Remove, RemoveIgnored}
	otherOrder    = []component.Outcome{Merge, Recorded, Follow, Share, Remove, RemoveIgnored, Local, Ignore}
)

// Offers returns the decisions an item's question offers, leaving it undecided
// last, which is all a blocked item has.
func Offers(item component.Item) []component.Decision {
	undecided := component.Decision{Item: item}
	switch {
	case item.Blocked:
		return []component.Decision{undecided}
	case item.Compared == nil:
		return []component.Decision{{Item: item, Run: true}, undecided}
	}
	order := otherOrder
	if item.Question != "" {
		order = questionOrder
	} else if hasValue(item) {
		order = valueOrder
	}
	var out []component.Decision
	for _, o := range order {
		if !item.Compared.Allows(o.Repo, o.Mac) || !shows(item, o) {
			continue
		}
		secrets := o == Share && len(item.Secrets) > 0
		if !secrets || item.SecretsMove {
			out = append(out, component.Decision{Item: item, Outcome: o})
		}
		if secrets {
			out = append(out, component.Decision{Item: item, Outcome: o, WithSecrets: true})
		}
	}
	return append(out, undecided)
}

// lacks reports whether this Mac lacks an item that is declared, or has only
// its own copy of the app.
func lacks(c *component.Compared) bool {
	declared := c.Repo != nil || isLocal(c)
	return !c.OnMac() || declared && c.Mac.ByHand
}

func isLocal(c *component.Compared) bool { return c.Treatment() == component.AsLocal }

// shows reports whether a screen offers an outcome Compare allows.
func shows(item component.Item, o component.Outcome) bool {
	c := item.Compared
	switch o {
	case Follow:
		if !isLocal(c) {
			return true
		}
		// Replacing an app leaves both Brewfiles as they are.
		return c.Repo != nil && item.Replace == "" || c.Repo == nil && !c.OnMac()
	case Share:
		return !lacks(c)
	case Local:
		// With this Mac at the state repo's value, Follow keeps it too.
		return !lacks(c) && (c.Difference != component.Same || !c.Allows(Follow.Repo, Follow.Mac))
	case Remove, RemoveIgnored:
		return lacks(c) && (o == Remove || !c.Allows(Remove.Repo, Remove.Mac))
	case Ignore:
		if c.Repo == nil && isLocal(c) {
			// Deleting what is saved for this Mac only does, where it can be.
			return lacks(c) && (c.OnMac() || !c.Allows(Follow.Repo, Follow.Mac))
		}
		return lacks(c) || c.Repo == nil && c.Mac.ByHand || isFile(item)
	}
	return true
}

// OnceAdded returns the decisions of the question whether to replace this Mac's
// copy of an app, when d lists the app and Homebrew can't take the copy over,
// with the item that asks it.
func OnceAdded(d component.Decision) (item component.Item, choices []component.Decision, asks bool) {
	if !d.TakesOver() || d.AddedQuestion == "" {
		return item, nil, false
	}
	item = d.Item
	item.Question = d.AddedQuestion
	return item, ToReplace(d, item), true
}

// ToReplace returns the decisions of item, which asks whether to replace this
// Mac's copy of the app of d, decided before: to carry d out by replacing it,
// to ignore the app instead, and to leave it undecided.
func ToReplace(d component.Decision, item component.Item) []component.Decision {
	d.Item = item
	choices := []component.Decision{d}
	if d.Compared.Allows(d.Outcome.Repo, component.MacIgnore) {
		choices = append(choices, component.Decision{Item: item, Outcome: component.Outcome{Repo: d.Outcome.Repo, Mac: component.MacIgnore}})
	}
	return append(choices, component.Decision{Item: item})
}

// Update returns the decision that brings this Mac in line with what is
// declared, when the item offers one that removes nothing from this Mac and
// asks no questions of its own.
func Update(item component.Item) (component.Decision, bool) {
	for _, d := range Offers(item) {
		recorded := item.Compared != nil && isLocal(item.Compared)
		if d.Run || d.Outcome == Recorded || d.Outcome == Follow && !recorded {
			return d, !item.Destructive && !item.Prompts && (d.Run || !uninstalls(d))
		}
	}
	return component.Decision{}, false
}

func uninstalls(d component.Decision) bool { return d.Compared.Repo == nil && d.Removes() }

// dropsLocal reports whether d deletes the only declaration of an item this Mac
// lacks, which is saved for this Mac only. This Mac then ignores its own copy
// of the item's app.
func dropsLocal(d component.Decision) bool {
	if d.Compared == nil {
		return false
	}
	x := d.Compared.Exception()
	return x != nil && x.As == component.AsLocal && !x.Stuck && d.Compared.Repo == nil &&
		(d.Outcome == Follow && !d.Removes() || d.Outcome == Ignore)
}

// The bulk choices of a section each return the decision they make for an
// item, or false for one they leave to be asked about on its own.

// BulkUpdate updates this Mac from what is declared, unless that replaces
// something the operator made, or the item's saved version is not the state
// repo's.
func BulkUpdate(item component.Item) (component.Decision, bool) {
	d, ok := Update(item)
	return d, ok && !item.Alone && item.Override == nil
}

// BulkShare saves this Mac's version in the state repo. It never removes a
// declaration there.
func BulkShare(item component.Item) (component.Decision, bool) {
	d, ok := offered(item, Share)
	return d, ok && item.Kind != component.Missing && !item.AdoptAlone && item.Override == nil && !item.Alone
}

// BulkIgnore ignores what is new on this Mac.
func BulkIgnore(item component.Item) (component.Decision, bool) {
	d, ok := offered(item, Ignore)
	return d, ok && IsNew(item) && !item.Alone
}

func offered(item component.Item, o component.Outcome) (component.Decision, bool) {
	for _, d := range Offers(item) {
		if d.Outcome == o {
			return d, true
		}
	}
	return component.Decision{}, false
}

// IsNew reports whether an item is one this Mac has and nothing lists.
func IsNew(item component.Item) bool { return item.Kind == component.Unlisted }

// isFile reports whether an item is a file, rather than a script chezmoi runs.
func isFile(item component.Item) bool { return item.Target != "" && item.Compared != nil }

func isPackage(item component.Item) bool {
	switch item.Noun {
	case component.App, component.Package, component.Tap, component.Extension:
		return true
	}
	return false
}

// hasValue reports whether an item is something with a value, whose choices
// name it: not a file, a hook or a job, and of the packages only one whose
// options differ.
func hasValue(item component.Item) bool {
	c := item.Compared
	switch {
	case c == nil, item.FollowLabel != "", item.Replace != "":
		return false
	case isPackage(item):
		return item.Override != nil || !lacks(c) && (c.Repo != nil || isLocal(c))
	}
	return item.Target == "" || item.Override != nil
}

// Value is one of an item's values: where it is, and the file it is saved in.
type Value struct{ Where, Value, Source string }

// Values returns what an item's question shows of its values, with repo the
// state repo's name, or none for an item without any.
func Values(item component.Item, repo string) []Value {
	if !hasValue(item) || item.Current == "" {
		return nil
	}
	values := []Value{{"Current value", item.Current, ""}}
	if isLocal(item.Compared) {
		values = append(values, Value{"Saved for this Mac only", item.Declared, item.Source})
	}
	if item.Compared.Repo != nil {
		value, source := shared(item)
		values = append(values, Value{"Saved in " + repo, value, source})
	}
	return values
}

// shared returns the state repo's value of an item, and its file.
func shared(item component.Item) (value, source string) {
	if item.Override != nil {
		return item.Override.Shared, item.Override.Source
	}
	if isLocal(item.Compared) {
		return item.Compared.Repo.Value, ""
	}
	return item.Declared, item.Source
}

// Key is the letter a choice is listed under: r and o for a saved value, the
// state repo's and this Mac's own, m and l to keep what this Mac has, in the
// state repo and on this Mac only, a to add a file with the lines that look
// like secrets, u to uninstall, b for both sides' edits, i
// to ignore, and s to skip. What is missing is kept so by deleting its
// declaration, under m and l too.
func Key(d component.Decision) byte {
	switch {
	case replaces(d):
		return 'r'
	case d.WithSecrets:
		return 'a'
	}
	switch d.Outcome {
	case Follow:
		switch {
		case uninstalls(d):
			return 'u'
		case dropsLocal(d):
			return 'l'
		}
		return 'r'
	case Recorded:
		return 'o'
	case Share, Remove, RemoveIgnored:
		return 'm'
	case Local:
		return 'l'
	case Merge:
		return 'b'
	case Ignore, ShareIgnored:
		if dropsLocal(d) && d.Replace == "" {
			return 'l'
		}
		return 'i'
	}
	if d.Run {
		return 'r'
	}
	return 's'
}

// replaces reports whether d answers a question whether to replace an app by
// replacing it.
func replaces(d component.Decision) bool {
	return d.Question != "" && d.Replace != "" && !d.Undecided() && !dropsLocal(d) &&
		d.Outcome.Mac != component.MacIgnore && d.Outcome.Repo != component.RepoRemove
}

// Label is a choice's words, with repo the state repo's name. A value that
// would make it longer than width is not named.
func Label(d component.Decision, repo string, width int) string {
	item, o := d.Item, d.Outcome
	this := "this " + string(item.Noun)
	switch {
	case d.Undecided() && item.SkipLabel != "":
		return item.SkipLabel
	case d.Undecided():
		return "Skip for now"
	case item.FollowLabel != "":
		return item.FollowLabel
	case replaces(d):
		return item.Replace
	case item.Replace != "" && item.Question != "" && o.Mac == component.MacIgnore && o.Repo != component.RepoRemove:
		return "Keep your copy, and ignore " + this + " on this Mac"
	case o.Repo == component.RepoRemove:
		return "Remove " + this + " from " + repo
	case dropsLocal(d):
		return "Remove " + this + " from " + filepath.Base(item.Source)
	case o == Ignore:
		return "Ignore " + this + " on this Mac"
	case o == Merge:
		return "Merge both, and save the result in " + repo
	case hasValue(item):
		return valueLabel(d, repo, width)
	case isPackage(item):
		return packageLabel(d, this, repo)
	case isFile(item):
		return fileLabel(d, repo)
	}
	switch o {
	case Share:
		return "Update " + repo + " from this Mac"
	case Local:
		return "Keep this Mac's version on this Mac only"
	}
	return "Update this Mac from " + repo
}

func fileLabel(d component.Decision, repo string) string {
	lines := "those lines"
	if len(d.Secrets) == 1 {
		lines = "that line"
	}
	switch {
	case d.WithSecrets:
		return "Add the whole file, including " + lines
	case d.Outcome == Share && len(d.Secrets) > 0:
		return "Add this file, with " + lines + " moved to " + d.LocalFile + ", which is never committed"
	case d.Outcome == Share && IsNew(d.Item):
		return "Add this file to " + repo
	case d.Outcome == Share:
		return "Use this Mac's version, and save it in " + repo
	case d.Outcome == Local && d.LocalFile != "":
		return "Move this Mac's added lines to " + d.LocalFile
	case d.Outcome == Local:
		return "Keep this Mac's version on this Mac only"
	case d.Destructive:
		return "Use " + repo + "'s version (removes it)"
	}
	return "Use " + repo + "'s version"
}

func valueLabel(d component.Decision, repo string, width int) string {
	value, none, where := d.Current, "the current value", ", and save it in "+repo
	switch d.Outcome {
	case Local:
		where = ", and save it for this Mac only"
	case Recorded:
		value, none, where = d.Declared, "the value", ", saved for this Mac only"
	case Follow:
		value, _ = shared(d.Item)
		none, where = "the value", ", saved in "+repo
	}
	label := "Use " + value + where
	if value == "" || value == component.NotSet || value == component.NotDeclared || strings.Contains(value, "\n") || utf8.RuneCountInString(label) > width {
		return "Use " + none + where
	}
	return label
}

func packageLabel(d component.Decision, this, repo string) string {
	byHand := d.TakesOver()
	switch {
	case uninstalls(d):
		return "Uninstall " + this
	case d.Outcome == Share && byHand:
		return "Add " + this + " to " + repo + ", and let Homebrew manage it"
	case d.Outcome == Share:
		return "Add " + this + " to " + repo
	case d.Outcome == Local && byHand:
		return "Let Homebrew manage " + this + ", on this Mac only"
	case d.Outcome == Local:
		return "Keep " + this + " on this Mac only"
	case isLocal(d.Compared) && d.Compared.Repo != nil && d.Outcome == Recorded:
		return "Install " + this + ", as saved for this Mac only"
	case isLocal(d.Compared) && d.Compared.Repo != nil:
		return "Install " + this + ", as saved in " + repo
	}
	return "Install " + this
}

// The go-ahead summary's headings, {repo} standing for the state repo's name.
const (
	Installs       = "Install"
	Uninstalls     = "Uninstall"
	Adds           = "Add to {repo}"
	Removes        = "Remove from {repo}"
	RemovesLocal   = "Remove what's saved for this Mac only"
	UsesShared     = "Use what's saved in {repo}"
	UsesLocal      = "Use what's saved for this Mac only"
	SavesShared    = "Save in {repo}"
	SavesLocal     = "Save for this Mac only"
	KeepsLocal     = "Keep on this Mac only"
	Ignores        = "Ignore on this Mac"
	Replaces       = "Replace with Homebrew's version"
	MergesBoth     = "Merge both"
	Upgrades       = "Upgrade"
	HoldsBack      = "Hold back"
	LeavesForLater = "Skip for now"
)

// HeadingOrder is the order of the headings.
var HeadingOrder = []string{
	Installs, Uninstalls, Adds, Removes, RemovesLocal, UsesShared, UsesLocal, SavesShared, SavesLocal,
	KeepsLocal, Ignores, Replaces, MergesBoth, Upgrades, HoldsBack, LeavesForLater,
}

// Headings returns the headings the summary lists a decision under: what
// becomes of the state repo's declaration, and what this Mac does, when the
// first does not say.
func Headings(d component.Decision) []string {
	var out []string
	valued := !isPackage(d.Item) || hasValue(d.Item)
	newFile := isFile(d.Item) && IsNew(d.Item)
	switch {
	case d.Undecided():
		return []string{LeavesForLater}
	case d.Silent, d.FollowLabel != "":
		return []string{Installs}
	case d.Run:
		return []string{UsesShared}
	}
	if dropsLocal(d) {
		out = append(out, RemovesLocal)
	}
	switch d.Outcome.Repo {
	case component.RepoMacVersion:
		if valued && !newFile {
			out = append(out, SavesShared)
		} else {
			out = append(out, Adds)
		}
	case component.RepoRemove:
		out = append(out, Removes)
	case component.RepoMerged:
		out = append(out, MergesBoth)
	}
	replacing := d.Replace != "" && (d.Restores() || d.TakesOver())
	switch {
	case d.Outcome.Mac == component.MacIgnore:
		out = append(out, Ignores)
	case d.Removes():
		out = append(out, Uninstalls)
	case d.Outcome.Mac == component.MacLocal && valued:
		out = append(out, SavesLocal)
	case d.Outcome.Mac == component.MacLocal:
		out = append(out, KeepsLocal)
	case replacing:
	case d.Drops():
	case d.Restores() && !valued:
		out = append(out, Installs)
	case d.Outcome == Recorded:
		out = append(out, UsesLocal)
	case d.Outcome == Follow:
		out = append(out, UsesShared)
	}
	if replacing {
		out = append(out, Replaces)
	}
	return slices.Compact(out)
}
