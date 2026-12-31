package history

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/paths"
)

// recordFile is the name of a run's record, in its folder.
const recordFile = "run.json"

// Run is one run's record, as run.json has it.
type Run struct {
	// Name is the run's folder's, which names the run.
	Name    string     `json:"-"`
	Command string     `json:"command"`
	Version string     `json:"version"`
	Started time.Time  `json:"started"`
	Ended   *time.Time `json:"ended,omitempty"`
	Repo    Repo       `json:"repo"`
	Status  *Status    `json:"status,omitempty"`
	Entries []Entry    `json:"entries"`
	// Applying is when the run began to apply changes, if it did, and Step the
	// logged step in progress when the record was written.
	Applying *time.Time `json:"applying,omitempty"`
	Step     *Step      `json:"step,omitempty"`
	// Told is whether the user was told that the run was cut off.
	Told bool `json:"told,omitempty"`

	folder string
}

// Repo is the state repo's commit before the run, and after it when the run
// pushed.
type Repo struct {
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// Step is a logged step: its command, and the packages the command was given,
// if any.
type Step struct {
	Name     string   `json:"name"`
	Packages []string `json:"packages,omitempty"`
}

// Status is how a run ended: Finished, Stopped with Reason, or Failed with
// the steps that failed.
type Status struct {
	State  string   `json:"state"`
	Reason string   `json:"reason,omitempty"`
	Failed []string `json:"failed,omitempty"`
}

// The states a run ends in.
const (
	Finished = "finished"
	Stopped  = "stopped"
	Failed   = "failed"
)

// Entry is what a run did at a path.
type Entry struct {
	// Path is from the home folder.
	Path   string `json:"path"`
	Effect Effect `json:"effect"`
	// By is the writer, named for the file it owns.
	By      string  `json:"by"`
	Why     Why     `json:"why"`
	Outcome Outcome `json:"outcome"`
	// Reason is why the change was left, when the run knows.
	Reason string `json:"reason,omitempty"`
	// Copy is whether the run kept a copy of what was at Path before.
	Copy bool `json:"copy"`
}

// Effect is what a change does to what is at its path.
type Effect string

const (
	Create  Effect = "create"
	Replace Effect = "replace"
	Edit    Effect = "edit"
	Remove  Effect = "remove"
)

// Why is how the run came to make a change: Asked, when the user chose it in
// this run, or Followed, when the run made it without a question.
type Why string

const (
	Asked    Why = "asked"
	Followed Why = "followed"
)

// Outcome is whether a change was made: Pending until the run knows.
type Outcome string

const (
	Pending Outcome = "pending"
	Changed Outcome = "changed"
	Left    Outcome = "left"
)

// Runs returns the runs with a record, newest first. A record that can't be
// read is in the error, and the rest are returned.
func Runs(stateDir string) ([]Run, error) {
	dir := Dir(stateDir)
	folders, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var runs []Run
	var errs []error
	for _, f := range folders {
		if _, err := time.ParseInLocation(runName, f.Name(), time.Local); err != nil || !f.IsDir() {
			continue
		}
		folder := filepath.Join(dir, f.Name())
		data, err := os.ReadFile(filepath.Join(folder, recordFile))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		run := Run{Name: f.Name(), folder: folder}
		if err == nil {
			err = json.Unmarshal(data, &run)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("could not read the record of %s: %w", f.Name(), err))
			continue
		}
		runs = append(runs, run)
	}
	// By when they started, which a name, in the time zone of its run,
	// doesn't always sort as.
	slices.SortFunc(runs, func(a, b Run) int {
		if c := b.Started.Compare(a.Started); c != 0 {
			return c
		}
		return strings.Compare(b.Name, a.Name)
	})
	return runs, errors.Join(errs...)
}

// CutOff returns the last run to apply changes when it was cut off before it
// ended and the user wasn't told, or false. The last is by when it began to
// apply them, since a run can wait for macelium's lock while one started
// after it goes first. A run still going looks cut off, so the caller holds
// the lock. A record that can't be read is as if there were none.
func CutOff(stateDir string) (Run, bool) {
	runs, _ := Runs(stateDir)
	var last Run
	for _, run := range runs {
		if run.Applying != nil && (last.Applying == nil || run.Applying.After(*last.Applying)) {
			last = run
		}
	}
	if last.Applying == nil || last.Ended != nil || last.Told {
		return Run{}, false
	}
	return last, true
}

// MarkTold records that the user was told the run was cut off.
func (run Run) MarkTold() error {
	run.Told = true
	return writeRun(run.folder, run)
}

// writeRun writes run's record in folder, its own.
func writeRun(folder string, run Run) error {
	data, err := json.MarshalIndent(run, "", "  ")
	if err != nil {
		return err
	}
	return paths.WriteAtomic(filepath.Join(folder, recordFile), append(data, '\n'), 0o600)
}

// Interrupted reports whether the run was killed before it ended, or before
// it knew how a change it started went.
func (run Run) Interrupted() bool {
	return run.Ended == nil || slices.ContainsFunc(run.Entries, func(e Entry) bool { return e.Outcome == Pending })
}

// Failed reports whether a change the run started was left, for a reason.
func (run Run) Failed() bool {
	return slices.ContainsFunc(run.Entries, func(e Entry) bool { return e.Outcome == Left && e.Reason != "" })
}

// Holding returns the run's entry for path, which is from the home folder,
// or else for the innermost folder or symlink that holds it.
func (run Run) Holding(path string) (Entry, bool) {
	return innermost(run.Entries, func(e Entry) bool { return inside(path, e.Path) })
}

// Copy is what the run kept of what was at a path, from the home folder.
type Copy struct {
	// Path is where the copy is, when there is one.
	Path string
	// Of is the path, from the home folder, of the entry whose copy holds it.
	Of string
	// Expired is a copy deleted for its age, and Deleted one the user had
	// deleted (Saved.Delete).
	Expired, Deleted bool
	// Link is a copy of a symlink that held path, which holds the link and
	// not path.
	Link bool
}

// CopyOf returns what the run kept of path: in the copy of the innermost
// entry, at path or a folder or symlink holding it, that has one.
func (run Run) CopyOf(path string) Copy {
	e, ok := innermost(run.Entries, func(e Entry) bool { return e.Copy && inside(path, e.Path) })
	if !ok {
		return Copy{}
	}
	files := filepath.Join(run.folder, "files")
	if _, err := os.Lstat(files); errors.Is(err, os.ErrNotExist) {
		return Copy{Of: e.Path, Expired: true}
	}
	if absent(filepath.Join(files, e.Path)) {
		return Copy{Of: e.Path, Deleted: true}
	}
	// A symlink on the way, the saved one or one inside it, holds the link
	// and not path.
	copy, link := copyAt(files, e.Path, path)
	if link != "" {
		return Copy{Of: e.Path, Link: true}
	}
	if _, err := os.Lstat(copy); err != nil {
		// The folder held no file at path when it was saved.
		return Copy{}
	}
	return Copy{Path: copy, Of: e.Path}
}

// Put puts what copy holds, a file with its mode, a symlink or a folder, at
// path in place of what is there. Each folder it makes has mode 700, as the
// copy's does. On an error it leaves what was at path.
func Put(copy, path string) error {
	return swapIn(path, func(put string) error { return copyTree(copy, put, keeping{}) })
}

// PutFolder puts a copy of the folder from at path in place of what is there,
// with every folder's own mode and its owner's access added, hidden files
// included. A symlink in it that follow reports is copied as the folder it
// leads to, and any other leads where link says, given its path, its copy's
// path from path, and where it leads. On an error it leaves what was at path.
func PutFolder(from, path string, follow func(path string) bool, link func(path, rel, to string) string) error {
	return swapIn(path, func(put string) error {
		return copyTree(from, put, keeping{modes: true, follow: follow, link: link})
	})
}

// swapIn has fill make, at the path it is given, what is to take path's
// place, beside path, then moves what is at path aside and the new one in. On
// an error it leaves what was at path.
func swapIn(path string, fill func(put string) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(path), ".macelium-restore-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	put, was := filepath.Join(work, "put"), filepath.Join(work, "was")
	if err := fill(put); err != nil {
		return err
	}
	// Moved aside whole, since rename replaces only a file with a file.
	if err := os.Rename(path, was); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(put, path); err != nil {
		if errBack := os.Rename(was, path); errBack != nil && !errors.Is(errBack, os.ErrNotExist) {
			return errors.Join(err, errBack)
		}
		return err
	}
	return nil
}
