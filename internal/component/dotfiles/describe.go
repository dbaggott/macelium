package dotfiles

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoistate"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

// FileDiff is one target's part of chezmoi diff: its lines, headed
// --- this Mac and +++ repo, and how many lines the repo's version adds and
// removes.
type FileDiff struct {
	Lines          []string
	Added, Removed int
}

// Diffs runs chezmoi diff, without color, and returns each target's part,
// by its path on this Mac. chezmoi diff shows what chezmoi apply would do,
// so a line it removes is on this Mac now, and one it adds is the repo's.
func Diffs(env *component.Env) (map[string]FileDiff, error) {
	// Split: chezmoi warns on stderr, of a stale config say, which is no
	// part of any file's diff.
	out, errs, status := run.Split("chezmoi", "diff", "--no-pager", "--color=false")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi diff", strings.TrimSpace(out+"\n"+errs), status))
	}
	return splitDiff(env.Home, out), nil
}

// splitDiff splits a git-format diff, whose paths are relative to home,
// into each file's part, by path, its git header lines left out and its
// side labels rewritten.
func splitDiff(home, diff string) map[string]FileDiff {
	out := map[string]FileDiff{}
	var target string
	var cur *FileDiff
	inHunk := false
	flush := func() {
		if cur != nil && target != "" {
			out[filepath.Join(home, target)] = *cur
		}
	}
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			flush()
			target, cur, inHunk = gitPath(line), &FileDiff{}, false
			continue
		}
		if cur == nil {
			continue
		}
		switch {
		case inHunk:
			switch {
			case strings.HasPrefix(line, "+"):
				cur.Added++
			case strings.HasPrefix(line, "-"):
				cur.Removed++
			}
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case strings.HasPrefix(line, "index "):
			continue
		case strings.HasPrefix(line, "--- "):
			if p, ok := strings.CutPrefix(unquote(line[4:]), "a/"); ok {
				target = p
			}
			line = "--- this Mac"
		case strings.HasPrefix(line, "+++ "):
			if p, ok := strings.CutPrefix(unquote(line[4:]), "b/"); ok {
				target = p
			}
			line = "+++ repo"
		}
		cur.Lines = append(cur.Lines, line)
	}
	flush()
	for k, d := range out {
		for len(d.Lines) > 0 && d.Lines[len(d.Lines)-1] == "" {
			d.Lines = d.Lines[:len(d.Lines)-1]
		}
		out[k] = d
	}
	return out
}

// unquote returns a path as a git diff header names it, unquoted: git
// quotes a path with a quote or a byte outside printable ASCII in it, C
// style, which Go's quoting reads.
func unquote(path string) string {
	if strings.HasPrefix(path, `"`) {
		if p, err := strconv.Unquote(path); err == nil {
			return p
		}
	}
	return path
}

// gitPath returns the path a diff --git line names, from its b/ side, for
// a path with no spaces; the ---/+++ lines name it otherwise.
func gitPath(line string) string {
	fields := strings.Fields(strings.TrimPrefix(line, "diff --git "))
	if len(fields) == 2 {
		return strings.TrimPrefix(fields[1], "b/")
	}
	return ""
}

// statusLabels name what each of chezmoi status's codes says changed, as
// chezmoi help status describes the columns: the first is the target's
// change since chezmoi last wrote it, the second what chezmoi apply would
// do.
// {repo} stands for the state repo's name.
var statusLabels = map[string]string{
	" M": "changed in {repo}",
	"MM": "edited on this Mac",
	" A": "new in {repo}",
	" D": "removed in {repo}",
	"DA": "deleted on this Mac",
	" R": "script to run",
}

// BothSides is the status of a target edited on this Mac whose source has
// changed since chezmoi last wrote it, where either side's version loses
// the other's edits.
const BothSides = "edited on both sides"

// The statuses of a file on this Mac that chezmoi never wrote: one the
// state repo has another version of, and one it removes. {repo} stands for
// the state repo's name.
const (
	neverWrittenLabel = "already on this Mac, differs from {repo}"
	neverWrittenGone  = "already on this Mac, {repo} removes it"
)

// Describe names a target's item by its path from the home directory, and
// what its status says changed, naming the state repo as env does. A
// target edited on this Mac whose source has changed since chezmoi last
// wrote it is edited on both sides.
func (c *Component) Describe(env *component.Env, item component.Item) (string, string, bool) {
	if item.Key == staleConfigKey {
		return "chezmoi's config", "from an older config template", true
	}
	if item.Target == "" || item.Component != name || len(item.Summary) < 3 {
		return "", "", false
	}
	code := item.Summary[:2]
	label, ok := statusLabels[code]
	if !ok {
		label = lastWritten[code[0]] + ", " + toApply[code[1]]
	}
	switch {
	case c.unwritten[item.Target] && code == " D":
		label = neverWrittenGone
	case c.unwritten[item.Target]:
		label = neverWrittenLabel
	case code == "MM" && c.bothSides(item.Target):
		label = BothSides
	}
	repo := env.RepoName
	if repo == "" {
		repo = "the state repo"
	}
	return path.Join("~", item.Summary[3:]), strings.ReplaceAll(label, "{repo}", repo), true
}

// SideChange returns the one side a target's status says changed since
// chezmoi last wrote it, mac true for this Mac and false for the state
// repo, and that side's change, from the target's diff. The other side is
// still what chezmoi last wrote, so the diff between them is that change:
// as it is for the repo's, and inverted for this Mac's, since chezmoi diff
// shows what chezmoi apply would do to this Mac. ok is false for a status
// naming both sides, a file edited on both sides among them, or a script,
// and for a file chezmoi never wrote, which no side changed since.
func (c *Component) SideChange(item component.Item, d FileDiff) (mac bool, change FileDiff, ok bool) {
	if len(item.Summary) < 2 || c.unwritten[item.Target] {
		return false, FileDiff{}, false
	}
	switch item.Summary[:2] {
	case " M", " A", " D":
		return false, FileDiff{Added: d.Added, Removed: d.Removed}, true
	case "MM":
		if c.bothSides(item.Target) {
			return false, FileDiff{}, false
		}
		fallthrough
	case "DA":
		return true, FileDiff{Added: d.Removed, Removed: d.Added}, true
	}
	return false, FileDiff{}, false
}

// bothSides reports whether a target's source has changed since chezmoi
// last wrote it: the hash chezmoi recorded then differs from its target
// contents now. It is false whenever that cannot be told, as for a symlink,
// which chezmoi records no contents hash of.
func (c *Component) bothSides(target string) bool {
	c.readState()
	if both, ok := c.both[target]; ok {
		return both
	}
	both := false
	if recorded, ok := c.written[target]; ok {
		// chezmoi cat renders the target, which can run a template's
		// commands, so it runs once a target.
		cmd := exec.Command("chezmoi", "cat", target)
		var out bytes.Buffer
		cmd.Stdout = &out
		if cmd.Run() == nil {
			sum := sha256.Sum256(out.Bytes())
			both = hex.EncodeToString(sum[:]) != recorded
		}
	}
	c.both[target] = both
	return both
}

// readState reads what chezmoi recorded of the targets it wrote, once a
// check.
func (c *Component) readState() {
	if !c.stateRead {
		c.stateRead = true
		c.recorded, c.stateErr = chezmoistate.Read()
		c.written = contentHashes(c.recorded)
		c.both = map[string]bool{}
		c.sides = map[string]Sides{}
	}
}

// contentHashes returns the contents hash of each entry recorded has one
// for, by path.
func contentHashes(recorded map[string]chezmoistate.Entry) map[string]string {
	hashes := map[string]string{}
	for p, e := range recorded {
		if e.ContentsSHA256 != "" {
			hashes[p] = e.ContentsSHA256
		}
	}
	return hashes
}
