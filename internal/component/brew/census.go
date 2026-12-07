package brew

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// An app can come from a cask, from the App Store or by hand, and a Brewfile
// can list it as a cask or as an App Store app. The census knows both sides
// of each app in Applications, so that every check about an app gives it one
// answer.

// macApp is an app in Applications: its path, its bundle ID, or "", whether
// it has an App Store receipt, its App Store ID, or "" when Spotlight does
// not give it, and the installed cask that provides it, or "". One with
// neither a receipt nor a cask was installed by hand.
type macApp struct {
	path, id string
	receipt  bool
	storeID  string
	cask     string
}

func (a macApp) byHand() bool { return !a.receipt && a.cask == "" }

// named reports whether name, ignoring case, is the app's, or is what the
// writer makes of it in a Brewfile.
func (a macApp) named(name string) bool {
	own := appName(a.path)
	return strings.EqualFold(own, name) || strings.EqualFold(storeName(own), name)
}

// asIgnored is how the app, which has a bundle ID, is recorded when it is
// ignored.
func (a macApp) asIgnored() component.Ignored {
	return ignored.App(a.id, appName(a.path))
}

// macApps are the apps in Applications, and the casks installed, or why brew
// info could not say.
type macApps struct {
	apps          []macApp
	installed     []cask
	ownersUnknown string
}

func findApps() macApps {
	var m macApps
	files, _ := os.ReadDir(Applications)
	for _, f := range files {
		path := filepath.Join(Applications, f.Name())
		if !strings.HasSuffix(f.Name(), ".app") || !paths.IsDir(path) {
			continue
		}
		a := macApp{path: path, id: plistValue(path, "CFBundleIdentifier"), receipt: paths.Exists(filepath.Join(path, "Contents/_MASReceipt"))}
		if a.receipt {
			id, status := run.Output("mdls", "-raw", "-name", "kMDItemAppStoreAdamID", path)
			if status == 0 && appID.MatchString(id) {
				a.storeID = id
			}
		}
		m.apps = append(m.apps, a)
	}
	if len(m.apps) == 0 {
		return m
	}
	m.installed, m.ownersUnknown = caskInfo("--installed")
	for _, c := range m.installed {
		for _, bundle := range c.bundles() {
			for i := range m.apps {
				if strings.EqualFold(filepath.Base(m.apps[i].path), bundle) {
					m.apps[i].cask = c.Token
				}
			}
		}
	}
	return m
}

// of returns the apps that cask c, which Homebrew has not installed, would
// install over.
func (m macApps) of(c cask) []macApp {
	var apps []macApp
	for _, path := range c.appsHere() {
		for _, a := range m.apps {
			if strings.EqualFold(a.path, path) {
				apps = append(apps, a)
			}
		}
	}
	return apps
}

// installsOver reports whether cask c would install over the app.
func (m macApps) installsOver(c cask, a macApp) bool {
	return slices.ContainsFunc(m.of(c), func(o macApp) bool { return o.path == a.path })
}

// ignores reports whether the app is recorded as ignored, however this Mac
// got it.
func (cs *census) ignores(a macApp) bool {
	return a.id != "" && slices.ContainsFunc(cs.ignored, func(r component.Ignored) bool { return r.Key == a.asIgnored().Key })
}

// masEntry is a Brewfile's App Store app: its name, and its ID, or "" when
// the Brewfile's text does not give it.
type masEntry struct{ name, id string }

// census is macApps with what this Mac ignores, and what the two Brewfiles,
// and this Mac's ignored entries, name.
type census struct {
	macApps
	ignored []component.Ignored
	// code is the Brewfiles' text without its comments, and ruby its lines
	// that start no entry, which may list one in a way only Ruby reads.
	code, ruby string
	casks      []string
	mas        []masEntry
	// infos is what brew info says of each of casks not installed, by the
	// name a Brewfile gives it.
	infos map[string]cask
	// lookedUp are the casks brew info was asked about, by that name.
	lookedUp map[string]bool
	// appdirElsewhere is whether casks may install apps in a folder other
	// than /Applications, where an app there is in no cask's way.
	appdirElsewhere bool
}

// masLine is an App Store app's entry: its quoted name, and its ID.
var masLine = regexp.MustCompile(`(?m)(?:^|[\s;{])mas[\s(]+(?:"([^"]*)"|'([^']*)')\s*,\s*(?:id:|:id\s*=>)\s*([0-9_]+)`)

// infoName is a cask's name that brew info can take, not one Ruby completes.
var infoName = regexp.MustCompile(`^[A-Za-z0-9][\w@.+/-]*$`)

// takeCensus counts this Mac's apps, and what brewfiles, listedText's, names
// of them.
func takeCensus(env *component.Env, brewfiles string) *census {
	cs := &census{macApps: findApps(), code: withoutComments(brewfiles)}
	// A record that can't be read fails the checks before this.
	cs.ignored, _ = ignored.Read(env.Home)
	var ruby []string
	for _, line := range strings.Split(brewfiles, "\n") {
		m := anyEntryLine.FindStringSubmatch(line)
		// On a line that is no entry's own, it is cask_args', for them all.
		if _, _, entry := simpleAnyEntry(line); !entry && appsElsewhere(line) {
			cs.appdirElsewhere = true
		}
		switch {
		case m == nil:
			code, _ := splitComment(line)
			ruby = append(ruby, code)
		case m[1] == "cask":
			cs.addCask(m[2] + m[3])
		}
	}
	cs.ruby = strings.Join(ruby, "\n")
	for _, m := range masLine.FindAllStringSubmatch(cs.code, -1) {
		cs.mas = append(cs.mas, masEntry{m[1] + m[2], strings.ReplaceAll(m[3], "_", "")})
	}
	if len(cs.apps) == 0 && cs.recordsApps() {
		cs.installed, cs.ownersUnknown = caskInfo("--installed")
	}
	cs.lookUpCasks()
	return cs
}

// addMissing adds the entries brew bundle check found missing, which name
// those only Ruby reads.
func (cs *census) addMissing(missing []component.Item) {
	for _, item := range missing {
		word, name, ok := itemEntry(item)
		switch {
		case ok && word == "cask":
			cs.addCask(name)
		case ok && word == "mas" && cs.masID(name) == "":
			cs.mas = append(cs.mas, masEntry{name, ""})
		}
	}
	cs.lookUpCasks()
}

func (cs *census) addCask(name string) {
	if infoName.MatchString(name) && !slices.Contains(cs.casks, name) {
		cs.casks = append(cs.casks, name)
	}
}

// lookUpCasks fills infos for the casks not asked about yet, when there is an
// app, here or recorded, that one may be of.
func (cs *census) lookUpCasks() {
	if len(cs.apps) == 0 && !cs.recordsApps() {
		return
	}
	if cs.infos == nil {
		cs.infos, cs.lookedUp = map[string]cask{}, map[string]bool{}
	}
	names := slices.DeleteFunc(slices.Clone(cs.casks), func(name string) bool { return cs.lookedUp[name] || cs.isInstalled(name) })
	for _, name := range names {
		cs.lookedUp[name] = true
	}
	maps.Copy(cs.infos, caskInfos(names))
}

// recordsApps reports whether this Mac ignores any app.
func (cs *census) recordsApps() bool {
	return slices.ContainsFunc(cs.ignored, func(r component.Ignored) bool { _, ok := ignored.BundleID(r); return ok })
}

// isOf reports whether the cask installs the app recorded as r: an app of its
// name, or the only app that its uninstall quits.
func (c cask) isOf(r component.Ignored) bool {
	if slices.ContainsFunc(c.bundles(), func(bundle string) bool { return strings.EqualFold(appName(bundle), r.Name) }) {
		return true
	}
	id, _ := ignored.BundleID(r)
	quits := c.quits()
	return slices.ContainsFunc(quits, func(q string) bool { return strings.EqualFold(q, id) }) &&
		// A helper of the app's own has an ID that carries on from the app's.
		!slices.ContainsFunc(quits, func(q string) bool {
			return !strings.HasPrefix(strings.ToLower(q)+".", strings.ToLower(id)+".")
		})
}

// quits returns the bundle IDs the cask's uninstall quits.
func (c cask) quits() []string {
	var ids []string
	for _, artifact := range c.Artifacts {
		var stanzas []struct {
			Quit json.RawMessage `json:"quit"`
		}
		_ = json.Unmarshal(artifact["uninstall"], &stanzas)
		for _, stanza := range stanzas {
			var one string
			var several []string
			if json.Unmarshal(stanza.Quit, &one) == nil && one != "" {
				ids = append(ids, one)
			} else if json.Unmarshal(stanza.Quit, &several) == nil {
				ids = append(ids, several...)
			}
		}
	}
	return ids
}

// ignoredCopy returns the name of an ignored app that this Mac has and no
// installed cask provides, or "".
func (cs *census) ignoredCopy() string {
	for _, a := range cs.apps {
		if a.cask == "" && cs.ignores(a) {
			return appName(a.path)
		}
	}
	return ""
}

// coveredEntries returns the listed casks and App Store apps that a recorded
// app covers.
func (cs *census) coveredEntries() []entryRef {
	var covered []entryRef
	for _, r := range cs.ignored {
		if _, ok := ignored.BundleID(r); ok {
			covered = append(covered, cs.coveredBy(r)...)
		}
	}
	return covered
}

// copiesOf returns the copies this Mac has of the app recorded as r.
func (cs *census) copiesOf(r component.Ignored) []macApp {
	id, _ := ignored.BundleID(r)
	var here []macApp
	for _, a := range cs.apps {
		if a.id == id {
			here = append(here, a)
		}
	}
	return here
}

// isManaged reports whether an installed cask provides the app recorded as r,
// which leaves the record with no effect.
func (cs *census) isManaged(r component.Ignored) bool {
	here := cs.copiesOf(r)
	return slices.ContainsFunc(here, func(a macApp) bool { return a.cask != "" }) ||
		len(here) == 0 && slices.ContainsFunc(cs.installed, func(c cask) bool { return c.isOf(r) })
}

// coveredBy returns the listed casks and App Store apps that the app recorded
// as r covers: those that are the app's, unless an installed cask provides it.
func (cs *census) coveredBy(r component.Ignored) []entryRef {
	if cs.isManaged(r) {
		return nil
	}
	here := cs.copiesOf(r)
	var covered []entryRef
	for _, name := range cs.casks {
		info, known := cs.infos[name]
		if known && info.Installed == nil && (info.isOf(r) || slices.ContainsFunc(here, func(a macApp) bool { return cs.installsOver(info, a) })) {
			covered = append(covered, entryRef{"cask", name})
		}
	}
	if len(here) == 0 {
		here = []macApp{{path: r.Name}}
	}
	for _, e := range cs.mas {
		if slices.ContainsFunc(here, func(a macApp) bool {
			if a.storeID != "" && e.id != "" {
				return a.storeID == e.id
			}
			return a.named(e.name)
		}) {
			covered = append(covered, entryRef{"mas", e.name})
		}
	}
	return covered
}

// recordsOf returns the keys of the recorded apps that the installed cask
// named provides.
func (cs *census) recordsOf(name string) []string {
	var keys []string
	for _, r := range cs.ignored {
		id, ok := ignored.BundleID(r)
		if ok && (slices.ContainsFunc(cs.apps, func(a macApp) bool { return a.id == id && a.cask == skipName(name) }) ||
			slices.ContainsFunc(cs.installed, func(c cask) bool { return c.Token == skipName(name) && c.isOf(r) })) {
			keys = append(keys, r.Key)
		}
	}
	return keys
}

// isInstalled reports whether Homebrew has installed the cask named.
func (cs *census) isInstalled(name string) bool {
	return slices.ContainsFunc(cs.installed, func(c cask) bool { return c.Token == skipName(name) })
}

// masID returns the ID the Brewfiles give the App Store app named, or "".
func (cs *census) masID(name string) string {
	for _, e := range cs.mas {
		if e.name == name {
			return e.id
		}
	}
	return ""
}

// listsStoreID reports whether the Brewfiles hold an App Store ID, anywhere
// in their Ruby.
func (cs *census) listsStoreID(id string) bool {
	return regexp.MustCompile(`\b` + id + `\b`).MatchString(digitSeparator.ReplaceAllString(cs.code, "$1$2"))
}

// names reports whether a Brewfile names the app in any form but the
// installed cask that provides it: a cask that would install it, or its App
// Store entry. An App Store copy is that entry's by its ID, or by the name
// this Mac ignores the entry under, and any other copy by its name.
func (cs *census) names(a macApp) bool {
	for _, info := range cs.infos {
		if cs.installsOver(info, a) {
			return true
		}
	}
	ignoredEntry := slices.ContainsFunc(entriesOf(cs.ignored), func(e entryRef) bool { return e.word == "mas" && a.named(e.name) })
	if ignoredEntry || a.storeID != "" && cs.listsStoreID(a.storeID) {
		return true
	}
	return (a.storeID == "" || a.cask != "") && slices.ContainsFunc(cs.mas, func(e masEntry) bool { return a.named(e.name) })
}

// tapPrefix is the tap in a tapped name.
var tapPrefix = regexp.MustCompile(`\b[\w.-]+/[\w.-]+/`)

// namesCask reports whether a Brewfile names a cask, given without its tap.
func (cs *census) namesCask(token string) bool {
	return slices.ContainsFunc(cs.casks, func(name string) bool { return skipName(name) == token }) ||
		wholeName(token).MatchString(tapPrefix.ReplaceAllString(cs.ruby, ""))
}

// storeEntryApp returns the app this Mac has of the App Store entry named,
// when it has one, and whether that is the App Store's own copy.
func (cs *census) storeEntryApp(name string) (a macApp, own, ok bool) {
	id := cs.masID(name)
	for _, a := range cs.apps {
		if id != "" && a.storeID == id {
			return a, true, true
		}
	}
	for _, a := range cs.apps {
		switch {
		case !a.named(name):
		case a.receipt && (id == "" || a.storeID == ""):
			return a, true, true
		case a.receipt && a.cask == "":
			// Another App Store app of the same name.
		default:
			return a, false, true
		}
	}
	return macApp{}, false, false
}
