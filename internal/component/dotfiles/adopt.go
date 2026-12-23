package dotfiles

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/secrets"
)

// The kinds of source a target can have, as adopting it for every Mac
// sees them.
type kind int

const (
	// otherSource is a source adopting cannot write: a script, an external,
	// an encrypted file, a symlink, a directory, a create_ file.
	otherSource kind = iota
	// plainFile is a file that is its target's contents as they are.
	plainFile
	// editedFile is a template or a modify_ script, which is edited by hand.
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

// addedLines returns the lines target, an item's target's contents in syntax
// s, has that the item's plain source does not, and whether the target only
// adds lines: the source's are all in it, in order. In a gitconfig, a run of added lines inside a section
// starts with that section's line, so it means the same on its own, and a
// line added before the first section, which has none, is not only adding.
func addedLines(s syntax, target []byte, item component.Item) ([]string, bool) {
	source, err := os.ReadFile(item.Source)
	if err != nil {
		return nil, false
	}
	gitconfig := s == gitconfigSyntax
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

// localLines returns the lines adopting an item, whose target holds target,
// for this Mac only moves into its companion, and whether it can: the target
// is one with a companion, its source names the companion, so it reads it,
// the target only adds lines, and none of them names the companion.
func localLines(item component.Item, target []byte) ([]string, bool) {
	local := localOf(homePath(item))
	companion := local.path
	if companion == "" {
		return nil, false
	}
	source, err := os.ReadFile(item.Source)
	if err != nil || !strings.Contains(string(source), companion) {
		return nil, false
	}
	added, ok := addedLines(local.syntax, target, item)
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

// Record records what is ignored, and adds to a target's companion the lines
// that adding the target to the state repo moves there, or that a target to
// keep on this Mac only adds to its source. It leaves the target as it is:
// WriteFiles takes the lines out of it. A target edited since it was shown is
// left, with its companion, for the next run.
func (c *Component) Record(x component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	var written []string
	var refused []component.Refusal
	if wrote, err := ignored.Settle(x.History(), env.Home, decisions); err != nil {
		return nil, nil, err
	} else if wrote {
		written = append(written, ignored.File(env.Home))
	}
	for _, d := range decisions {
		item := d.Item
		target := targetPath(env, item)
		if adds(d) {
			local, err := c.saveNew(x.History(), env, d)
			if err != nil {
				return written, refused, err
			}
			if local != "" {
				written = append(written, local)
			}
			continue
		}
		companion := localOf(homePath(item)).path
		if companion == "" || d.Outcome.Mac != component.MacLocal {
			continue
		}
		data, why, err := c.readShown(target)
		if err != nil {
			return written, refused, err
		}
		if why != "" {
			c.unsaved[target] = true
			continue
		}
		added, ok := localLines(item, data)
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: target + " no longer only adds lines to a source that reads ~/" + companion})
			continue
		}
		path := filepath.Join(env.Home, companion)
		text, err := component.ReadText(path)
		if err != nil {
			return written, refused, err
		}
		if !hasLines(text, strings.Join(added, "\n")) {
			if err := appendLines(x.History(), path, added, false); err != nil {
				return written, refused, err
			}
			written = append(written, path)
		}
	}
	return written, refused, nil
}

// appendLines appends lines to the file at path, unless it already ends with
// them. It creates the file with mode 0600, which private also gives one that
// exists, before the lines are in it. When path is a symlink to a regular
// file, it saves the symlink in history and replaces it with a regular file
// holding its old contents and the new lines at mode 0600.
func appendLines(rec *history.Record, path string, added []string, private bool) error {
	isLink := kindOf(path) == linkedTarget
	text, err := os.ReadFile(path)
	created := errors.Is(err, os.ErrNotExist)
	if err != nil && !created {
		return err
	}
	block := strings.Join(added, "\n") + "\n"
	if strings.HasSuffix("\n"+string(text), "\n"+block) {
		return nil
	}
	if isLink {
		if err := rec.Save(history.Change{Path: path, Effect: history.Replace, By: "dotfiles", Why: history.Followed}).Err(); err != nil {
			return err
		}
		if len(text) > 0 && !strings.HasSuffix(string(text), "\n") {
			block = "\n" + block
		}
		return paths.WriteAtomic(path, append(text, block...), 0o600)
	}
	if err := rec.SaveFile(history.Change{Path: path, Effect: history.Edit, By: "dotfiles", Why: history.Followed}); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if created || private {
		if err := f.Chmod(0o600); err != nil {
			return errors.Join(err, f.Close())
		}
	}
	if len(text) > 0 && !strings.HasSuffix(string(text), "\n") {
		block = "\n" + block
	}
	if n, err := f.WriteString(block); err != nil {
		// Part of a line must not stay.
		if info, serr := f.Stat(); serr == nil && n > 0 {
			err = errors.Join(err, f.Truncate(info.Size()-int64(n)))
		}
		return errors.Join(err, f.Close())
	}
	return f.Close()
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

// removableSources returns the source of each target that can be removed from
// the state repo, by the target's path from the home directory: a plain file, a
// template or a modify_ script in the checkout that HEAD has, so that a discard
// can put it back. A file in an external has no source of its own, though
// chezmoi source-path can name another file's for it.
func removableSources(env *component.Env) (map[string]string, error) {
	out, errs, status := chezmoi.Managed("--include=files", "--exclude=externals", "--path-style=all")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi managed --path-style=all", errs, status))
	}
	var managed map[string]struct{ SourceAbsolute string }
	if err := json.Unmarshal([]byte(out), &managed); err != nil {
		return nil, fmt.Errorf("`chezmoi managed --path-style=all` printed no JSON: %w", err)
	}
	tree, errs, status := run.Split("git", "-C", env.Repo, "ls-tree", "-r", "-z", "--name-only", "HEAD")
	if status != 0 {
		return nil, errors.New(run.Failure("git ls-tree", errs, status))
	}
	committed := map[string]bool{}
	for _, rel := range strings.Split(tree, "\x00") {
		committed[filepath.Join(env.Repo, rel)] = true
	}
	rules, err := readOSRules(env)
	if err != nil {
		return nil, err
	}
	sources := map[string]string{}
	for target, paths := range managed {
		if source := paths.SourceAbsolute; !rules.forOtherOS(target) && committed[source] && sourceKind(source) != otherSource {
			sources[target] = source
		}
	}
	return sources, nil
}

// Touches returns the sources adopting items writes or deletes, relative to the
// checkout.
func (c *Component) Touches(env *component.Env, decisions []component.Decision) []string {
	var paths []string
	for _, d := range decisions {
		item := d.Item
		if marks(d) {
			paths = append(paths, ListFile)
		}
		if raises(env, d) {
			// Raising the contract can rewrite the list too (ListFiles).
			paths = append(paths, manifestFile, ListFile)
		}
		if m, ok := c.moves[item.Target]; ok && d.Outcome.Repo == component.RepoMoved {
			paths = append(paths, m.source, m.to)
		}
		if !inCheckout(env, item.Source) || d.Outcome.Repo == component.RepoMarked || d.Outcome.Repo == component.RepoMoved {
			continue
		}
		if rel, err := sourcePath(env, item); err == nil {
			paths = append(paths, rel)
		}
		if d.WithSecrets {
			paths = append(paths, secrets.IgnoreFile)
		}
	}
	return paths
}

// Adopt writes items' targets into their sources under w's root: a file the
// state repo lacks, or a dropped one, as a new source, a plain file as it is,
// or as a merge resolved it (writePlain), and a template or a modify_ script by an edit by hand in
// $EDITOR, after which it checks whether the target still differs. It deletes the source of one to
// remove, moves lines to a companion for one OS (moveLines), and marks files
// and scripts as for one (writeMarks).
func (c *Component) Adopt(x component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	var plain []component.Decision
	var edited []component.Item
	var refused []component.Refusal
	var forOneOS []component.Decision
	if slices.ContainsFunc(decisions, func(d component.Decision) bool { return raises(env, d) }) {
		var err error
		if c.nowForOneOS, err = NowForOneOS(env); err != nil {
			return nil, err
		}
	}
	for _, d := range decisions {
		item := d.Item
		before := len(refused)
		switch {
		case d.Outcome.Repo == component.RepoMarked:
		case d.Outcome.Repo == component.RepoMoved:
			r, err := c.moveLines(w, env, d)
			if err != nil {
				return nil, err
			}
			refused = append(refused, r...)
		case !inCheckout(env, item.Source):
			refused = append(refused, component.Refusal{Item: item, Why: item.Source + " is outside the checkout"})
		case d.Outcome.Repo == component.RepoRemove:
			if err := removeSource(w, env, item); err != nil {
				return nil, err
			}
		case isNew(item), isDropped(item):
			r, err := c.addNew(w, env, d)
			if err != nil {
				return nil, err
			}
			refused = append(refused, r...)
		case sourceKind(item.Source) == plainFile:
			plain = append(plain, d)
		case d.Outcome.Repo == component.RepoMerged:
			refused = append(refused, component.Refusal{Item: item, Why: item.Source + " is no longer a plain file", Left: component.LeftFailed})
		case sourceKind(item.Source) == editedFile:
			edited = append(edited, item)
		default:
			refused = append(refused, component.Refusal{Item: item, Why: item.Source + " is no longer a file chezmoi can adopt"})
		}
		if needsOSContract(d) && len(refused) == before {
			forOneOS = append(forOneOS, d)
		}
	}
	if len(forOneOS) > 0 {
		if err := c.writeMarks(w, env, forOneOS); err != nil {
			return nil, err
		}
	} else {
		c.nowForOneOS = nil
	}
	if len(plain) > 0 {
		r, err := c.writePlain(w, env, plain)
		if err != nil {
			return nil, err
		}
		refused = append(refused, r...)
	}
	for _, item := range edited {
		r, err := editSource(x, w, env, item, c.repoLinks)
		if err != nil {
			return nil, err
		}
		refused = append(refused, r...)
	}
	return refused, nil
}

// NowForOneOS returns, a line each, the files that what the last Adopt wrote
// makes for one OS, by their names (NowForOneOS).
func (c *Component) NowForOneOS() []string { return c.nowForOneOS }

// removeSource deletes an item's source under w's root, with each folder that
// leaves empty in the directory chezmoi reads.
func removeSource(w component.StateWriter, env *component.Env, item component.Item) error {
	rel, err := sourcePath(env, item)
	if err != nil {
		return err
	}
	return w.Edit(func(root string) ([]string, error) {
		path := filepath.Join(root, rel)
		if err := os.Remove(path); err != nil {
			return nil, err
		}
		// os.Remove fails on a folder that is not empty.
		for dir := filepath.Dir(path); dir != SourceDir(root) && os.Remove(dir) == nil; {
			dir = filepath.Dir(dir)
		}
		return []string{rel}, nil
	})
}

// writePlain writes the target of each decision's item, a file on this Mac
// whose source is a plain file in the checkout, into its source under w's
// root, as it was shown, or what a merge resolved it to, under the name
// chezmoi would give that source now, having w accept the lines that look
// like secrets when the decision includes them, so that the scan before
// committing asks about any other line. A target edited since it was shown,
// or a merged one whose source was, is left out, as a failure, for the next
// run.
// Nothing but chezmoi's answers comes from chezmoi, which writes nothing of
// the user's: the user's chezmoi config can commit what chezmoi writes.
func (c *Component) writePlain(w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	var refused []component.Refusal
	for _, d := range decisions {
		live, why, err := c.readShown(targetPath(env, d.Item))
		if err != nil {
			return nil, err
		}
		numbers := c.edits[d.Target]
		if d.Merged != nil {
			if why == "" && stateOf(d.Source) != c.sourceShown[d.Target] {
				why = "its copy in the state repo was edited since it was shown"
			}
			live, numbers = d.Merged, d.MergedSecrets
		}
		if why != "" {
			refused = append(refused, component.Refusal{Item: d.Item, Why: why, Left: component.LeftFailed})
			continue
		}
		source, why, err := writeOnePlain(w, env, d.Item, live)
		switch {
		case err != nil:
			return nil, err
		case why != "":
			refused = append(refused, component.Refusal{Item: d.Item, Why: why})
		case d.WithSecrets:
			w.Accept(source, numbers, acceptedLines(d))
		}
	}
	return refused, nil
}

// writeOnePlain writes live, item's target's contents, into its source under
// w's root, unless the source holds them already, returning the source,
// relative to the checkout, or why not when it can't.
func writeOnePlain(w component.StateWriter, env *component.Env, item component.Item, live []byte) (source, why string, err error) {
	target := targetPath(env, item)
	old, err := sourcePath(env, item)
	if err != nil {
		return "", "", err
	}
	rel := homePath(item)
	under := filepath.Dir(rel)
	if under == "." {
		under = ""
	}
	name, err := sourceNameOf(env.Home, rel, under, addedFile{source: string(live)})
	switch {
	case err != nil:
		return "", "", err
	case name == "":
		return "", target + " holds only blank space, which chezmoi doesn't keep", nil
	}
	source = filepath.Join(filepath.Dir(old), name)
	if source != old {
		if paths.Exists(filepath.Join(env.Repo, source)) {
			return "", source + ", the name chezmoi gives its source now, already exists", nil
		}
		ignored, err := gitIgnores(env.Repo, source)
		if err != nil {
			return "", "", err
		}
		if ignored {
			return "", "git ignores " + source + ", the name chezmoi gives its source now, so it would never be committed", nil
		}
	}
	err = w.Edit(func(root string) ([]string, error) {
		// A merge can be the source as it is.
		if now, err := os.ReadFile(filepath.Join(root, old)); source == old && err == nil && bytes.Equal(now, live) {
			return nil, nil
		}
		if err := os.WriteFile(filepath.Join(root, source), live, 0o644); err != nil {
			return nil, err
		}
		if source == old {
			return []string{source}, nil
		}
		return []string{source, old}, os.Remove(filepath.Join(root, old))
	})
	return source, "", err
}

// PlainSource returns the source of target, a file on this Mac, when it is
// a plain file in the checkout, which a writer can edit as it is; else why
// not, naming the target and any source.
func PlainSource(env *component.Env, target string) (source, why string) {
	out, status := chezmoi.SourcePath(target)
	switch {
	case status != 0:
		return "", target + " is not a file chezmoi manages"
	case !inCheckout(env, out):
		return "", target + "'s source " + out + " is outside the checkout"
	}
	rules, err := readOSRules(env)
	if err != nil {
		return "", err.Error()
	}
	if rel := strings.TrimPrefix(target, env.Home+"/"); rules.forOtherOS(rel) {
		return "", target + "'s source " + out + " is for " + rules.osOf(rel).Only()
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
// left undecided, with what w saw its editor sessions change under the root
// undone, so the commit neither names it nor holds any of its edit. A file
// saved after the editor returned, which w did not see, is left as it is,
// and is not in the commit either.
func editSource(x component.Executor, w component.StateWriter, env *component.Env, item component.Item, links map[string]bool) ([]component.Refusal, error) {
	rel, err := sourcePath(env, item)
	if err != nil {
		return nil, err
	}
	target := targetPath(env, item)
	// chezmoi status lists a symlink as differing from a file whatever it
	// leads to, and adopting it puts the file's contents in its place.
	linked := isLinkedFile(target, links)
	var undos []func() ([]string, error)
	for {
		var differs string
		undo, err := w.Run(func(root string) error {
			path := filepath.Join(root, rel)
			argv := run.EditArgv(path)
			if x.Interactive(argv[0], argv[1:]...) != 0 {
				return errors.New("the editor failed on " + path)
			}
			if linked {
				differs = linkedDiffers(x, SourceDir(root), target)
				return nil
			}
			out, errs, status := chezmoi.StatusFrom(SourceDir(root), target)
			if status != 0 {
				x.Warn("could not check " + target + " against its edited source: " + run.Failure("chezmoi status", strings.TrimSpace(out+"\n"+errs), status))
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
		undos = append(undos, undo)
		if !x.Confirm(target+" still differs from its edited source ("+differs+"). Edit it again? No undoes this edit and leaves "+target+" for the next run.", true) {
			why := target + " still differs from its edited source"
			for _, undo := range slices.Backward(undos) {
				undone, err := undo()
				if err != nil {
					return nil, err
				}
				if len(undone) > 0 {
					why = target + " still differs from its edited source, and its edit was undone"
				}
			}
			return []component.Refusal{{Item: item, Why: why, Left: component.LeftSkipped}}, nil
		}
	}
}

// linkedDiffers returns how target, a symlink to a file, differs from what the
// source in source gives it, or "" when its contents are the same.
func linkedDiffers(x component.Executor, source, target string) string {
	ft, err := readFileTarget(target)
	if err != nil {
		x.Warn("could not check " + target + " against its edited source: " + err.Error())
		return ""
	}
	out, errs, status := chezmoi.CatFrom(source, target)
	if status != 0 {
		x.Warn("could not check " + target + " against its edited source: " + run.Failure("chezmoi cat", strings.TrimSpace(errs), status))
		return ""
	}
	if bytes.Equal(out, ft.data) {
		return ""
	}
	return "its contents"
}
