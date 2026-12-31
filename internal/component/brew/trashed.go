package brew

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// Homebrew counts a cask as installed while its record in the Caskroom
// exists, so brew bundle check never finds that its app was dragged to the
// Trash, or lost to an upgrade cut off between removing the old version and
// putting the new one in place, and brew bundle can't put the app back.
// macelium finds such a cask itself and treats it as missing: reinstalling it
// is a step of its own (Restore), and nothing listing it any more uninstalls
// the record.

// trashedCask is such a cask, as the Brewfiles name it, and its folder in the
// Caskroom.
type trashedCask struct{ name, folder string }

// trashed returns the casks the Brewfiles list that Homebrew counts as
// installed though their apps are gone.
func (c *Component) trashed(inv *inventory) []trashedCask {
	var listed []entryRef
	for _, e := range slices.Concat(inv.shared, inv.local) {
		if e.word == "cask" && inv.isInstalled(e) && !slices.ContainsFunc(slices.Concat(c.recorded, c.covered), e.skippedAs) {
			listed = append(listed, e)
		}
	}
	if len(listed) == 0 {
		return nil
	}
	caskroom, status := run.Output("brew", "--caskroom")
	if caskroom = strings.TrimSpace(caskroom); status != 0 || caskroom == "" {
		return nil
	}
	var gone []trashedCask
	for _, e := range listed {
		folder := filepath.Join(caskroom, strings.TrimPrefix(inv.id(e), "cask:"))
		if !appsGone(folder) {
			continue
		}
		name := e.name
		if i := slices.IndexFunc(c.cs.casks, func(n string) bool { return skipName(n) == skipName(e.name) }); i >= 0 {
			name = c.cs.casks[i]
		}
		if t := (trashedCask{name, folder}); !slices.Contains(gone, t) {
			gone = append(gone, t)
		}
	}
	return gone
}

// appsGone reports whether every app Homebrew installed for the cask whose
// Caskroom folder is given is gone. An app the Caskroom links to counts too:
// an upgrade links the new version's before it records that version, which may
// install an app of another name.
func appsGone(folder string) bool {
	apps := installedApps(folder)
	return len(apps) > 0 && !slices.ContainsFunc(apps, mayBeHere) && !slices.ContainsFunc(linkedApps(folder), mayBeHere)
}

// mayBeHere reports whether an app is at path, or may be: one whose own folder
// is missing too, as on a drive that isn't connected, may not be gone. An empty
// folder is no app: an upgrade empties the old version's before it moves the
// new one in.
func mayBeHere(path string) bool {
	if paths.EmptyDir(path) {
		return false
	}
	// Lstat, since the app may itself be a link to such a drive.
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist) || !paths.IsDir(filepath.Dir(path))
}

// copyLeft reports whether the Caskroom folder given holds an app itself, and
// not a link to one, as a cut-off upgrade leaves it.
func copyLeft(folder string) bool {
	copies, _ := caskroomApps(folder)
	return len(copies) > 0
}

// caskroomApps returns the apps in the Caskroom folder given, and the links
// there named as apps. Homebrew keeps an app where its download has it, which
// may be folders down, or inside an installer that is itself an app.
func caskroomApps(folder string) (copies, links []string) {
	// The folder of a renamed cask may be a link, which WalkDir doesn't follow.
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, nil
	}
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".app" {
			return nil //nolint:nilerr // what can't be read is passed over
		}
		switch {
		case entry.IsDir():
			copies = append(copies, path)
		case entry.Type()&fs.ModeSymlink != 0:
			links = append(links, path)
		}
		return nil
	})
	return copies, links
}

// installedApps returns where Homebrew put each app of the cask whose Caskroom
// folder is given, from its record of the installation, or none when it can't
// tell. brew info can't: it names the apps of the newest version, not of the
// one installed.
func installedApps(folder string) []string {
	var receipt struct {
		Artifacts []map[string]json.RawMessage `json:"uninstall_artifacts"`
	}
	err := readJSON(filepath.Join(folder, ".metadata", "INSTALL_RECEIPT.json"), &receipt)
	if errors.Is(err, fs.ErrNotExist) {
		// An old version of Homebrew kept none.
		return linkedApps(folder)
	}
	if err != nil {
		return nil
	}
	var apps []string
	for _, artifact := range receipt.Artifacts {
		if artifact["app"] == nil {
			continue
		}
		app := resolveTarget(folder, appTarget(artifact))
		if app == "" {
			return nil
		}
		apps = append(apps, app)
	}
	return apps
}

// resolveTarget returns the full path of target, which appTarget returned for
// the cask whose Caskroom folder is given, or "" when it can't tell.
func resolveTarget(folder, target string) string {
	if target = expandHome(target); target == "" || filepath.IsAbs(target) {
		return target
	}
	type dirs struct {
		App string `json:"appdir"`
	}
	var config struct{ Explicit, Env, Default dirs }
	if readJSON(filepath.Join(folder, ".metadata", "config.json"), &config) != nil {
		return ""
	}
	appdir := expandHome(cmp.Or(config.Explicit.App, config.Env.App, config.Default.App))
	if !filepath.IsAbs(appdir) {
		return ""
	}
	return filepath.Join(appdir, target)
}

// expandHome returns path with a leading "~" as the home folder, or "" when
// that isn't known.
func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, path[1:])
}

// linkedApps returns where Homebrew put each app of the cask whose Caskroom
// folder is given, from the link it leaves there to each app it moved. A
// relative link is none of those: it is a bundle's own, to an app within it.
func linkedApps(folder string) []string {
	_, links := caskroomApps(folder)
	var apps []string
	for _, link := range links {
		app, err := os.Readlink(link)
		if err == nil && filepath.IsAbs(app) {
			apps = append(apps, app)
		}
	}
	return apps
}

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}

// reinstall reinstalls the casks among decisions whose apps are gone, and
// reports whether none failed.
func (c *Component) reinstall(x component.Executor, decisions []component.Decision) bool {
	ok := true
	for _, d := range decisions {
		t, gone := c.appGone[d.Key]
		if !gone || d.Drops() {
			continue
		}
		ok = whileUnpinned(x, entryRef{"cask", t.name}, true, "brew", "reinstall", "--cask", t.name) && ok
	}
	return ok
}

// readyToUninstall reports whether the cask can be uninstalled: not when its
// app is back since the last Check, as from the Trash, since uninstalling
// would delete it.
func (t trashedCask) readyToUninstall(x component.Executor) bool {
	if appsGone(t.folder) {
		return true
	}
	x.Warn(t.name + " was not uninstalled: its app may be back. Run `macelium resolve` again to decide what to do with it.")
	return false
}
