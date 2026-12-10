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
}

// FindHandChanges returns the changes never committed in the checkout at
// root, or nil with none. It stages them in an index of its own, so the
// checkout's index stays as it is.
func FindHandChanges(root string) (*HandChanges, error) {
	paths, err := Changed(root)
	if err != nil || len(paths) == 0 {
		return nil, err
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
	// Only the changed paths, which leaves unchanged files unread. Each is in
	// HEAD's index or the working tree, so git add stages a deletion too.
	if _, err := git(append([]string{"add", "--"}, paths...)...); err != nil {
		return nil, err
	}
	tree, err := git("write-tree")
	if err != nil {
		return nil, err
	}
	diff, err := git("diff", "--cached", "--no-color", "--no-ext-diff", "--no-renames", "--submodule=short", "--src-prefix=a/", "--dst-prefix=b/", "HEAD")
	if err != nil {
		return nil, err
	}
	return &HandChanges{Paths: paths, Files: gitdiff.Parse(diff), Tree: strings.TrimSpace(tree)}, nil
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
	for _, key := range []string{"name", "email"} {
		if v, _ := run.Output("git", "-C", root, "config", "user."+key); v == "" {
			format := map[string]string{"name": "%cn", "email": "%ce"}[key]
			v, _ = run.Output("git", "-C", root, "log", "--no-show-signature", "-1", "--format="+format)
			args = append(args, "-c", "user."+key+"="+v)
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
	for _, op := range []struct{ path, name string }{
		{"rebase-merge", "rebase"},
		{"rebase-apply/applying", "am"},
		{"rebase-apply", "rebase"},
		{"MERGE_HEAD", "merge"},
		{"CHERRY_PICK_HEAD", "cherry-pick"},
		{"REVERT_HEAD", "revert"},
	} {
		path, status := run.Output("git", "-C", root, "rev-parse", "--path-format=absolute", "--git-path", op.path)
		if status != 0 {
			return ""
		}
		if _, err := os.Stat(path); err == nil {
			return op.name
		}
	}
	return ""
}
