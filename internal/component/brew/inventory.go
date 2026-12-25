package brew

import (
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/run"
)

// formula is what brew info says of an installed formula, whose installed
// versions are oldest first.
type formula struct {
	Name      string   `json:"name"`
	FullName  string   `json:"full_name"`
	Tap       string   `json:"tap"`
	Aliases   []string `json:"aliases"`
	OldNames  []string `json:"oldnames"`
	Installed []struct {
		OnRequest bool `json:"installed_on_request"`
		Needs     []struct {
			FullName string `json:"full_name"`
		} `json:"runtime_dependencies"`
	} `json:"installed"`
}

// onMac is what Homebrew has installed: the formulae, dependencies included,
// and the lines brew bundle dump writes for those installed on request, the
// casks and the taps, in its order.
type onMac struct {
	formulae []formula
	dumped   []dumpBlock
}

func findInstalled() (*onMac, error) {
	m := &onMac{}
	var wg sync.WaitGroup
	var infoErr, dumpErr error
	wg.Go(func() {
		out, errs, status := run.Split("brew", "info", "--formula", "--json=v2", "--installed")
		if status != 0 {
			infoErr = errors.New(run.Failure("brew info --formula --json=v2 --installed", errs, status))
			return
		}
		var parsed struct {
			Formulae []formula `json:"formulae"`
		}
		if err := json.Unmarshal([]byte(out), &parsed); err != nil {
			infoErr = errors.New("brew info printed no JSON: " + err.Error())
		}
		m.formulae = parsed.Formulae
	})
	wg.Go(func() {
		out, errs, status := run.Split("brew", "bundle", "dump", "--formula", "--cask", "--tap", "--file=-")
		if status != 0 {
			dumpErr = errors.New(run.Failure("brew bundle dump", errs, status))
			return
		}
		for _, line := range strings.Split(out, "\n") {
			if e, ok := entryOf(line); ok {
				m.dumped = append(m.dumped, dumpBlock{e, []string{line}})
			}
		}
	})
	wg.Wait()
	return m, errors.Join(infoErr, dumpErr)
}

// onRequest reports whether f was installed on request. brew bundle dump
// writes only such formulae, and counts one whose receipt does not say, which
// brew info does not.
func (m *onMac) onRequest(f formula) bool {
	n := len(f.Installed)
	return n > 0 && f.Installed[n-1].OnRequest || m.line(entryRef{"brew", f.FullName}) != ""
}

// entryOf returns the entry a Brewfile line starts.
func entryOf(line string) (entryRef, bool) {
	m := entryLine.FindStringSubmatch(line)
	if m == nil {
		return entryRef{}, false
	}
	return entryRef{m[1], m[2] + m[3]}, true
}

// line returns the line brew bundle dump writes for an entry, or "".
func (m *onMac) line(e entryRef) string {
	if m != nil {
		for _, b := range m.dumped {
			if b.entry == e {
				return b.lines[len(b.lines)-1]
			}
		}
	}
	return ""
}

// find returns the installed formula that a Brewfile calls name: by its name,
// else by an alias or an old name. One named with a tap is only that tap's.
func (m *onMac) find(name string) (formula, bool) {
	if m == nil {
		return formula{}, false
	}
	return findFormula(m.formulae, name)
}

// findFormula is find among formulae.
func findFormula(formulae []formula, name string) (formula, bool) {
	name = entryRef{"brew", name}.canonical()
	tap, short := "", name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		tap, short = name[:i], name[i+1:]
	}
	for _, named := range []func(formula) bool{
		func(f formula) bool { return strings.EqualFold(f.Name, short) },
		func(f formula) bool { return slices.Contains(f.Aliases, short) || slices.Contains(f.OldNames, short) },
	} {
		for _, f := range formulae {
			if named(f) && (tap == "" || strings.EqualFold(f.Tap, tap)) {
				return f, true
			}
		}
	}
	return formula{}, false
}

// describe returns what brew info says of the formulae names call, none of
// them installed, less those it can't describe. A name in a tap this Mac
// lacks is not looked up, as none is described.
func (m *onMac) describe(names []string) []formula {
	names = slices.DeleteFunc(names, func(name string) bool {
		tap := tapOf(entryRef{"brew", entryRef{"brew", name}.canonical()})
		return !infoName.MatchString(name) || tap != "homebrew/core" && m.line(entryRef{"tap", tap}) == ""
	})
	info := func(names ...string) ([]formula, string) {
		out, errs, status := run.Split("brew", append([]string{"info", "--formula", "--json=v2"}, names...)...)
		var parsed struct {
			Formulae []formula `json:"formulae"`
		}
		if status != 0 || json.Unmarshal([]byte(out), &parsed) != nil {
			return nil, cmp.Or(errs, "it failed")
		}
		return parsed.Formulae, ""
	}
	for len(names) > 0 {
		found, why := info(names...)
		if why == "" {
			return found
		}
		// One name it does not know fails the call for them all.
		i := slices.IndexFunc(names, func(name string) bool { return strings.Contains(why, `"`+name+`"`) })
		if i < 0 {
			for _, name := range names {
				one, _ := info(name)
				found = append(found, one...)
			}
			return found
		}
		names = slices.Delete(names, i, i+1)
	}
	return nil
}

// neededBy returns the installed formulae and casks that need f.
func (m *onMac) neededBy(f formula, casks []cask) []string {
	var by []string
	for _, o := range m.formulae {
		if n := len(o.Installed); n > 0 && o.Name != f.Name {
			for _, need := range o.Installed[n-1].Needs {
				if need.FullName == f.FullName {
					by = append(by, o.FullName)
				}
			}
		}
	}
	for _, c := range casks {
		var needs struct {
			Formula []string `json:"formula"`
		}
		_ = json.Unmarshal(c.DependsOn, &needs)
		if slices.ContainsFunc(needs.Formula, func(name string) bool { g, ok := m.find(name); return ok && g.Name == f.Name }) {
			by = append(by, c.Token)
		}
	}
	return by
}

// listKinds are the kinds of entry brew bundle list lists, by their Brewfile
// word, each with its flag.
var listKinds = map[string]string{
	"brew": "--formula", "cask": "--cask", "tap": "--tap", "mas": "--mas", "vscode": "--vscode",
	"npm": "--npm", "go": "--go", "cargo": "--cargo", "uv": "--uv", "krew": "--krew",
}

// listBoth returns the entries each Brewfile's text lists. The local one's are
// what it adds to the state repo's, since its Ruby can use what that defines.
func listBoth(shared, local string) (inShared, inLocal []entryRef, err error) {
	before, err := listNames(shared)
	if err != nil {
		return nil, nil, err
	}
	both := before
	if strings.TrimSpace(local) != "" {
		if both, err = listNames(shared + "\n" + local); err != nil {
			return nil, nil, err
		}
	}
	for _, word := range entryWords {
		inShared = append(inShared, before[word]...)
		inLocal = append(inLocal, both[word][min(len(before[word]), len(both[word])):]...)
	}
	return inShared, inLocal, nil
}

// listNames returns the entries of a Brewfile's text, by their word, as Ruby
// evaluates it. A cask goes without its tap. Each kind the text may hold is a call of its own,
// since brew bundle list does not say which kind a name is.
func listNames(text string) (map[string][]entryRef, error) {
	code := withoutComments(text)
	var words []string
	for _, word := range entryWords {
		if listKinds[word] != "" && (includes.MatchString(codeLines(text)) || regexp.MustCompile(`\b`+word+`\b`).MatchString(code)) {
			words = append(words, word)
		}
	}
	found, errs := make([][]entryRef, len(words)), make([]error, len(words))
	var wg sync.WaitGroup
	for i, word := range words {
		wg.Go(func() {
			out, stderr, status := run.SplitInput(strings.NewReader(text), "brew", "bundle", "list", listKinds[word], "--file=-")
			if status != 0 {
				errs[i] = errors.New(run.Failure("brew bundle list "+listKinds[word], stderr, status))
				return
			}
			for _, name := range strings.Split(out, "\n") {
				if name != "" {
					found[i] = append(found[i], entryRef{word, name})
				}
			}
		})
	}
	wg.Wait()
	byWord := map[string][]entryRef{}
	for i, word := range words {
		byWord[word] = found[i]
	}
	return byWord, errors.Join(errs...)
}

// inventory is both sides of what Homebrew manages, as the checks fill it in.
type inventory struct {
	onMac     *onMac
	installed []cask
	// described is what brew info says of the formulae named that are not
	// installed, and casks of the casks, by the name a Brewfile gives them.
	described []formula
	casks     map[string]cask
	// The entries each Brewfile lists, and those this Mac ignores.
	shared, local, ignored []entryRef
	mac, repo              map[string]*component.Entry
	order                  []string
	// storeID returns the ID the Brewfiles give an App Store app, or "".
	storeID func(name string) string
	// leavable is whether an entry can be left out of both Brewfiles.
	leavable func(entryRef) bool
	// unlisted are the IDs of what no Brewfile lists.
	unlisted map[string]bool
	shown    []component.Shown
}

// id returns an entry's ID, the same for each way to name it: a formula's
// name, or the one given when Homebrew can't describe it, a cask's token,
// and an App Store app's ID, or its name when no Brewfile gives its ID.
func (inv *inventory) id(e entryRef) string {
	name := strings.TrimPrefix(e.bundleName(), "homebrew/core/")
	switch e.word {
	case "brew":
		if f, ok := inv.onMac.find(e.name); ok {
			name = f.FullName
		} else if f, ok := findFormula(inv.described, e.name); ok {
			name = f.FullName
		}
	case "mas":
		if id := inv.storeID(e.name); id != "" {
			return storeAppID(id)
		}
	case "cask":
		for _, c := range inv.installed {
			if slices.Contains(c.OldTokens, name) {
				name = c.Token
			}
		}
		for listed, c := range inv.casks {
			if skipName(listed) == name {
				return e.word + ":" + c.Token
			}
		}
	}
	return e.word + ":" + name
}

// storeAppID is the ID of the App Store app with an App Store ID, which is no
// app's name.
func storeAppID(id string) string { return "mas-id:" + id }

// lookUp has id know the formulae and casks named that are not installed.
func (inv *inventory) lookUp(cs *census) {
	var names []string
	for _, e := range slices.Concat(inv.shared, inv.local, inv.ignored) {
		if _, installed := inv.onMac.find(e.name); e.word == "brew" && !installed && !slices.Contains(names, e.name) {
			names = append(names, e.name)
		}
	}
	if inv.onMac != nil {
		inv.described = inv.onMac.describe(names)
	}
	inv.casks = cs.infos
	if inv.casks == nil {
		// The census asks about none without an app that one may be of.
		inv.casks = caskInfos(slices.DeleteFunc(slices.Clone(cs.casks), func(name string) bool {
			return slices.ContainsFunc(inv.dumped(), func(b dumpBlock) bool { return b.entry.word == "cask" && skipName(b.entry.name) == skipName(name) })
		}))
	}
}

func (inv *inventory) macEntry(id string) *component.Entry {
	if inv.mac[id] == nil {
		inv.mac[id] = &component.Entry{ID: id}
		inv.order = append(inv.order, id)
	}
	return inv.mac[id]
}

func (inv *inventory) repoEntry(id string) *component.Entry {
	if inv.repo[id] == nil {
		inv.repo[id] = &component.Entry{ID: id}
		inv.macEntry(id)
	}
	return inv.repo[id]
}

// lists reports whether a Brewfile lists the entry, or this Mac ignores it.
func (inv *inventory) lists(e entryRef) bool {
	same := func(o entryRef) bool { return o.word == e.word && inv.id(o) == inv.id(e) }
	return slices.ContainsFunc(inv.shared, same) || slices.ContainsFunc(inv.local, same) || slices.ContainsFunc(inv.ignored, same)
}

// otherNames returns the listed entries that this Mac ignores under another
// name.
func (inv *inventory) otherNames() []entryRef {
	var out []entryRef
	for _, e := range slices.Concat(inv.shared, inv.local) {
		if !slices.ContainsFunc(inv.ignored, e.skippedAs) &&
			slices.ContainsFunc(inv.ignored, func(i entryRef) bool { return i.word == e.word && inv.id(i) == inv.id(e) }) {
			out = append(out, e)
		}
	}
	return out
}

// has is the value of something installed, or tapped, as declared.
const has = "installed"

// here returns this Mac's entry for e, as it is when this Mac has what e names.
func (inv *inventory) here(e entryRef) *component.Entry {
	m := inv.macEntry(inv.id(e))
	writable := slices.Contains(writableWords, e.word)
	m.Value, m.CanKeep, m.CanShare, m.Stays = has, writable, writable, e.word == "mas" || !writable
	if e.word == "brew" {
		if f, ok := inv.onMac.find(e.name); ok {
			m.Dependency, m.NeededBy = !inv.onMac.onRequest(f), inv.onMac.neededBy(f, inv.installed)
		}
	}
	return m
}

// addListed adds what the two Brewfiles list, each as this Mac has it unless
// unmet says otherwise.
func (inv *inventory) addListed(d declarations) {
	for _, e := range inv.shared {
		r := inv.repoEntry(inv.id(e))
		r.Value, r.Options = has, optionsOf(d.shared.lineAs(e))
		r.CanRemove, r.Ignore = slices.Contains(writableWords, e.word), inv.record(e)
		inv.here(e)
	}
	for _, e := range inv.local {
		m := inv.here(e)
		m.Exception = &component.Exception{
			As: component.AsLocal, Value: has, Options: optionsOf(d.local.lineAs(e)),
			Stuck: inv.repo[m.ID] == nil && !slices.Contains(writableWords, e.word),
		}
		m.Ignore = inv.record(e)
	}
	for _, b := range inv.dumped() {
		if m := inv.mac[inv.id(b.entry)]; m != nil {
			m.Options = optionsOf(b.lines[0])
		}
	}
}

// record is how ignoring a listed entry is recorded, or zero for one that
// could not be left out of the Brewfiles.
func (inv *inventory) record(e entryRef) component.Ignored {
	if !slices.Contains(writableWords, e.word) || !inv.leavable(e) {
		return component.Ignored{}
	}
	return ignored.Entry(e.word, e.name)
}

// lineAs returns the simple, top-level line that lists the entry under any
// name brew bundle takes for it, or "".
func (b *brewfile) lineAs(e entryRef) string {
	for i, line := range b.lines {
		if word, name, ok := simpleAnyEntry(line); ok && b.depth[i] == 0 && e.skippedAs(entryRef{word, name}) {
			return line
		}
	}
	return ""
}

func (inv *inventory) dumped() []dumpBlock {
	if inv.onMac == nil {
		return nil
	}
	return inv.onMac.dumped
}

// optionsOf returns the options of a simple single-line entry, as written.
func optionsOf(line string) string {
	m := anyEntryLine.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	code, _ := splitComment(m[4])
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(code), ","))
}

// addIgnored adds what this Mac ignores: entries by their own records, and
// those that an ignored app covers.
func (inv *inventory) addIgnored(d declarations, cs *census) {
	for _, e := range inv.ignored {
		inv.ignore(d, cs, e, ignored.Entry(e.word, e.name), false)
	}
	for _, r := range cs.ignored {
		id, ok := ignored.BundleID(r)
		if !ok || cs.isManaged(r) {
			continue
		}
		here := slices.ContainsFunc(cs.apps, func(a macApp) bool { return a.id == id })
		covered := cs.coveredBy(r)
		for _, e := range covered {
			inv.ignore(d, cs, e, r, here)
		}
		if len(covered) == 0 {
			m := inv.macEntry(r.Key)
			m.Value, m.Absent, m.Stays = has, !here, true
			m.Exception, m.Ignore = &component.Exception{As: component.AsIgnored}, r
		}
	}
}

// ignore adds an entry that this Mac ignores by record. appHere is whether
// that is an app's record, and this Mac has the app.
func (inv *inventory) ignore(d declarations, cs *census, e entryRef, record component.Ignored, appHere bool) {
	same := func(o entryRef) bool { return o.word == e.word && inv.id(o) == inv.id(e) }
	listed := slices.ContainsFunc(inv.shared, same) || slices.ContainsFunc(inv.local, same)
	m := inv.here(e)
	m.Exception, m.Ignore = &component.Exception{As: component.AsIgnored}, record
	m.Absent, m.Drifted = false, false
	if inv.isInstalled(e) {
		for _, b := range inv.dumped() {
			if inv.id(b.entry) == m.ID {
				m.Options = optionsOf(b.lines[0])
			}
		}
		// A tap in use is not untapped.
		m.Stays = m.Stays || e.word == "tap" && !listed && inv.tapInUse(e.canonical(), nil)
		return
	}
	found := cs.copiesFor(d, e)
	if found.own {
		if id := found.apps[0].storeID; !listed {
			// A new line needs the app's ID.
			m.CanKeep, m.CanShare = id != "", id != ""
			if id != "" {
				m.Options = "id: " + id
			}
		}
		return
	}
	m.Absent, m.Stays = !found.byHand && !appHere, true
	m.ByHand, m.CannotFollow = found.byHand, found.cannot
	if listed {
		m.Value = "not installed"
	}
	// Once a new line lists its cask, Homebrew takes the copy over.
	m.CanKeep, m.CanShare = found.byHand && !listed, found.byHand && !listed
}

// isInstalled reports whether Homebrew has what an entry names.
func (inv *inventory) isInstalled(e entryRef) bool {
	if e.word == "brew" {
		_, ok := inv.onMac.find(e.name)
		return ok
	}
	return slices.ContainsFunc(inv.dumped(), func(b dumpBlock) bool { return inv.id(b.entry) == inv.id(e) })
}

// unmet records that this Mac is not as item, which brew bundle check found,
// declares. absent is whether it lacks it, and keep and share whether what it
// has can be written to Brewfile.local and to the state repo.
func (inv *inventory) unmet(item component.Item, absent, keep, share bool) *component.Entry {
	id, e := item.Key, entryRef{}
	if word, name, ok := itemEntry(item); ok {
		e = entryRef{word, name}
		id = inv.id(e)
	}
	m := inv.macEntry(id)
	if inv.repo[id] == nil && (!item.Local || item.InsteadOf != nil) {
		r := inv.repoEntry(id)
		r.Value, r.CanRemove, r.Ignore = has, e.word != "", inv.record(e)
	}
	if item.Local && m.Exception == nil {
		m.Exception = &component.Exception{As: component.AsLocal, Value: has, Stuck: item.InsteadOf == nil && e.word == ""}
		m.Ignore = inv.record(e)
	}
	m.Value, m.Absent, m.Drifted, m.Stays = item.Current, absent, true, m.Stays || e.word == ""
	m.CanKeep, m.CanShare = keep, share
	inv.shown = append(inv.shown, component.Shown{ID: id, Item: item})
	return m
}

// addUnlisted adds an entry that this Mac has and no Brewfile lists.
func (inv *inventory) addUnlisted(m component.Entry, item component.Item) {
	e := inv.macEntry(m.ID)
	m.Value, m.CanKeep, m.CanShare = has, true, true
	*e = m
	inv.unlisted[m.ID] = true
	inv.shown = append(inv.shown, component.Shown{ID: m.ID, Item: item})
}

// unlistedCask returns the installed cask of the token given that no Brewfile
// lists, by the name its item has, or "" when there is none.
func (inv *inventory) unlistedCask(token string) string {
	for _, s := range inv.shown {
		if name, ok := caskOfItem(s.Item); ok && inv.unlisted[s.ID] && skipName(name) == token {
			return name
		}
	}
	return ""
}

// compare returns what comparing the two sides found: what no Brewfile
// lists, and the rest.
func (inv *inventory) compare() (unlisted, listed []component.Compared) {
	var mac, repo component.Inventory
	for _, id := range inv.order {
		mac = append(mac, *inv.mac[id])
		if r := inv.repo[id]; r != nil {
			repo = append(repo, *r)
		}
	}
	for _, item := range component.Compare(mac, repo) {
		if inv.unlisted[item.ID] {
			unlisted = append(unlisted, item)
		} else {
			listed = append(listed, item)
		}
	}
	return unlisted, listed
}

// tapInUse reports whether a listed or ignored package, or a dependency, comes
// from the tap.
func (inv *inventory) tapInUse(tap string, named []entryRef) bool {
	from := func(e entryRef) bool { return strings.EqualFold(tapOf(entryRef{e.word, e.canonical()}), tap) }
	if slices.ContainsFunc(named, from) || slices.ContainsFunc(inv.shared, from) || slices.ContainsFunc(inv.local, from) || slices.ContainsFunc(inv.ignored, from) {
		return true
	}
	return slices.ContainsFunc(inv.onMac.formulae, func(f formula) bool {
		return strings.EqualFold(f.Tap, tap) && (!inv.onMac.onRequest(f) || inv.lists(entryRef{"brew", f.FullName}))
	}) || slices.ContainsFunc(inv.dumped(), func(b dumpBlock) bool {
		return b.entry.word == "cask" && from(b.entry) && inv.lists(b.entry)
	})
}

// writableWords are the words of the entries macelium edits.
var writableWords = []string{"brew", "cask", "tap", "mas", "vscode"}
