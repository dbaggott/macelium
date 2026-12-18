package dotfiles

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
)

// A dotfile folder on this Mac that is a symlink leading to a folder, other
// than one the state repo gives as a symlink, is one item when anything under
// it differs, is new or was dropped, or the state repo gives a folder there.
// resolve asks about it before anything under it (Item.LinkedFolder).
// Adopting it puts a copy of the whole folder in the link's place before
// anything under it is written (WriteFiles), and nothing is written under a
// folder that is a link when it is written.

// linkedFolder reports whether path is a symlink leading to a folder, other
// than one the state repo gives as a symlink (repoLinks).
func (c *Component) linkedFolder(path string) bool {
	return isLink(path) && paths.IsDir(path) && !c.repoLinks[path]
}

// foldersOn returns every linked folder (linkedFolder) that path is in, other
// than path itself, outermost first.
func (c *Component) foldersOn(home, path string) []string {
	rel, ok := strings.CutPrefix(path, home+"/")
	if !ok {
		return nil
	}
	var folders []string
	names := strings.Split(rel, "/")
	for i := 1; i < len(names); i++ {
		if dir := filepath.Join(home, filepath.Join(names[:i]...)); c.linkedFolder(dir) {
			folders = append(folders, dir)
		}
	}
	return folders
}

// folderItem returns the item of the linked folder at target, with both
// sides' entries, and keeps its link note and where its link leads, which
// adopting it checks. One this Mac ignores (isIgnored) is reconciled.
func (c *Component) folderItem(env *component.Env, target string, isIgnored bool) (it component.Item, mac, repo component.Entry) {
	rel := strings.TrimPrefix(target, env.Home+"/")
	to, _ := os.Readlink(target)
	dest := linkDisplayPath(env.Home, target, to)
	it = component.Item{
		Component: name, Kind: component.Modified, Key: targetID(rel), Target: target, Noun: component.File,
		Current: "a symlink to " + dest, Declared: "a folder", Summary: tilde(rel) + " is a symlink to a folder",
		Alone: true, LinkedFolder: true,
	}
	record := ignored.Folder(rel)
	mac = component.Entry{ID: it.Key, Value: it.Current, Drifted: true, Ignore: record}
	repo = component.Entry{ID: it.Key, Value: it.Declared, Ignore: record}
	if isIgnored {
		mac.Exception = &component.Exception{As: component.AsIgnored}
	}
	c.linkNotes[target] = LinkNote{Target: tilde(rel), Dest: dest, NixStore: inNixStore(target), Folder: true}
	c.folderLinks[target], _ = filepath.EvalSymlinks(target)
	return it, mac, repo
}

// adoptsFolder reports whether d adopts its linked folder.
func adoptsFolder(d component.Decision) bool {
	return d.LinkedFolder && d.Component == name && d.Outcome.Mac == component.MacFollow
}

// adoptFolders puts a copy of the folder the symlink at target leads to in
// the link's place, copying through each of nested, the linked folders in it
// adopted with it, as the folders they lead to, unless target leads elsewhere
// than at the last full Check. It returns why it did not, and why each of
// nested left out of the copy, as one that leads elsewhere, stays a link.
//
// The copy holds every file, hidden ones included, with each folder's mode.
// A symlink in it is decided by where it leads: into what is copied, it leads
// to the copy, by a relative path; elsewhere, where it led, by its full path.
func (c *Component) adoptFolders(env *component.Env, target string, nested []string) (why string, left map[string]string) {
	left = map[string]string{}
	if from, err := filepath.EvalSymlinks(target); err != nil || from != c.folderLinks[target] {
		return editedSince, left
	}
	// Where each folder copied is now, and where its copy goes.
	copies := map[string]string{c.folderLinks[target]: target}
	follow := map[string]bool{}
	slices.Sort(nested)
	for _, n := range nested {
		if outer := outerOf(slices.Collect(maps.Keys(left)), n); outer != "" {
			left[n] = leftWith(env, outer)
			continue
		}
		real, err := filepath.EvalSymlinks(n)
		dir, errDir := filepath.EvalSymlinks(filepath.Dir(n))
		if err != nil || errDir != nil || real != c.folderLinks[n] {
			left[n] = editedSince
			continue
		}
		copies[real] = n
		follow[filepath.Join(dir, filepath.Base(n))] = true
	}
	relink := func(path, rel, to string) string {
		dest := to
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(path), to)
		}
		from := ""
		for real := range copies {
			if (dest == real || strings.HasPrefix(dest, real+"/")) && len(real) > len(from) {
				from = real
			}
		}
		if from == "" {
			return dest
		}
		inCopy := copies[from] + strings.TrimPrefix(dest, from)
		if r, err := filepath.Rel(filepath.Dir(filepath.Join(target, rel)), inCopy); err == nil {
			return r
		}
		return inCopy
	}
	err := history.PutFolder(c.folderLinks[target], target, func(path string) bool { return follow[path] }, relink)
	if err != nil {
		return "it could not be copied into the symlink's place, so it is left as it is: " + err.Error(), left
	}
	return "", left
}
