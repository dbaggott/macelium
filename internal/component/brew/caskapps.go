package brew

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// Applications is the folder casks install apps in. The test build replaces
// it.
var Applications = "/Applications"

// AppsToAdopt returns the path of each app in Applications that one of casks
// would install, while Homebrew has not installed that cask, or why brew
// info could not say.
func AppsToAdopt(casks []string) ([]string, string) {
	if len(casks) == 0 {
		return nil, ""
	}
	infos, why := caskInfo(casks...)
	var apps []string
	for _, c := range infos {
		if c.Installed != nil {
			continue
		}
		for _, artifact := range c.Artifacts {
			if bundle := appBundle(artifact); bundle != "" && paths.IsDir(filepath.Join(Applications, bundle)) {
				apps = append(apps, filepath.Join(Applications, bundle))
			}
		}
	}
	return apps, why
}

// cask is what brew info says of a cask: the version installed, or nil, and
// its artifacts.
type cask struct {
	Installed *string                      `json:"installed"`
	Artifacts []map[string]json.RawMessage `json:"artifacts"`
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

// managedApps returns the names of the app bundles that the installed casks
// install, or why brew info could not say.
func managedApps() (map[string]bool, string) {
	installed, why := caskInfo("--installed")
	managed := map[string]bool{}
	for _, cask := range installed {
		for _, artifact := range cask.Artifacts {
			managed[appBundle(artifact)] = true
		}
	}
	return managed, why
}

// ignoredApp returns how an app is ignored: by its bundle ID, under its
// name. ok is false for an app with no bundle ID.
func ignoredApp(path string) (component.Ignored, bool) {
	id, status := run.Output("plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(path, "Contents/Info.plist"))
	if status != 0 || id == "" {
		return component.Ignored{}, false
	}
	return component.Ignored{Key: appKey + id, Name: strings.TrimSuffix(filepath.Base(path), ".app")}, true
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
		found, why := AppsToAdopt([]string{name})
		if why != "" && !strings.Contains(why, "is unavailable") {
			failed = append(failed, errors.New(why))
		}
		apps = append(apps, found...)
	}
	if len(apps) == 0 {
		return nil, errors.Join(failed...)
	}
	managed, why := managedApps()
	if why != "" {
		return nil, errors.Join(append(failed, errors.New(why))...)
	}
	var out []component.Ignored
	for _, path := range apps {
		if app, ok := ignoredApp(path); ok && !managed[filepath.Base(path)] {
			out = append(out, app)
		}
	}
	return out, errors.Join(failed...)
}
