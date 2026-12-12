package dotfiles

import (
	"bytes"
	"errors"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// Diffs runs chezmoi diff, without color, and returns each target's part,
// by its path on this Mac. chezmoi diff shows what chezmoi apply would do,
// so a line it removes is on this Mac now, and one it adds is the repo's.
func Diffs(env *component.Env) (map[string]gitdiff.File, error) {
	// Split: chezmoi warns on stderr, of a stale config say, which is no
	// part of any file's diff.
	out, errs, status := run.Split("chezmoi", "diff", "--no-pager", "--color=false")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi diff", strings.TrimSpace(out+"\n"+errs), status))
	}
	return splitDiff(env.Home, out), nil
}

// splitDiff splits a git-format diff, whose paths are relative to home,
// into each file's part, by path.
func splitDiff(home, diff string) map[string]gitdiff.File {
	out := map[string]gitdiff.File{}
	for _, f := range gitdiff.Parse(diff) {
		if f.Path != "" {
			out[filepath.Join(home, f.Path)] = f
		}
	}
	return out
}

// statusLabels name what each status's codes say changed (File's Status):
// the first column is the target's change on this Mac since it was last
// synced, the second what chezmoi apply would do.
// {repo} stands for the state repo's name.
var statusLabels = map[string]string{
	" M": "changed in {repo}",
	"MM": "edited on this Mac",
	" A": "new in {repo}",
	" D": "removed in {repo}",
	"DA": "deleted on this Mac",
	" R": "script to run",
}

// ChangedSince ends the status of a target deleted on this Mac whose source
// has changed since it was last synced, which removing it from the state repo
// loses.
const ChangedSince = "'s copy changed since it was last synced"

// BothSides is the status of a target edited on this Mac whose source has
// changed since it was last synced, where either side's version loses
// the other's edits.
const BothSides = "edited on both sides"

// The statuses of a file on this Mac that never synced: one the
// state repo has another version of, and one it removes. {repo} stands for
// the state repo's name.
const (
	neverWrittenLabel = "already on this Mac, differs from {repo}"
	neverWrittenGone  = "already on this Mac, {repo} removes it"
)

// Describe names a target's item by its path from the home directory, and
// what its status says changed, naming the state repo as env does. A
// target edited on this Mac whose source has changed since it was last
// synced is edited on both sides.
func (c *Component) Describe(env *component.Env, item component.Item) (string, string, bool) {
	if item.Key == staleConfigKey {
		return "chezmoi's config", "from an older config template", true
	}
	if item.Target == "" || item.Component != name || len(item.Summary) < 3 {
		return "", "", false
	}
	repo := env.RepoName
	if repo == "" {
		repo = "the state repo"
	}
	if isDropped(item) {
		return strings.TrimPrefix(item.Key, "dotfile:"), "no longer in " + repo, true
	}
	if isNew(item) {
		return strings.TrimPrefix(item.Key, "dotfile:"), "Not in " + repo, true
	}
	code := item.Summary[:2]
	label, ok := statusLabels[code]
	if !ok {
		label = lastSynced[code[0]] + ", " + toApply[code[1]]
	}
	switch {
	case c.unwritten[item.Target] && code == " D":
		label = neverWrittenGone
	case c.unwritten[item.Target]:
		label = neverWrittenLabel
	case code == "MM" && c.bothSides(item.Target):
		label = BothSides
	case code == "DA" && c.bothSides(item.Target):
		label += "; {repo}" + ChangedSince
	}
	return path.Join("~", item.Summary[3:]), strings.ReplaceAll(label, "{repo}", repo), true
}

// SideChange returns the one side a target's status says changed since it
// was last synced, mac true for this Mac and false for the state
// repo, and that side's change, from the target's diff. The other side is
// still as last synced, so the diff between them is that change:
// as it is for the repo's, and inverted for this Mac's, since chezmoi diff
// shows what chezmoi apply would do to this Mac. ok is false for a status
// naming both sides, a file edited on both sides among them, or a script,
// and for a file never synced, which no side changed since.
func (c *Component) SideChange(item component.Item, d gitdiff.File) (mac bool, change gitdiff.File, ok bool) {
	if len(item.Summary) < 2 || c.unwritten[item.Target] {
		return false, gitdiff.File{}, false
	}
	switch item.Summary[:2] {
	case " M", " A", " D":
		return false, gitdiff.File{Added: d.Added, Removed: d.Removed}, true
	case "MM":
		if c.bothSides(item.Target) {
			return false, gitdiff.File{}, false
		}
		fallthrough
	case "DA":
		return true, gitdiff.File{Added: d.Removed, Removed: d.Added}, true
	}
	return false, gitdiff.File{}, false
}

// bothSides reports whether a target's source has changed since the target
// was last synced: the contents' hash the sync record has differs from what
// the state repo gives this Mac now. It is false whenever that cannot be told,
// as for a symlink, which has no contents.
func (c *Component) bothSides(target string) bool {
	if both, ok := c.both[target]; ok {
		return both
	}
	both := false
	if entry, ok := c.record.Get(target); ok && syncrecord.Contents(entry.Hash) != "" {
		both = c.repoChanged(target, entry)
	}
	c.both[target] = both
	return both
}

// repoChanged reports whether the contents the state repo gives this Mac at
// target now differ from those it was synced with, entry's. chezmoi cat
// renders the target, which can run a template's commands, so it runs once a
// target.
func (c *Component) repoChanged(target string, entry syncrecord.Entry) bool {
	cmd := exec.Command("chezmoi", "cat", target)
	var out bytes.Buffer
	cmd.Stdout = &out
	return cmd.Run() == nil && hashOf(out.Bytes()) != syncrecord.Contents(entry.Hash)
}
