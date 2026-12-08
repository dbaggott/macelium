package dotfiles

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoistate"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
)

// The kinds of source a target can have, as adopting it for every Mac
// sees them.
type kind int

const (
	// otherSource is a source adopting cannot write: a script, an external,
	// an encrypted file, a symlink, a directory, a create_ file.
	otherSource kind = iota
	// plainFile is a file chezmoi re-add updates.
	plainFile
	// editedFile is a template or a modify_ script, which re-add skips, so
	// it is edited by hand.
	editedFile
)

// sourceKind returns the kind of the source at path, from chezmoi's
// attribute prefixes and suffixes. An external's source path names no file.
func sourceKind(path string) kind {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return otherSource
	}
	base := filepath.Base(path)
	for _, prefix := range []string{"create_", "symlink_", "run_", "remove_", "encrypted_"} {
		if strings.HasPrefix(base, prefix) {
			return otherSource
		}
	}
	if strings.HasPrefix(base, "modify_") || strings.HasSuffix(base, ".tmpl") {
		return editedFile
	}
	return plainFile
}

// companions are the targets that can be adopted for this Mac only, each
// with the file that holds this Mac's own lines, which the target's source
// is to read.
var companions = map[string]string{
	".zshrc":     ".zshrc.local",
	".gitconfig": ".gitconfig.local",
}

// lines splits text into its lines, with no line for a final newline.
func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// isSection reports whether a gitconfig line opens a section.
func isSection(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "[")
}

// addedLines returns the lines an item's target has that its plain source
// does not, and whether the target only adds lines: the source's are all in
// it, in order. In a gitconfig, a run of added lines inside a section
// starts with that section's line, so it means the same on its own, and a
// line added before the first section, which has none, is not only adding.
func addedLines(env *component.Env, item component.Item) ([]string, bool) {
	target, err := os.ReadFile(targetPath(env, item))
	if err != nil {
		return nil, false
	}
	source, err := os.ReadFile(item.Source)
	if err != nil {
		return nil, false
	}
	gitconfig := filepath.Base(targetPath(env, item)) == ".gitconfig"
	want := lines(string(source))
	matched, section, inRun := 0, "", false
	var added []string
	for _, line := range lines(string(target)) {
		if matched < len(want) && line == want[matched] {
			matched++
			inRun = false
		} else {
			if gitconfig && !isSection(line) && section == "" {
				return nil, false
			}
			if gitconfig && !inRun && !isSection(line) {
				added = append(added, section)
			}
			added = append(added, line)
			inRun = true
		}
		if gitconfig && isSection(line) {
			section = line
		}
	}
	return added, matched == len(want) && len(added) > 0
}

// localLines returns the lines adopting an item for this Mac only moves
// into its companion, and whether it can: the target is one with a
// companion, its source names the companion, so it reads it, the target
// only adds lines, and none of them names the companion.
func localLines(env *component.Env, item component.Item) ([]string, bool) {
	companion, ok := companions[strings.TrimPrefix(item.Key, "dotfile:~/")]
	if !ok {
		return nil, false
	}
	source, err := os.ReadFile(item.Source)
	if err != nil || !strings.Contains(string(source), companion) {
		return nil, false
	}
	added, ok := addedLines(env, item)
	if !ok {
		return nil, false
	}
	for _, line := range added {
		if strings.Contains(line, companion) {
			return nil, false
		}
	}
	return added, true
}

// movedLines is a target whose added lines its companion now has: the target
// as it was then, and what puts the companion back.
// targets are what chezmoi then writes for a file being added to the state
// repo, and nil for one it had, where that is the target alone.
type movedLines struct {
	live    []byte
	undo    func() error
	targets []string
}

// Record records what is ignored, and adds to a target's companion the lines
// that adding the target to the state repo moves there, or that a target to
// keep on this Mac only adds to its source. It leaves the target as it is:
// FinishAdopting takes the lines out of it.
func (c *Component) Record(x component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	var written []string
	var refused []component.Refusal
	if c.moved == nil {
		c.moved = map[string]movedLines{}
	}
	if wrote, err := ignored.Settle(env.Home, decisions); err != nil {
		return nil, nil, err
	} else if wrote {
		written = append(written, ignored.File(env.Home))
	}
	for _, d := range decisions {
		item := d.Item
		target := targetPath(env, item)
		if isNew(item) && d.Outcome.Repo == component.RepoMacVersion && d.Outcome.Mac == component.MacFollow {
			local, err := c.saveNew(x, env, d)
			if err != nil {
				return written, refused, err
			}
			if local != "" {
				written = append(written, local)
			}
			continue
		}
		companion, ok := companions[strings.TrimPrefix(item.Key, "dotfile:~/")]
		if !ok || d.Outcome.Mac != component.MacLocal {
			continue
		}
		live, err := os.ReadFile(target)
		if err != nil {
			return written, refused, err
		}
		added, ok := localLines(env, item)
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: target + " no longer only adds lines to a source that reads ~/" + companion})
			continue
		}
		path := filepath.Join(env.Home, companion)
		undo, err := appendLines(path, added)
		if err != nil {
			return written, refused, err
		}
		c.moved[target] = movedLines{live: live, undo: undo}
		written = append(written, path)
	}
	return written, refused, nil
}

var _ component.AdoptFinisher = (*Component)(nil)

// FinishAdopting writes the targets of decisions that Record readied,
// or whose sides Merge merged, with chezmoi apply. When it fails for moved
// lines still in the target, it puts the companion back.
func (c *Component) FinishAdopting(x component.Executor, env *component.Env, decisions []component.Decision) {
	for _, d := range decisions {
		target := targetPath(env, d.Item)
		if m, ok := c.merged[target]; ok {
			c.finishMerge(x, target, m)
		}
		if m, ok := c.moved[target]; ok {
			c.finishMove(x, target, m)
		}
	}
}

// finishMove writes a target whose lines its companion now has, unless it
// was edited since. When it can't, it puts the companion back, unless the
// target is a file being added that changed: something else, such as a script
// that runs chezmoi apply, may have taken the lines out of it.
func (c *Component) finishMove(x component.Executor, target string, m movedLines) {
	why := "it failed"
	live, err := os.ReadFile(target)
	unchanged := err == nil && bytes.Equal(live, m.live)
	if err != nil {
		why = err.Error()
	} else if !unchanged {
		why = editedMeanwhile
	} else {
		args := []string{"apply", "--force", target}
		if m.targets != nil {
			args = append([]string{"apply", "--force", "--recursive=false"}, m.targets...)
		}
		x.UI().Step("chezmoi apply")
		if x.Interactive("chezmoi", args...) == 0 {
			return
		}
		// It can fail with the target written, which then needs its companion.
		if live, err := os.ReadFile(target); err != nil || !bytes.Equal(live, m.live) {
			x.FailedStep(apps.FilesStep+" "+target, why)
			return
		}
	}
	if m.targets != nil && !unchanged {
		x.FailedStep(apps.FilesStep+" "+target, why)
		return
	}
	if err := m.undo(); err != nil {
		why += "; its .local file could not be put back: " + err.Error()
	} else {
		why += "; its .local file is as it was"
	}
	x.FailedStep(apps.FilesStep+" "+target, why)
}

// editedMeanwhile is why a target edited since its item was decided is not
// written over.
const editedMeanwhile = "it was edited while resolve ran, so it is left as it is"

// appendLines appends lines to the file at path, creating it with mode
// 0600. A file already ending with them, as a run that stopped leaves it, is
// left as it is. It returns what puts the file back as it was.
func appendLines(path string, added []string) (undo func() error, err error) {
	text, err := os.ReadFile(path)
	created := errors.Is(err, os.ErrNotExist)
	if err != nil && !created {
		return nil, err
	}
	block := strings.Join(added, "\n") + "\n"
	if strings.HasSuffix("\n"+string(text), "\n"+block) {
		return func() error { return nil }, nil
	}
	undo = func() error { return os.Remove(path) }
	if !created {
		undo = func() error { return os.WriteFile(path, text, 0o600) }
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	if len(text) > 0 && !strings.HasSuffix(string(text), "\n") {
		block = "\n" + block
	}
	if _, err := f.WriteString(block); err != nil {
		_ = f.Close()
		return nil, errors.Join(err, undo())
	}
	if err := f.Close(); err != nil {
		return nil, errors.Join(err, undo())
	}
	if created {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, errors.Join(err, undo())
		}
	}
	return undo, nil
}

// inCheckout reports whether path is inside the checkout, as a source must
// be for its adoption to go through the change set.
func inCheckout(env *component.Env, path string) bool {
	rel, err := filepath.Rel(env.Repo, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// sourcePath returns an item's source relative to the checkout.
func sourcePath(env *component.Env, item component.Item) (string, error) {
	return filepath.Rel(env.Repo, item.Source)
}

// Touches returns the sources adopting items writes, relative to the
// checkout.
func (c *Component) Touches(env *component.Env, decisions []component.Decision) []string {
	var paths []string
	for _, d := range decisions {
		item := d.Item
		if !inCheckout(env, item.Source) {
			continue
		}
		if rel, err := sourcePath(env, item); err == nil {
			paths = append(paths, rel)
		}
		if d.WithSecrets {
			paths = append(paths, staterepo.IgnoreFile)
		}
	}
	return paths
}

// Adopt writes items' targets into their sources under w's root: a file the
// state repo lacks as a new source, a plain file with chezmoi re-add, and a template or a modify_ script, which
// re-add skips, by an edit by hand in $EDITOR, after which it checks
// whether the target still differs.
func (c *Component) Adopt(x component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	var plain []string
	var edited []component.Item
	var refused []component.Refusal
	for _, d := range decisions {
		item := d.Item
		switch {
		case !inCheckout(env, item.Source):
			refused = append(refused, component.Refusal{Item: item, Why: item.Source + " is outside the checkout"})
		case isNew(item):
			r, err := c.addNew(w, env, d)
			if err != nil {
				return nil, err
			}
			refused = append(refused, r...)
		case sourceKind(item.Source) == plainFile:
			plain = append(plain, targetPath(env, item))
		case sourceKind(item.Source) == editedFile:
			edited = append(edited, item)
		default:
			refused = append(refused, component.Refusal{Item: item, Why: item.Source + " is no longer a file chezmoi can adopt"})
		}
	}
	if len(plain) > 0 {
		if err := reAdd(w, plain); err != nil {
			return nil, err
		}
	}
	for _, item := range edited {
		r, err := editSource(x, w, env, item)
		if err != nil {
			return nil, err
		}
		refused = append(refused, r...)
	}
	return refused, nil
}

// reAdd writes targets, each a file on this Mac whose source is a plain
// file in the checkout, into their sources under w's root with chezmoi
// re-add. That also records each target in chezmoi's state as chezmoi last
// wrote it, which a discard undoes, so that the target still shows as edited
// on this Mac.
func reAdd(w component.StateWriter, targets []string) error {
	restore, err := chezmoistate.Snapshot(targets)
	if err != nil {
		return err
	}
	w.OnDiscard(restore)
	return w.Run(func(root string) error {
		args := append([]string{"--source", sourceDir(root), "re-add"}, targets...)
		if out, status := run.Capture(nil, "chezmoi", args...); status != 0 {
			return errors.New(run.Failure("chezmoi re-add", out, status))
		}
		return nil
	})
}

// PlainSource returns the source of target, a file on this Mac, when it is
// a plain file in the checkout, which a writer can edit as it is; else why
// not, naming the target and any source.
func PlainSource(env *component.Env, target string) (source, why string) {
	// Output, not Capture: chezmoi warns on stderr, of a stale config say.
	out, status := run.Output("chezmoi", "source-path", target)
	switch {
	case status != 0:
		return "", target + " is not a file chezmoi manages"
	case !inCheckout(env, out):
		return "", target + "'s source " + out + " is outside the checkout"
	}
	switch sourceKind(out) {
	case plainFile:
		return out, ""
	case editedFile:
		return "", target + "'s source " + out + " is a template or a modify_ script, not a plain file"
	}
	return "", target + "'s source " + out + " is not a plain file"
}

// editSource opens an item's source under w's root in $EDITOR, then asks
// chezmoi, reading that source, whether apply would still change the
// target, offering to edit again while it would. An item left differing is
// refused and its source reverted, so the commit neither names it nor holds
// its edit. A source w did not record as changed is left as it is, and is
// not in the commit either.
func editSource(x component.Executor, w component.StateWriter, env *component.Env, item component.Item) ([]component.Refusal, error) {
	rel, err := sourcePath(env, item)
	if err != nil {
		return nil, err
	}
	target := targetPath(env, item)
	for {
		var differs string
		err := w.Run(func(root string) error {
			path := filepath.Join(root, rel)
			argv := run.EditArgv(path)
			if x.Interactive(argv[0], argv[1:]...) != 0 {
				return errors.New("the editor failed on " + path)
			}
			out, status := run.Output("chezmoi", "--source", sourceDir(root), "status", target)
			if status != 0 {
				x.Warn("could not check " + target + " against its edited source: " + run.Failure("chezmoi status", out, status))
				return nil
			}
			for _, line := range strings.Split(out, "\n") {
				if statusLine.MatchString(line) && line[1] != ' ' {
					differs = line
				}
			}
			return nil
		})
		if err != nil || differs == "" {
			return nil, err
		}
		if !x.Confirm(target+" still differs from its edited source ("+differs+"). Edit it again?", true) {
			reverted, err := w.Revert(rel)
			if err != nil {
				return nil, err
			}
			why := target + " still differs from its edited source"
			if len(reverted) > 0 {
				why += ". The edit was undone"
			}
			return []component.Refusal{{Item: item, Why: why}}, nil
		}
	}
}

// Differing returns the targets, as absolute paths, whose live file does
// not match its source: those chezmoi status lists.
func Differing(env *component.Env) (map[string]bool, error) {
	// Output, not Capture: chezmoi warns on stderr, of a stale config say.
	out, status := run.Output("chezmoi", "status")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi status", out, status))
	}
	differing := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if statusLine.MatchString(line) {
			differing[filepath.Join(env.Home, line[3:])] = true
		}
	}
	return differing, nil
}

// Deployed returns the targets on this Mac, as absolute paths, of the paths
// relative to root, the checkout or a tree of it, that are sources chezmoi
// manages: those under its source directory, mapped by chezmoi target-path,
// that chezmoi managed lists. That leaves out chezmoi's own files, such as
// .chezmoidata.toml, and the state repo's other files.
func Deployed(env *component.Env, root string, paths []string) ([]string, error) {
	source := sourceDir(root)
	var sources []string
	for _, p := range paths {
		abs := filepath.Join(root, p)
		// A source the change set deleted has no target to map: chezmoi
		// target-path fails on it.
		if _, err := os.Lstat(abs); err != nil {
			continue
		}
		if rel, err := filepath.Rel(source, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			sources = append(sources, abs)
		}
	}
	if len(sources) == 0 {
		return nil, nil
	}
	out, status := run.Output("chezmoi", append([]string{"target-path"}, sources...)...)
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi target-path", out, status))
	}
	listed, status := run.Output("chezmoi", "managed")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi managed", listed, status))
	}
	managed := map[string]bool{}
	for _, line := range strings.Split(listed, "\n") {
		if line != "" {
			managed[filepath.Join(env.Home, line)] = true
		}
	}
	var targets []string
	for _, target := range strings.Split(out, "\n") {
		if managed[target] && !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	}
	return targets, nil
}
