package brew

import (
	"encoding/json"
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
	const command = "brew info --cask --json=v2"
	out, errs, status := run.Split("brew", append([]string{"info", "--cask", "--json=v2"}, casks...)...)
	if status != 0 {
		if errs != "" {
			return nil, errs
		}
		return nil, run.Failure(command, "", status)
	}
	var parsed struct {
		Casks []struct {
			Installed *string                      `json:"installed"`
			Artifacts []map[string]json.RawMessage `json:"artifacts"`
		} `json:"casks"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		return nil, "brew info printed no JSON: " + err.Error()
	}
	var apps []string
	for _, c := range parsed.Casks {
		if c.Installed != nil {
			continue
		}
		for _, artifact := range c.Artifacts {
			if bundle := appBundle(artifact); bundle != "" && paths.IsDir(filepath.Join(Applications, bundle)) {
				apps = append(apps, filepath.Join(Applications, bundle))
			}
		}
	}
	return apps, ""
}

// ignoredApp returns how an app is ignored: by its bundle ID, under its
// name. ok is false for an app with no bundle ID.
func ignoredApp(path string) (component.Ignored, bool) {
	id, status := run.Output("plutil", "-extract", "CFBundleIdentifier", "raw", filepath.Join(path, "Contents/Info.plist"))
	if status != 0 || id == "" {
		return component.Ignored{}, false
	}
	return component.Ignored{Key: "app:" + id, Name: strings.TrimSuffix(filepath.Base(path), ".app")}, true
}

var _ component.LeftoverFinder = (*Component)(nil)

// Leftovers returns the apps this Mac has of the missing casks among items
// that neither Brewfile names any longer.
func (c *Component) Leftovers(env *component.Env, items []component.Item) ([]component.Ignored, error) {
	shared, err := component.ReadText(env.Brewfile)
	if err != nil {
		return nil, err
	}
	local, err := component.ReadText(LocalBrewfile(env.Home))
	if err != nil {
		return nil, err
	}
	var out []component.Ignored
	for _, item := range items {
		word, name, ok := itemEntry(item)
		e := entryRef{word, name}
		if !ok || word != "cask" || item.Kind != component.Missing || mentions(shared, e) || mentions(local, e) {
			continue
		}
		// Each on its own, since one cask brew info does not know, which
		// may be why its line was removed, fails the call for them all. Such
		// a cask has no app to find.
		apps, _ := AppsToAdopt([]string{name})
		for _, path := range apps {
			if app, ok := ignoredApp(path); ok {
				out = append(out, app)
			}
		}
	}
	return out, nil
}
