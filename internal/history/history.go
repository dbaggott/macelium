// Package history keeps, for each run that changes the home folder, a record
// of each path it changed, how and why, with a copy of what was at the path
// before, in a folder of the run's own under macelium's state folder. A copy
// stays only when what is at its path changed. Copies are deleted after Days
// days, and the record after RecordDays.
package history

import (
	"encoding/json"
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

	"github.com/dbaggott/macelium/internal/paths"
)

// Days is how many days copies are kept, and RecordDays how many a run's
// record is.
const (
	Days       = 30
	RecordDays = 365
)

// runName is the name of a run's folder, as a time layout.
const runName = "2006-01-02-150405"

// Dir returns the folder that holds each run's folder, in macelium's state
// folder.
func Dir(stateDir string) string { return filepath.Join(stateDir, "history") }

// Record is one run's record and copies.
type Record struct {
	// Command and Version are the run's, and Repo the state repo's commits,
	// as the run's record has them.
	Command, Version string
	Repo             Repo

	// home is the home folder as given, and real with its symlinks followed.
	home, real, dir string
	started         time.Time
	// folder is the run's, once it has an entry; saved are the paths copied
	// into its files folder.
	folder  string
	saved   []string
	entries []Entry
	// err is why the record could not be written since End last returned.
	err error
}

// New returns the record of a run whose home folder is home, keeping it in
// stateDir.
func New(home, stateDir string) *Record {
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		real = home
	}
	return &Record{home: home, real: real, dir: Dir(stateDir), started: time.Now()}
}

// Change is what a writer is about to do at Path, and who it is and why.
type Change struct {
	Path   string
	Effect Effect
	By     string
	Why    Why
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

// Save records each change as pending, with a copy of what is at its path,
// before the caller makes it. A path with nothing at it is recorded as a
// create, with nothing to copy. A path outside the home folder isn't
// recorded. A path that this run already recorded, or that is inside one it
// recorded, is as it was before the run changed it, so it isn't recorded
// again. When the outer one is a symlink, a path inside it is a file
// elsewhere, which stays. The caller changes nothing that Unsaved names.
func (r *Record) Save(changes ...Change) Unsaved {
	unsaved := Unsaved{home: r.home, why: map[string]error{}}
	// Compared by their parts, a path's contents come right after it.
	changes = slices.SortedFunc(slices.Values(changes), func(a, b Change) int {
		return slices.Compare(strings.Split(a.Path, "/"), strings.Split(b.Path, "/"))
	})
	recorded := len(r.entries)
	for _, c := range changes {
		if !inside(c.Path, r.home) || c.Path == r.home || slices.ContainsFunc(r.entries, func(e Entry) bool { return r.holds(e, c.Path) }) {
			continue
		}
		e := Entry{Path: strings.TrimPrefix(c.Path, r.home+"/"), Effect: c.Effect, By: c.By, Why: c.Why, Outcome: Pending}
		if _, err := os.Lstat(c.Path); errors.Is(err, os.ErrNotExist) {
			e.Effect = Create
		} else if err := r.save(c.Path); err != nil {
			unsaved.why[c.Path] = err
			e.Outcome, e.Reason = Left, "no copy could be saved: "+err.Error()
		} else {
			e.Copy = true
			r.saved = append(r.saved, c.Path)
		}
		r.entries = append(r.entries, e)
	}
	if len(r.entries) == recorded {
		return unsaved
	}
	// A record that can't be written loses nothing a copy would keep, so End
	// says so rather than the change waiting on it.
	if err := r.write(nil); err != nil {
		r.err = err
	}
	return unsaved
}

// Left records that the change at path was not made, for reason. A path the
// run didn't record has nothing to update.
func (r *Record) Left(path, reason string) {
	i := slices.IndexFunc(r.entries, func(e Entry) bool { return r.path(e) == path })
	if i < 0 {
		return
	}
	r.entries[i].Outcome, r.entries[i].Reason = Left, reason
	if err := r.write(nil); err != nil {
		r.err = err
	}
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
	if err := r.makeFolder(); err != nil {
		return err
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

// makeFolder makes the run's folder, if it has none yet.
func (r *Record) makeFolder() error {
	if r.folder != "" {
		return nil
	}
	folder, err := newRunFolder(r.dir)
	if err != nil {
		return err
	}
	r.folder = folder
	return nil
}

// SaveFile is Save for the file a write to c's path lands on, through any
// symlink on the way. It returns why that could not be saved, or nil.
func (r *Record) SaveFile(c Change) error {
	c.Path = r.LandsOn(c.Path)
	return r.Save(c).Err()
}

// LandsOn returns the file a write to path lands on, through any symlink on
// the way, in the home folder as it is given where it is in it.
func (r *Record) LandsOn(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	// The home folder's own symlinks lead to its real path.
	if rel, ok := strings.CutPrefix(real, r.real+"/"); ok {
		return filepath.Join(r.home, rel)
	}
	return real
}

// holds reports whether e records what was at path before the run: e has a
// copy, or there was nothing, at path or a folder holding it.
func (r *Record) holds(e Entry, path string) bool {
	return (e.Copy || e.Effect == Create) && inside(path, r.path(e))
}

// path returns the path e is of.
func (r *Record) path(e Entry) string { return filepath.Join(r.home, e.Path) }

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

// End settles each pending entry: changed when what is at its path changed,
// left otherwise. It deletes the copy of what is still as it was, records
// the run's end with status, and returns what is kept. What is saved after it
// goes in a new folder.
func (r *Record) End(status Status) (Copies, error) {
	if r.folder == "" {
		err := r.err
		r.entries, r.err = nil, nil
		return Copies{}, err
	}
	errs := []error{r.err}
	files := filepath.Join(r.folder, "files")
	copies := Copies{Folder: files}
	for i := range r.entries {
		e := &r.entries[i]
		path := r.path(*e)
		if !e.Copy {
			if e.Outcome == Pending {
				// A create, which changed something once there is something.
				e.Outcome = Left
				if _, err := os.Lstat(path); err == nil {
					e.Outcome = Changed
				}
			}
			continue
		}
		copy := r.copyOf(path)
		if !same(copy, path) {
			if e.Outcome == Pending {
				e.Outcome = Changed
			}
			n, err := count(copy)
			copies.Files += n
			errs = append(errs, err)
			continue
		}
		if e.Outcome == Pending {
			e.Outcome = Left
		}
		e.Copy = false
		errs = append(errs, os.RemoveAll(copy))
		// And the folders made only to hold it.
		dir := filepath.Dir(copy)
		for dir != r.folder && os.Remove(dir) == nil {
			dir = filepath.Dir(dir)
		}
	}
	ended := time.Now()
	errs = append(errs, r.write(&runEnd{ended, status}))
	if copies.Files == 0 {
		copies = Copies{}
	}
	r.folder, r.saved, r.entries, r.err = "", nil, nil, nil
	r.started = ended
	return copies, errors.Join(errs...)
}

// write writes the run's record, with its end once it has one.
func (r *Record) write(end *runEnd) error {
	if err := r.makeFolder(); err != nil {
		return err
	}
	run := Run{
		Command: r.Command, Version: r.Version, Started: r.started, Repo: r.Repo,
		Entries: r.entries,
	}
	if end != nil {
		run.Ended, run.Status = &end.at, &end.status
	}
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}
	return paths.WriteAtomic(filepath.Join(r.folder, recordFile), append(data, '\n'), 0o600)
}

type runEnd struct {
	at     time.Time
	status Status
}

// Prune deletes the copies of runs more than Days days before now, and the
// runs' folders more than RecordDays days before, by their names.
func Prune(stateDir string, now time.Time) error {
	dir := Dir(stateDir)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var errs []error
	for _, entry := range entries {
		made, err := time.ParseInLocation(runName, entry.Name(), time.Local)
		switch {
		case err != nil:
		case made.Before(now.AddDate(0, 0, -RecordDays)):
			errs = append(errs, os.RemoveAll(filepath.Join(dir, entry.Name())))
		case made.Before(now.AddDate(0, 0, -Days)):
			errs = append(errs, os.RemoveAll(filepath.Join(dir, entry.Name(), "files")))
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
