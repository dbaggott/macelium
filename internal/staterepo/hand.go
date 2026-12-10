package staterepo

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/ui"
)

// HandChanges are a checkout's changes that were never committed: what
// differs from HEAD, staged or not, and what is untracked, less what git
// ignores.
type HandChanges struct {
	// Paths are the changed paths, relative to the checkout, sorted.
	Paths []string
	// Files are their diff against HEAD, an untracked file's as added.
	Files []gitdiff.File
	// Tree is the tree that committing them all makes, for Commit's Shown.
	Tree string
	// StagedOnly is changes whose files are as HEAD has them, all but what
	// is staged, which leaves nothing to commit. Files are then the staged
	// diff.
	StagedOnly bool
	// Nested are the untracked folders that are git repos of their own,
	// which git can neither commit nor stash. With any, nothing else is
	// found.
	Nested []string
}

// FindHandChanges returns the changes never committed in the checkout at
// root, or nil with none. It stages them in an index of its own, so the
// checkout's index stays as it is.
func FindHandChanges(root string) (*HandChanges, error) {
	paths, err := Changed(root)
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	var nested []string
	for _, p := range paths {
		if _, err := os.Stat(filepath.Join(root, p, ".git")); strings.HasSuffix(p, "/") && err == nil {
			nested = append(nested, strings.TrimSuffix(p, "/"))
		}
	}
	if len(nested) > 0 {
		return &HandChanges{Paths: paths, Nested: nested}, nil
	}
	dir, err := os.MkdirTemp("", "macelium-index-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	git := func(args ...string) (string, error) {
		cmd := run.Command("git", append([]string{"--literal-pathspecs", "-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
		var out, errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errs
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("git %s in %s failed: %s", args[0], root, strings.TrimSpace(errs.String()))
		}
		return out.String(), nil
	}
	if _, err := git("read-tree", "HEAD"); err != nil {
		return nil, err
	}
	// Only the changed paths, which leaves unchanged files unread. A path in
	// neither HEAD nor the working tree, staged as new and then deleted, is
	// as HEAD has it.
	indexed, err := git(append([]string{"ls-files", "-z", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	if stage := addable(root, indexed, paths); len(stage) > 0 {
		if _, err := git(append([]string{"add", "--"}, stage...)...); err != nil {
			return nil, err
		}
	}
	tree, err := git("write-tree")
	if err != nil {
		return nil, err
	}
	h := &HandChanges{Paths: paths, Tree: strings.TrimSpace(tree)}
	diffArgs := []string{"diff", "--cached", "--no-color", "--no-ext-diff", "--no-renames", "--submodule=short", "--src-prefix=a/", "--dst-prefix=b/", "HEAD"}
	if headTree, err := git("rev-parse", "HEAD^{tree}"); err != nil {
		return nil, err
	} else if strings.TrimSpace(headTree) == h.Tree {
		h.StagedOnly = true
		out, status := run.Capture(nil, "git", append([]string{"-C", root}, diffArgs...)...)
		if status != 0 {
			return nil, fmt.Errorf("git diff in %s failed: %s", root, out)
		}
		h.Files = gitdiff.Parse(out)
		return h, nil
	}
	diff, err := git(diffArgs...)
	if err != nil {
		return nil, err
	}
	h.Files = gitdiff.Parse(diff)
	return h, nil
}

// List draws a rule titled heading, with the count of files, then a row for
// each file.
func (h *HandChanges) List(p ui.Printer, heading string) { listFiles(p, heading, h.Files) }

// Show shows each file's part, at most limit lines of each when limit is
// not 0, and reports whether it cut any short.
func (h *HandChanges) Show(p ui.Printer, limit int) bool { return showFiles(p, h.Files, limit) }

// Allowlist returns what in the changes edits the secret scan's allowlist,
// as the review warns of it.
func (h *HandChanges) Allowlist() []string { return allowlistChanges(h.Files) }

// IndexCopy is a copy of a checkout's index, which Restore puts back.
type IndexCopy struct {
	index, copy string
	dropped     bool
}

// CopyIndex copies the index of the checkout at root.
func CopyIndex(root string) (*IndexCopy, error) {
	index, status := run.Output("git", "-C", root, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if status != 0 {
		return nil, fmt.Errorf("git rev-parse in %s failed", root)
	}
	c := &IndexCopy{index: index}
	data, err := os.ReadFile(index)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp("", "macelium-index-")
	if err != nil {
		return nil, err
	}
	c.copy = f.Name()
	_, err = f.Write(data)
	return c, errors.Join(err, f.Close())
}

// Restore puts the index back as it was copied, then removes the copy.
func (c *IndexCopy) Restore() error {
	if c.dropped {
		return nil
	}
	if c.copy == "" {
		if err := os.Remove(c.index); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := os.ReadFile(c.copy)
	if err != nil {
		return err
	}
	if err := os.WriteFile(c.index, data, 0o644); err != nil {
		return err
	}
	c.Drop()
	return nil
}

// Drop removes the copy, after which Restore does nothing.
func (c *IndexCopy) Drop() {
	if c.copy != "" {
		_ = os.Remove(c.copy)
	}
	c.dropped = true
}

// TakeBack takes the checkout at root back to commit was, keeping its files
// as they are, and puts back the index as it was copied.
func TakeBack(root, was string, index *IndexCopy) error {
	if out, status := run.Capture(nil, "git", "-C", root, "reset", "-q", "--soft", was); status != 0 {
		return fmt.Errorf("git reset in %s failed: %s", root, out)
	}
	return index.Restore()
}

// Stash stashes every change never committed in the checkout at root,
// untracked files included, and the index, under message.
func Stash(root, message string) error {
	args := []string{"-C", root}
	// Git needs a committer for the stash, which this Mac's git config may
	// not name.
	for _, id := range []struct{ key, format string }{{"user.name", "%cn"}, {"user.email", "%ce"}} {
		if v, _ := run.Output("git", "-C", root, "config", id.key); v == "" {
			v, _ = run.Output("git", "-C", root, "log", "--no-show-signature", "-1", "--format="+id.format)
			args = append(args, "-c", id.key+"="+v)
		}
	}
	if out, status := run.Capture(nil, "git", append(args, "stash", "push", "-q", "--include-untracked", "-m", message)...); status != 0 {
		return fmt.Errorf("git stash in %s failed: %s", root, out)
	}
	return nil
}

// InProgress returns what git operation the checkout at root is in the
// middle of, as its command names it, or "" for none.
func InProgress(root string) string {
	gitPath := func(name string) string {
		path, _ := run.Output("git", "-C", root, "rev-parse", "--path-format=absolute", "--git-path", name)
		return path
	}
	exists := func(name string) bool {
		path := gitPath(name)
		_, err := os.Stat(path)
		return path != "" && err == nil
	}
	for _, op := range []struct{ path, name string }{
		{"rebase-merge", "rebase"},
		{"rebase-apply/applying", "am"},
		{"rebase-apply", "rebase"},
		{"MERGE_HEAD", "merge"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
		{"BISECT_LOG", "bisect"},
	} {
		if exists(op.path) {
			return op.name
		}
	}
	// A cherry-pick or revert of several commits, between two of them.
	if todo, err := os.ReadFile(gitPath("sequencer/todo")); err == nil {
		if first := strings.Fields(string(todo)); len(first) > 0 && (first[0] == "revert" || first[0] == "r") {
			return "revert"
		}
		return "cherry-pick"
	}
	return ""
}
