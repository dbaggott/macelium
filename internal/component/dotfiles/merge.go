package dotfiles

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/secrets"
)

// Sides is what a file whose two versions each have changes the other lacks
// is to its merge: with a base, what each side changed since the last sync,
// as diffs against it; how many of the two sides' edits conflict, every
// difference without a base; and whether they merge, or else overlap. Edits
// git can't merge as text, as in a binary file, do neither.
type Sides struct {
	Mac, Repo       gitdiff.File
	Based           bool
	Merges, Overlap bool
	Conflicts       int
}

// Sides returns the sides of a target that the last check could compare: one
// edited on both sides, or never synced and differing, whose source is a
// plain file in the checkout.
func (c *Component) Sides(target string) (Sides, bool) {
	s, ok := c.sides[target]
	return s, ok
}

// compareSides tells, for an item edited on this Mac whose source is a
// plain file in the checkout, whether the two can be merged: whether the
// source has changed since the target was last synced, or the target was
// never synced, and how their edits merge. A plain file's source is what
// chezmoi would write, so it is read as it is.
func (c *Component) compareSides(env *component.Env, it component.Item) bool {
	var sides Sides
	if !c.unwritten[it.Target] {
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
		if base, remove, ok := c.baseFile(env, it.Target, it.Source); ok {
			defer remove()
			mac, err := diffFiles(base, it.Target)
			if err != nil {
				return false
			}
			repo, err := diffFiles(base, it.Source)
			if err != nil {
				return false
			}
			sides = Sides{Mac: mac, Repo: repo, Based: true}
		}
	}
	m, err := c.StartMerge(env, it)
	if err == nil {
		sides.Conflicts = m.Conflicts()
		sides.Merges, sides.Overlap = sides.Conflicts == 0, sides.Conflicts > 0
	}
	c.sides[it.Target] = sides
	c.sourceShown[it.Target] = stateOf(it.Source)
	return err == nil
}

// Part is a run of a merge's lines: those both sides' edits give, or a
// conflict, which takes Mac's lines, Repo's, or others in their place. Each
// line keeps its newline.
type Part struct {
	Text      []byte
	Conflict  bool
	Mac, Repo []byte
}

// Merging is a file's merge: this Mac's version, the state repo's, and the
// parts that give the result.
type Merging struct {
	Mac, Repo []byte
	Parts     []Part
}

// Conflicts counts the merge's conflicts.
func (m Merging) Conflicts() int {
	n := 0
	for _, p := range m.Parts {
		if p.Conflict {
			n++
		}
	}
	return n
}

// Result returns the merge with each conflict resolved as resolved has it, by
// its place among the conflicts.
func (m Merging) Result(resolved [][]byte) []byte {
	var out []byte
	i := 0
	for _, p := range m.Parts {
		if !p.Conflict {
			out = append(out, p.Text...)
			continue
		}
		out = append(out, resolved[i]...)
		i++
	}
	return out
}

// Against returns what result changes in this Mac's version and in the state
// repo's.
func (m Merging) Against(result []byte) (mac, repo gitdiff.File, err error) {
	dir, err := os.MkdirTemp("", "macelium-merge-")
	if err != nil {
		return mac, repo, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	paths := map[string][]byte{"mac": m.Mac, "repo": m.Repo, "result": result}
	for name, data := range paths {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return mac, repo, err
		}
	}
	if mac, err = diffFiles(filepath.Join(dir, "mac"), filepath.Join(dir, "result")); err != nil {
		return mac, repo, err
	}
	repo, err = diffFiles(filepath.Join(dir, "repo"), filepath.Join(dir, "result"))
	return mac, repo, err
}

// StartMerge returns the merge of an item's target with its source, a plain
// file in the checkout: of the edits each made since the last sync, with the
// version last synced, and else of every difference between them, each a
// conflict. Its error is a file git can't merge as text.
func (c *Component) StartMerge(env *component.Env, item component.Item) (Merging, error) {
	mac, err := os.ReadFile(filePath(item.Target))
	if err != nil {
		return Merging{}, err
	}
	repo, err := os.ReadFile(item.Source)
	if err != nil {
		return Merging{}, err
	}
	m := Merging{Mac: mac, Repo: repo}
	if !c.unwritten[item.Target] {
		if base, remove, ok := c.baseFile(env, item.Target, item.Source); ok {
			defer remove()
			m.Parts, err = threeWay(base, filePath(item.Target), item.Source, mac, repo)
			return m, err
		}
	}
	m.Parts, err = twoWay(filePath(item.Target), item.Source, mac)
	return m, err
}

// lineRun is a line of only one of the characters git merge-file marks a
// conflict with.
var lineRun = regexp.MustCompile(`(?m)^(<+|\|+|=+|>+)`)

// markerSize is a size of git merge-file's conflict markers longer than any
// run of their characters that starts a line of texts.
func markerSize(texts ...[]byte) int {
	size := 7
	for _, text := range texts {
		for _, r := range lineRun.FindAll(text, -1) {
			size = max(size, len(r)+1)
		}
	}
	return size
}

// threeWay returns the parts of the merge of the edits mac and repo, whose
// files hold macText and repoText, made to base, from git merge-file. Output
// it can't read in full, such as a file with CRLF line endings gives, is an
// error, as a file it can't merge.
func threeWay(base, mac, repo string, macText, repoText []byte) ([]Part, error) {
	baseText, err := os.ReadFile(base)
	if err != nil {
		return nil, err
	}
	size := markerSize(macText, baseText, repoText)
	// --diff3 sets the conflicts' form over the user's merge.conflictStyle,
	// which git merge-file reads, outside a repository, over any -c.
	cmd := exec.Command("git", "merge-file", "--diff3", "-p", "-q", "--marker-size="+strconv.Itoa(size),
		"-L", "mac", "-L", "base", "-L", "repo", mac, base, repo)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err = cmd.Run()
	// git merge-file exits with the number of conflicts, up to 127, and
	// negative, so 255, on an error.
	status := run.Status(err)
	if err != nil && (status < 1 || status > 127) {
		return nil, errors.New(run.Failure("git merge-file", strings.TrimSpace(errs.String()), status))
	}
	marker := func(c, label string) string {
		if label != "" {
			label = " " + label
		}
		return strings.Repeat(c, size) + label + "\n"
	}
	open, inBase, middle, end := marker("<", "mac"), marker("|", "base"), marker("=", ""), marker(">", "repo")
	const (
		outside = iota
		onMac
		onBase
		onRepo
	)
	var parts []Part
	var clean, side []byte
	var conflict Part
	at, conflicts := outside, 0
	for _, line := range bytes.SplitAfter(out.Bytes(), []byte("\n")) {
		switch l := string(line); {
		case at == outside && l == open:
			if len(clean) > 0 {
				parts = append(parts, Part{Text: clean})
			}
			clean, side, conflict, at = nil, nil, Part{Conflict: true}, onMac
		case at == onMac && l == inBase:
			conflict.Mac, side, at = append([]byte{}, side...), nil, onBase
		case at == onBase && l == middle:
			side, at = nil, onRepo
		case at == onRepo && l == end:
			conflict.Repo = side
			parts = append(parts, conflict)
			side, at = nil, outside
			conflicts++
		case at == outside:
			clean = append(clean, line...)
		default:
			side = append(side, line...)
		}
	}
	// git counts conflicts up to 127.
	if at != outside || conflicts != status && (status < 127 || conflicts < 127) {
		return nil, errors.New("git merge-file gave conflicts that could not be read")
	}
	if len(clean) > 0 {
		parts = append(parts, Part{Text: clean})
	}
	return parts, nil
}

// hunkRange is the lines a hunk of a diff with no context takes from each side.
var hunkRange = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// twoWay returns the parts of the merge of mac and repo with no base: each
// hunk of a diff between them with no context is a conflict. macText is
// what mac holds.
func twoWay(mac, repo string, macText []byte) ([]Part, error) {
	// The hunks number the files' own lines: no textconv, and none fused.
	out, errs, status := run.Split("git", "-c", "diff.interHunkContext=0", "diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv", "-U0", "--", mac, repo)
	if status > 1 {
		return nil, errors.New(run.Failure("git diff", strings.TrimSpace(out+"\n"+errs), status))
	}
	repoText, err := os.ReadFile(repo)
	if err != nil {
		return nil, err
	}
	macLines, repoLines := bytes.SplitAfter(macText, []byte("\n")), bytes.SplitAfter(repoText, []byte("\n"))
	joined := func(lines [][]byte, from, n int) []byte { return bytes.Join(lines[from:from+n], nil) }
	var parts []Part
	at, hunks := 0, 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Binary files ") {
			return nil, errors.New(mac + " is not text")
		}
		m := hunkRange.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		hunks++
		macStart, macN, repoStart, repoN := atoi(m[1]), count(m[2]), atoi(m[3]), count(m[4])
		// A hunk that takes no lines from a side starts after the line it names.
		if macN > 0 {
			macStart--
		}
		if repoN > 0 {
			repoStart--
		}
		if macStart < at || macStart+macN > len(macLines) || repoStart < 0 || repoStart+repoN > len(repoLines) {
			return nil, errors.New("git diff gave a hunk outside " + mac)
		}
		if macStart > at {
			parts = append(parts, Part{Text: joined(macLines, at, macStart-at)})
		}
		parts = append(parts, Part{Conflict: true, Mac: joined(macLines, macStart, macN), Repo: joined(repoLines, repoStart, repoN)})
		at = macStart + macN
	}
	if status == 1 && hunks == 0 {
		return nil, errors.New(mac + " is not text")
	}
	if rest := joined(macLines, at, len(macLines)-at); len(rest) > 0 {
		parts = append(parts, Part{Text: rest})
	}
	return parts, nil
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// count is a hunk range's count of lines, 1 when it gives none.
func count(s string) int {
	if s == "" {
		return 1
	}
	return atoi(s)
}

// Keeps reports whether chezmoi keeps content as an item's target, as it keeps
// no file of only blank space, by the name it would give its source.
func (c *Component) Keeps(env *component.Env, item component.Item, content []byte) (bool, error) {
	rel := homePath(item)
	under := filepath.Dir(rel)
	if under == "." {
		under = ""
	}
	name, err := sourceNameOf(env.Home, rel, under, addedFile{source: string(content)})
	return name != "", err
}

// ScanMerged returns what look like secrets in the lines that content, an
// item's merged target, adds over its source, as the scan before committing
// would find them: their numbers in content, and the lines as shown.
func (c *Component) ScanMerged(env *component.Env, item component.Item, content []byte) (numbers []int, shown []string, err error) {
	rel, err := sourcePath(env, item)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp("", "macelium-merge-")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	merged := filepath.Join(dir, filepath.Base(item.Target))
	if err := os.WriteFile(merged, content, 0o600); err != nil {
		return nil, nil, err
	}
	found, err := secrets.Edit(env.Repo, rel, item.Source, merged)
	if err != nil {
		return nil, nil, err
	}
	numbers = lineNumbers(found)
	if len(numbers) == 0 {
		return nil, nil, nil
	}
	return numbers, shortened(strings.TrimRight(string(content), "\n"), numbers), nil
}
