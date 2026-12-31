// Package history keeps, for each run that applies changes or changes the home
// folder, a record of how it went and of each path it changed, how and why,
// with a copy of what was at the path before, in a folder of the run's own
// under macelium's state folder. A copy stays only when what is at its path
// changed. Copies are deleted after the days a Record's Days gives, or when
// the user says, and the record after RecordDays of those.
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
	"time"
)

// MinRecordDays is the fewest days a run's record is kept, however few its
// copies are.
const MinRecordDays = 365

// RecordDays returns how many days a run's record is kept when its copies are
// kept for days: never fewer, so the record lasts at least as long as they do.
func RecordDays(days int) int { return max(MinRecordDays, days) }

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
	// Days returns how many days copies are kept, or false when that can't be
	// known, which skips the prune a run's first entry makes. Nil is false.
	Days func() (int, bool)

	// home is the home folder as given, and real with its symlinks followed.
	home, real, dir string
	started         time.Time
	// folder is the run's, once it has an entry or is applying; saved are the
	// paths copied into its files folder.
	folder  string
	saved   []string
	entries []Entry
	// applying is when Applying was called, if it was, and step the logged step
	// in progress since.
	applying *time.Time
	step     *Step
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

// Save records each change as pending, before the caller makes it, with what
// was at its path before the run: a copy of it, or that there was nothing, as
// a create. A path inside one the run already recorded that way is as that
// record has it, so it gets an entry of its own and no copy of its own. A
// path that already has an entry with what was there isn't recorded again,
// nor is a path outside the home folder. When the outer one is a symlink, a
// path inside it is a file elsewhere, which stays. The caller changes nothing
// that Unsaved names.
func (r *Record) Save(changes ...Change) Unsaved {
	unsaved := Unsaved{home: r.home, why: map[string]error{}}
	// Compared by their parts, a path's contents come right after it.
	changes = slices.SortedFunc(slices.Values(changes), func(a, b Change) int {
		return slices.Compare(strings.Split(a.Path, "/"), strings.Split(b.Path, "/"))
	})
	recorded := len(r.entries)
	for _, c := range changes {
		if !inside(c.Path, r.home) || c.Path == r.home {
			continue
		}
		before, known := r.before(c.Path)
		if known && slices.ContainsFunc(r.entries, func(e Entry) bool { return r.path(e) == c.Path }) {
			continue
		}
		e := Entry{Path: strings.TrimPrefix(c.Path, r.home+"/"), Effect: c.Effect, By: c.By, Why: c.Why, Outcome: Pending}
		switch {
		case known:
			// Inside a symlink the copy holds, path was a file elsewhere.
			if copy, link := copyAt(r.files(), before.Path, e.Path); !before.Copy || link == "" && absent(copy) {
				e.Effect = Create
			}
		case absent(c.Path):
			e.Effect = Create
		default:
			if err := r.save(c.Path); err != nil {
				unsaved.why[c.Path] = err
				e.Outcome, e.Reason = Left, "no copy could be saved: "+err.Error()
			} else {
				e.Copy = true
				r.saved = append(r.saved, c.Path)
			}
		}
		r.entries = append(r.entries, e)
	}
	if len(r.entries) == recorded {
		return unsaved
	}
	// A record that can't be written loses nothing a copy would keep, so End
	// says so rather than the change waiting on it.
	r.update()
	return unsaved
}

// Applying records that the run is about to apply changes, whether or not a
// file will be among them, so that a run cut off from here on is known by a
// record with no end (CutOff). End says when it can't be written.
func (r *Record) Applying() {
	now := time.Now()
	r.applying = &now
	r.update()
}

// StartStep records the logged step in progress, for a run that is applying.
func (r *Record) StartStep(step Step) {
	if r.applying != nil {
		r.step = &step
		r.update()
	}
}

// EndStep records that no logged step is in progress.
func (r *Record) EndStep() {
	if r.step != nil {
		r.step = nil
		r.update()
	}
}

// update writes the record of a run still going, keeping why it can't for
// End.
func (r *Record) update() {
	if err := r.write(nil); err != nil {
		r.err = err
	}
}

// Left records that the change at path was not made, for reason, on the
// latest entry for path. A path the run didn't record has nothing to update.
func (r *Record) Left(path, reason string) {
	for i := len(r.entries) - 1; i >= 0; i-- {
		if r.path(r.entries[i]) == path {
			r.entries[i].Outcome, r.entries[i].Reason = Left, reason
			r.update()
			return
		}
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
	if err := copyTree(path, to, keeping{}); err != nil {
		return errors.Join(err, os.RemoveAll(to))
	}
	return nil
}

// makeFolder makes the run's folder, if it has none yet.
func (r *Record) makeFolder() error {
	if r.folder != "" {
		return nil
	}
	folder, err := newRunFolder(r.dir, r.Days)
	if err != nil {
		return err
	}
	r.folder = folder
	return nil
}

// SaveFile is Save for the file a write to c's path lands on, through any
// symlink on the way. It returns why that could not be saved, or nil.
func (r *Record) SaveFile(c Change) error {
	path, err := r.LandsOn(c.Path)
	if err != nil {
		return err
	}
	c.Path = path
	return r.Save(c).Err()
}

// LandsOn returns the path a write to path lands on, through any symlink on
// the way, including one whose target doesn't exist yet. A path in the home
// folder is given from the home folder as it was given to New.
func (r *Record) LandsOn(path string) (string, error) {
	real, err := landsOn(path, 0)
	if err != nil {
		return "", err
	}
	// The home folder's own symlinks lead to its real path.
	if rel, ok := strings.CutPrefix(real, r.real+"/"); ok {
		return filepath.Join(r.home, rel), nil
	}
	return real, nil
}

// maxLinks is how many symlinks landsOn follows before it takes them to be a
// loop.
const maxLinks = 32

// landsOn is LandsOn without the home folder, having followed links symlinks.
// What is missing at the end of path is joined to where its nearest existing
// folder leads.
func landsOn(path string, links int) (string, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		dir, err := landsOn(filepath.Dir(path), links)
		return filepath.Join(dir, filepath.Base(path)), err
	case err != nil:
		return "", err
	case info.Mode().Type() != fs.ModeSymlink:
		return filepath.EvalSymlinks(path)
	case links == maxLinks:
		return "", fmt.Errorf("%s: too many levels of symbolic links", path)
	}
	to, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(to) {
		// Resolved first, so that a .. in to leaves the folder the link is in.
		dir, err := filepath.EvalSymlinks(filepath.Dir(path))
		if err != nil {
			return "", err
		}
		to = filepath.Join(dir, to)
	}
	return landsOn(to, links+1)
}

// before returns the entry that records what was at path before the run:
// the innermost entry, at path or a folder holding it, with a copy or of a
// create.
func (r *Record) before(path string) (Entry, bool) {
	return innermost(r.entries, func(e Entry) bool {
		return (e.Copy || e.Effect == Create) && inside(path, r.path(e))
	})
}

// unchanged reports whether what is at path is what was there before the run,
// as before has it.
func (r *Record) unchanged(path string) bool {
	if e, _ := r.before(path); e.Copy {
		copy, link := copyAt(r.files(), e.Path, strings.TrimPrefix(path, r.home+"/"))
		switch {
		case link != "":
			// What is at path is as it was while the symlink holding it is.
			return Same(filepath.Join(r.files(), link), filepath.Join(r.home, link))
		case !absent(copy):
			return Same(copy, path)
		}
	}
	return absent(path)
}

// files returns the folder the run's copies are in.
func (r *Record) files() string { return filepath.Join(r.folder, "files") }

// copyAt returns where the copy of path is in files, under the copy of of,
// which holds it, both from the home folder; or, when a symlink in that copy
// holds path, that symlink's path instead.
func copyAt(files, of, path string) (copy, link string) {
	for at := of; at != path; at = filepath.Join(at, strings.Split(strings.TrimPrefix(path, at+"/"), "/")[0]) {
		if info, err := os.Lstat(filepath.Join(files, at)); err == nil && info.Mode().Type() == fs.ModeSymlink {
			return "", at
		}
	}
	return filepath.Join(files, path), ""
}

// path returns the path e is of.
func (r *Record) path(e Entry) string { return filepath.Join(r.home, e.Path) }

// copyOf returns where the copy of path is.
func (r *Record) copyOf(path string) string {
	return filepath.Join(r.files(), strings.TrimPrefix(path, r.home+"/"))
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
	defer func() { r.applying = nil }()
	if r.folder == "" {
		err := r.err
		r.entries, r.err = nil, nil
		return Copies{}, err
	}
	errs := []error{r.err}
	copies := Copies{Folder: r.files()}
	// Every outcome first, since deleting a folder's copy loses what was
	// before at the paths inside it.
	for i, e := range r.entries {
		if e.Outcome == Pending {
			r.entries[i].Outcome = Changed
			if r.unchanged(r.path(e)) {
				r.entries[i].Outcome = Left
			}
		}
	}
	for i := range r.entries {
		e := &r.entries[i]
		if !e.Copy {
			continue
		}
		path := r.path(*e)
		copy := r.copyOf(path)
		if !Same(copy, path) {
			n, err := count(copy)
			copies.Files += n
			errs = append(errs, err)
			continue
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
		Entries: r.entries, Applying: r.applying, Step: r.step,
	}
	if end != nil {
		run.Ended, run.Status = &end.at, &end.status
	}
	return writeRun(r.folder, run)
}

type runEnd struct {
	at     time.Time
	status Status
}

// Prune deletes the copies of runs more than days days before now, and the
// runs' folders more than RecordDays(days) days before, by their names. It also
// finishes any Delete that was cut short.
func Prune(stateDir string, now time.Time, days int) error {
	dir := Dir(stateDir)
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var errs []error
	for _, entry := range entries {
		made, err := time.ParseInLocation(runName, entry.Name(), time.Local)
		if err == nil {
			errs = append(errs, finishDeleting(filepath.Join(dir, entry.Name())))
		}
		switch {
		case err != nil:
		case made.Before(now.AddDate(0, 0, -RecordDays(days))):
			errs = append(errs, os.RemoveAll(filepath.Join(dir, entry.Name())))
		case made.Before(now.AddDate(0, 0, -days)):
			errs = append(errs, os.RemoveAll(filepath.Join(dir, entry.Name(), "files")))
		}
	}
	return errors.Join(errs...)
}

// newRunFolder prunes dir, when days gives how many days copies are kept,
// then makes a run's folder in it named for the time, or for the next second
// no other run's is.
func newRunFolder(dir string, days func() (int, bool)) (string, error) {
	now := time.Now()
	if days != nil {
		// resolve prunes too, and says when it can't.
		if n, ok := days(); ok {
			_ = Prune(filepath.Dir(dir), now, n)
		}
	}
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

// innermost returns the entry that matches with the longest path, the latest
// of those with that path.
func innermost(entries []Entry, match func(Entry) bool) (Entry, bool) {
	var found Entry
	ok := false
	for _, e := range entries {
		if match(e) && (!ok || len(e.Path) >= len(found.Path)) {
			found, ok = e, true
		}
	}
	return found, ok
}

// absent reports whether there is nothing at path, a symlink not followed.
func absent(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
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

// copyTree copies the file, symlink or folder from to to, keeping what keep
// says besides each file's mode and contents. A socket or pipe has nothing to
// copy.
func copyTree(from, to string, keep keeping) error {
	if keep.root == "" {
		keep.root = to
	}
	var folders []string
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dest := to + strings.TrimPrefix(path, from)
		switch {
		case entry.IsDir():
			if keep.modes {
				folders = append(folders, path)
			}
			return os.Mkdir(dest, 0o700)
		case entry.Type() == fs.ModeSymlink:
			if keep.follow != nil && keep.follow(path) {
				real, err := filepath.EvalSymlinks(path)
				if err != nil {
					return err
				}
				return copyTree(real, dest, keep)
			}
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if keep.link != nil {
				link = keep.link(path, strings.TrimPrefix(dest, keep.root+"/"), link)
			}
			return os.Symlink(link, dest)
		case entry.Type().IsRegular():
			return copyFile(path, dest)
		}
		return nil
	})
	// Innermost first, so that a folder whose mode keeps its owner out is
	// filled before it gets that mode.
	for i := len(folders) - 1; err == nil && i >= 0; i-- {
		var info fs.FileInfo
		if info, err = os.Lstat(folders[i]); err == nil {
			err = os.Chmod(to+strings.TrimPrefix(folders[i], from), info.Mode().Perm()|0o700)
		}
	}
	return err
}

// keeping is what copyTree keeps of what it copies besides each file's mode
// and contents. The zero value makes every folder mode 700, so that the copies
// are private and can be deleted, and keeps where each symlink leads.
type keeping struct {
	// modes keeps each folder's own mode, with its owner's access added, so
	// that the copy can be moved into place and written, as a read-only
	// folder's, in /nix/store say, could not be.
	modes bool
	// follow reports whether the symlink at path is copied as the folder it
	// leads to.
	follow func(path string) bool
	// link returns where the copy of the symlink at path leads, given the
	// copy's path in the whole copy, rel, and where the symlink leads, to.
	link func(path, rel, to string) string
	// root is the whole copy's path, which copyTree sets.
	root string
}

// copyBytes copies a regular file with its mode, byte by byte.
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

// Same reports whether what is at path is what copyTree copied to copy: the
// same files, with their modes and contents, and symlinks leading to the same
// places. A folder's own mode isn't compared, since its copy's is always 700.
func Same(copy, path string) bool {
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
			return !Same(filepath.Join(copy, name), filepath.Join(path, name))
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
