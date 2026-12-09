// Package history keeps, for each run, a copy of what was at each path in the
// home folder before the run changed it, in a folder of the run's own under
// macelium's state folder. A copy stays only when what is at its path changed.
// Copies are deleted after Days days.
package history

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// Days is how many days copies are kept.
const Days = 30

// runName is the name of a run's folder, as a time layout.
const runName = "2006-01-02-150405"

// Dir returns the folder that holds each run's folder, in macelium's state
// folder.
func Dir(stateDir string) string { return filepath.Join(stateDir, "history") }

// Record is one run's copies.
type Record struct {
	// home is the home folder as given, and real with its symlinks followed.
	home, real, dir string
	// folder is the run's, once something is saved; saved are the paths
	// copied into its files folder.
	folder string
	saved  []string
}

// New returns the record of a run whose home folder is home, keeping its
// copies in stateDir.
func New(home, stateDir string) *Record {
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		real = home
	}
	return &Record{home: home, real: real, dir: Dir(stateDir)}
}

// Unsaved are the paths whose copies could not be saved, and why.
type Unsaved struct {
	home string
	why  map[string]error
}

// Why returns why path, or what holds it, could not be saved, or nil.
func (u Unsaved) Why(path string) error {
	for failed, err := range u.why {
		if inside(path, failed) {
			return err
		}
	}
	return nil
}

// Err returns, for the paths that could not be saved, an error saying each is
// left as it is, or nil.
func (u Unsaved) Err() error {
	var errs []error
	for _, path := range slices.Sorted(maps.Keys(u.why)) {
		errs = append(errs, fmt.Errorf("no copy of %s could be saved, so it is left as it is: %w", tilde(u.home, path), u.why[path]))
	}
	return errors.Join(errs...)
}

// Save copies what is at each of paths, before the caller changes it. Nothing
// at a path, or a path outside the home folder, has nothing to save. A path
// that this run already saved, or that is inside one it saved, was saved as
// it was before the run changed it, so it isn't saved again. When the outer
// one is a symlink, a path inside it is a file elsewhere, which stays. The
// caller changes nothing that Unsaved names.
func (r *Record) Save(paths ...string) Unsaved {
	unsaved := Unsaved{home: r.home, why: map[string]error{}}
	// Compared by their parts, a path's contents come right after it.
	for _, path := range slices.SortedFunc(slices.Values(paths), func(a, b string) int {
		return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
	}) {
		if !inside(path, r.home) || path == r.home || slices.ContainsFunc(r.saved, func(s string) bool { return inside(path, s) }) {
			continue
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := r.save(path); err != nil {
			unsaved.why[path] = err
			continue
		}
		r.saved = append(r.saved, path)
	}
	return unsaved
}

// save copies what is at path into the run's folder. On an error it leaves no
// part of the copy.
func (r *Record) save(path string) error {
	if holds(path, r.dir) {
		return errors.New("macelium keeps its copies inside it")
	}
	if slices.ContainsFunc(r.saved, func(s string) bool { return inside(s, path) }) {
		return errors.New("this run already saved part of it, and has changed it since")
	}
	if r.folder == "" {
		folder, err := newRunFolder(r.dir)
		if err != nil {
			return err
		}
		r.folder = folder
	}
	to := r.copyOf(path)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := copyTree(path, to); err != nil {
		return errors.Join(err, os.RemoveAll(to))
	}
	return nil
}

// SaveFile is Save for the file a write to path lands on, through any symlink
// on the way. It returns why that could not be saved, or nil.
func (r *Record) SaveFile(path string) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
		// The home folder's own symlinks lead to its real path.
		if rel, ok := strings.CutPrefix(real, r.real+"/"); ok {
			path = filepath.Join(r.home, rel)
		}
	}
	return r.Save(path).Err()
}

// copyOf returns where the copy of path is.
func (r *Record) copyOf(path string) string {
	return filepath.Join(r.folder, "files", strings.TrimPrefix(path, r.home+"/"))
}

// Copies are what a run kept: the folder that holds them, each at its path
// from the home folder, and how many files and symlinks that is.
type Copies struct {
	Folder string
	Files  int
}

// End deletes each copy of what is still as it was, and a run folder left with
// none, and returns what is kept. What is saved after it goes in a new folder.
func (r *Record) End() (Copies, error) {
	if r.folder == "" {
		return Copies{}, nil
	}
	var errs []error
	copies := Copies{Folder: filepath.Join(r.folder, "files")}
	for _, path := range r.saved {
		copy := r.copyOf(path)
		if same(copy, path) {
			errs = append(errs, os.RemoveAll(copy))
			// And the folders made only to hold it.
			dir := filepath.Dir(copy)
			for dir != copies.Folder && os.Remove(dir) == nil {
				dir = filepath.Dir(dir)
			}
			continue
		}
		files, err := count(copy)
		copies.Files += files
		errs = append(errs, err)
	}
	if copies.Files == 0 {
		errs = append(errs, os.RemoveAll(r.folder))
		copies = Copies{}
	}
	r.folder, r.saved = "", nil
	return copies, errors.Join(errs...)
}

// Prune deletes the run folders more than Days days before now, by their names.
func Prune(stateDir string, now time.Time) error {
	dir := Dir(stateDir)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var errs []error
	for _, entry := range entries {
		made, err := time.ParseInLocation(runName, entry.Name(), time.Local)
		if err == nil && made.Before(now.AddDate(0, 0, -Days)) {
			errs = append(errs, os.RemoveAll(filepath.Join(dir, entry.Name())))
		}
	}
	return errors.Join(errs...)
}

// newRunFolder prunes dir, then makes a run's folder in it named for the time,
// or for the next second no other run's is.
func newRunFolder(dir string) (string, error) {
	now := time.Now()
	// resolve prunes too, and says when it can't.
	_ = Prune(filepath.Dir(dir), now)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for at := now; ; at = at.Add(time.Second) {
		folder := filepath.Join(dir, at.Format(runName))
		if err := os.Mkdir(folder, 0o700); !errors.Is(err, os.ErrExist) {
			return folder, err
		}
	}
}

// inside reports whether path is dir or in it.
func inside(path, dir string) bool { return strings.HasPrefix(path+"/", dir+"/") }

// holds reports whether path is dir or on the way to it, as dir is written or
// with its symlinks followed.
func holds(path, dir string) bool {
	if inside(dir, path) {
		return true
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	// Before the first run, dir doesn't exist yet: what it will be is the
	// nearest folder on its way that does.
	real, err := filepath.EvalSymlinks(dir)
	for at := dir; err != nil && at != "/"; {
		at = filepath.Dir(at)
		real, err = filepath.EvalSymlinks(at)
	}
	for ; err == nil && real != "/"; real = filepath.Dir(real) {
		if parent, err := os.Lstat(real); err == nil && os.SameFile(parent, info) {
			return true
		}
	}
	return false
}

// copyTree copies the file, symlink or folder from to to. Each folder it makes
// has mode 700, so that the copies are private and can be deleted. A socket or
// pipe has nothing to copy.
func copyTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := to + strings.TrimPrefix(path, from)
		switch {
		case entry.IsDir():
			return os.Mkdir(dest, 0o700)
		case entry.Type() == fs.ModeSymlink:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, dest)
		case entry.Type().IsRegular():
			return copyFile(path, dest)
		}
		return nil
	})
}

// The flags chflags calls uchg and uappnd, which keep a file from being deleted.
const undeletable = 0x2 | 0x4

// copyFile copies a regular file with its mode: as an APFS clone, which takes no
// space, or byte by byte where there can't be one. A clone keeps the file's
// flags, so it loses those that would keep it from being deleted.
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

// same reports whether what is at path is what copyTree copied to copy: the
// same files, with their modes and contents, and symlinks leading to the same
// places. A folder's own mode isn't compared, since its copy's is always 700.
func same(copy, path string) bool {
	c, err := os.Lstat(copy)
	if err != nil {
		return false
	}
	p, err := os.Lstat(path)
	if err != nil || c.Mode().Type() != p.Mode().Type() {
		return false
	}
	switch {
	case c.IsDir():
		want, err := copied(copy)
		if err != nil {
			return false
		}
		got, err := copied(path)
		return err == nil && slices.Equal(want, got) && !slices.ContainsFunc(want, func(name string) bool {
			return !same(filepath.Join(copy, name), filepath.Join(path, name))
		})
	case c.Mode().Type() == fs.ModeSymlink:
		a, errA := os.Readlink(copy)
		b, errB := os.Readlink(path)
		return errA == nil && errB == nil && a == b
	}
	if c.Mode() != p.Mode() || c.Size() != p.Size() {
		return false
	}
	a, errA := os.ReadFile(copy)
	b, errB := os.ReadFile(path)
	return errA == nil && errB == nil && string(a) == string(b)
}

// copied returns the names in dir that copyTree copies, sorted.
func copied(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || entry.Type() == fs.ModeSymlink || entry.Type().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

// count returns how many files and symlinks are at path.
func count(path string) (files int, err error) {
	err = filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files++
		}
		return err
	})
	return files, err
}

// tilde shortens a path in the home folder.
func tilde(home, path string) string {
	if rel, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rel
	}
	return path
}
