package dotfiles

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
)

// A dotfile folder on this Mac that is a symlink leading to a folder, other
// than one the state repo gives as a symlink, is one item when anything under
// it differs, is new or was dropped, or the state repo gives a folder there.
// resolve asks about it before anything under it (component.Folder).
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
		Alone: true, Folder: &component.Folder{},
	}
	record := ignored.Folder(rel)
	mac = component.Entry{ID: it.Key, Value: it.Current, Drifted: true, Ignore: record}
	repo = component.Entry{ID: it.Key, Value: it.Declared, Ignore: record}
	if isIgnored {
		mac.Exception = &component.Exception{As: component.AsIgnored}
	}
	c.linkNotes[target] = LinkNote{Target: tilde(rel), Dest: dest, NixStore: inNixStore(target), Folder: true}
	c.folderLinks[target] = stateOf(target)
	return it, mac, repo
}

// adoptsFolder reports whether d adopts its linked folder.
func adoptsFolder(d component.Decision) bool {
	return d.Folder != nil && d.Component == name && d.Outcome.Mac == component.MacFollow
}

// adoptFolder puts a copy of the folder the symlink at target leads to in the
// link's place, unless the link changed since the last full Check: every file,
// hidden ones included, with each folder's mode, and each symlink as a
// symlink, one leading out of the folder by an absolute path to where it led.
// It returns why it did not.
func (c *Component) adoptFolder(target string) string {
	if stateOf(target) != c.folderLinks[target] {
		return editedSince
	}
	from, err := filepath.EvalSymlinks(target)
	if err != nil {
		return err.Error()
	}
	relink := func(path, to string) string {
		if filepath.IsAbs(to) {
			return to
		}
		dest := filepath.Join(filepath.Dir(path), to)
		if dest == from || strings.HasPrefix(dest, from+"/") {
			return to
		}
		return dest
	}
	if err := history.PutFolder(from, target, relink); err != nil {
		return "it could not be copied into the symlink's place, so it is left as it is: " + err.Error()
	}
	return ""
}
