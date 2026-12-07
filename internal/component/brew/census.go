package brew

import (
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

// asIgnored is how the app is recorded when it is ignored: by its bundle ID,
// or by its App Store ID without one, or zero with neither.
func (a macApp) asIgnored() component.Ignored {
	switch {
	case a.id != "":
		return component.Ignored{Key: appKey + a.id, Name: appName(a.path)}
	case a.storeID != "":
		return component.Ignored{Key: masKey + a.storeID, Name: appName(a.path)}
	}
	return component.Ignored{}
}

// macApps are the apps in Applications, the casks installed, or why brew
// info could not say, and what this Mac ignores.
type macApps struct {
	apps          []macApp
	installed     []cask
	ownersUnknown string
	ignored       []component.Ignored
}

func findApps(home string) macApps {
	var m macApps
	// apply and plan warn of a record they can't read.
	m.ignored, _ = ignored.Read(home)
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

// ignores reports whether this Mac ignores the app: by its bundle ID, by its
// App Store ID, or, for a copy without one, by the name an App Store app was
// ignored under.
func (m macApps) ignores(a macApp) bool {
	return slices.ContainsFunc(m.ignored, func(r component.Ignored) bool {
		storeID, store := strings.CutPrefix(r.Key, masKey)
		switch {
		case !store:
			return a.id != "" && r.Key == appKey+a.id
		case a.storeID != "":
			return storeID == a.storeID
		}
		return a.named(r.Name)
	})
}

// masEntry is a Brewfile's App Store app: its name, and its ID, or "" when
// the Brewfile's text does not give it.
type masEntry struct{ name, id string }

// census is macApps with what the two Brewfiles, excluded entries included,
// name.
type census struct {
	macApps
	// code is the Brewfiles' text without its comments, and ruby its lines
	// that start no entry, which may list one in a way only Ruby reads.
	code, ruby string
	casks      []string
	mas        []masEntry
	// excludedMas are the names of the App Store apps Brewfile.exclude names.
	excludedMas []string
	// infos is what brew info says of each of casks not installed, by the
	// name a Brewfile gives it.
	infos map[string]cask
	// appdirElsewhere is whether casks may install apps in a folder other
	// than /Applications, where an app there is in no cask's way.
	appdirElsewhere bool
}

// masLine is an App Store app's entry: its quoted name, and its ID.
var masLine = regexp.MustCompile(`(?m)(?:^|[\s;{])mas[\s(]+(?:"([^"]*)"|'([^']*)')\s*,\s*(?:id:|:id\s*=>)\s*([0-9_]+)`)

// infoName is a cask's name that brew info can take, not one Ruby completes.
var infoName = regexp.MustCompile(`^[A-Za-z0-9][\w@.+/-]*$`)

// takeCensus counts this Mac's apps, and what brewfiles, the text of the two
// Brewfiles with what this Mac excludes, names of them. missing are the
// entries brew bundle check found missing, which name those only Ruby reads.
func takeCensus(env *component.Env, brewfiles string, missing []component.Item) *census {
	cs := &census{macApps: findApps(env.Home), code: withoutComments(brewfiles)}
	var ruby []string
	addCask := func(name string) {
		if infoName.MatchString(name) && !slices.Contains(cs.casks, name) {
			cs.casks = append(cs.casks, name)
		}
	}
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
			addCask(m[2] + m[3])
		}
	}
	cs.ruby = strings.Join(ruby, "\n")
	for _, m := range masLine.FindAllStringSubmatch(cs.code, -1) {
		cs.mas = append(cs.mas, masEntry{m[1] + m[2], strings.ReplaceAll(m[3], "_", "")})
	}
	for _, item := range missing {
		word, name, ok := itemEntry(item)
		switch {
		case ok && word == "cask":
			addCask(name)
		case ok && word == "mas" && cs.masID(name) == "":
			cs.mas = append(cs.mas, masEntry{name, ""})
		}
	}
	// A bad exclusion file fails the checks before this.
	exclusions, _ := readExclusions(ExcludeFile(env.Home))
	for _, e := range exclusions {
		if e.kind == "mas" {
			cs.excludedMas = append(cs.excludedMas, e.name)
		}
	}
	if len(cs.apps) > 0 {
		cs.infos = caskInfos(slices.DeleteFunc(slices.Clone(cs.casks), cs.isInstalled))
	}
	return cs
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
// Brewfile.exclude gives it, and any other copy by its name.
func (cs *census) names(a macApp) bool {
	for _, info := range cs.infos {
		if cs.installsOver(info, a) {
			return true
		}
	}
	if a.storeID != "" && (cs.listsStoreID(a.storeID) || slices.ContainsFunc(cs.excludedMas, a.named)) {
		return true
	}
	return (a.storeID == "" || a.cask != "") && slices.ContainsFunc(cs.mas, func(e masEntry) bool { return a.named(e.name) })
}

// namesCask reports whether a Brewfile names a cask, given without its tap.
func (cs *census) namesCask(token string) bool {
	return slices.ContainsFunc(cs.casks, func(name string) bool { return skipName(name) == token }) ||
		wholeName(token).MatchString(cs.ruby)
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
