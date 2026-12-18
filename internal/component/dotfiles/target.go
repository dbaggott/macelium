package dotfiles

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// A dotfile on this Mac that is a symlink leading to a regular file, where the
// state repo gives a regular file, is read through: its contents are shown,
// compared and scanned as the file's. It always differs from the state repo,
// as chezmoi reports it, until the user adopts it, by any choice that writes
// it, which puts a regular file in place of the link, or ignores or skips it.

// LinkNote is what a screen says of an item whose target is a symlink: where
// it leads, from the home folder, or that it leads into /nix/store, which
// macelium leaves to the tool that made it. Removes is a link that resolving
// the item deletes rather than adopts. Local and LocalDest name the item's
// .local file when it is a symlink that keeping lines there adopts too.
type LinkNote struct {
	Target, Dest     string
	NixStore         bool
	Removes          bool
	Local, LocalDest string
}

var nixStoreDir = "/nix/store"

// targetKind is what a dotfile target on this Mac is to macelium.
type targetKind int

const (
	// notFile is absent, a folder, or a symlink leading nowhere or to a
	// folder.
	notFile targetKind = iota
	regularTarget
	// linkedTarget is a symlink leading to a regular file, which adopting
	// puts a regular file in place of.
	linkedTarget
	// storeTarget is a symlink into /nix/store (inNixStore), whatever it
	// leads to. One leading to a file is read through, but macelium never
	// writes, adopts or removes it.
	storeTarget
)

// kindOf says what path is.
func kindOf(path string) targetKind {
	info, err := os.Lstat(path)
	if err != nil {
		return notFile
	}
	return kindFrom(path, info)
}

// kindFrom is kindOf, given what os.Lstat says of path.
func kindFrom(path string, info fs.FileInfo) targetKind {
	switch {
	case info.Mode().IsRegular():
		return regularTarget
	case info.Mode()&os.ModeSymlink == 0:
		return notFile
	case inNixStore(path):
		return storeTarget
	case leadsToFile(path):
		return linkedTarget
	}
	return notFile
}

// adoptable reports whether path is a file macelium may share, write lines
// into, or put a regular file in place of: a regular file, or a symlink
// leading to one outside /nix/store.
func adoptable(path string) bool {
	kind := kindOf(path)
	return kind == regularTarget || kind == linkedTarget
}

// leadsToFile reports whether path is a regular file or a symlink leading to
// one, in /nix/store or not.
func leadsToFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// fileTarget is a dotfile target on this Mac that is a regular file or a
// symlink leading to one: its kind, the file's mode and contents, and for a
// link where it points and the file it leads to.
type fileTarget struct {
	kind     targetKind
	linkTo   string
	resolved string
	mode     fs.FileMode
	data     []byte
}

// isLink reports whether the target is a symlink, in /nix/store or not.
func (ft fileTarget) isLink() bool { return ft.kind != regularTarget }

// state is what stateOf says of the target.
func (ft fileTarget) state() string {
	if ft.isLink() {
		return linkedState(ft.linkTo, ft.mode, ft.data)
	}
	return fileState(ft.mode, ft.data)
}

// linkedState is stateOf's word for a symlink leading to a regular file: where
// it points, and the mode and contents of the file there, so that an edit
// through the link and a link pointed elsewhere both change it.
func linkedState(to string, mode fs.FileMode, data []byte) string {
	return "linked " + strconv.Quote(to) + " " + fileState(mode, data)
}

// isLinked reports whether a stateOf state is a symlink leading to a regular
// file.
func isLinked(state string) bool { return strings.HasPrefix(state, "linked ") }

// readFileTarget reads path when it is a regular file or a symlink leading to
// one, /nix/store's included, and fails on anything else: absent, a folder, a
// broken link, a link to a folder.
func readFileTarget(path string) (fileTarget, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return fileTarget{}, err
	}
	ft := fileTarget{kind: kindFrom(path, linfo), resolved: path, mode: linfo.Mode()}
	if linfo.Mode()&os.ModeSymlink != 0 {
		if ft.linkTo, err = os.Readlink(path); err != nil {
			return fileTarget{}, err
		}
		if ft.resolved, err = filepath.EvalSymlinks(path); err != nil {
			return fileTarget{}, err
		}
		info, err := os.Stat(ft.resolved)
		if err != nil {
			return fileTarget{}, err
		}
		ft.mode = info.Mode()
	}
	if !ft.mode.IsRegular() {
		return fileTarget{}, fmt.Errorf("%s is %s, not a regular file", path, ft.mode.Type())
	}
	if ft.data, err = os.ReadFile(ft.resolved); err != nil {
		return fileTarget{}, err
	}
	return ft, nil
}

// isLink reports whether path is a symlink.
func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&os.ModeSymlink != 0
}

// filePath returns the regular file a symlink at path leads to, for a tool
// such as git diff that would compare the link itself, or else path.
func filePath(path string) string {
	if !leadsToFile(path) {
		return path
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// isLinkedFile reports whether target is a symlink leading to a regular file
// where the state repo gives a file, so that its contents are what is
// compared, rather than where it points: links, the targets the state repo
// gives as links (repoLinks), are not.
func isLinkedFile(target string, links map[string]bool) bool {
	ft, err := readFileTarget(target)
	return err == nil && ft.isLink() && !links[target]
}

// repoLinks returns the targets the state repo gives as symlinks, from chezmoi
// symlink_ sources.
func repoLinks(env *component.Env) (map[string]bool, error) {
	targets, err := managedTargets(env, onlySymlinks)
	if err != nil {
		return nil, err
	}
	links := map[string]bool{}
	for _, target := range targets {
		links[target] = true
	}
	return links, nil
}

// inNixStore reports whether path is a symlink pointing into /nix/store, as
// home-manager's are, or leading there through other links, as through a nix
// profile: the tool that made it puts it back at its next switch, or refuses
// to run, so macelium leaves it alone. The first hop counts on its own, since
// home-manager's link to a file out of the store passes through the store.
func inNixStore(path string) bool {
	to, err := os.Readlink(path)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(path), to)
	}
	if underNixStore(to) {
		return true
	}
	end, err := filepath.EvalSymlinks(path)
	return err == nil && underNixStore(end)
}

// underNixStore reports whether p is in /nix/store, by that path or, for p
// with no symlinks left in it, by the store's own.
func underNixStore(p string) bool {
	under := func(p, dir string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }
	p = filepath.Clean(p)
	if under(p, nixStoreDir) {
		return true
	}
	store, err := filepath.EvalSymlinks(nixStoreDir)
	return err == nil && under(p, store)
}

// linkDisplayPath returns where a symlink at target pointing to linkTo leads,
// from the home folder where it is under it.
func linkDisplayPath(home, target, linkTo string) string {
	dest := linkTo
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(target), dest)
	}
	dest = filepath.Clean(dest)
	// A link written with the home folder's real path, where that differs.
	if real, err := filepath.EvalSymlinks(home); err == nil && real != home {
		if rel, ok := strings.CutPrefix(dest, real+"/"); ok {
			dest = filepath.Join(home, rel)
		}
	}
	return component.Tilde(home, dest)
}

// linkNote returns the note for target, shown as rel from the home folder,
// and whether there is one: when target or, where keepsLocal, its .local file
// is a symlink to a regular file.
func (c *Component) linkNote(home, rel string, keepsLocal bool) (LinkNote, bool) {
	var note LinkNote
	target := filepath.Join(home, rel)
	ft, err := readFileTarget(target)
	switch {
	case kindOf(target) == storeTarget:
		return LinkNote{Target: tilde(rel), NixStore: true}, true
	case err == nil && ft.kind == linkedTarget && !c.repoLinks[target]:
		note.Target, note.Dest = tilde(rel), linkDisplayPath(home, target, ft.linkTo)
	}
	if local := localOf(rel); keepsLocal && local.path != "" {
		p := filepath.Join(home, local.path)
		if ft, err := readFileTarget(p); err == nil && ft.kind == linkedTarget {
			note.Local, note.LocalDest = local.shown(), linkDisplayPath(home, p, ft.linkTo)
		}
	}
	return note, note.Target != "" || note.Local != ""
}

func tilde(rel string) string { return path.Join("~", rel) }
