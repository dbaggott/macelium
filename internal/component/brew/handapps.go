package brew

import (
	"encoding/json"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/versions"
)

// handApps adds an item for each cask that would install an app this Mac
// has that was installed by hand, no Brewfile names, and this Mac does not
// ignore. It fetches Homebrew's cask list at most daily (caskList.due), and
// only for an app its copy of the list gives no cask for.
func (c *Component) handApps(env *component.Env, inv *inventory, cs *census) {
	if cs.ownersUnknown != "" || cs.appdirElsewhere {
		return
	}
	var open []macApp
	for _, a := range cs.apps {
		// Without a bundle ID, an app can be neither ignored nor told from
		// another of its name.
		if a.id != "" && !strings.HasPrefix(a.id, "com.apple.") && a.byHand() && !cs.ignores(a) && !cs.names(a) {
			open = append(open, a)
		}
	}
	if len(open) == 0 {
		return
	}
	list, now := readCaskList(env.StateDir), time.Now()
	found, open := cs.match(open, list)
	if len(open) > 0 && list.due(now) {
		var changed bool
		if list, changed = fetchCaskList(env.StateDir, list, now, open); changed {
			more, _ := cs.match(open, list)
			found = append(found, more...)
		}
	}
	for _, m := range found {
		key := entry{"cask", m.cask.Token}.key()
		apps := cs.of(m.cask)
		// Another app of the same cask has its item, or is one the cask can't
		// take over.
		if _, have := c.takeOvers[key]; have || slices.ContainsFunc(apps, func(a macApp) bool { return !a.byHand() || cs.ignores(a) }) {
			continue
		}
		c.takeOvers[key] = takeOver{m.cask.Token, pathsOf(apps)}
		c.changesApps[key] = pathsOf(apps)
		c.keptOut[key] = keepOutCask(m.cask.Token)
		item := handItem(env, m, apps)
		if list.newFor(m.app, now) {
			item.News = "You already have " + appName(m.app.path) + ". It was newly added to Homebrew, which is why it's listed now."
		}
		inv.addUnlisted(component.Entry{
			ID: inv.id(entryRef{"cask", m.cask.Token}), Ignore: m.app.asIgnored(), ByHand: true, Stays: true,
		}, item)
	}
}

// handItem is the item for an app installed by hand, whose cask would
// install over apps. Once it is listed, Homebrew takes them over, or, when
// they are of another version, does what its question was answered.
func handItem(env *component.Env, m handMatch, apps []macApp) component.Item {
	item := newItem(env, entry{"cask", m.cask.Token}, "app "+appName(m.app.path)+" (cask "+m.cask.Token+")")
	item.Noun = component.App
	if !m.cask.AutoUpdates {
		added := item
		askIfDifferent(&added, apps, m.cask.Version)
		item.AddedQuestion, item.Replace = added.Question, added.Replace
	}
	// Adopting an app that only shares its file name with the cask's would
	// have a later upgrade replace it, so the operator sees what it is first.
	sure, _ := m.cask.namesID(m.app.id)
	item.Alone = item.AddedQuestion != "" || !sure
	item.Description = m.cask.Desc
	return item
}

// handMatch is an app installed by hand and the cask that would install it.
type handMatch struct {
	app  macApp
	cask cask
}

// match finds the cask of each of apps, as list and brew info say, and
// returns those with one, and those with none. An app whose cask a Brewfile
// names, though brew info could not say so, is neither.
func (cs *census) match(apps []macApp, list caskList) (found []handMatch, none []macApp) {
	var tokens []string
	candidates := map[string][]string{}
	for _, a := range apps {
		casks := list.casksOf(a)
		if slices.ContainsFunc(casks, cs.namesCask) {
			continue
		}
		candidates[a.path] = casks
		tokens = append(tokens, casks...)
	}
	slices.Sort(tokens)
	infos := caskInfos(slices.Compact(tokens))
	for _, a := range apps {
		casks, unlisted := candidates[a.path]
		if !unlisted {
			continue
		}
		var usable []cask
		for _, token := range casks {
			info, known := infos[token]
			if known && !info.Deprecated && !info.Disabled && runsHere(info.DependsOn) &&
				!slices.ContainsFunc(info.Conflicts.Cask, cs.isInstalled) && cs.installsOver(info, a) {
				usable = append(usable, info)
			}
		}
		if c, ok := chooseCask(usable, a.id); ok {
			found = append(found, handMatch{a, c})
		} else {
			none = append(none, a)
		}
	}
	return found, none
}

// chooseCask returns which of casks, each of which installs an app of the
// same file name, is the one of the app with a bundle ID, or none when it
// can't tell: the one that is no variant of another, as iterm2@beta is, or,
// of several, the one whose uninstall or zap names the ID. One whose
// uninstall and zap name only other apps is none.
func chooseCask(casks []cask, id string) (cask, bool) {
	variant := func(c cask) bool { return strings.Contains(c.Token, "@") }
	if plain := slices.DeleteFunc(slices.Clone(casks), variant); len(plain) > 0 {
		casks = plain
	}
	if len(casks) > 1 {
		casks = slices.DeleteFunc(slices.Clone(casks), func(c cask) bool {
			names, _ := c.namesID(id)
			return !names
		})
	}
	if len(casks) != 1 {
		return cask{}, false
	}
	names, others := casks[0].namesID(id)
	return casks[0], names || !others
}

// bundleID is a bundle ID in a cask's uninstall or zap, which a file's name
// may carry on from, as in com.example.app.plist or com.example.*.
var bundleID = regexp.MustCompile(`[A-Za-z][A-Za-z0-9-]*(?:\.[A-Za-z0-9_-]+)+(?:\.?\*)?`)

// reverseDomain is what a bundle ID in a file's name starts with, which
// tells it from any other name with dots in it.
var reverseDomain = regexp.MustCompile(`^(?:[a-z]{2,3}|info|dev|app|group|name|tech)\.[^.]+\.`)

// namesID reports whether the cask's uninstall or zap names the app with the
// bundle ID id, or a part of it, such as its helper, and whether they name
// any other app but Apple's.
func (c cask) namesID(id string) (names, others bool) {
	id = strings.ToLower(id)
	var visit func(v any, isID bool)
	visit = func(v any, isID bool) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				visit(e, isID)
			}
		case map[string]any:
			for key, e := range v {
				visit(e, key == "quit" || key == "signal")
			}
		case string:
			for _, part := range strings.Split(strings.ToLower(v), "/") {
				for _, found := range bundleID.FindAllString(part, -1) {
					prefix, glob := strings.CutSuffix(found, "*")
					switch {
					case found == id, strings.HasPrefix(found, id+"."), strings.HasSuffix(found, "."+id), strings.Contains(found, "."+id+"."):
						names = true
					case glob && strings.HasPrefix(id, prefix):
						// com.example.* covers all of a developer's apps, which
						// says nothing of this one.
						names = names || !strings.HasSuffix(prefix, ".")
					case strings.HasPrefix(found, "com.apple."):
					case isID && strings.Contains(found, "."), reverseDomain.MatchString(found):
						others = true
					}
				}
			}
		}
	}
	for _, artifact := range c.Artifacts {
		for _, stanza := range []string{"uninstall", "zap"} {
			var v any
			if json.Unmarshal(artifact[stanza], &v) == nil {
				visit(v, false)
			}
		}
	}
	return names, others
}

// runsHere reports whether this Mac meets what a cask's depends_on says of
// its macOS and its processor.
func runsHere(dependsOn json.RawMessage) bool {
	var needs struct {
		MacOS   map[string][]string `json:"macos"`
		Maximum map[string][]string `json:"maximum_macos"`
		Arch    []struct {
			Type string `json:"type"`
		} `json:"arch"`
	}
	if len(dependsOn) == 0 {
		return true
	}
	if json.Unmarshal(dependsOn, &needs) != nil {
		return false
	}
	arch := map[string]string{"arm64": "arm", "amd64": "intel"}[runtime.GOARCH]
	if len(needs.Arch) > 0 && !slices.ContainsFunc(needs.Arch, func(a struct {
		Type string `json:"type"`
	}) bool {
		return a.Type == arch
	}) {
		return false
	}
	if len(needs.MacOS)+len(needs.Maximum) == 0 {
		return true
	}
	version, _ := run.Output("sw_vers", "-productVersion")
	return meetsMacOS(version, needs.MacOS) && meetsMacOS(version, needs.Maximum)
}

// meetsMacOS reports whether a macOS version meets needs, versions by the
// comparison it has to pass with one of them. A version such as 15 stands
// for each of its releases.
func meetsMacOS(version string, needs map[string][]string) bool {
	for comparison, listed := range needs {
		if !slices.ContainsFunc(listed, func(v string) bool {
			parts := strings.Split(version, ".")
			release := strings.Join(parts[:min(len(parts), strings.Count(v, ".")+1)], ".")
			order, ok := versions.Compare(release, v)
			switch comparison {
			case ">=":
				return ok && order >= 0
			case "<=":
				return ok && order <= 0
			case "==":
				return ok && order == 0
			}
			return false
		}) {
			return false
		}
	}
	return true
}
