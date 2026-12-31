// Package brew is the component for what Homebrew installs from the state
// repo's Brewfile and this Mac's Brewfile.local.
package brew

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/wording"
)

const name = "brew"

// SelfFormula is how brew bundle check names macelium in a state repo's
// Brewfile.
const SelfFormula = "dbaggott/tap/macelium"

// SelfLine is macelium's line in a new state repo's Brewfile, with what its
// drift check's service needs.
const SelfLine = `brew "` + SelfFormula + `", trusted: true, restart_service: :always`

var (
	unmetEntry  = regexp.MustCompile(`(?m)^→ .* needs to be `)
	bundleEntry = regexp.MustCompile(`^(?:→ )?(.*) needs to be (.*?)\.?$`)
	// A line starting an entry whose name is a Ruby string. One whose
	// argument starts with no quote, such as a block's variable, is not.
	quotedEntryStart = regexp.MustCompile(`^\s*(brew|cask|tap|mas|vscode)\s+["']`)
)

// CheckEntries re-parses the simple entries of the Brewfile at path, the
// lines that start brew, cask, tap, mas or vscode and a quote, failing on
// the first whose name is not a whole quoted string, naming its line.
func CheckEntries(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for i, line := range strings.Split(string(data), "\n") {
		if !quotedEntryStart.MatchString(line) {
			continue
		}
		if m := entryLine.FindStringSubmatch(line); m == nil || m[2]+m[3] == "" {
			return fmt.Errorf("%s:%d: not a simple Brewfile entry: %s", path, i+1, line)
		}
	}
	return nil
}

// LocalBrewfile returns this Mac's own Brewfile, which macelium reads after
// the state repo's.
func LocalBrewfile(home string) string {
	return filepath.Join(paths.MaceliumConfig(home), "Brewfile.local")
}

type Component struct {
	unlisted, missing, outdated component.Check
	// Whether the last Check ran the outdated check, which only the full
	// diff does.
	full bool
	// Why brew update failed, when it did, and whether macelium is held
	// back from this run's upgrades.
	updateFailed string
	heldBack     bool
	// Why the last Check could not list the VS Code extensions, when it
	// could not.
	extensionsFailed string
	// The editor the last Check listed the extensions of, which a restore
	// may put another ahead of.
	editor string
	// edits are the option edits that keep what this Mac has, by the key
	// of the item they adopt.
	edits map[string]optionEdit
	// takeOvers are the casks whose apps this Mac has that TakeOver handles,
	// missing ones and those of the apps found installed by hand, by the key
	// of their item. keptOut are the entries every brew bundle leaves out,
	// those casks among them.
	takeOvers map[string]takeOver
	keptOut   map[string]keptOut
	// appGone are the casks Homebrew counts as installed whose apps are gone
	// (trashed), by the key of their item.
	appGone map[string]trashedCask
	// changesApps are the paths of the apps installed by hand that Homebrew takes
	// over for a cask, by the key of its item.
	changesApps map[string][]string
	// heldLate says why each entry that ProtectIgnored added to keptOut was
	// not installed, by the key of its item.
	heldLate map[string]string
	// storeIDs are the App Store IDs of the App Store apps found, and
	// entryApps the app this Mac has of each missing App Store entry, by the
	// key of their item.
	storeIDs  map[string]string
	entryApps map[string]macApp
	// cs is the last Check's census, onMac what it found Homebrew had
	// installed, or nil when it could not tell, recorded the entries this Mac
	// ignored then, and covered those the apps it ignored cover, and those a
	// Brewfile lists under another name than the record's. appRecords are the
	// keys of the ignored apps that an unlisted cask provides, by the key of
	// its item.
	cs                *census
	onMac             *onMac
	recorded, covered []entryRef
	// spellings are the names the Brewfiles list each entry by, by its ID.
	spellings  map[string][]entryRef
	appRecords map[string][]string
	// reported are the entries the last Check's brew bundle check
	// --no-upgrade reported, including those no item stands for.
	reported map[string]bool
	// described is what brew info said of each cask describe looked up, by
	// the name a Brewfile gives it, the zero cask when it could not say.
	described map[string]cask
}

var (
	_ component.Restorer      = (*Component)(nil)
	_ component.Preparer      = (*Component)(nil)
	_ component.SelfUpgrader  = (*Component)(nil)
	_ component.UpgradeHolder = (*Component)(nil)
)

func New() component.Component { return &Component{} }

func (*Component) Name() string           { return name }
func (*Component) Stage() component.Stage { return component.Machine }

func (c *Component) Checks() []*component.Check {
	checks := []*component.Check{&c.unlisted, &c.missing}
	if c.full {
		checks = append(checks, &c.outdated)
	}
	return checks
}

// Warnings warns that the outdated check read the metadata the last
// update left, when brew update failed, and that the VS Code extensions were
// not checked, when brew could not list them.
func (c *Component) Warnings() []string {
	var warnings []string
	if c.updateFailed != "" && c.full {
		warnings = append(warnings, "brew update failed, so the Homebrew sections are as of its last update: "+c.updateFailed)
	}
	if c.extensionsFailed != "" {
		warnings = append(warnings, "could not check for VS Code extensions no Brewfile lists: "+c.extensionsFailed)
	}
	return warnings
}

// bundle runs brew bundle with the Brewfiles on stdin.
func bundle(brewfiles string, args ...string) (string, int) {
	return run.Capture(strings.NewReader(brewfiles), "brew", append([]string{"bundle"}, args...)...)
}

// Check runs the unlisted and missing checks, and with full the outdated
// check after.
func (c *Component) Check(env *component.Env, full bool) {
	c.unlisted = component.Check{Name: "brew"}
	c.missing = component.Check{Name: "missing"}
	c.outdated = component.Check{Name: "outdated", Advisory: true}
	c.full = full
	c.edits = map[string]optionEdit{}
	c.takeOvers, c.keptOut = map[string]takeOver{}, map[string]keptOut{}
	c.appGone = map[string]trashedCask{}
	c.heldLate, c.changesApps = map[string]string{}, map[string][]string{}
	c.storeIDs, c.entryApps = map[string]string{}, map[string]macApp{}
	c.extensionsFailed = ""
	c.cs, c.onMac, c.covered, c.appRecords = nil, nil, nil, map[string][]string{}
	c.reported, c.described = nil, map[string]cask{}
	recorded, err := ignored.Read(env.Home)
	c.recorded = entriesOf(recorded)
	if err != nil {
		for _, check := range c.Checks() {
			check.Fail(err.Error())
		}
		return
	}
	if env.Repo == "" {
		for _, check := range c.Checks() {
			check.Fail(env.RepoDetail)
		}
		return
	}
	if !paths.Exists(env.Brewfile) {
		for _, check := range c.Checks() {
			check.Result = component.Skipped
		}
		return
	}
	fail := func(err error) {
		for _, check := range c.Checks() {
			check.Fail(err.Error())
		}
	}
	l, err := readListing(env)
	var listed string
	if err == nil {
		listed, err = listedText(env)
	}
	inv := &inventory{ignored: c.recorded, mac: map[string]*component.Entry{}, repo: map[string]*component.Entry{}, unlisted: map[string]bool{}}
	var d declarations
	if err == nil {
		d, err = readDeclarations(env, l)
	}
	if err == nil {
		inv.shared, inv.local, err = listBoth(d.shared.String(), d.local.String())
	}
	if err != nil {
		fail(err)
		return
	}
	found, installedErr := findInstalled()
	if installedErr == nil {
		inv.onMac = found
	}
	c.onMac = inv.onMac
	c.cs = takeCensus(env, listed)
	inv.storeID = c.cs.masID
	// For a listed cask's old name, and the formulae that casks need.
	if c.cs.installed == nil && c.cs.ownersUnknown == "" && slices.ContainsFunc(inv.dumped(), func(b dumpBlock) bool { return b.entry.word == "cask" }) {
		c.cs.installed, _ = caskInfo("--installed")
	}
	inv.installed = c.cs.installed
	inv.lookUp(c.cs)
	c.spellings = map[string][]entryRef{}
	for _, e := range slices.Concat(inv.shared, inv.local) {
		c.spellings[inv.id(e)] = append(c.spellings[inv.id(e)], e)
	}
	c.covered = append(c.cs.coveredEntries(), inv.otherNames()...)
	if err := l.leaveApps(c.covered); err != nil {
		fail(err)
		return
	}
	brewfiles := l.String()
	missing, why := c.findMissing(env, d, brewfiles, c.trashed(inv))
	c.cs.addMissing(missing)
	if why == "" {
		why = c.missingIgnored(missing)
	}
	inv.leavable = leavable(d)
	inv.addListed(d)
	if installedErr == nil {
		c.addUnlisted(env, inv, c.cs, listedEntries(withoutComments(listed)))
	}
	if why == "" {
		why = c.addMissing(env, inv, d, brewfiles, missing)
	}
	inv.addIgnored(d, c.cs)
	unlisted, rest := inv.compare()
	c.unlisted.Keep(unlisted, nil, inv.shown)
	c.missing.Keep(rest, nil, inv.shown)
	if installedErr != nil {
		c.unlisted.Fail(installedErr.Error())
	}
	if why != "" {
		c.missing.Fail(why)
	}
	if full {
		c.checkOutdated(env, brewfiles)
	}
}

// missingIgnored returns why a check of missing can't go on when this Mac
// ignores one, or its app. Only one that Ruby lists, as a loop does, is among
// them: every other was left out of what brew bundle check read.
func (c *Component) missingIgnored(missing []component.Item) string {
	for _, e := range slices.Concat(c.recorded, c.covered, c.cs.coveredEntries()) {
		for _, item := range missing {
			if word, name, ok := itemEntry(item); ok && e.skippedAs(entryRef{word, name}) {
				return cannotLeaveOut(e, filepath.Base(item.Source)).Error()
			}
		}
	}
	return ""
}

// UpdateReleases runs brew update, returning the last line of a failed
// one's output: a newer release then goes unseen, and the outdated check
// reads the metadata the last update left.
func (c *Component) UpdateReleases() string {
	out, status := run.Capture(nil, "brew", "update", "--quiet")
	c.updateFailed = ""
	if status != 0 {
		lines := strings.Split(out, "\n")
		c.updateFailed = lines[len(lines)-1]
		if c.updateFailed == "" {
			c.updateFailed = fmt.Sprintf("it exited %d", status)
		}
	}
	return c.updateFailed
}

// entry is a Brewfile entry: its kind, as brew bundle names it, and its
// name.
type entry struct{ kind, name string }

func (e entry) String() string { return e.kind + " " + e.name }

// key returns the entry's item key: its kind lower-cased, its words joined
// by hyphens, and its name.
func (e entry) key() string {
	return "brew:" + strings.ReplaceAll(strings.ToLower(e.kind), " ", "-") + ":" + e.name
}

// checkLabels are the kinds brew bundle check names in more than one word.
// Any other kind is one word.
var checkLabels = []string{"VSCode Extension", "WinGet Package", "Cargo Package", "Krew Plugin", "Go Package", "npm Package", "uv Tool"}

// checkEntry splits an entry as brew bundle check names it, "<kind> <name>".
func checkEntry(s string) entry {
	for _, label := range checkLabels {
		if name, ok := strings.CutPrefix(s, label+" "); ok {
			return entry{label, name}
		}
	}
	kind, name, _ := strings.Cut(s, " ")
	return entry{kind, name}
}

// addUnlisted adds what Homebrew has that no Brewfile lists and this Mac does
// not ignore, then the apps installed by hand that Homebrew has a cask for, the
// App Store apps and the VS Code extensions (handApps, storeApps, extensions).
// named are the entries the Brewfiles' lines start.
func (c *Component) addUnlisted(env *component.Env, inv *inventory, cs *census, named []entryRef) {
	add := func(e entry, m component.Entry) {
		item := newItem(env, e, e.String())
		word, name, _ := itemEntry(item)
		ref := entryRef{word, name}
		m.ID, m.Ignore, m.Options = inv.id(ref), ignored.Entry(word, name), optionsOf(inv.onMac.line(ref))
		if word == "cask" {
			item.AdoptAlone = slices.ContainsFunc(cs.apps, func(a macApp) bool { return a.cask == skipName(name) && cs.names(a) })
			c.appRecords[item.Key] = cs.recordsOf(name)
		}
		inv.addUnlisted(m, item)
	}
	for _, b := range inv.onMac.dumped {
		if b.entry.word == "cask" && !inv.lists(b.entry) {
			add(entry{"cask", b.entry.name}, component.Entry{})
		}
	}
	for _, f := range inv.onMac.formulae {
		if !inv.lists(entryRef{"brew", f.FullName}) {
			add(entry{"formula", f.FullName}, component.Entry{Dependency: !inv.onMac.onRequest(f), NeededBy: inv.onMac.neededBy(f, cs.installed)})
		}
	}
	for _, b := range inv.onMac.dumped {
		if b.entry.word == "tap" && !inv.lists(b.entry) && !inv.tapInUse(b.entry.name, named) {
			add(entry{"tap", b.entry.name}, component.Entry{})
		}
	}
	c.handApps(env, inv, cs)
	c.storeApps(env, inv, cs)
	c.editor = run.LookBrewPath(editors...)
	c.extensionsFailed = extensions(env, inv)
}

// sources tells which Brewfile lists a package: the local one when it
// names the package in quotes, as each of its entries does, else the state
// repo's.
type sources struct{ shared, local, localText string }

// ofItem is of for the entry an item names: the Brewfile with a line
// starting that entry, the local one first, else as of says.
func (s sources) ofItem(item component.Item, sharedText, name string) (string, bool) {
	if word, name, ok := leaveEntry(item); ok {
		e := entryRef{word, name}
		switch {
		case mentions(s.localText, e):
			return s.local, true
		case mentions(sharedText, e):
			return s.shared, false
		}
	}
	return s.of(name)
}

func newSources(env *component.Env) sources {
	local := LocalBrewfile(env.Home)
	data, _ := os.ReadFile(local)
	return sources{env.Brewfile, local, string(data)}
}

// of returns the Brewfile that lists pkg, and whether it is this Mac's own.
func (s sources) of(pkg string) (string, bool) {
	if strings.Contains(s.localText, `"`+pkg+`"`) {
		return s.local, true
	}
	return s.shared, false
}

// declarations is what the two Brewfiles declare, for the items of the
// missing check: the state repo's Brewfile as it is, this Mac's own, and
// the lines of the state repo's that this Mac's own replaces.
type declarations struct {
	shared, local *brewfile
	replaced      map[entryRef]string
}

// sharedValue returns what the state repo declares of an entry this Mac's
// own Brewfile replaces, or nil when it replaces none.
func (d declarations) sharedValue(env *component.Env, e entryRef) *component.SharedValue {
	line, ok := d.replaced[e]
	if !ok {
		return nil
	}
	return &component.SharedValue{Shared: strings.TrimSpace(line), Source: env.Brewfile}
}

// keepAll reports whether keeping this Mac's state for every Mac is a
// choice for an entry this Mac's own Brewfile replaces, which rewrites the
// state repo's line with edit and then deletes the local one: the rewrite
// changes the state repo's line, and the local line differs from it in
// nothing edit sets, so deleting it loses nothing. A state repo's line that
// is not a simple, top-level one may change: adopting it then offers the
// editor.
func (d declarations) keepAll(e entryRef, edit optionEdit) bool {
	shared := d.shared.line(e.word, e.name)
	if shared == "" {
		return true
	}
	sharedEdited, why := editOptions(shared, edit)
	if why != "" || sharedEdited == shared {
		return false
	}
	localEdited, why := editOptions(d.local.line(e.word, e.name), edit)
	return why == "" && sameOptions(localEdited, sharedEdited)
}

// readDeclarations returns what the two Brewfiles declare.
func readDeclarations(env *component.Env, l *listing) (declarations, error) {
	shared, err := component.ReadText(env.Brewfile)
	if err != nil {
		return declarations{}, err
	}
	local, err := component.ReadText(LocalBrewfile(env.Home))
	return declarations{parseBrewfile(shared), parseBrewfile(local), l.replaced}, err
}

// findMissing returns what either Brewfile lists that the machine lacks, or
// why it could not tell. trashed are the casks whose apps are gone, which are
// reported as brew bundle check reports a missing one.
// brew bundle check exits 1 both for an entry the machine does not meet
// and for a Brewfile it cannot read, so the output tells them apart:
// --verbose prints a line per unmet entry, whatever it lacks (not
// installed, not tapped, not linked, a service not started). Without
// --no-upgrade an installed package with a newer release counts as unmet.
// check has no filter by entry type, so it covers every kind of entry a
// Brewfile holds.
//
// An entry whose formula is not installed is one item, the formula's: brew
// bundle check also reports its service as not started, which installing the
// formula starts, and which can't run without it.
func (c *Component) findMissing(env *component.Env, d declarations, brewfiles string, trashed []trashedCask) (items []component.Item, why string) {
	out, status := bundle(brewfiles, "check", "--no-upgrade", "--verbose", "--file=-")
	switch {
	case status == 0 && len(trashed) == 0:
	case status == 0, status == 1 && unmetEntry.MatchString(out):
		lines := strings.Split(out, "\n")
		for _, t := range trashed {
			e := entry{"Cask", t.name}
			lines = append(lines, "→ "+e.String()+" needs to be installed.")
			c.appGone[e.key()] = t
		}
		c.reported = bundleEntries(lines)
		src := newSources(env)
		absent := map[string]bool{}
		for _, line := range lines {
			rest, ok := strings.CutPrefix(line, "→ ")
			if !ok {
				continue
			}
			item := component.Item{
				Component: name, Kind: component.Missing, Key: "brew:" + rest,
				Current: "not as listed", Declared: "listed", Source: env.Brewfile, Summary: rest, Noun: component.Package,
			}
			if m := bundleEntry.FindStringSubmatch(rest); m != nil {
				e := checkEntry(m[1])
				item.Key = e.key()
				if noun := entryNoun(item); noun != "" {
					item.Noun = noun
				}
				item.Current = "not " + m[2]
				item.Source, item.Local = src.ofItem(item, d.shared.String(), e.name)
				// What is declared of something this Mac has is how it needs to be.
				if !needsInstall(m[2]) {
					item.Declared = m[2]
				} else if e.kind == "Formula" {
					absent[e.name] = true
				}
				setSharedValue(env, d, &item)
			}
			items = append(items, item)
		}
		items = slices.DeleteFunc(items, func(item component.Item) bool {
			service, ok := strings.CutPrefix(item.Key, "brew:service:")
			return ok && absent[service]
		})
	default:
		return nil, run.Failure("brew bundle check --no-upgrade", out, status)
	}
	return items, ""
}

// needsInstall reports whether needs, what brew bundle check says an entry
// needs to be, is for something this Mac lacks.
func needsInstall(needs string) bool {
	return strings.HasPrefix(needs, "installed") || needs == "tapped"
}

// addMissing adds missing, which findMissing returned, settled by what this
// Mac has of their apps (settleMissing), or returns why it could not tell the
// rest. brew bundle check never compares a pin, so the entries with pin: true
// that brew has installed but not pinned are found apart.
//
// A link or a service this Mac lacks can be kept by rewriting the option of an
// entry that Brewfile.local replaces, for every Mac when keepAll says so.
func (c *Component) addMissing(env *component.Env, inv *inventory, d declarations, brewfiles string, missing []component.Item) (why string) {
	pins, why := c.unpinned(env, d, brewfiles, missing)
	if why != "" {
		return why
	}
	for _, item := range missing {
		needs := strings.TrimPrefix(item.Current, "not ")
		absent := needsInstall(needs)
		keep, share := false, false
		if edit, current, ok := keepEdit(item, needs); ok && item.InsteadOf != nil {
			word, name, _ := leaveEntry(item)
			c.edits[item.Key], item.Current = edit, current
			keep, share = true, d.keepAll(entryRef{word, name}, edit)
		}
		copies := c.settleMissing(d, inv, c.cs, &item)
		m := inv.unmet(item, absent, keep, share)
		if absent {
			if item.SwitchFrom == "" {
				m.CannotFollow = copies.cannot
			}
			// This Mac has the app, though not from its cask.
			m.ByHand, m.Absent, m.Stays = copies.byHand, !copies.byHand, true
			_, m.Recorded = c.appGone[item.Key]
			// What removing the entry leaves to ignore is the copy.
			if copies.record.Key != "" {
				m.Copy, m.Ignore = true, copies.record
			}
		}
	}
	for _, item := range pins {
		word, name, _ := leaveEntry(item)
		share := !item.Local || item.InsteadOf != nil && d.keepAll(entryRef{word, name}, unpinEdit)
		inv.unmet(item, false, true, share)
	}
	return ""
}

// setSharedValue gives item the three values of an entry in both, when this Mac's
// own Brewfile replaces the state repo's entry for it.
func setSharedValue(env *component.Env, d declarations, item *component.Item) {
	word, name, ok := leaveEntry(*item)
	if !ok {
		return
	}
	shared := d.sharedValue(env, entryRef{word, name})
	if shared == nil {
		return
	}
	item.InsteadOf = shared
	item.Source, item.Local = LocalBrewfile(env.Home), true
	item.Declared = strings.TrimSpace(d.local.line(word, name))
	if item.Declared == "" {
		item.Declared = "listed"
	}
}

// keepEdit returns the option edit that makes an entry say what this Mac
// has, and what that is, for what brew bundle check says it needs to be: a
// formula linked, unlinked, or its service started.
func keepEdit(item component.Item, needs string) (optionEdit, string, bool) {
	kind, _, _ := strings.Cut(strings.TrimPrefix(item.Key, "brew:"), ":")
	switch {
	case kind == "formula" && needs == "linked":
		return optionEdit{set: [2]string{"link", "false"}}, "unlinked", true
	case kind == "formula" && needs == "unlinked":
		return optionEdit{set: [2]string{"link", "true"}}, "linked", true
	case kind == "service" && needs == "started":
		return optionEdit{remove: []string{"start_service", "restart_service"}}, "not started", true
	}
	return optionEdit{}, "", false
}

// unpinEdit makes an entry declare nothing about pinning.
var unpinEdit = optionEdit{remove: []string{"pin"}}

// pinFlags are the flags brew pin takes, by the kind a pin item's key
// names.
var pinFlags = map[string]string{"formula-pin": "--formula", "cask-pin": "--cask"}

// pinEntries returns the simple, top-level brew and cask entries of
// brewfiles with pin: true.
func pinEntries(brewfiles string) []entryRef {
	var entries []entryRef
	b := parseBrewfile(brewfiles)
	for i, line := range b.lines {
		word, name, ok := simpleEntry(line)
		if !ok || b.depth[i] > 0 || (word != "brew" && word != "cask") {
			continue
		}
		if v, _ := option(line, "pin"); v == "true" {
			entries = append(entries, entryRef{word, name})
		}
	}
	return entries
}

// unpinned returns an item for each entry of brewfiles with pin: true
// whose package is installed but not pinned, as brew list --pinned says,
// or why it could not tell. An entry brew bundle check found not installed
// is left to that item. A package pinned with no pin: true is no item: an
// entry without pin: declares nothing about pinning, and brew bundle never
// unpins.
func (c *Component) unpinned(env *component.Env, d declarations, brewfiles string, found []component.Item) ([]component.Item, string) {
	entries := pinEntries(brewfiles)
	if len(entries) == 0 {
		return nil, ""
	}
	absent := map[string]bool{}
	for _, item := range found {
		if strings.HasPrefix(item.Current, "not installed") {
			absent[item.Key] = true
		}
	}
	pinned := map[string]map[string]bool{}
	var items []component.Item
	for _, e := range entries {
		kind := map[string]string{"brew": "formula", "cask": "cask"}[e.word]
		flag := e.pinFlag()
		if absent[entry{kind, e.name}.key()] {
			continue
		}
		if pinned[kind] == nil {
			names, why := listPinned(flag)
			if why != "" {
				return nil, why
			}
			pinned[kind] = map[string]bool{}
			for _, name := range names {
				pinned[kind][name] = true
			}
		}
		if pinned[kind][e.name[strings.LastIndex(e.name, "/")+1:]] {
			continue
		}
		label := map[string]string{"formula": "Formula", "cask": "Cask"}[kind]
		item := component.Item{
			Component: name, Kind: component.Modified, Key: "brew:" + kind + "-pin:" + e.name,
			Current: "not pinned", Declared: "pin: true", Source: env.Brewfile,
			Summary: label + " " + e.name + " needs to be pinned.", Noun: component.Package,
		}
		c.edits[item.Key] = unpinEdit
		if shared := d.sharedValue(env, e); shared != nil {
			item.InsteadOf = shared
			item.Declared = strings.TrimSpace(d.local.line(e.word, e.name))
		}
		if item.InsteadOf != nil || d.local.line(e.word, e.name) != "" {
			item.Source, item.Local = LocalBrewfile(env.Home), true
		}
		items = append(items, item)
	}
	return items, ""
}

// bundleEntries returns the entries in brew bundle check's messages: the
// text before " needs to be ", which is the same with and without
// --no-upgrade.
func bundleEntries(lines []string) map[string]bool {
	entries := map[string]bool{}
	for _, line := range lines {
		if m := bundleEntry.FindStringSubmatch(line); m != nil {
			entries[m[1]] = true
		}
	}
	return entries
}

// checkOutdated lists the upgrades brew bundle would make. Without
// --no-upgrade, brew bundle check also reports an installed entry with a
// newer release, so an entry it reports that findMissing's check did not is
// one brew bundle would upgrade. With HOMEBREW_BUNDLE_NO_UPGRADE set, check
// reads it as --no-upgrade and finds none, as brew bundle then upgrades
// none.
func (c *Component) checkOutdated(env *component.Env, brewfiles string) {
	if c.missing.Result == component.Error {
		c.outdated.Fail("needs check 'missing', which failed")
		return
	}
	out, status := bundle(brewfiles, "check", "--verbose", "--file=-")
	var entries []string
	if status == 1 && unmetEntry.MatchString(out) {
		for entry := range bundleEntries(strings.Split(out, "\n")) {
			if !c.reported[entry] && (!c.heldBack || !isSelf(entry)) {
				entries = append(entries, entry)
			}
		}
		sort.Strings(entries)
	} else if status != 0 {
		c.outdated.Fail(run.Failure("brew bundle check", out, status))
		return
	}
	items := make([]component.Item, len(entries))
	jobs, shown := make([]component.Job, len(entries)), make([]component.Shown, len(entries))
	sources := newSources(env)
	// Only resolve shows the versions, so a run no one watches skips the
	// call.
	var versions map[string]upgrade
	var running map[string]bool
	if len(entries) > 0 && !env.Unattended {
		versions = outdatedVersions()
		var casks []string
		for _, text := range entries {
			if e := checkEntry(text); e.kind == "Cask" {
				casks = append(casks, e.name)
			}
		}
		running = runningCasks(c.describe(casks))
	}
	for i, text := range entries {
		e := checkEntry(text)
		src, local := sources.of(e.name)
		kind := strings.ToLower(e.kind)
		v, ok := versions[kind+" "+e.name]
		if !ok {
			v, ok = versions[kind+" "+e.name[strings.LastIndex(e.name, "/")+1:]]
		}
		if !ok {
			v = upgrade{Installed, "its newest release"}
		}
		items[i] = component.Item{
			Component: name, Kind: component.Outdated, Key: e.key(),
			Current: v.installed, Declared: v.newest, Source: src, Local: local, Summary: text,
		}
		if e.kind == "Cask" && running[e.name] {
			items[i].Note = "running"
		}
		jobs[i] = component.Job{ID: "upgrade:" + items[i].Key, Name: "Upgrade " + text}
		shown[i] = component.Shown{ID: jobs[i].ID, Item: items[i]}
	}
	c.outdated.Keep(nil, jobs, shown)
}

// runningCasks returns which of the casks in infos, by name, have an app
// running, as brew info names its apps. A cask brew info names no app of does
// not.
func runningCasks(infos map[string]cask) map[string]bool {
	var bundles []string
	for _, c := range infos {
		bundles = append(bundles, c.bundles()...)
	}
	apps := runningApps(bundles)
	running := map[string]bool{}
	for name, c := range infos {
		running[name] = slices.ContainsFunc(c.bundles(), func(bundle string) bool { return apps[bundle] })
	}
	return running
}

// runningApps returns which of the app bundles named are running: a process
// has its executable in the bundle. None is when pgrep fails.
func runningApps(bundles []string) map[string]bool {
	if len(bundles) == 0 {
		return nil
	}
	inside := func(bundle string) string { return "/" + bundle + "/Contents/MacOS/" }
	patterns := make([]string, len(bundles))
	for i, bundle := range bundles {
		patterns[i] = regexp.QuoteMeta(inside(bundle))
	}
	// pgrep exits 1 when no process matches.
	procs, _, status := run.Split("pgrep", "-lf", strings.Join(patterns, "|"))
	if status != 0 {
		return nil
	}
	running := map[string]bool{}
	for _, line := range strings.Split(procs, "\n") {
		_, command, _ := strings.Cut(line, " ")
		for _, bundle := range bundles {
			running[bundle] = running[bundle] || runs(command, inside(bundle))
		}
	}
	return running
}

// runs reports whether a process's command line is the executable at a
// path inside a bundle, p, rather than one naming such a path among its
// arguments: its executable's path ends before the first " /" or " -".
func runs(command, p string) bool {
	i := strings.Index(command, p)
	return i >= 0 && strings.HasPrefix(command, "/") && !strings.Contains(command[:i], " /") && !strings.Contains(command[:i], " -")
}

// appBundle returns the name of the app bundle a cask's artifact installs,
// such as "Google Chrome.app", or "" for an artifact that is not an app.
func appBundle(artifact map[string]json.RawMessage) string {
	if target := appTarget(artifact); target != "" {
		return filepath.Base(target)
	}
	return ""
}

// appTarget returns where a cask's artifact installs its app, or "" for an
// artifact that is not an app: a name or path in the folder Homebrew installs
// apps in, a path that starts with "~", or a full one. An app artifact lists
// the bundle in the cask, optionally then where it goes, and brew info adds
// that target in full for an installed cask.
func appTarget(artifact map[string]json.RawMessage) string {
	raw, ok := artifact["app"]
	if !ok {
		return ""
	}
	var target string
	if json.Unmarshal(artifact["target"], &target) == nil && target != "" {
		return target
	}
	var app []json.RawMessage
	if json.Unmarshal(raw, &app) != nil || len(app) == 0 {
		return ""
	}
	var to struct {
		Target string `json:"target"`
	}
	if len(app) > 1 && json.Unmarshal(app[1], &to) == nil && to.Target != "" {
		return to.Target
	}
	var source string
	if json.Unmarshal(app[0], &source) != nil || source == "" {
		return ""
	}
	return filepath.Base(source)
}

// upgrade is a package's installed version and the newest one.
type upgrade struct{ installed, newest string }

// Installed is an upgrade's Current when brew outdated reports no version
// of it.
const Installed = "installed"

// outdatedVersions returns the installed and newest versions brew outdated
// reports of each outdated formula and cask, by its kind and the name brew
// outdated gives it ("formula <name>", "cask <name>"), a tap's formula's
// full, or none when brew outdated fails.
func outdatedVersions() map[string]upgrade {
	// brew outdated exits 1 when it lists any.
	out, _, status := run.Split("brew", "outdated", "--json=v2")
	type pkg struct {
		Name              string   `json:"name"`
		InstalledVersions []string `json:"installed_versions"`
		CurrentVersion    string   `json:"current_version"`
	}
	var parsed struct {
		Formulae []pkg `json:"formulae"`
		Casks    []pkg `json:"casks"`
	}
	if (status != 0 && status != 1) || json.Unmarshal([]byte(out), &parsed) != nil {
		return nil
	}
	versions := map[string]upgrade{}
	for kind, pkgs := range map[string][]pkg{"formula": parsed.Formulae, "cask": parsed.Casks} {
		for _, p := range pkgs {
			if n := len(p.InstalledVersions); n > 0 && p.CurrentVersion != "" {
				versions[kind+" "+p.Name] = upgrade{p.InstalledVersions[n-1], p.CurrentVersion}
			}
		}
	}
	return versions
}

// Diff returns the warnings: diff lists the items as resolve does.
func (c *Component) Diff(env *component.Env) ([]component.Section, []string) {
	var warnings []string
	if paths.IsFile(LocalBrewfile(env.Home)) && !paths.Exists(env.Brewfile) {
		warnings = append(warnings, "macelium reads ~/.config/macelium/Brewfile.local only with the state repo's Brewfile, and "+env.Brewfile+" does not exist: its packages are not checked or installed")
	}
	return nil, warnings
}

// entryRef names a Brewfile entry by its word and name.
type entryRef struct{ word, name string }

// label names an entry among the failures.
func (e entryRef) label() string {
	if e.word == "brew" {
		return "formula " + e.name
	}
	return e.word + " " + e.name
}

var (
	// The lines brew bundle prints for an entry that failed.
	entryFailed = regexp.MustCompile(`(?:^|\s)(?:Installing|Upgrading|Reinstalling|Tapping) (\S.*?) has failed!$`)
	entryRaised = regexp.MustCompile(`Failed to install (\S+): (.*)$`)
	errorLine   = regexp.MustCompile(`^Error: (.+)$`)
	// What brew bundle prints when it can't tap a tap no Brewfile lists, which
	// ends it before it installs anything.
	tapClone = regexp.MustCompile(`git\b.* clone .*github\.com/([^/\s]+)/homebrew-([^/\s` + "`" + `]+)`)
)

// bundleRun is a brew bundle run over text, a Brewfile, as the logged step
// named step, with flags. refusal, when set, is output that makes a failed
// run the caller's to answer rather than a failure.
type bundleRun struct {
	step, text, refusal string
	flags               []string
}

// runBundle runs b and records each entry that failed, returning them, and
// whether it failed, but for a run that failed with b's refusal, which it
// records nothing of and reports as refused. When it ends for a tap it can't
// reach, it runs again without that tap's entries.
func (c *Component) runBundle(x component.Executor, b bundleRun) (failed []entryRef, ok, refused bool) {
	ok = true
	argv := append(append([]string{"brew", "bundle"}, b.flags...), "--file=-")
	for {
		status, out := x.LoggedStepOutput(b.step, strings.NewReader(b.text), argv...)
		if status == 0 {
			return failed, ok, false
		}
		ok = false
		if b.refusal != "" && strings.Contains(out, b.refusal) {
			return failed, false, true
		}
		lines := strings.Split(out, "\n")
		if tap, unreached := unreachedTap(lines, b.text, failed); len(unreached) > 0 {
			for _, e := range unreached {
				x.Failed(e.label(), "Homebrew couldn't add its tap, "+tap)
			}
			failed = append(failed, unreached...)
			c.skipIgnored(unreached)
			continue
		}
		found := failedEntries(lines, b.text)
		for _, f := range found {
			x.Failed(f.label(), f.why)
			failed = append(failed, f.entryRef)
		}
		if len(found) == 0 {
			x.Failed(b.step, firstError(lines, "it failed"))
		}
		return failed, false, false
	}
}

// unreachedTap returns the tap that lines, brew bundle's output, says could
// not be cloned, and its formulae and casks in text, less those in failed. It
// returns none when brew bundle went on to the entries.
func unreachedTap(lines []string, text string, failed []entryRef) (tap string, entries []entryRef) {
	for _, line := range lines {
		if strings.Contains(line, "`brew bundle` failed!") {
			return "", nil
		}
		if m := tapClone.FindStringSubmatch(line); m != nil {
			tap = strings.ToLower(m[1] + "/" + m[2])
		}
	}
	if tap == "" {
		return "", nil
	}
	for _, line := range strings.Split(text, "\n") {
		m := entryLine.FindStringSubmatch(line)
		if m == nil || m[1] != "brew" && m[1] != "cask" {
			continue
		}
		e := entryRef{m[1], m[2] + m[3]}
		if strings.EqualFold(tapOf(e), tap) && !slices.Contains(failed, e) {
			entries = append(entries, e)
		}
	}
	return tap, entries
}

// failedEntry is an entry brew bundle failed to install, and why.
type failedEntry struct {
	entryRef
	why string
}

// failedEntries returns the entries of text that lines, brew bundle's output,
// says failed, each with the first message that names it, else the only error.
// brew's errors can come after the lines they explain.
func failedEntries(lines []string, text string) []failedEntry {
	words := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		if m := anyEntryLine.FindStringSubmatch(line); m != nil {
			words[m[2]+m[3]] = m[1]
			words[skipName(m[2]+m[3])] = m[1]
		}
	}
	var messages, errs []string
	for _, line := range lines {
		if m := errorLine.FindStringSubmatch(line); m != nil {
			errs = append(errs, m[1])
			messages = append(messages, m[1])
		} else if warning, ok := strings.CutPrefix(line, "Warning: "); ok {
			messages = append(messages, warning)
		}
	}
	var found []failedEntry
	for _, line := range lines {
		name, why := "", ""
		if m := entryFailed.FindStringSubmatch(line); m != nil {
			name = m[1]
			if len(errs) == 1 {
				why = errs[0]
			}
			named := wholeName(name)
			if i := slices.IndexFunc(messages, func(s string) bool { return named.MatchString(strings.TrimSuffix(s, ".")) }); i >= 0 {
				why = messages[i]
			}
		} else if m := entryRaised.FindStringSubmatch(line); m != nil {
			name, why = m[1], m[2]
		}
		if name == "" {
			continue
		}
		word := cmp.Or(words[name], "package")
		found = append(found, failedEntry{entryRef{word, name}, cmp.Or(why, "it failed to install")})
	}
	return found
}

// firstError returns the first error in lines, a brew command's output, or
// none.
func firstError(lines []string, none string) string {
	for _, line := range lines {
		if m := errorLine.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return none
}

// install installs items, those that ask for a password first (needsPassword),
// so the question comes early and the rest needs no one there. It returns the
// entries that failed, and whether nothing did.
func (c *Component) install(x component.Executor, env *component.Env, items []component.Item) (failed []entryRef, ok bool) {
	asking := c.needsPassword(items)
	failed, ok = c.installTogether(x, env, asking, " (may ask for your password)")
	rest := slices.DeleteFunc(slices.Clone(items), func(item component.Item) bool {
		if slices.ContainsFunc(asking, func(a component.Item) bool { return a.Key == item.Key }) {
			return true
		}
		// The first run may have tried a line these need too, such as mas's.
		word, name, known := leaveEntry(item)
		return known && slices.ContainsFunc(failed, entryRef{word, name}.skippedAs)
	})
	restFailed, restOK := c.installTogether(x, env, rest, "")
	return append(failed, restFailed...), ok && restOK
}

// installTogether runs brew bundle over each Brewfile that lists any of items,
// on stdin, the state repo's then the local one, each a logged step of its own
// whose name ends in note, over the lines that restore those items alone
// (lift). An item it can't lift out fails. It returns the entries that failed,
// and whether nothing did.
func (c *Component) installTogether(x component.Executor, env *component.Env, items []component.Item, note string) (failed []entryRef, ok bool) {
	if len(items) == 0 || !paths.Exists(env.Brewfile) {
		return nil, true
	}
	sharedStep := "brew bundle, the state repo's Brewfile" + note
	l, err := readListing(env)
	if err != nil {
		x.FailedStep(sharedStep, err.Error())
		return nil, false
	}
	shared, local, refused := l.lift(env, items)
	ok = true
	for _, r := range refused {
		x.FailedStep(strings.TrimSuffix(r.Item.Summary, "."), r.Why)
		if word, name, known := leaveEntry(r.Item); known {
			failed = append(failed, entryRef{word, name})
		}
		ok = false
	}
	for _, step := range []struct{ name, text string }{{sharedStep, shared}, {wording.Fill("brew bundle, this {machine}'s Brewfile.local") + note, local}} {
		if step.text == "" {
			continue
		}
		stepFailed, stepOK, _ := c.runBundle(x, bundleRun{step: step.name, text: step.text})
		failed, ok = append(failed, stepFailed...), ok && stepOK
	}
	return failed, ok
}

// restoring returns those of decisions that Restore has brew bundle
// restore: the missing and changed entries and the upgrades, but for those
// every brew bundle leaves out and the casks whose apps TakeOver installs,
// each by a brew bundle of its own. A cask that takes another's place is among
// them, since it is only left out until it is chosen (replace).
func (c *Component) restoring(decisions []component.Decision) []component.Item {
	var items []component.Item
	for _, d := range decisions {
		_, kept := c.keptOut[d.Key]
		_, taken := c.takeOvers[d.Key]
		if (!kept || d.SwitchFrom != "") && !taken && !d.Removes() && (d.Kind == component.Missing || d.Kind == component.Modified || d.Kind == component.Outdated) {
			items = append(items, d.Item)
		}
	}
	return items
}

// alone returns those of decisions that brew bundle restores whose entry
// no item left undecided shares, since its line would restore that item too.
// It warns of each it leaves out, but a pin, which brew pin restores.
func (c *Component) alone(x component.Executor, decisions []component.Decision) []component.Item {
	decided := map[string]bool{}
	for _, d := range decisions {
		decided[d.Key] = true
	}
	undecided := map[entryRef]string{}
	for _, item := range c.missing.Items {
		_, kept := c.keptOut[item.Key]
		if word, name, ok := leaveEntry(item); ok && !kept && !decided[item.Key] {
			undecided[entryRef{word, name}] = item.Summary
		}
	}
	return slices.DeleteFunc(c.restoring(decisions), func(item component.Item) bool {
		word, name, ok := leaveEntry(item)
		why, shares := undecided[entryRef{word, name}]
		if !ok || !shares {
			return false
		}
		kind, _, _ := strings.Cut(strings.TrimPrefix(item.Key, "brew:"), ":")
		if pinFlags[kind] == "" {
			x.Warn(strings.TrimSuffix(item.Summary, ".") + " was not restored: brew bundle would also have restored " + strings.TrimSuffix(why, ".") + ", which was not chosen")
		}
		return true
	})
}

var _ component.RestoreChecker = (*Component)(nil)

// CannotRestore refuses each of decisions that brew bundle can't install or
// upgrade alone, a cask TakeOver installs included: one macelium cannot tell
// the Brewfile line of, or one a Brewfile lists in a form it can't lift out
// (lift), such as in a loop or spanning lines, or with a cask_args line that
// is. An app installed by hand that a decision lists is lifted with the line
// Apply writes for it. The file to edit is the one that lists it so,
// Brewfile.local first, else the state repo's Brewfile.
func (c *Component) CannotRestore(env *component.Env, decisions []component.Decision) []component.Refusal {
	items := c.restoring(decisions)
	var adding []component.Decision
	for _, d := range decisions {
		_, taken := c.takeOvers[d.Key]
		switch {
		case taken && d.TakesOver():
			adding = append(adding, d)
		case taken && !d.Removes():
			items = append(items, d.Item)
		}
	}
	if len(items) == 0 && len(adding) == 0 {
		return nil
	}
	l, err := readListing(env)
	if err != nil {
		return nil
	}
	_, _, refused := l.lift(env, items)
	if len(adding) == 0 {
		return refused
	}
	listed := *l
	added := make([]component.Item, len(adding))
	for i, d := range adding {
		added[i] = d.Item
		word, name, _ := leaveEntry(d.Item)
		line := "\n" + word + ` "` + name + `"` + "\n"
		if d.Outcome.Mac == component.MacLocal {
			listed.local += line
		} else {
			listed.shared += line
		}
	}
	_, _, more := listed.lift(env, added)
	return append(refused, more...)
}

// Ruby that can bring in entries a Brewfile's own lines do not show.
var includes = regexp.MustCompile(`\b(instance_eval|eval|load|require|require_relative)\b|File\.read`)

// gone reports whether a Brewfile can no longer bring in an entry named
// name, as when it was deleted by hand: no word of it is the name, and it
// reads in no other Ruby.
func gone(text, name string) bool {
	return !wholeName(name).MatchString(text) && !includes.MatchString(codeLines(text))
}

// codeLines returns a Brewfile's text with each line's comment cut.
func codeLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = codeOf(line)
	}
	return strings.Join(lines, "\n")
}

// mentions reports whether a Brewfile's text has a line starting the entry,
// single-line or not.
func mentions(text string, e entryRef) bool {
	for _, line := range strings.Split(text, "\n") {
		if m := anyEntryLine.FindStringSubmatch(line); m != nil && m[1] == e.word && m[2]+m[3] == e.name {
			return true
		}
	}
	return false
}

// Restore uninstalls the casks that those to install conflict with
// (replace), then runs brew bundle over the lines of each Brewfile that
// restore the entries decided and run the upgrades decided, and nothing else
// (install), leaving out one whose line restores an undecided item too
// (alone), then pins each entry chosen whose package is not pinned and that
// the Brewfiles still list with pin: true, then removes the rest of what no
// Brewfile lists: uninstalls the extensions, then the packages, then untaps
// the taps. An item that follows the state repo has had its Brewfile.local
// entry removed already, so the Brewfiles say whether its entry is still
// pinned. A step that fails stops none of the rest but the install that needs
// it, the pin of what failed to install, and, when anything did, those last
// uninstalls, since what failed to install may be what replaces a package to
// uninstall. A cask whose app is gone is reinstalled first, and uninstalled
// with the rest when nothing lists it any more.
func (c *Component) Restore(x component.Executor, env *component.Env, decisions []component.Decision) error {
	// Those brew pin restores, and those to uninstall.
	var items, removing []component.Item
	for _, d := range decisions {
		if d.Drops() {
			removing = append(removing, d.Item)
		} else {
			items = append(items, d.Item)
		}
		if why, held := c.heldLate[d.Key]; held {
			x.Warn(why)
		}
	}
	reinstalled := c.reinstall(x, decisions)
	installing, removing, blocked := c.replace(x, env, c.alone(x, decisions), removing)
	failed, ok := c.install(x, env, installing)
	failed, ok = append(failed, blocked...), ok && reinstalled && len(blocked) == 0
	if err := pin(x, env, items, failed); err != nil {
		x.FailedStep("brew pin", err.Error())
	}
	if !ok {
		for _, item := range removing {
			what := item.Summary
			if t, gone := c.appGone[item.Key]; gone {
				what = entryRef{"cask", t.name}.label()
			}
			x.NotRun("uninstall " + what)
		}
		return nil
	}
	// First, while the editor that uninstalls them is there.
	c.uninstallExtensions(x, removing)
	for _, taps := range []bool{false, true} {
		for _, item := range removing {
			word, _, ok := itemEntry(item)
			if !ok || word == "vscode" || (word == "tap") != taps {
				continue
			}
			c.uninstall(x, item)
		}
	}
	return nil
}

// uninstall uninstalls the formula or cask, or untaps the tap, that item is,
// and reports whether it did.
func (c *Component) uninstall(x component.Executor, item component.Item) bool {
	t, gone := c.appGone[item.Key]
	if gone && !t.readyToUninstall(x) {
		return false
	}
	word, name, _ := itemEntry(item)
	argv := []string{"brew", "uninstall", name}
	switch word {
	case "cask":
		argv = []string{"brew", "uninstall", "--cask", name}
		// Homebrew refuses to overwrite the copy without --force, and with it
		// says nothing of a cask it can't find.
		if gone && copyLeft(t.folder) {
			argv = append(argv, "--force")
		}
	case "tap":
		argv = []string{"brew", "untap", name}
	}
	return whileUnpinned(x, entryRef{word, name}, false, argv...)
}

// pin runs brew pin for each pin item of items whose entry the Brewfiles
// still list with pin: true, and is not in failed, going on past one that
// fails.
func pin(x component.Executor, env *component.Env, items []component.Item, failed []entryRef) error {
	type pinning struct {
		entry entryRef
		flag  string
	}
	var pins []pinning
	for _, item := range items {
		kind, _, _ := strings.Cut(strings.TrimPrefix(item.Key, "brew:"), ":")
		if flag, ok := pinFlags[kind]; ok {
			word, name, _ := leaveEntry(item)
			pins = append(pins, pinning{entryRef{word, name}, flag})
		}
	}
	if len(pins) == 0 {
		return nil
	}
	l, err := readListing(env)
	if err != nil {
		return err
	}
	listed := pinEntries(l.String())
	for _, p := range pins {
		if !slices.Contains(listed, p.entry) {
			continue
		}
		argv := []string{"brew", "pin", p.flag, p.entry.name}
		if slices.ContainsFunc(failed, p.entry.skippedAs) {
			x.NotRun(strings.Join(argv, " "))
			continue
		}
		x.LoggedStep(strings.Join(argv, " "), argv...)
	}
	return nil
}

// PrepareRestore keeps every brew bundle from upgrading when no upgrade
// runs, a state repo's chezmoi script that runs brew bundle included. When
// any runs, it leaves the formulae and casks held back out of every brew
// bundle, which skipping an installed entry only keeps from upgrading, so a
// restore that installs or changes one does not upgrade it: under the name
// brew bundle check gave a formula, and a cask's without its tap, the ones
// its skip lists match. It leaves out keptOut's entries, and those this Mac
// ignores (skipIgnored), the same way. With macelium held back, it also
// leaves macelium out of every brew bundle, under both names a Brewfile may
// write for it, its full name and its short one.
func (c *Component) PrepareRestore(upgrades []component.Decision) {
	running := slices.ContainsFunc(upgrades, func(d component.Decision) bool { return d.Run })
	if !running {
		os.Setenv("HOMEBREW_BUNDLE_NO_UPGRADE", "1")
	}
	var formulae, casks []string
	if c.heldBack {
		formulae = append(formulae, selfName, SelfFormula)
	}
	if running {
		for _, d := range upgrades {
			if d.Run {
				continue
			}
			switch e := checkEntry(d.Summary); e.kind {
			case "Formula":
				formulae = append(formulae, e.name)
			case "Cask":
				casks = append(casks, e.name)
			}
		}
	}
	for i, name := range casks {
		casks[i] = skipName(name)
	}
	var storeIDs []string
	for _, k := range c.keptOut {
		switch {
		case k.skips == caskSkip:
			casks = append(casks, k.as)
		case k.as != "":
			storeIDs = append(storeIDs, k.as)
		}
	}
	slices.Sort(casks)
	slices.Sort(storeIDs)
	addSkips(formulaSkip, formulae)
	addSkips(caskSkip, casks)
	addSkips(masSkip, storeIDs)
	c.skipIgnored(append(slices.Clone(c.recorded), c.covered...))
}

var _ component.Withholder = (*Component)(nil)

// Withhold keeps items' entries out of every brew bundle a state repo's
// script runs from here on, where brew bundle has a skip list for them.
// Restore lifts out only what was decided, so it leaves them out already.
func (c *Component) Withhold(items []component.Item) {
	for _, item := range items {
		word, name, ok := leaveEntry(item)
		if !ok {
			continue
		}
		e := entryRef{word, name}
		unskippable := word == "mas" && (c.cs == nil || c.cs.masID(name) == "")
		if unskippable || !slices.Contains([]string{"brew", "cask", "tap", "mas"}, word) {
			continue
		}
		c.keptOut[item.Key] = keptOut{entryRef: e, as: e.bundleName()}
		c.skipIgnored([]entryRef{e})
	}
}

// skipIgnored has every brew bundle from here on skip entries, as those this
// Mac ignores. brew bundle has no skip list for VS Code extensions, and its lists
// are split at spaces, so an App Store app goes by its ID.
func (c *Component) skipIgnored(entries []entryRef) {
	for _, e := range entries {
		name, list := e.bundleName(), map[string]string{"brew": formulaSkip, "cask": caskSkip, "tap": tapSkip, "mas": masSkip}[e.word]
		if e.word == "mas" && c.cs != nil {
			name = c.cs.masID(e.name)
		}
		if list != "" && name != "" && !strings.ContainsAny(name, " \t") && !slices.Contains(strings.Fields(os.Getenv(list)), name) {
			addSkips(list, []string{name})
		}
	}
}

// unskip has every brew bundle from here on install entries again, which this
// Mac no longer ignores.
func (c *Component) unskip(entries []entryRef) {
	in := func(e entryRef) bool { return slices.ContainsFunc(entries, e.skippedAs) }
	c.recorded = slices.DeleteFunc(slices.Clone(c.recorded), in)
	c.covered = slices.DeleteFunc(slices.Clone(c.covered), in)
	for _, e := range entries {
		list := map[string]string{"brew": formulaSkip, "cask": caskSkip, "tap": tapSkip}[e.word]
		if names := strings.Fields(os.Getenv(list)); list != "" && slices.Contains(names, e.bundleName()) {
			os.Setenv(list, strings.Join(slices.DeleteFunc(names, func(n string) bool { return n == e.bundleName() }), " "))
		}
	}
}

// StartSelfService starts macelium's own service, the drift check, through
// its Brewfile line, upgrading nothing, and reports whether it did: not
// when the Brewfiles have no such line.
func StartSelfService(x component.Executor, env *component.Env) (bool, error) {
	return runSelfLine(x, env, "Starting macelium's drift check")
}

// runSelfLine runs macelium's own Brewfile lines on their own, upgrading
// nothing, as the logged step named step, and reports whether there were any
// and they succeeded.
func runSelfLine(x component.Executor, env *component.Env, step string) (bool, error) {
	l, err := readListing(env)
	if err != nil {
		return false, err
	}
	brewfiles := l.String()
	var lines []string
	for _, line := range strings.Split(brewfiles, "\n") {
		if word, name, ok := simpleAnyEntry(line); ok && word == "brew" && (name == selfName || name == SelfFormula) {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		if mentions(brewfiles, entryRef{"brew", selfName}) || mentions(brewfiles, entryRef{"brew", SelfFormula}) {
			x.Warn("macelium's Brewfile entry is no simple single line, so it could not be run on its own: run `brew services start macelium` if the drift check's service is not running")
		}
		return false, nil
	}
	skips, skipSet := os.LookupEnv(formulaSkip)
	noUpgrade, noUpgradeSet := os.LookupEnv("HOMEBREW_BUNDLE_NO_UPGRADE")
	var others []string
	for _, f := range strings.Fields(skips) {
		if f != selfName && f != SelfFormula {
			others = append(others, f)
		}
	}
	os.Setenv(formulaSkip, strings.Join(others, " "))
	os.Setenv("HOMEBREW_BUNDLE_NO_UPGRADE", "1")
	defer restoreEnv(formulaSkip, skips, skipSet)
	defer restoreEnv("HOMEBREW_BUNDLE_NO_UPGRADE", noUpgrade, noUpgradeSet)
	if x.LoggedStepInput(step, strings.Join(lines, "\n")+"\n", "brew", "bundle", "--file=-") != 0 {
		return false, errors.New(step + " failed")
	}
	return true, nil
}

// restoreEnv sets the environment variable v back to value, or unsets it
// when it was not set.
func restoreEnv(v, value string, set bool) {
	if set {
		os.Setenv(v, value)
	} else {
		_ = os.Unsetenv(v)
	}
}

// The environment variables listing the formulae, the casks, the taps, and
// the IDs of the App Store apps, that brew bundle skips.
const (
	formulaSkip = "HOMEBREW_BUNDLE_BREW_SKIP"
	caskSkip    = "HOMEBREW_BUNDLE_CASK_SKIP"
	tapSkip     = "HOMEBREW_BUNDLE_TAP_SKIP"
	masSkip     = "HOMEBREW_BUNDLE_MAS_SKIP"
)

// skipName is the name brew bundle matches a cask by in caskSkip: without
// its tap, in lower case.
func skipName(cask string) string {
	return strings.ToLower(cask[strings.LastIndex(cask, "/")+1:])
}

// addSkips adds names to the skip list in the environment variable v.
func addSkips(v string, names []string) {
	if len(names) > 0 {
		os.Setenv(v, strings.TrimSpace(os.Getenv(v)+" "+strings.Join(names, " ")))
	}
}

// UpgradedAnyway returns the formulae among held that Homebrew upgrades
// anyway when brew bundle upgrades the formulae among upgrading, which their
// place in the skip lists does not stop: a dependency older than the one a
// formula's bottle was built with, and an outdated dependent. brew upgrade
// --dry-run names both, and is asked only when upgrading and held each have
// a formula. It does not name the dependencies a dependent it names needs
// upgraded in turn. The dry run names a tap's formula by its full name, and
// homebrew/core's by its short one (namedIn).
func (c *Component) UpgradedAnyway(upgrading, held []component.Item) ([]component.Item, error) {
	asked, back := formulae(upgrading), formulae(held)
	if len(asked) == 0 || len(back) == 0 {
		return nil, nil
	}
	argv := append([]string{"upgrade", "--dry-run", "--formula"}, asked...)
	cmd := run.Command("brew", argv...)
	// HOMEBREW_COLOR would color the headings even through a pipe.
	cmd.Env = append(cmd.Environ(), "HOMEBREW_NO_COLOR=1")
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if status := run.Status(cmd.Run()); status != 0 {
		return nil, errors.New(run.Failure("brew "+strings.Join(argv, " "), strings.TrimRight(errs.String(), "\n"), status))
	}
	named := wouldUpgrade(out.String())
	var anyway []component.Item
	for _, item := range held {
		if e := checkEntry(item.Summary); e.kind == "Formula" && namedIn(named, e.name) {
			anyway = append(anyway, item)
		}
	}
	return anyway, nil
}

// namedIn reports whether the formula a Brewfile names name is among the
// names brew upgrade --dry-run gave: a homebrew/core formula by its short
// name, a tap's by its full name. A short name also matches a tap's formula
// of that name, which a Brewfile may write short when no core formula has it.
func namedIn(named map[string]bool, name string) bool {
	name = strings.TrimPrefix(name, "homebrew/core/")
	if named[name] {
		return true
	}
	if strings.Contains(name, "/") {
		return false
	}
	for n := range named {
		if strings.HasSuffix(n, "/"+name) {
			return true
		}
	}
	return false
}

// formulae are the names of the formulae among items.
func formulae(items []component.Item) []string {
	var names []string
	for _, item := range items {
		if e := checkEntry(item.Summary); e.kind == "Formula" {
			names = append(names, e.name)
		}
	}
	return names
}

// dryRunHeading is a heading of brew upgrade --dry-run's, such as
// "==> Would upgrade 1 dependent", with its words after the arrow.
var dryRunHeading = regexp.MustCompile(`^==>\s+(.*)$`)

// wouldUpgrade returns the packages brew upgrade --dry-run names under its
// "Would upgrade" headings, a row each, "<name> <old> -> <new>", with
// spaces lining up its columns.
func wouldUpgrade(out string) map[string]bool {
	named := map[string]bool{}
	upgrading := false
	for _, line := range strings.Split(out, "\n") {
		if m := dryRunHeading.FindStringSubmatch(line); m != nil {
			upgrading = strings.HasPrefix(m[1], "Would upgrade")
			continue
		}
		if f := strings.Fields(line); upgrading && len(f) >= 4 && f[2] == "->" {
			named[f[0]] = true
		}
	}
	return named
}

// selfName is macelium's formula's short name, which a Brewfile may write
// in place of SelfFormula.
const selfName = "macelium"

// isSelf reports whether an entry, as brew bundle check names it, is
// macelium's formula.
func isSelf(entry string) bool {
	return entry == "Formula "+SelfFormula || entry == "Formula "+selfName
}

func (c *Component) HoldSelfBack() { c.heldBack = true }

// SelfRelease asks brew outdated about macelium's formula alone. Named, it
// exits 1 when the formula is outdated, so its JSON, on exit 0 or 1, is the
// answer: no formula listed is up to date, and the one listed carries its
// pin, which brew outdated does not leave it out for. Anything else, such
// as a macelium Homebrew did not install, is a failure.
func (c *Component) SelfRelease() (component.Release, error) {
	args := []string{"outdated", "--json=v2", SelfFormula}
	out, errs, status := run.Split("brew", args...)
	var parsed struct {
		Formulae []struct {
			InstalledVersions []string `json:"installed_versions"`
			CurrentVersion    string   `json:"current_version"`
			Pinned            bool     `json:"pinned"`
		} `json:"formulae"`
	}
	if (status != 0 && status != 1) || json.Unmarshal([]byte(out), &parsed) != nil || parsed.Formulae == nil {
		return component.Release{}, errors.New(run.Failure("brew "+strings.Join(args, " "), strings.TrimSpace(errs+"\n"+out), status))
	}
	if len(parsed.Formulae) == 0 {
		return component.Release{}, nil
	}
	f := parsed.Formulae[0]
	installed := ""
	if n := len(f.InstalledVersions); n > 0 {
		installed = f.InstalledVersions[n-1]
	}
	return component.Release{Installed: installed, Newer: f.CurrentVersion, Pinned: f.Pinned}, nil
}

// UpgradeSelf upgrades macelium, and returns the upgraded binary under brew
// --prefix: this process's path can name the old keg, which the upgrade
// replaced.
func (c *Component) UpgradeSelf(x component.Executor) (string, string) {
	x.UI().Step("brew upgrade " + SelfFormula)
	if x.Interactive("brew", "upgrade", SelfFormula) != 0 {
		fmt.Fprintln(x.Out(), "No changes made.")
		return "", ""
	}
	prefix, status := run.Output("brew", "--prefix")
	upgraded := filepath.Join(prefix, "bin", "macelium")
	if info, err := os.Stat(upgraded); status != 0 || err != nil || info.Mode()&0o111 == 0 {
		return "", "macelium was upgraded, but not found under brew --prefix to run"
	}
	return upgraded, ""
}
