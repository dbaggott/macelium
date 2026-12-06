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

// AppsToAdopt returns the path of each app in Applications that Homebrew
// would take over for one of casks, or why brew info could not say: an app
// the cask installs, while Homebrew has installed neither that cask nor
// another that provides the app.
func AppsToAdopt(casks []string) ([]string, string) {
	apps, why := appsOf(casks)
	if len(apps) == 0 {
		return nil, why
	}
	// When brew info can't say whose an app is, it counts as no cask's.
	owners, _ := installedApps()
	return slices.DeleteFunc(apps, func(app string) bool { return owners[filepath.Base(app)] != "" }), why
}

// appsOf returns the path of each app in Applications that one of casks
// would install, while Homebrew has not installed that cask, or why brew
// info could not say.
func appsOf(casks []string) ([]string, string) {
	if len(casks) == 0 {
		return nil, ""
	}
	infos, why := caskInfo(casks...)
	var apps []string
	for _, c := range infos {
		apps = append(apps, c.appsHere()...)
	}
	return apps, why
}

// cask is what brew info says of a cask: its name without its tap,
// its newest version, whether its app updates itself, the version
// installed, or nil, and its artifacts.
type cask struct {
	Token       string                       `json:"token"`
	Version     string                       `json:"version"`
	AutoUpdates bool                         `json:"auto_updates"`
	Installed   *string                      `json:"installed"`
	Artifacts   []map[string]json.RawMessage `json:"artifacts"`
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
	for _, artifact := range c.Artifacts {
		bundle := appBundle(artifact)
		// Where the app would go, which HOMEBREW_CASK_OPTS can change.
		var target string
		_ = json.Unmarshal(artifact["target"], &target)
		if bundle == "" || target != "" && filepath.Dir(target) != "/Applications" {
			continue
		}
		if path := filepath.Join(Applications, bundle); paths.IsDir(path) {
			apps = append(apps, path)
		}
	}
	return apps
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
				} else if len(all) == len(together) {
					// A cask's old name is answered under its new one.
					alone(name)
				}
			}
			break
		}
		m := unavailableCask.FindStringSubmatch(why)
		if m == nil || !slices.Contains(together, m[1]) {
			break
		}
		together = slices.DeleteFunc(together, func(name string) bool { return name == m[1] })
	}
	return infos
}

// installedApps returns the installed cask that provides each app bundle, by
// the bundle's name, or why brew info could not say.
func installedApps() (map[string]string, string) {
	installed, why := caskInfo("--installed")
	owners := map[string]string{}
	for _, c := range installed {
		for _, bundle := range c.bundles() {
			owners[bundle] = c.Token
		}
	}
	return owners, why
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

// ignoredApp returns how an app is ignored: by its bundle ID, under its
// name. ok is false for an app with no bundle ID.
func ignoredApp(path string) (component.Ignored, bool) {
	id := plistValue(path, "CFBundleIdentifier")
	return component.Ignored{Key: appKey + id, Name: appName(path)}, id != ""
}

var _ component.LeftoverFinder = (*Component)(nil)

// Leftovers returns the apps this Mac has of the missing casks among items
// that neither Brewfile names any longer, less an app another installed cask
// installs, as a cask's beta may.
func (c *Component) Leftovers(env *component.Env, items []component.Item) ([]component.Ignored, error) {
	shared, err := component.ReadText(env.Brewfile)
	if err != nil {
		return nil, err
	}
	local, err := component.ReadText(LocalBrewfile(env.Home))
	if err != nil {
		return nil, err
	}
	var apps []string
	var failed []error
	for _, item := range items {
		word, name, ok := itemEntry(item)
		e := entryRef{word, name}
		if !ok || word != "cask" || item.Kind != component.Missing || mentions(shared, e) || mentions(local, e) {
			continue
		}
		// Each on its own, since one that fails fails the call for them all.
		// A cask Homebrew no longer has, which may be why its line was
		// removed, has no app to find.
		found, why := appsOf([]string{name})
		if why != "" && !strings.Contains(why, "is unavailable") {
			failed = append(failed, errors.New(why))
		}
		apps = append(apps, found...)
	}
	if len(apps) == 0 {
		return nil, errors.Join(failed...)
	}
	owners, why := installedApps()
	if why != "" {
		return nil, errors.Join(append(failed, errors.New(why))...)
	}
	var out []component.Ignored
	for _, path := range apps {
		if app, ok := ignoredApp(path); ok && owners[filepath.Base(path)] == "" {
			out = append(out, app)
		}
	}
	return out, errors.Join(failed...)
}
