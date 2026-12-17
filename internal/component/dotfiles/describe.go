package dotfiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// Diffs runs chezmoi diff, without color, and returns each target's part,
// by its path on this Mac. chezmoi diff shows what chezmoi apply would do,
// so a line it removes is on this Mac now, and one it adds is the repo's.
// For a target on this Mac that is a symlink to a regular file whose source
// gives a regular file, it diffs the file the link leads to against chezmoi cat.
func Diffs(env *component.Env) (map[string]gitdiff.File, error) {
	// Split: chezmoi warns on stderr, of a stale config say, which is no
	// part of any file's diff.
	out, errs, status := chezmoi.Diff("--no-pager", "--color=false")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi diff", strings.TrimSpace(out+"\n"+errs), status))
	}
	diffs := splitDiff(env.Home, out)
	var links []string
	linked := map[string]fileTarget{}
	for target, f := range diffs {
		if f.Deleted {
			continue
		}
		if ft, err := readFileTarget(target); err == nil && ft.isLink {
			links = append(links, target)
			linked[target] = ft
		}
	}
	if len(links) == 0 {
		return diffs, nil
	}
	dumped, errs, status := chezmoi.Dump(links...)
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi dump", errs, status))
	}
	for _, target := range links {
		rel, _ := filepath.Rel(env.Home, target)
		entry, ok := dumped[rel]
		if !ok || entry.Type != "file" {
			continue
		}
		catData, errs, status := chezmoi.Cat(target)
		if status != 0 {
			return nil, errors.New(run.Failure("chezmoi cat", strings.TrimRight(errs, "\n"), status))
		}
		f, err := diffLinkedFile(rel, linked[target], catData, fs.FileMode(entry.Perm))
		if err != nil {
			return nil, err
		}
		diffs[target] = f
	}
	return diffs, nil
}

func diffLinkedFile(rel string, ft fileTarget, repoData []byte, repoPerm fs.FileMode) (gitdiff.File, error) {
	dir, err := os.MkdirTemp("", "macelium-diff-")
	if err != nil {
		return gitdiff.File{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	tmp := filepath.Join(dir, filepath.Base(rel))
	if err := os.WriteFile(tmp, repoData, 0o600); err != nil {
		return gitdiff.File{}, err
	}
	f, err := rawDiffFiles(ft.resolved, tmp)
	if err != nil {
		return gitdiff.File{}, err
	}
	f.Path = rel
	var header []string
	if ft.mode.Perm() != repoPerm {
		header = append(header,
			fmt.Sprintf("old mode %o", 0o100000|ft.mode.Perm()),
			fmt.Sprintf("new mode %o", 0o100000|repoPerm),
		)
	}
	for _, h := range f.Header {
		if !strings.HasPrefix(h, "old mode ") && !strings.HasPrefix(h, "new mode ") {
			header = append(header, h)
		}
	}
	f.Header = header
	return f, nil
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

// SideChange returns the one side that changed a target since it
// was last synced, mac true for this Mac and false for the state
// repo, and that side's change, from the target's diff. The other side is
// still as last synced, so the diff between them is that change:
// as it is for the repo's, and inverted for this Mac's, since chezmoi diff
// shows what chezmoi apply would do to this Mac. ok is false unless one side
// alone is known to have changed it.
func (c *Component) SideChange(item component.Item, d gitdiff.File) (mac bool, change gitdiff.File, ok bool) {
	if item.Compared == nil || item.Compared.Mac == nil {
		return false, gitdiff.File{}, false
	}
	switch item.Compared.Mac.Changed {
	case component.ChangedInRepo:
		return false, d, true
	case component.ChangedHere:
		return true, d.Invert(), true
	}
	return false, gitdiff.File{}, false
}

// ChangedBy returns which side a target's chezmoi status says changed it since
// it was last synced. That doesn't say whether the state repo also changed one
// edited on this Mac. A target never synced (unwritten) is this Mac's own.
func ChangedBy(status string, unwritten bool) component.Changed {
	switch {
	case status == "":
		return component.ChangedUnknown
	case unwritten:
		return component.ChangedHereAtLeast
	case status[0] == ' ':
		return component.ChangedInRepo
	case status[1] == 'D':
		return component.ChangedBoth
	}
	return component.ChangedHereAtLeast
}

// changedHere returns which side changed a target that this Mac changed, by
// the sync record.
func (c *Component) changedHere(target, source string) component.Changed {
	switch {
	case c.bothSides(target):
		return component.ChangedBoth
	case c.repoAsSynced(target, source):
		return component.ChangedHere
	}
	return component.ChangedHereAtLeast
}

// repoState is what is known of the contents the state repo gives this Mac for
// a target, against those it was last synced with.
type repoState int

const (
	repoUnknown repoState = iota
	repoSame
	repoChanged
)

// sinceSync compares the hash of the contents the state repo gives now with
// entry's, which can't be told for a symlink, as it has no contents.
func sinceSync(now string, entry syncrecord.Entry) repoState {
	switch syncrecord.Contents(entry.Hash) {
	case "":
		return repoUnknown
	case now:
		return repoSame
	}
	return repoChanged
}

// bothSides reports whether a target's source is known to have changed since
// the target was last synced.
func (c *Component) bothSides(target string) bool { return c.repoState(target) == repoChanged }

// repoAsSynced reports whether what the state repo gives this Mac at target,
// from source, is known to be as it was last synced, contents and mode.
func (c *Component) repoAsSynced(target, source string) bool {
	entry, ok := c.record.Get(target)
	return ok && c.repoState(target) == repoSame && modeAsSynced(source, entry)
}

// repoState returns a target's repoState. chezmoi cat renders the target,
// which can run a template's commands, so it runs once a target.
func (c *Component) repoState(target string) repoState {
	if state, ok := c.repo[target]; ok {
		return state
	}
	state := repoUnknown
	if entry, ok := c.record.Get(target); ok && syncrecord.Contents(entry.Hash) != "" {
		if out, _, status := chezmoi.Cat(target); status == 0 {
			state = sinceSync(hashOf(out), entry)
		}
	}
	c.repo[target] = state
	return state
}

// modeAsSynced reports whether the mode source's name gives its target, by
// chezmoi's attribute prefixes, is the one entry was synced with, as far as
// those say. It is false for a source that is no file, whose mode isn't known.
func modeAsSynced(source string, entry syncrecord.Entry) bool {
	octal, _, _ := strings.Cut(entry.Hash, ":")
	mode, err := strconv.ParseUint(octal, 8, 32)
	if err != nil || !regular(source) {
		return false
	}
	var private, readonly, executable bool
	for name := filepath.Base(source); ; {
		prefix, rest, _ := strings.Cut(name, "_")
		switch prefix {
		case "private":
			private = true
		case "readonly":
			readonly = true
		case "executable":
			executable = true
		case "modify", "create", "encrypted", "empty":
		default:
			return private == (mode&0o077 == 0) && readonly == (mode&0o200 == 0) && executable == (mode&0o100 != 0)
		}
		name = rest
	}
}
