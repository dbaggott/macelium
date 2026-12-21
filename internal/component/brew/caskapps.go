package brew

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// Applications is the folder casks install apps in. The test build replaces
// it.
var Applications = "/Applications"

var _ component.AppChanger = (*Component)(nil)

// ChangesApps returns the apps installed by hand that Homebrew takes over or
// replaces for item, a missing cask, or one an app found was matched to.
func (c *Component) ChangesApps(item component.Item) []string { return c.changesApps[item.Key] }

// cask is what brew info says of a cask: its name without its tap, its old
// names, its description, its newest version, whether its app updates itself, whether
// Homebrew is dropping it, what it needs of this Mac, the casks it can't be
// installed beside, the version installed, or nil, and its artifacts.
type cask struct {
	Token       string          `json:"token"`
	OldTokens   []string        `json:"old_tokens"`
	Desc        string          `json:"desc"`
	Version     string          `json:"version"`
	AutoUpdates bool            `json:"auto_updates"`
	Deprecated  bool            `json:"deprecated"`
	Disabled    bool            `json:"disabled"`
	DependsOn   json.RawMessage `json:"depends_on"`
	Conflicts   struct {
		Cask []string `json:"cask"`
	} `json:"conflicts_with"`
	Installed *string                      `json:"installed"`
	Artifacts []map[string]json.RawMessage `json:"artifacts"`
}

// bundles returns the names of the app bundles the cask installs.
func (c cask) bundles() []string {
	var bundles []string
	for _, artifact := range c.Artifacts {
		if bundle := appBundle(artifact); bundle != "" {
			bundles = append(bundles, bundle)
		}
	}
	return bundles
}

// appsHere returns the path of each app in Applications that the cask would
// install, or none once Homebrew has installed it.
func (c cask) appsHere() []string {
	if c.Installed != nil {
		return nil
	}
	var apps []string
	for _, bundle := range c.bundlesInApplications() {
		if path := filepath.Join(Applications, bundle); paths.IsDir(path) {
			apps = append(apps, path)
		}
	}
	return apps
}

// bundlesInApplications returns the names of the app bundles the cask
// installs in /Applications itself.
func (c cask) bundlesInApplications() []string {
	var bundles []string
	for _, artifact := range c.Artifacts {
		bundle := appBundle(artifact)
		// Where the app would go, which HOMEBREW_CASK_OPTS can change.
		var target string
		_ = json.Unmarshal(artifact["target"], &target)
		if bundle != "" && (target == "" || filepath.Dir(target) == "/Applications") {
			bundles = append(bundles, bundle)
		}
	}
	return bundles
}

// needsSudo reports whether installing the cask runs sudo: it installs a .pkg,
// or runs an installer that asks for sudo.
func (c cask) needsSudo() bool {
	return slices.ContainsFunc(c.Artifacts, func(artifact map[string]json.RawMessage) bool {
		if _, ok := artifact["pkg"]; ok {
			return true
		}
		var installers []struct {
			Script struct {
				Sudo bool `json:"sudo"`
			} `json:"script"`
		}
		if json.Unmarshal(artifact["installer"], &installers) != nil {
			return false
		}
		for _, installer := range installers {
			if installer.Script.Sudo {
				return true
			}
		}
		return false
	})
}

var _ component.PasswordAsker = (*Component)(nil)

// AsksPassword returns the items of decisions that Restore installs first,
// since they ask for a password.
func (c *Component) AsksPassword(decisions []component.Decision) []component.Item {
	return c.needsPassword(c.restoring(decisions))
}

// needsPassword returns those of items whose install or upgrade is known to
// use sudo: an App Store app, which mas installs as root, and a cask that
// needsSudo.
func (c *Component) needsPassword(items []component.Item) []component.Item {
	var casks []string
	for _, item := range items {
		if word, name, ok := itemEntry(item); ok && word == "cask" {
			casks = append(casks, name)
		}
	}
	infos := c.describe(casks)
	return slices.DeleteFunc(slices.Clone(items), func(item component.Item) bool {
		word, name, ok := itemEntry(item)
		return !ok || word != "mas" && (word != "cask" || !infos[name].needsSudo())
	})
}

// describe returns what brew info says of each of the casks named, by name,
// asking only about those the last Check and an earlier call did not.
func (c *Component) describe(names []string) map[string]cask {
	if c.described == nil {
		c.described = map[string]cask{}
	}
	var unknown []string
	for _, name := range names {
		if _, ok := c.described[name]; ok || !infoName.MatchString(name) {
			continue
		}
		if c.cs != nil {
			if info, ok := c.cs.infos[name]; ok {
				c.described[name] = info
				continue
			}
		}
		unknown = append(unknown, name)
	}
	found := caskInfos(unknown)
	for _, name := range unknown {
		c.described[name] = found[name]
	}
	infos := map[string]cask{}
	for _, name := range names {
		infos[name] = c.described[name]
	}
	return infos
}

// unavailableCask is brew info's error for a name it does not know, which
// fails the call for every cask named.
var unavailableCask = regexp.MustCompile(`Cask '([^']+)' is unavailable`)

// caskInfos returns what brew info says of each of names it knows, by name.
// A tap's cask is looked up on its own, since a tap not yet tapped or
// trusted fails the call.
func caskInfos(names []string) map[string]cask {
	infos := map[string]cask{}
	alone := func(name string) {
		if one, _ := caskInfo(name); len(one) == 1 {
			infos[name] = one[0]
		}
	}
	var together []string
	for _, name := range names {
		if strings.Contains(name, "/") {
			alone(name)
		} else {
			together = append(together, name)
		}
	}
	for len(together) > 0 {
		all, why := caskInfo(together...)
		if why == "" {
			for _, name := range together {
				if i := slices.IndexFunc(all, func(c cask) bool { return c.Token == name }); i >= 0 {
					infos[name] = all[i]
				} else {
					// A cask's old name is answered under its new one, once
					// when both are named.
					alone(name)
				}
			}
			break
		}
		m := unavailableCask.FindStringSubmatch(why)
		if m == nil || !slices.Contains(together, m[1]) {
			// One that fails the call for another reason leaves the others to
			// be answered.
			for _, name := range together {
				alone(name)
			}
			break
		}
		together = slices.DeleteFunc(together, func(name string) bool { return name == m[1] })
	}
	return infos
}

// caskInfo returns what brew info says of the casks args name, or why it
// could not say.
func caskInfo(args ...string) ([]cask, string) {
	out, errs, status := run.Split("brew", append([]string{"info", "--cask", "--json=v2"}, args...)...)
	if status != 0 {
		if errs != "" {
			return nil, errs
		}
		return nil, run.Failure("brew info --cask --json=v2", "", status)
	}
	var parsed struct {
		Casks []cask `json:"casks"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		return nil, "brew info printed no JSON: " + err.Error()
	}
	return parsed.Casks, ""
}

// leftovers returns the apps this Mac has of the casks and App Store entries
// that items, missing ones, no longer declare, less an app that a Brewfile still names, or an
// entry this Mac ignores, that an installed cask provides, as a cask's beta
// may, or that has no bundle ID to record it by.
func (c *Component) leftovers(env *component.Env, items []component.Item) ([]component.Ignored, error) {
	listed, err := listedText(env)
	if err != nil {
		return nil, err
	}
	var casks []cask
	var apps []macApp
	var failed []error
	for _, item := range items {
		word, name, ok := itemEntry(item)
		if !ok || mentions(listed, entryRef{word, name}) {
			continue
		}
		if a, found := c.entryApps[item.Key]; found {
			apps = append(apps, a)
		}
		if word != "cask" {
			continue
		}
		// Each on its own, since one that fails fails the call for them all.
		// A cask Homebrew no longer has, which may be why its line was
		// removed, has no app to find.
		found, why := caskInfo(name)
		if why != "" && !strings.Contains(why, "is unavailable") {
			failed = append(failed, errors.New(why))
		}
		for _, info := range found {
			if len(info.appsHere()) > 0 {
				casks = append(casks, info)
			}
		}
	}
	if len(casks)+len(apps) == 0 {
		return nil, errors.Join(failed...)
	}
	cs := takeCensus(env, listed)
	if cs.ownersUnknown != "" {
		return nil, errors.Join(append(failed, errors.New(cs.ownersUnknown))...)
	}
	for _, info := range casks {
		apps = append(apps, cs.of(info)...)
	}
	var out []component.Ignored
	for _, a := range apps {
		if a.id != "" && a.cask == "" && !cs.names(a) {
			out = append(out, a.asIgnored())
		}
	}
	return out, errors.Join(failed...)
}
