// Package syncrecord is macelium's record of the state repo as this Mac last
// synced it: for each file chezmoi applies for macelium, the latest commit of
// the state repo at which macelium saw this Mac's file equal to what the state
// repo gave this Mac, and that content's hash. It is a fact, not a log: every
// check of it can be made again, so nothing depends on an earlier run having
// finished.
//
// It is macelium's state, under ~/.local/state/macelium/, so a record that is
// absent or can't be read is empty.
package syncrecord

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/paths"
)

// header is the record file's first line, which names its format.
const header = "macelium sync record 1"

// Entry is what a file's record holds: the commit, and the hash of its
// content then (Hash).
type Entry struct{ Commit, Hash string }

// Record is the sync record, by path on this Mac.
type Record struct {
	// entries are by path as paths.Comparable gives it.
	entries map[string]stored
}

type stored struct {
	path string
	Entry
}

// New returns an empty record.
func New() *Record { return &Record{entries: map[string]stored{}} }

// File returns the record's path in stateDir.
func File(stateDir string) string { return filepath.Join(stateDir, "sync-record") }

// Read returns the record in stateDir, which is empty when there is none or
// it can't be read.
func Read(stateDir string) *Record {
	r := New()
	if stateDir == "" {
		return r
	}
	data, err := os.ReadFile(File(stateDir))
	if err != nil {
		return r
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if lines[0] != header {
		return r
	}
	for _, line := range lines[1:] {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 || fields[0] == "" || !filepath.IsAbs(fields[2]) {
			return New()
		}
		r.Set(fields[2], Entry{Commit: fields[0], Hash: fields[1]})
	}
	return r
}

func key(path string) string { return paths.Comparable(path, false) }

// Get returns path's entry, and whether it has one.
func (r *Record) Get(path string) (Entry, bool) {
	s, ok := r.entries[key(path)]
	return s.Entry, ok
}

// Set records e as path's entry.
func (r *Record) Set(path string, e Entry) { r.entries[key(path)] = stored{path, e} }

// Delete deletes path's entry.
func (r *Record) Delete(path string) { delete(r.entries, key(path)) }

// Paths returns the paths with an entry, sorted.
func (r *Record) Paths() []string {
	var out []string
	for _, s := range r.entries {
		out = append(out, s.path)
	}
	slices.Sort(out)
	return out
}

// Write writes the record to stateDir, replacing the one there whole. Only
// the user can read it, as the paths of their files are in it.
func (r *Record) Write(stateDir string) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(header + "\n")
	for _, path := range r.Paths() {
		// A line can't hold it, and one that broke would make the whole
		// record unreadable: the file has no entry instead.
		if strings.Contains(path, "\n") {
			continue
		}
		e := r.entries[key(path)]
		b.WriteString(e.Commit + "\t" + e.Hash + "\t" + path + "\n")
	}
	temp, err := os.CreateTemp(stateDir, ".sync-record-*")
	if err != nil {
		return err
	}
	_, werr := temp.WriteString(b.String())
	if err := errors.Join(werr, temp.Close()); err != nil {
		return errors.Join(err, os.Remove(temp.Name()))
	}
	if err := os.Rename(temp.Name(), File(stateDir)); err != nil {
		return errors.Join(err, os.Remove(temp.Name()))
	}
	return nil
}

// Forget deletes the record in stateDir, when there is one.
func Forget(stateDir string) error {
	if err := os.Remove(File(stateDir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Hash returns the hash an entry holds of what is at path, and false when
// nothing is, or what is can't be read: of a file, its mode, which chezmoi
// syncs too, and its contents' SHA-256 (Contents), of a symlink, where it
// leads, and of a directory, which has no contents of its own, "".
func Hash(path string) (string, bool) {
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return "", false
	case info.IsDir():
		return "", true
	case info.Mode()&os.ModeSymlink != 0:
		to, err := os.Readlink(path)
		if err != nil {
			return "", false
		}
		return "symlink:" + Of([]byte(to)), true
	case !info.Mode().IsRegular():
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return fmt.Sprintf("%o:%s", info.Mode().Perm(), Of(data)), true
}

// Contents returns the SHA-256 of a file's contents in hash, which Hash
// returned, or "" for anything but a file.
func Contents(hash string) string {
	if strings.HasPrefix(hash, "symlink:") {
		return ""
	}
	_, sum, _ := strings.Cut(hash, ":")
	return sum
}

// Of returns the hash of a file's contents.
func Of(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
