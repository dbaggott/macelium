package dotfiles

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/component"
)

// Copies are what a run saved of this Mac's files before it replaced or removed
// them: how many files, and the folder that holds them, each at its path from
// the home directory.
type Copies struct {
	Folder string
	Files  int
}

// CopyDays is how many days copies are kept.
const CopyDays = 30

// copiesName is the name of a run's folder of copies, as a time layout.
const copiesName = "2006-01-02-150405"

func copiesDir(env *component.Env) string { return filepath.Join(env.StateDir, "replaced") }

// RemoveOldCopies deletes the copies of runs more than CopyDays before now.
func RemoveOldCopies(env *component.Env, now time.Time) error {
	entries, err := os.ReadDir(copiesDir(env))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var errs []error
	for _, entry := range entries {
		made, err := time.ParseInLocation(copiesName, entry.Name(), time.Local)
		if err == nil && made.Before(now.AddDate(0, 0, -CopyDays)) {
			errs = append(errs, os.RemoveAll(filepath.Join(copiesDir(env), entry.Name())))
		}
	}
	return errors.Join(errs...)
}

// notCopied are the paths that could not be copied, and why.
type notCopied map[string]error

// why returns why path, or what it is inside, could not be copied, or nil.
func (n notCopied) why(path string) error {
	for failed, err := range n {
		if within([]string{failed}, path) {
			return err
		}
	}
	return nil
}

// newCopiesFolder makes a run's folder of copies, named for the time, or for the
// next second no other run's is.
func newCopiesFolder(env *component.Env) (string, error) {
	if err := os.MkdirAll(env.StateDir, 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(copiesDir(env), 0o700); err != nil {
		return "", err
	}
	for at := time.Now(); ; at = at.Add(time.Second) {
		folder := filepath.Join(copiesDir(env), at.Format(copiesName))
		if err := os.Mkdir(folder, 0o700); !errors.Is(err, os.ErrExist) {
			return folder, err
		}
	}
}

// saveCopies copies what is at each of paths to a folder of this run's. A path
// inside another is part of that one's copy, or of its failure: when the outer
// one is a symlink, the inner one is a file elsewhere, which stays.
func saveCopies(env *component.Env, paths []string) (Copies, notCopied) {
	failed := notCopied{}
	if len(paths) == 0 {
		return Copies{}, failed
	}
	folder, err := newCopiesFolder(env)
	if err != nil {
		for _, path := range paths {
			failed[path] = err
		}
		return Copies{}, failed
	}
	copies := Copies{Folder: folder}
	outer := ""
	// Compared by their parts, a path's contents come right after it.
	for _, path := range slices.SortedFunc(slices.Values(paths), func(a, b string) int {
		return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
	}) {
		if within([]string{outer}, path) {
			continue
		}
		outer = path
		files, err := saveCopy(env, path, copies.Folder)
		if err != nil {
			failed[path] = err
		}
		copies.Files += files
	}
	if copies.Files == 0 {
		_ = os.RemoveAll(copies.Folder)
	}
	return copies, failed
}

// saveCopy copies what is at path into folder, and returns how many files that
// is. On an error it leaves no part of the copy.
func saveCopy(env *component.Env, path, folder string) (files int, err error) {
	if holds(path, folder) {
		return 0, errors.New("macelium keeps its copies inside it")
	}
	rel, err := filepath.Rel(env.Home, path)
	if err != nil {
		return 0, err
	}
	to := filepath.Join(folder, rel)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return 0, err
	}
	if files, err = copyTree(path, to); err != nil {
		_ = os.RemoveAll(to)
		return 0, err
	}
	return files, nil
}

// holds reports whether path is dir or on the way to it, as dir is written or
// with its symlinks followed.
func holds(path, dir string) bool {
	if within([]string{path}, dir) {
		return true
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	real, err := filepath.EvalSymlinks(dir)
	for ; err == nil && real != "/"; real = filepath.Dir(real) {
		if parent, err := os.Lstat(real); err == nil && os.SameFile(parent, info) {
			return true
		}
	}
	return false
}

// copyTree copies the file, symlink or folder from to to, and returns how many
// files and symlinks that is. Each folder it makes has mode 700, so that the
// copies are private and can be deleted. A socket or pipe has nothing to copy.
func copyTree(from, to string) (files int, err error) {
	err = filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := to + strings.TrimPrefix(path, from)
		switch {
		case entry.IsDir():
			return os.Mkdir(dest, 0o700)
		case entry.Type() == fs.ModeSymlink:
			files++
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, dest)
		case entry.Type().IsRegular():
			files++
			return copyFile(path, dest)
		}
		return nil
	})
	return files, err
}

// The flags chflags calls uchg and uappnd, which keep a file from being deleted.
const undeletable = 0x2 | 0x4

// copyFile copies a regular file with its mode: as an APFS clone, which takes no
// space, or byte by byte where there can't be one.
func copyFile(from, to string) error {
	if unix.Clonefile(from, to, unix.CLONE_NOFOLLOW|unix.CLONE_NOOWNERCOPY) != nil {
		return copyBytes(from, to)
	}
	info, err := os.Lstat(to)
	if err != nil {
		return err
	}
	if flags := info.Sys().(*syscall.Stat_t).Flags; flags&undeletable != 0 {
		return unix.Chflags(to, int(flags&^undeletable))
	}
	return nil
}

func copyBytes(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Chmod(info.Mode()), out.Close())
}
