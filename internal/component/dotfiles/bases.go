package dotfiles

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

// A dotfile's base is its contents as last synced: what chezmoi last wrote
// to it, so what both this Mac and the state repo started from. chezmoi
// records only the hash of what it wrote, so whenever a check finds a
// target whose contents hash to that, it keeps the contents as the base.
// That covers every write, macelium's or the user's own chezmoi apply. A
// base counts only while its hash is still the one chezmoi recorded: a
// write since that macelium has not seen makes it stale. Bases are kept
// only for plain-file sources, the only ones whose two sides are compared
// or merged, so an encrypted target gets no extra plaintext copy.

// basesDir holds the bases, by target path relative to the home
// directory.
func basesDir(env *component.Env) string {
	return filepath.Join(env.StateDir, "dotfile-bases")
}

// basePath returns where target's base is kept, or false for a target
// outside the home directory or with no state directory to keep it in.
func basePath(env *component.Env, target string) (string, bool) {
	if env.StateDir == "" {
		return "", false
	}
	rel, err := filepath.Rel(env.Home, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return filepath.Join(basesDir(env), rel), true
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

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

// validBase returns the path of target's base when it holds what chezmoi
// last wrote to target, recorded.
func validBase(env *component.Env, target, recorded string) (string, bool) {
	path, ok := basePath(env, target)
	if !ok {
		return "", false
	}
	hash, ok := fileHash(path)
	return path, ok && hash == recorded
}

// captureBases keeps as its base each target with a plain-file source whose
// contents are what chezmoi last wrote to it, written being those hashes by
// target. A base that is already current is left as it is, so only a
// target that needs a base asks chezmoi for its source. A failure costs
// only the base, so it is not reported: the file shows as it would with no
// base.
func captureBases(env *component.Env, written map[string]string) {
	want := map[string][]byte{}
	for target, recorded := range written {
		path, ok := basePath(env, target)
		if !ok {
			continue
		}
		if hash, ok := fileHash(path); ok && hash == recorded {
			continue
		}
		info, err := os.Lstat(target)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		data, err := os.ReadFile(target)
		if err != nil || hashOf(data) != recorded {
			continue
		}
		want[target] = data
	}
	if len(want) == 0 {
		return
	}
	sources, err := managedSources()
	if err != nil {
		return
	}
	for target, data := range want {
		if source, ok := sources[target]; ok && sourceKind(source) == plainFile {
			path, _ := basePath(env, target)
			_ = writePrivate(path, data)
		}
	}
}

// managedSources returns the source of each file chezmoi manages, by
// target, from one chezmoi managed.
func managedSources() (map[string]string, error) {
	out, status := run.Output("chezmoi", "managed", "--include=files", "--path-style=all", "--format=json")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi managed", out, status))
	}
	var entries map[string]struct {
		Absolute       string `json:"absolute"`
		SourceAbsolute string `json:"sourceAbsolute"`
	}
	if err := json.Unmarshal([]byte(out), &entries); err != nil {
		return nil, err
	}
	sources := map[string]string{}
	for _, e := range entries {
		sources[e.Absolute] = e.SourceAbsolute
	}
	return sources, nil
}

// writePrivate writes data to path with mode 0600, in a directory only the
// user can read, as a dotfile can hold secrets. It replaces any file there
// whole, so a reader never sees half of one.
func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".base-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	// CreateTemp makes the file 0600 already.
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Sides is what each side of a file edited on both sides changed since the
// last sync, as diffs against its base, and whether those edits merge
// without overlapping.
type Sides struct {
	Mac, Repo FileDiff
	Merges    bool
}

// Sides returns the sides of the target of an item edited on both sides
// that the last check could compare: one with a plain-file source in the
// checkout and a current base.
func (c *Component) Sides(target string) (Sides, bool) {
	s, ok := c.sides[target]
	return s, ok
}

// compareSides tells, for an item edited on this Mac whose source is a
// plain file in the checkout, whether the source has changed since chezmoi
// last wrote the target, and, when it has and the base is current, what
// each side changed and whether the two merge, offering MergeBoth when they
// do. A plain file's source is what chezmoi would write, so it is read as
// it is.
func (c *Component) compareSides(env *component.Env, it *component.Item) {
	recorded, ok := c.written[it.Target]
	if !ok {
		return
	}
	repoHash, ok := fileHash(it.Source)
	if !ok {
		return
	}
	both := repoHash != recorded
	c.both[it.Target] = both
	if !both {
		return
	}
	base, ok := validBase(env, it.Target, recorded)
	if !ok {
		return
	}
	mac, err := diffFiles(base, it.Target)
	if err != nil {
		return
	}
	repo, err := diffFiles(base, it.Source)
	if err != nil {
		return
	}
	_, merges := merge(base, it.Target, it.Source)
	c.sides[it.Target] = Sides{Mac: mac, Repo: repo, Merges: merges}
	if merges {
		it.Resolutions = append(it.Resolutions, component.MergeBoth)
	}
}

// diffFiles returns what changed from file a to file b, its hunks only,
// with the lines each adds and removes counted.
func diffFiles(a, b string) (FileDiff, error) {
	out, errs, status := run.Split("git", "diff", "--no-index", "--no-color", "--no-ext-diff", "-U3", "--", a, b)
	if status > 1 {
		return FileDiff{}, errors.New(run.Failure("git diff", strings.TrimSpace(out+"\n"+errs), status))
	}
	var d FileDiff
	inHunk := false
	for _, line := range strings.Split(out, "\n") {
		inHunk = inHunk || strings.HasPrefix(line, "@@")
		if !inHunk {
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			d.Added++
		case strings.HasPrefix(line, "-"):
			d.Removed++
		}
		d.Lines = append(d.Lines, line)
	}
	return d, nil
}

// merge returns the merge of the edits target and source each made to
// base, and whether they merged with none overlapping.
func merge(base, target, source string) ([]byte, bool) {
	cmd := exec.Command("git", "merge-file", "-p", "-q", target, base, source)
	var out bytes.Buffer
	cmd.Stdout = &out
	if cmd.Run() != nil {
		return nil, false
	}
	return out.Bytes(), true
}

// Merge writes to this Mac each item's merge of the edits it and its
// source made since the last sync, for Adopt to adopt, refusing an item
// whose sides no longer merge or whose base is no longer current. undo puts
// the targets written back as they were.
func (c *Component) Merge(env *component.Env, items []component.Item) (merged []component.Item, refused []component.Refusal, undo func() error, err error) {
	originals := map[string][]byte{}
	undo = func() error {
		var errs []error
		for target, data := range originals {
			errs = append(errs, os.WriteFile(target, data, 0o600))
		}
		return errors.Join(errs...)
	}
	for _, item := range items {
		target := item.Target
		base, ok := validBase(env, target, c.written[target])
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: target + " no longer has a current copy of what was last synced"})
			continue
		}
		result, ok := merge(base, target, item.Source)
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: "the edits to " + target + " on this Mac and in the state repo now overlap"})
			continue
		}
		data, rerr := os.ReadFile(target)
		if rerr != nil {
			return merged, refused, undo, rerr
		}
		// WriteFile keeps an existing file's mode.
		if werr := os.WriteFile(target, result, 0o600); werr != nil {
			return merged, refused, undo, errors.Join(werr, os.WriteFile(target, data, 0o600))
		}
		originals[target] = data
		merged = append(merged, item)
	}
	return merged, refused, undo, nil
}
