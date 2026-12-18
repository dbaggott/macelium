package dotfiles

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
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

// fileTarget is a dotfile target on this Mac that is a regular file or a
// symlink leading to one: the file's mode and contents, and for a link where
// it points and the file it leads to.
type fileTarget struct {
	isLink   bool
	linkTo   string
	resolved string
	mode     fs.FileMode
	data     []byte
}

// state is what stateOf says of the target.
func (ft fileTarget) state() string {
	if ft.isLink {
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
// one, and fails on anything else: absent, a folder, a broken link, a link to
// a folder.
func readFileTarget(path string) (fileTarget, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return fileTarget{}, err
	}
	ft := fileTarget{resolved: path, mode: linfo.Mode()}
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
		ft.isLink, ft.mode = true, info.Mode()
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

// isFileTarget reports whether path is a regular file or a symlink leading to
// one.
func isFileTarget(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// filePath returns the regular file a symlink at path leads to, for a tool
// such as git diff that would compare the link itself, or else path.
func filePath(path string) string {
	if !isFileTarget(path) {
		return path
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// isLinkedFile reports whether target is a symlink leading to a regular file
// where the state repo gives one, which adopting puts a regular file in place
// of. One whose source is a chezmoi symlink_ is the state repo's own link.
func isLinkedFile(target string) bool {
	ft, err := readFileTarget(target)
	return err == nil && ft.isLink && !isSymlinkSource(target)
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

func isSymlinkSource(target string) bool {
	src, status := chezmoi.SourcePath(target)
	return status == 0 && strings.HasPrefix(filepath.Base(src), "symlink_")
}

// linkNote returns the note for target, shown as rel from the home folder,
// and whether there is one: when target or, where keepsLocal, its .local file
// is a symlink to a regular file.
func linkNote(home, rel string, keepsLocal bool) (LinkNote, bool) {
	var note LinkNote
	target := filepath.Join(home, rel)
	if inNixStore(target) {
		return LinkNote{Target: tilde(rel), NixStore: true}, true
	}
	if isLinkedFile(target) {
		ft, _ := readFileTarget(target)
		note.Target, note.Dest = tilde(rel), linkDisplayPath(home, target, ft.linkTo)
	}
	if local := localOf(rel); keepsLocal && local.path != "" {
		p := filepath.Join(home, local.path)
		if ft, err := readFileTarget(p); err == nil && ft.isLink && !inNixStore(p) {
			note.Local, note.LocalDest = local.shown(), linkDisplayPath(home, p, ft.linkTo)
		}
	}
	return note, note.Target != "" || note.Local != ""
}

func tilde(rel string) string { return path.Join("~", rel) }
