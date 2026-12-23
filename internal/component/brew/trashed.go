package brew

import (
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
// Trash, and brew bundle can't put the app back. macelium finds such a cask
// itself and treats it as missing: reinstalling it is a step of its own
// (Restore), and nothing listing it any more uninstalls the record.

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
// Caskroom folder is given is gone, from the link Homebrew leaves there to
// each app it moved. An app whose own folder is missing too, as on a drive
// that isn't connected, may not be gone. brew info can't tell: it names the
// apps of the newest version, not of the one installed.
func appsGone(folder string) bool {
	links, _ := filepath.Glob(filepath.Join(folder, "*", "*.app"))
	found := false
	for _, link := range links {
		app, err := os.Readlink(link)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(app) {
			app = filepath.Join(filepath.Dir(link), app)
		}
		// Lstat, since the app may itself be a link to such a drive.
		if _, err := os.Lstat(app); !errors.Is(err, fs.ErrNotExist) || !paths.IsDir(filepath.Dir(app)) {
			return false
		}
		found = true
	}
	return found
}

// reinstall reinstalls the casks among decisions whose apps are gone, pinning
// each that was pinned again, and reports whether none failed.
func (c *Component) reinstall(x component.Executor, decisions []component.Decision) bool {
	ok := true
	for _, d := range decisions {
		t, gone := c.appGone[d.Key]
		if !gone || d.Drops() {
			continue
		}
		pinned, unpinned := t.unpin(x)
		if !unpinned || x.LoggedStep("brew reinstall --cask "+t.name, "brew", "reinstall", "--cask", t.name) != 0 {
			ok = false
			continue
		}
		if pinned {
			ok = x.LoggedStep("brew pin --cask "+t.name, "brew", "pin", "--cask", t.name) == 0 && ok
		}
	}
	return ok
}

// unpin unpins the cask when it is pinned, since Homebrew neither reinstalls
// nor uninstalls a pinned one, and exits 0 all the same. It reports whether
// the cask was pinned, and whether it no longer is.
func (t trashedCask) unpin(x component.Executor) (pinned, ok bool) {
	argv := []string{"brew", "list", "--pinned", "--cask"}
	out, status := run.Capture(nil, argv[0], argv[1:]...)
	if status != 0 {
		x.FailedStep(strings.Join(argv, " "), run.Failure(strings.Join(argv, " "), out, status))
		return false, false
	}
	if !slices.Contains(strings.Fields(out), skipName(t.name)) {
		return false, true
	}
	return true, x.LoggedStep("brew unpin --cask "+t.name, "brew", "unpin", "--cask", t.name) == 0
}

// readyToUninstall readies the cask to be uninstalled, and reports whether it
// can be: not when its app is back since the last Check, as from the Trash,
// since uninstalling would delete it.
func (t trashedCask) readyToUninstall(x component.Executor) bool {
	if !appsGone(t.folder) {
		x.Warn(t.name + " was not uninstalled: its app may be back. Run `macelium resolve` again to decide what to do with it.")
		return false
	}
	_, ok := t.unpin(x)
	return ok
}
