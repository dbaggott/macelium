package dotfiles

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// A dotfile's base is its contents as last synced: what both this Mac and the
// state repo started from. The sync record has the commit it was synced at and
// the hash of its contents, so the base is its source in that commit, when
// that hashes to it. Only a plain-file source has one: its contents are what
// chezmoi writes.

// removeSavedBases removes the copies of dotfiles that macelium 0.37.0 and
// older saved as their bases, which nothing reads.
func removeSavedBases(env *component.Env) {
	if env.StateDir != "" {
		_ = os.RemoveAll(filepath.Join(env.StateDir, "dotfile-bases"))
	}
}

func hashOf(data []byte) string { return syncrecord.Of(data) }

// fileHash returns the hash of a regular file's contents, or false for
// anything else.
func fileHash(path string) (string, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return hashOf(data), true
}

// syncedVersion returns the contents entry was synced with: those of source,
// relative to the checkout, in entry's commit, or, with source "" or one that
// had other contents there, of whichever file there has them. It returns
// false when none does, or git fails.
func syncedVersion(env *component.Env, entry syncrecord.Entry, source string) ([]byte, bool) {
	if source != "" {
		data, err := exec.Command("git", "-C", env.Repo, "show", entry.Commit+":"+filepath.ToSlash(source)).Output()
		if err == nil && syncrecord.Of(data) == syncrecord.Contents(entry.Hash) {
			return data, true
		}
		// The source was renamed since, as a change of mode renames it.
	}
	tree, status := run.Output("git", "-C", env.Repo, "ls-tree", "-r", "--format=%(objecttype) %(objectname)", entry.Commit)
	if status != 0 {
		return nil, false
	}
	var blobs []string
	for _, line := range strings.Split(tree, "\n") {
		if id, ok := strings.CutPrefix(line, "blob "); ok {
			blobs = append(blobs, id)
		}
	}
	if len(blobs) == 0 {
		return nil, false
	}
	cmd := exec.Command("git", "-C", env.Repo, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(strings.Join(blobs, "\n") + "\n")
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	// Each is <id> blob <size>, its contents, and a newline.
	for len(out) > 0 {
		head, rest, ok := bytes.Cut(out, []byte("\n"))
		fields := strings.Fields(string(head))
		if !ok || len(fields) != 3 {
			return nil, false
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || len(rest) < size+1 {
			return nil, false
		}
		if data := rest[:size]; syncrecord.Of(data) == syncrecord.Contents(entry.Hash) {
			return data, true
		}
		out = rest[size+1:]
	}
	return nil, false
}

// syncedFile writes what target was last synced with (syncedVersion) to a
// temporary file for git to read, and returns its path and what removes it,
// or false when there is none. The file has target's name, which git
// attributes can go by, and only the user can read it, as a dotfile can hold
// secrets.
func syncedFile(env *component.Env, entry syncrecord.Entry, target, source string) (path string, remove func(), ok bool) {
	data, ok := syncedVersion(env, entry, source)
	if !ok {
		return "", nil, false
	}
	dir, err := os.MkdirTemp("", "macelium-base-")
	if err != nil {
		return "", nil, false
	}
	remove = func() { _ = os.RemoveAll(dir) }
	path = filepath.Join(dir, filepath.Base(target))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		remove()
		return "", nil, false
	}
	return path, remove, true
}

// baseFile is syncedFile of target, whose source is source, as the base of a
// merge: what source held in the sync record's commit.
func (c *Component) baseFile(env *component.Env, target, source string) (path string, remove func(), ok bool) {
	entry, synced := c.record.Get(target)
	rel, err := filepath.Rel(env.Repo, source)
	if !synced || err != nil {
		return "", nil, false
	}
	return syncedFile(env, entry, target, rel)
}

// diffFiles returns what changed from file a to file b, its hunks only,
// with the lines each adds and removes counted.
func diffFiles(a, b string) (gitdiff.File, error) {
	a, b = filePath(a), filePath(b)
	out, errs, status := run.Split("git", "diff", "--no-index", "--no-color", "--no-ext-diff", "-U3", "--", a, b)
	if status > 1 {
		return gitdiff.File{}, errors.New(run.Failure("git diff", strings.TrimSpace(out+"\n"+errs), status))
	}
	files := gitdiff.Parse(out)
	if len(files) == 0 {
		return gitdiff.File{}, nil
	}
	files[0].Header = nil
	return files[0], nil
}
