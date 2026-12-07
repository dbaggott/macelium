package dotfiles

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
)

// A dotfile's base is its contents as last synced: what chezmoi last wrote
// to it, so what both this Mac and the state repo started from. chezmoi
// records only the hash of what it wrote, so the base is the version in the
// source's git history whose contents hash to that. The hash proves the
// contents, so any ref may supply them. Only a plain-file source has one:
// its contents are what chezmoi writes.

// removeSavedBases removes the copies of dotfiles that macelium 0.37.0 and
// older saved as their bases, which nothing reads.
func removeSavedBases(env *component.Env) {
	if env.StateDir != "" {
		_ = os.RemoveAll(filepath.Join(env.StateDir, "dotfile-bases"))
	}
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

// findBase returns the version of source in the checkout's history whose
// contents hash to recorded, or false when none does or git fails. It looks
// under source's own path first, then follows renames: once git takes a
// commit for a rename it looks only for the old name, on every branch, so
// following can skip versions under the current one.
func findBase(env *component.Env, source, recorded string) ([]byte, bool) {
	rel, err := filepath.Rel(env.Repo, source)
	if err != nil {
		return nil, false
	}
	read := map[string]bool{}
	for _, follow := range []string{"--no-follow", "--follow"} {
		// --diff-merges=separate, not -m, whose format the user's
		// log.diffMerges sets.
		out, status := run.Output("git", "-C", env.Repo, "--literal-pathspecs", "-c", "log.showRoot=true",
			"log", "--all", "--full-history",
			"--diff-merges=separate", "--format=", "--raw", "--no-abbrev", follow, "--", rel)
		if status != 0 {
			return nil, false
		}
		for _, line := range strings.Split(out, "\n") {
			// :<old mode> <new mode> <old blob> <new blob> <status>	<path>
			fields := strings.Fields(line)
			if !strings.HasPrefix(line, ":") || len(fields) < 4 {
				continue
			}
			// The new blob first, as it is the newer.
			for _, id := range []string{fields[3], fields[2]} {
				if read[id] || strings.Trim(id, "0") == "" {
					continue
				}
				read[id] = true
				data, err := exec.Command("git", "-C", env.Repo, "cat-file", "blob", id).Output()
				if err == nil && hashOf(data) == recorded {
					return data, true
				}
			}
		}
	}
	return nil, false
}

// baseFile writes the base of target, whose source is source and whose
// recorded hash is recorded, to a temporary file for git to read, and
// returns its path and what removes it, or false when there is no base. The
// file has target's name, which git attributes can go by, and only the user
// can read it, as a dotfile can hold secrets.
func baseFile(env *component.Env, target, source, recorded string) (path string, remove func(), ok bool) {
	data, ok := findBase(env, source, recorded)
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
// plain file in the checkout, whether the source has changed since chezmoi
// last wrote the target, and, when it has and there is a base, what each
// side changed and whether the two merge, offering MergeBoth when they
// do. A plain file's source is what chezmoi would write, so it is read as
// it is.
func (c *Component) compareSides(env *component.Env, it *component.Item) {
	c.readState()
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
	base, remove, ok := baseFile(env, it.Target, it.Source, recorded)
	if !ok {
		return
	}
	defer remove()
	mac, err := diffFiles(base, it.Target)
	if err != nil {
		return
	}
	repo, err := diffFiles(base, it.Source)
	if err != nil {
		return
	}
	_, conflicts, err := merge(base, it.Target, it.Source)
	merges := err == nil && conflicts == 0
	c.sides[it.Target] = Sides{Mac: mac, Repo: repo, Merges: merges, Overlap: err == nil && conflicts > 0}
	if merges {
		it.Resolutions = append(it.Resolutions, component.MergeBoth)
	}
}

// diffFiles returns what changed from file a to file b, its hunks only,
// with the lines each adds and removes counted.
func diffFiles(a, b string) (gitdiff.File, error) {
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

// mergedFile is a merge written into the state repo, and the edits on this
// Mac it was made from.
type mergedFile struct{ live, result []byte }

// Merge writes into each item's source, under w's root, the merge of the
// edits it and its target made since the last sync, refusing an item Adopt
// would refuse, or whose sides no longer merge or whose base is no longer
// found.
func (c *Component) Merge(w component.StateWriter, env *component.Env, items []component.Item) (merged []component.Item, refused []component.Refusal, err error) {
	c.merged = map[string]mergedFile{}
	for _, item := range items {
		target := item.Target
		if !inCheckout(env, item.Source) || sourceKind(item.Source) != plainFile {
			refused = append(refused, component.Refusal{Item: item, Why: item.Source + " is no longer a plain file in the checkout"})
			continue
		}
		base, remove, ok := baseFile(env, target, item.Source, c.written[target])
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: "what was last synced to " + target + " is no longer in the state repo's history"})
			continue
		}
		live, rerr := os.ReadFile(target)
		if rerr != nil {
			remove()
			return merged, refused, rerr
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
		c.merged[target] = mergedFile{live, result}
		merged = append(merged, item)
	}
	return merged, refused, nil
}

// finishMerge writes a merge, now that the state repo has it, to its target,
// unless that was edited since the merge was made.
func (c *Component) finishMerge(x component.Executor, target string, m mergedFile) {
	live, err := os.ReadFile(target)
	switch {
	case err != nil:
		x.FailedStep(apps.FilesStep+" "+target, err.Error())
	case !bytes.Equal(live, m.live) && !bytes.Equal(live, m.result):
		x.FailedStep(apps.FilesStep+" "+target, editedMeanwhile)
	default:
		x.UI().Step("chezmoi apply")
		if x.Interactive("chezmoi", "apply", "--force", target) != 0 {
			x.Failed(apps.FilesStep+" "+target, "it failed")
			return
		}
		fmt.Fprintln(x.Out(), "Merged both sides' edits into "+target)
	}
}
