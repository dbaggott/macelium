// Package reconcile is which outcomes resolve's screens offer for an item, of
// those Compare allows, and the words for each.
package reconcile

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/wording"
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
	// ForOtherOS marks a file or script as for the other OS alone, and leaves
	// this Mac's copy.
	ForOtherOS = component.Outcome{Repo: component.RepoMarked, Mac: component.MacAsIs}
	// TieLines makes lines for the other OS take effect there alone, and gives
	// this Mac the file as it then is if it lacks it. TieLinesOnly leaves this Mac's
	// version, which differs from both.
	TieLines     = component.Outcome{Repo: component.RepoTied, Mac: component.MacFollow}
	TieLinesOnly = component.Outcome{Repo: component.RepoTied, Mac: component.MacAsIs}
)

// The orders the choices are listed in: of an item with a value, of one with a
// question of its own, of any other, and of any other that nothing lists.
var (
	valueOrder    = []component.Outcome{Merge, Recorded, Follow, Local, Share, Remove, RemoveIgnored, Ignore}
	questionOrder = []component.Outcome{Recorded, Follow, Ignore, Remove, RemoveIgnored}
	otherOrder    = []component.Outcome{Merge, Recorded, Follow, Share, Remove, RemoveIgnored, Local, Ignore}
	// Following a state repo that lacks the item uninstalls it.
	unlistedOrder = []component.Outcome{Share, Local, Follow, Ignore}
)

// Offers returns the decisions an item's question offers, leaving it undecided
// last, which is all a blocked item has.
func Offers(item component.Item) []component.Decision {
	undecided := component.Decision{Item: item}
	switch {
	case item.Blocked:
		return []component.Decision{undecided}
	case item.Compared == nil:
		return withOneOS(item, []component.Decision{{Item: item, Run: true}}, undecided)
	}
	order := otherOrder
	if item.Question != "" {
		order = questionOrder
	} else if hasValue(item) {
		order = valueOrder
	} else if item.Compared.Treatment() == "" {
		order = unlistedOrder
	}
	var out []component.Decision
	for _, o := range order {
		if !item.Compared.Allows(o.Repo, o.Mac) || !shows(item, o) || isSelf(item) && !keepsShared(item.Compared, o) {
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
	return withOneOS(item, withVersions(item, out), undecided)
}

// withOneOS returns an item's choices with those about one OS, then undecided:
// to make lines take effect on the other OS alone first, to add a file for this one after adding
// it for any, and to keep what the state repo has for the other one last.
func withOneOS(item component.Item, choices []component.Decision, undecided component.Decision) []component.Decision {
	if item.Tie != nil {
		o := TieLinesOnly
		if lacks(item.Compared) {
			o = TieLines
		}
		choices = slices.Insert(choices, 0, component.Decision{Item: item, Outcome: o})
	}
	switch {
	case item.OnlyFor == "":
	case !IsNew(item):
		choices = append(choices, component.Decision{Item: item, Outcome: ForOtherOS})
	default:
		i := slices.IndexFunc(choices, func(d component.Decision) bool { return d.Outcome == Share && !d.WithSecrets })
		if i >= 0 {
			d := choices[i]
			d.OneOS = true
			choices = slices.Insert(choices, i+1, d)
		}
	}
	return append(choices, undecided)
}

// withVersions returns a tool's choices with what can be done about one of its
// several versions after the first, which installs all that are missing: to
// decide each missing one, or to remove the only one.
func withVersions(item component.Item, choices []component.Decision) []component.Decision {
	if item.Several == nil || len(item.Several.Items) == 0 || len(choices) == 0 {
		return choices
	}
	versions := item.Several.Items
	if len(versions) > 1 {
		return slices.Insert(choices, 1, component.Decision{Item: item, Each: true})
	}
	for _, d := range Offers(versions[0]) {
		if d.Drops() {
			return slices.Insert(choices, 1, d)
		}
	}
	return choices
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

// AdoptsFolder reports whether d adopts a linked folder (Item.LinkedFolder),
// putting a copy of what it leads to in its place.
func AdoptsFolder(d component.Decision) bool { return d.LinkedFolder && d.Outcome == Follow }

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
	case c == nil, item.FollowLabel != "", item.ShareLabel != "", item.Replace != "":
		return false
	case isPackage(item):
		return item.InsteadOf != nil || !lacks(c) && (c.Repo != nil || isLocal(c))
	}
	return item.Target == "" || item.InsteadOf != nil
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
		values = append(values, Value{wording.Fill("Saved for this {machine} only"), item.Declared, item.Source})
		for _, v := range item.Behind {
			values = append(values, Value{wording.Fill("Saved for this {machine} only"), v.Value, v.Source})
		}
	}
	if item.Compared.Repo != nil {
		value, source := shared(item)
		values = append(values, Value{"Saved in " + repo, value, source})
	}
	return values
}

// shared returns the state repo's value of an item, and its file.
func shared(item component.Item) (value, source string) {
	if item.InsteadOf != nil {
		return item.InsteadOf.Shared, item.InsteadOf.Source
	}
	if isLocal(item.Compared) {
		return item.Compared.Repo.Value, ""
	}
	return item.Declared, item.Source
}

// Key is the letter a choice is listed under: r and o for a saved value, the
// state repo's and this Mac's own, m and l to keep what this Mac has, in the
// state repo and on this Mac only, a to add a file with the lines that look
// like secrets, e to decide each of a tool's versions, u to uninstall, b to
// merge both sides' edits, i to ignore, f to have a file or script for one OS, v
// to have a file's lines take effect on one, wrapped or moved, and s to skip.
// What is missing is kept so by deleting its declaration, under m and l too.
func Key(d component.Decision) byte {
	switch {
	case d.Each:
		return 'e'
	case d.OneOS:
		return 'f'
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
	case ForOtherOS:
		return 'f'
	case TieLines, TieLinesOnly:
		return 'v'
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

// installs reports whether what this Mac lacks of an item is something to
// install.
func installs(item component.Item) bool {
	return item.Compared != nil && (isPackage(item) || item.Noun == component.Tool) && lacks(item.Compared)
}

// hasShared reports whether d gives this Mac the state repo's version of a tool
// that it has installed already.
func hasShared(d component.Decision) bool {
	return d.Outcome == Follow && d.InsteadOf != nil && d.InsteadOf.Installed
}

// deletes reports whether d deletes a file that the state repo deleted.
func deletes(d component.Decision) bool {
	return d.Outcome == Follow && d.Compared.Repo != nil && d.Compared.Repo.Deletes
}

// Label is a choice's words, with repo the state repo's name. A value that
// would make it longer than width is not named.
func Label(d component.Decision, repo string, width int) string {
	item, o := d.Item, d.Outcome
	remove := "Remove from "
	if item.Version != "" {
		remove = "Remove " + item.Declared + " from "
	}
	switch {
	case d.Each:
		return "Decide each"
	case d.Undecided() && item.SkipLabel != "":
		return item.SkipLabel
	case d.Undecided():
		return "Skip for now"
	case AdoptsFolder(d):
		return "Adopt it"
	case o == ForOtherOS:
		return "Keep for " + item.OnlyFor + " only"
	case o.Repo == component.RepoTied:
		those := "those lines"
		if item.Tie.Count == 1 {
			those = "that line"
		}
		if item.Tie.MovedTo == "" {
			return "Wrap " + those + " in a check for " + item.Tie.OS
		}
		return "Move " + those + " to " + item.Tie.MovedTo + ", for " + item.Tie.OS + " only"
	case item.FollowLabel != "":
		return item.FollowLabel
	case item.Kind == component.Pending:
		return "Run it"
	case d.Run:
		return wording.Fill("Update this {machine} from ") + repo
	case replaces(d):
		return item.Replace
	case item.Replace != "" && item.Question != "" && o.Mac == component.MacIgnore && o.Repo != component.RepoRemove:
		return wording.Fill("Keep your copy, and ignore on this {machine}")
	case o.Repo == component.RepoRemove:
		return remove + repo
	case dropsLocal(d):
		return remove + filepath.Base(item.Source)
	case o == Ignore && item.Several != nil && item.Several.Installed != "":
		return wording.Fill("Ignore on this {machine}, including ") + component.And(item.Several.Installed)
	case o == Ignore:
		return wording.Fill("Ignore on this {machine}")
	case o == Merge:
		return "Merge…"
	case uninstalls(d):
		return "Uninstall"
	case deletes(d):
		return wording.Fill("Remove from this {machine}")
	case o == Local:
		return localLabel(d)
	case o == Share && item.ShareLabel != "":
		return item.ShareLabel
	case o == Share:
		return shareLabel(d, repo, width)
	}
	return restoreLabel(d, repo, width)
}

func localLabel(d component.Decision) string {
	switch {
	case d.TakesOver():
		return wording.Fill("Let Homebrew manage it, on this {machine} only")
	case isFile(d.Item) && !hasValue(d.Item) && d.LocalFile != "":
		return wording.Fill("Move this {machine}'s added lines to ") + d.LocalFile
	}
	return wording.Fill("Keep on this {machine} only")
}

func shareLabel(d component.Decision, repo string, width int) string {
	lines := "those lines"
	if len(d.Secrets) == 1 {
		lines = "that line"
	}
	if d.WithSecrets {
		including := ", including " + lines
		without := d
		without.WithSecrets, without.Secrets = false, nil
		return shareLabel(without, repo, width-len(including)) + including
	}
	add := "Add to " + repo
	// A file the state repo no longer has, that it deletes.
	back := d.Compared.Repo != nil && d.Compared.Repo.Deletes
	if back {
		add = "Add back to " + repo
	}
	if d.OneOS {
		add += ", for " + d.OnlyFor + " only"
	}
	switch {
	case len(d.Secrets) > 0:
		return add + ", with " + lines + " moved to " + d.LocalFile + ", which is never committed"
	case d.TakesOver():
		return add + ", and let Homebrew manage it"
	case d.Compared.Repo == nil, back:
		return add
	}
	return naming(d.Item, d.Current, "Update "+repo+" to ", "", "Update "+repo+wording.Fill(" from this {machine}"), width)
}

// restoreLabel is the words for giving this Mac a saved version: the one saved
// for this Mac only, or the state repo's.
func restoreLabel(d component.Decision, repo string, width int) string {
	item, recorded := d.Item, d.Outcome == Recorded
	value, from, saved := d.Declared, wording.Fill(", saved for this {machine} only"), wording.Fill("for this {machine} only")
	if !recorded {
		value, _ = shared(item)
		from, saved = ", from "+repo, "in "+repo
	}
	replacing := ""
	if item.Noun == component.Tool {
		if item.Several != nil && (recorded || !isLocal(item.Compared)) {
			value = item.Several.Missing
		} else if !recorded && (item.Several != nil || len(item.Behind) > 0) {
			replaced := item.Declared
			for _, v := range item.Behind {
				replaced += ", " + v.Value
			}
			replacing = ", replacing " + component.And(replaced)
		}
		value = component.And(value)
	}
	switch {
	case hasShared(d):
		return naming(item, value, wording.Fill("Update this {machine} to "), from+replacing, wording.Fill("Update this {machine} from ")+repo+replacing, width)
	case installs(item) && isLocal(item.Compared) && item.Compared.Repo != nil:
		return naming(item, value, "Install ", from+replacing, "Install, as saved "+saved+replacing, width)
	case installs(item):
		return naming(item, value, "Install ", "", "Install", width)
	case isFile(item) && lacks(item.Compared):
		return wording.Fill("Add to this {machine}")
	case recorded:
		return naming(item, value, wording.Fill("Update this {machine} to "), from, wording.Fill("Update this {machine} to the value saved for this {machine} only"), width)
	}
	return naming(item, value, wording.Fill("Update this {machine} to "), from, wording.Fill("Update this {machine} from ")+repo, width)
}

// naming returns before, value and after as one label, or plain for an item
// whose choices don't name its value, as a package's don't, and for a value
// that is none, or has no room in width.
func naming(item component.Item, value, before, after, plain string, width int) string {
	label := before + value + after
	if isPackage(item) || !hasValue(item) || value == "" || value == component.NotSet || value == component.NotDeclared ||
		strings.Contains(value, "\n") || utf8.RuneCountInString(label) > width {
		return plain
	}
	return label
}

// The go-ahead summary's headings, {repo} standing for the state repo's name.
const (
	Installs       = "Install"
	Uninstalls     = "Uninstall"
	Adds           = "Add to {repo}"
	Removes        = "Remove from {repo}"
	RemovesLocal   = "Remove what's saved for this {machine} only"
	AddsToMac      = "Add to this {machine}"
	RemovesFromMac = "Remove from this {machine}"
	UpdatesMac     = "Update this {machine} from {repo}"
	AdoptsFolders  = "Adopt, as a real folder"
	UsesLocal      = "Update this {machine} to what's saved for this {machine} only"
	UpdatesRepo    = "Update {repo} from this {machine}"
	KeepsLocal     = "Keep on this {machine} only"
	Ignores        = "Ignore on this {machine}"
	Replaces       = "Replace with Homebrew's version"
	Merges         = "Merge"
	Runs           = "Run on this {machine}"
	Upgrades       = "Upgrade"
	HoldsBack      = "Hold back"
	LeavesForLater = "Skip for now"
	// These start headings that end with an OS (forOS), wrapsFor without "only".
	addsFor  = Adds + ", for "
	keepsFor = "Keep for "
	movesFor = "Move lines in {repo} to a file for "
	wrapsFor = "Wrap lines in {repo} in a check for "
)

// forOS is a heading about one OS.
func forOS(heading, os string) string { return heading + os + " only" }

// HeadingOrder is the order of the headings.
var HeadingOrder = []string{
	Installs, Uninstalls, Adds, forOS(addsFor, "macOS"), forOS(addsFor, "Linux"), forOS(keepsFor, "macOS"), forOS(keepsFor, "Linux"),
	wrapsFor + "macOS", wrapsFor + "Linux", forOS(movesFor, "macOS"), forOS(movesFor, "Linux"), Removes, RemovesLocal, AddsToMac, RemovesFromMac, UpdatesMac, AdoptsFolders, UsesLocal, UpdatesRepo,
	KeepsLocal, Ignores, Replaces, Merges, Runs, Upgrades, HoldsBack, LeavesForLater,
}

// Supply returns how this Mac gets what it lacks of items: Installs or
// AddsToMac when all of them do, and else UpdatesMac.
func Supply(items []component.Item) string {
	all := func(is func(component.Item) bool) bool {
		return !slices.ContainsFunc(items, func(item component.Item) bool { return !is(item) })
	}
	switch {
	case all(installs):
		return Installs
	case all(isFile):
		return AddsToMac
	}
	return UpdatesMac
}

// Headings returns the headings the summary lists a decision under: what
// becomes of the state repo's declaration, and what this Mac does, when the
// first does not say.
func Headings(d component.Decision) []string {
	var out []string
	switch {
	case d.Undecided():
		return []string{LeavesForLater}
	case d.Silent, d.FollowLabel != "":
		return []string{Installs}
	case d.Outcome == ForOtherOS:
		return []string{forOS(keepsFor, d.OnlyFor)}
	case d.Kind == component.Pending:
		return []string{Runs}
	case AdoptsFolder(d):
		return []string{AdoptsFolders}
	case d.Run:
		return []string{UpdatesMac}
	}
	if dropsLocal(d) {
		out = append(out, RemovesLocal)
	}
	switch d.Outcome.Repo {
	case component.RepoTied:
		if d.Tie.MovedTo == "" {
			out = append(out, wrapsFor+d.Tie.OS)
		} else {
			out = append(out, forOS(movesFor, d.Tie.OS))
		}
	case component.RepoMacVersion:
		if d.OneOS {
			out = append(out, forOS(addsFor, d.OnlyFor))
		} else if d.Compared.Repo == nil {
			out = append(out, Adds)
		} else {
			out = append(out, UpdatesRepo)
		}
	case component.RepoRemove:
		out = append(out, Removes)
	case component.RepoMerged:
		out = append(out, Merges)
	}
	replacing := d.Replace != "" && (d.Restores() || d.TakesOver())
	switch {
	case d.Outcome.Mac == component.MacIgnore:
		out = append(out, Ignores)
	case d.Removes():
		out = append(out, Uninstalls)
	case d.Outcome.Mac == component.MacLocal:
		out = append(out, KeepsLocal)
	case replacing:
	case d.Drops():
	case deletes(d):
		out = append(out, RemovesFromMac)
	case d.Restores() && installs(d.Item) && !hasShared(d):
		out = append(out, Installs)
	case d.Restores() && isFile(d.Item) && lacks(d.Compared):
		out = append(out, AddsToMac)
	case d.Outcome == Recorded:
		out = append(out, UsesLocal)
	case d.Outcome == Follow:
		out = append(out, UpdatesMac)
	}
	if replacing {
		out = append(out, Replaces)
	}
	return slices.Compact(out)
}
