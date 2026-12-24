package history

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Saved is a copy on disk, which is deleted whole: a folder's copy with part
// of it gone would, put back, delete that part from the home folder.
type Saved struct {
	// Run is the name of the run that kept it.
	Run string
	// Path is what it is a copy of, from the home folder: an entry's path, or
	// a file's that no entry holds, as where the run was killed or its record
	// can't be read.
	Path string
	// At is where the copy is.
	At string

	// files is the folder the run's copies are in.
	files string
}

// AllSaved returns every copy on disk, the newest run's first. It goes by what
// is there, not by the records, so that no copy is missed. What can't be read
// is in the error, and the rest are returned.
func AllSaved(stateDir string) ([]Saved, error) {
	dir := Dir(stateDir)
	folders, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	runs, err := Runs(stateDir)
	errs := []error{err}
	entries := map[string][]Entry{}
	for _, run := range runs {
		entries[run.Name] = run.Entries
	}
	var all []Saved
	for _, folder := range slices.Backward(folders) {
		if _, err := time.ParseInLocation(runName, folder.Name(), time.Local); err != nil {
			continue
		}
		files := filepath.Join(dir, folder.Name(), "files")
		if absent(files) {
			continue
		}
		errs = append(errs, filepath.WalkDir(files, func(at string, entry fs.DirEntry, err error) error {
			if err != nil {
				// The rest of the run's copies are still found.
				errs = append(errs, err)
				return nil
			}
			if at == files {
				return nil
			}
			path, err := filepath.Rel(files, at)
			if err != nil {
				return err
			}
			whole := slices.ContainsFunc(entries[folder.Name()], func(e Entry) bool { return e.Copy && e.Path == path })
			if !whole && entry.IsDir() {
				return nil
			}
			all = append(all, Saved{Run: folder.Name(), Path: path, At: at, files: files})
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}))
	}
	return all, errors.Join(errs...)
}

// Files returns the paths of the regular files in the copy.
func (s Saved) Files() ([]string, error) {
	var files []string
	err := filepath.WalkDir(s.At, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			files = append(files, path)
		}
		return err
	})
	return files, err
}

// Delete deletes the copy, and the folders made only to hold it. The folder of
// the run's copies stays, which is how CopyOf tells it from an expired one.
func (s Saved) Delete() error {
	if err := os.RemoveAll(s.At); err != nil {
		return err
	}
	for dir := filepath.Dir(s.At); dir != s.files && os.Remove(dir) == nil; {
		dir = filepath.Dir(dir)
	}
	return nil
}
