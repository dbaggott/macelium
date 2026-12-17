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

// Sides is what each side of a file edited on both sides changed since the
// last sync, as diffs against its base, and whether those edits merge, or
// else overlap. Edits git merge-file cannot merge at all, as in a binary
// file, do neither.
type Sides struct {
	Mac, Repo       gitdiff.File
	Merges, Overlap bool
}

// Sides returns the sides of the target of an item edited on both sides
// that the last check could compare: one with a plain-file source in the
// checkout and a base.
func (c *Component) Sides(target string) (Sides, bool) {
	s, ok := c.sides[target]
	return s, ok
}

// compareSides tells, for an item edited on this Mac whose source is a
// plain file in the checkout, whether the source has changed since the target
// was last synced, and, when it has and there is a base, what each side
// changed. It reports whether the two merge. A plain file's source is what
// chezmoi would write, so it is read as it is.
func (c *Component) compareSides(env *component.Env, it component.Item) bool {
	entry, ok := c.record.Get(it.Target)
	if !ok {
		return false
	}
	repoHash, ok := fileHash(it.Source)
	if !ok {
		return false
	}
	c.repo[it.Target] = sinceSync(repoHash, entry)
	if c.repo[it.Target] != repoChanged {
		return false
	}
	base, remove, ok := c.baseFile(env, it.Target, it.Source)
	if !ok {
		return false
	}
	defer remove()
	mac, err := diffFiles(base, it.Target)
	if err != nil {
		return false
	}
	repo, err := diffFiles(base, it.Source)
	if err != nil {
		return false
	}
	_, conflicts, err := merge(base, it.Target, it.Source)
	merges := err == nil && conflicts == 0
	c.sides[it.Target] = Sides{Mac: mac, Repo: repo, Merges: merges, Overlap: err == nil && conflicts > 0}
	return merges
}

// diffFiles returns what changed from file a to file b, its hunks only,
// with the lines each adds and removes counted.
func diffFiles(a, b string) (gitdiff.File, error) {
	f, err := rawDiffFiles(a, b)
	if err != nil {
		return gitdiff.File{}, err
	}
	f.Header = nil
	return f, nil
}

func rawDiffFiles(a, b string) (gitdiff.File, error) {
	if resolved, ok := resolveFileTarget(a); ok {
		a = resolved
	}
	if resolved, ok := resolveFileTarget(b); ok {
		b = resolved
	}
	out, errs, status := run.Split("git", "diff", "--no-index", "--no-color", "--no-ext-diff", "-U3", "--", a, b)
	if status > 1 {
		return gitdiff.File{}, errors.New(run.Failure("git diff", strings.TrimSpace(out+"\n"+errs), status))
	}
	files := gitdiff.Parse(out)
	if len(files) == 0 {
		return gitdiff.File{}, nil
	}
	return files[0], nil
}

// merge returns the merge of the edits target and source each made to
// base, and how many of them overlap, or an error when git merge-file
// cannot merge them at all.
func merge(base, target, source string) (merged []byte, conflicts int, err error) {
	if resolved, ok := resolveFileTarget(target); ok {
		target = resolved
	}
	cmd := exec.Command("git", "merge-file", "-p", "-q", target, base, source)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	// git merge-file exits with the number of conflicts, up to 127, and
	// negative, so 255, on an error.
	if status := run.Status(err); err != nil && (status < 1 || status > 127) {
		return nil, 0, errors.New(run.Failure("git merge-file", strings.TrimSpace(errs.String()), status))
	} else if err != nil {
		return nil, status, nil
	}
	return out.Bytes(), 0, nil
}

// Merge writes into each item's source, under w's root, the merge of the
// edits it and its target made since the last sync, refusing an item Adopt
// would refuse, or whose sides no longer merge or whose base is no longer
// found.
func (c *Component) Merge(w component.StateWriter, env *component.Env, decisions []component.Decision) (merged []component.Decision, refused []component.Refusal, err error) {
	for _, d := range decisions {
		item := d.Item
		target := item.Target
		if !inCheckout(env, item.Source) || sourceKind(item.Source) != plainFile {
			refused = append(refused, component.Refusal{Item: item, Why: item.Source + " is no longer a plain file in the checkout"})
			continue
		}
		base, remove, ok := c.baseFile(env, target, item.Source)
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: "what was last synced to " + target + " is no longer in the state repo's history"})
			continue
		}
		result, conflicts, merr := merge(base, target, item.Source)
		remove()
		if merr != nil || conflicts > 0 {
			refused = append(refused, component.Refusal{Item: item, Why: "the edits to " + target + " on this Mac and in the state repo no longer merge"})
			continue
		}
		rel, err := sourcePath(env, item)
		if err != nil {
			return merged, refused, err
		}
		err = w.Edit(func(root string) ([]string, error) {
			path := filepath.Join(root, rel)
			if source, err := os.ReadFile(path); err != nil || bytes.Equal(source, result) {
				return nil, err
			}
			// WriteFile keeps an existing file's mode.
			return []string{rel}, os.WriteFile(path, result, 0o644)
		})
		if err != nil {
			return merged, refused, err
		}
		merged = append(merged, d)
	}
	return merged, refused, nil
}
