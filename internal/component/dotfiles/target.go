package dotfiles

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// LinkNote describes how a symlink target affects what macelium does.
type LinkNote struct {
	Target      string
	Dest        string
	NixStore    bool
	Removes     bool
	AddBack     bool
	LocalTarget string
	LocalDest   string
}

var nixStoreDir = "/nix/store"

// fileTarget describes a dotfile target on this Mac when it is a regular file
// or a symlink leading to one.
type fileTarget struct {
	isLink   bool
	linkTo   string
	resolved string
	mode     fs.FileMode
	data     []byte
}

func (ft fileTarget) fileState() string {
	return fileState(ft.mode, ft.data)
}

func (ft fileTarget) state() string {
	if ft.isLink {
		return symlinkFileState(ft.linkTo, ft.mode, ft.data)
	}
	return ft.fileState()
}

func (ft fileTarget) syncHash() string {
	return fmt.Sprintf("%o:%s", ft.mode.Perm(), hashOf(ft.data))
}

func symlinkFileState(to string, mode fs.FileMode, data []byte) string {
	return "symlink " + strconv.Quote(to) + " " + fileState(mode, data)
}

// readFileTarget reads path when it is a regular file or a symlink leading to
// a regular file, returning its mode, contents, resolved path, and link
// target. For anything else (missing, directory, broken symlink, symlink to
// directory, special file) it returns an error.
func readFileTarget(path string) (fileTarget, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return fileTarget{}, err
	}
	var ft fileTarget
	switch {
	case linfo.Mode().IsRegular():
		ft.resolved = path
		ft.mode = linfo.Mode()
	case linfo.Mode()&os.ModeSymlink != 0:
		to, err := os.Readlink(path)
		if err != nil {
			return fileTarget{}, err
		}
		info, err := os.Stat(path)
		if err != nil {
			return fileTarget{}, err
		}
		if !info.Mode().IsRegular() {
			return fileTarget{}, fmt.Errorf("%s leads to %s, not a regular file", path, info.Mode().Type())
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return fileTarget{}, err
		}
		ft.isLink = true
		ft.linkTo = to
		ft.resolved = real
		ft.mode = info.Mode()
	default:
		return fileTarget{}, fmt.Errorf("%s is %s, not a regular file", path, linfo.Mode().Type())
	}
	data, err := os.ReadFile(ft.resolved)
	if err != nil {
		return fileTarget{}, err
	}
	ft.data = data
	return ft, nil
}

// isFileTarget reports whether path is a regular file or a symlink leading to
// one, without reading its contents.
func isFileTarget(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// resolveFileTarget returns the resolved regular-file path for path when path
// is a regular file or a symlink leading to one.
func resolveFileTarget(path string) (string, bool) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return "", false
	}
	if linfo.Mode().IsRegular() {
		return path, true
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", false
	}
	return real, true
}

// stateFileSuffix extracts the "file <mode> <hash>" portion of a stateOf string
// whether it came from a regular file or a symlink to one.
func stateFileSuffix(state string) (string, bool) {
	if strings.HasPrefix(state, "file ") {
		return state, true
	}
	if rest, ok := strings.CutPrefix(state, "symlink "); ok {
		if end := strings.Index(rest, " file "); end >= 0 && strings.HasPrefix(rest, `"`) {
			return rest[end+1:], true
		}
	}
	return "", false
}

// stateLinkDest extracts the symlink destination from a stateOf string, whether
// it is a plain symlink or a symlink to a regular file.
func stateLinkDest(state string) (string, bool) {
	rest, ok := strings.CutPrefix(state, "symlink ")
	if !ok {
		return "", false
	}
	if strings.HasPrefix(rest, `"`) {
		if end := strings.Index(rest, " file "); end >= 0 {
			if unquoted, err := strconv.Unquote(rest[:end]); err == nil {
				return unquoted, true
			}
		}
	}
	return rest, true
}

// underDir reports whether p is dir or inside dir.
func underDir(p, dir string) bool {
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	p = filepath.Clean(p)
	return p == dir || strings.HasPrefix(p, dir+"/")
}

func pathInNixStore(p string) bool {
	if underDir(p, nixStoreDir) {
		return true
	}
	if realDir, err := filepath.EvalSymlinks(nixStoreDir); err == nil && realDir != nixStoreDir {
		if underDir(p, realDir) {
			return true
		}
	}
	return false
}

// inNixStore reports whether path is a symlink whose resolution passes
// through nixStoreDir at any step.
func inNixStore(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	cur := path
	const maxHops = 40
	for range maxHops {
		if pathInNixStore(cur) {
			return true
		}
		if realDir, err := filepath.EvalSymlinks(filepath.Dir(cur)); err == nil {
			if pathInNixStore(filepath.Join(realDir, filepath.Base(cur))) {
				return true
			}
		}
		linfo, err := os.Lstat(cur)
		if err != nil || linfo.Mode()&os.ModeSymlink == 0 {
			break
		}
		to, err := os.Readlink(cur)
		if err != nil {
			break
		}
		if filepath.IsAbs(to) {
			cur = filepath.Clean(to)
		} else {
			cur = filepath.Clean(filepath.Join(filepath.Dir(cur), to))
		}
	}
	if pathInNixStore(cur) {
		return true
	}
	if real, err := filepath.EvalSymlinks(path); err == nil && pathInNixStore(real) {
		return true
	}
	return false
}

// linkDisplayPath formats linkTo (the immediate target of a symlink at
// target) from home for user-facing notes.
func linkDisplayPath(home, target, linkTo string) string {
	dest := linkTo
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(target), dest)
	}
	dest = filepath.Clean(dest)
	if realHome, err := filepath.EvalSymlinks(home); err == nil && realHome != home {
		if rel, ok := strings.CutPrefix(dest, realHome+"/"); ok {
			dest = filepath.Join(home, rel)
		}
	}
	return component.Tilde(home, dest)
}

func targetSyncHash(path string) (string, bool) {
	if ft, err := readFileTarget(path); err == nil {
		return ft.syncHash(), true
	}
	return syncrecord.Hash(path)
}

func isSymlinkSource(target string) bool {
	src, status := chezmoi.SourcePath(target)
	return status == 0 && strings.HasPrefix(filepath.Base(src), "symlink_")
}

// localLinkNote fills LocalTarget and LocalDest when rel's .local file is
// itself a symlink leading to a regular file.
func localLinkNote(home, rel string) (localTarget, localDest string) {
	local := localOf(rel)
	if local.path == "" {
		return "", ""
	}
	p := filepath.Join(home, local.path)
	if ft, err := readFileTarget(p); err == nil && ft.isLink {
		return local.shown(), linkDisplayPath(home, p, ft.linkTo)
	}
	return "", ""
}

// differingStatusLines parses chezmoi status output out, returning the
// differing status lines (line[1] != ' ') and any non-status warning lines.
// Any line with apply == 'M' whose target on disk is a symlink leading to a
// regular file that matches the regular file chezmoi gives (from source when
// non-empty) in both mode and contents is omitted. When subset is non-nil,
// status lines outside subset are omitted before checking chezmoi.
func differingStatusLines(home, source, out string, subset []string) (lines, notes []string, err error) {
	type linked struct {
		rel    string
		target string
		ft     fileTarget
	}
	var candidates []string
	var check []linked
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if !statusLine.MatchString(line) {
			notes = append(notes, line)
			continue
		}
		if line[1] == ' ' {
			continue
		}
		rel := line[3:]
		target := filepath.Join(home, rel)
		if subset != nil && !slices.Contains(subset, target) {
			continue
		}
		candidates = append(candidates, line)
		if line[1] == 'M' && !seen[target] {
			if ft, err := readFileTarget(target); err == nil && ft.isLink {
				seen[target] = true
				check = append(check, linked{rel: rel, target: target, ft: ft})
			}
		}
	}
	if len(check) == 0 {
		return candidates, notes, nil
	}
	targets := make([]string, len(check))
	for i, c := range check {
		targets[i] = c.target
	}
	var dumped map[string]chezmoi.DumpEntry
	var errs string
	var status int
	if source != "" {
		dumped, errs, status = chezmoi.DumpFrom(source, targets...)
	} else {
		dumped, errs, status = chezmoi.Dump(targets...)
	}
	if status != 0 {
		return nil, notes, errors.New(run.Failure("chezmoi dump", errs, status))
	}
	equal := map[string]bool{}
	for _, c := range check {
		entry, ok := dumped[c.rel]
		if !ok || entry.Type != "file" || c.ft.mode.Perm() != fs.FileMode(entry.Perm) {
			continue
		}
		var catData []byte
		if source != "" {
			catData, errs, status = chezmoi.CatFrom(source, c.target)
		} else {
			catData, errs, status = chezmoi.Cat(c.target)
		}
		if status != 0 {
			return nil, notes, errors.New(run.Failure("chezmoi cat", strings.TrimRight(errs, "\n"), status))
		}
		if bytes.Equal(c.ft.data, catData) {
			equal[c.target] = true
		}
	}
	var kept []string
	for _, line := range candidates {
		if !equal[filepath.Join(home, line[3:])] {
			kept = append(kept, line)
		}
	}
	return kept, notes, nil
}
