package dotfiles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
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
// with the file that holds this Mac's own lines, which the state repo's
// version of the target is to read.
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
// starts with that section's line, so it means the same on its own.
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
			if gitconfig && !inRun && !isSection(line) && section != "" {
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

// AdoptLocal moves the lines a target adds to its source into the target's
// companion, created with mode 0600, then restores the target with chezmoi
// apply, leaving the shared source as it is.
func (c *Component) AdoptLocal(x component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	var written []string
	var refused []component.Refusal
	for _, item := range items {
		target := targetPath(env, item)
		companion, ok := companions[strings.TrimPrefix(item.Key, "dotfile:~/")]
		if !ok {
			continue
		}
		added, ok := addedLines(env, item)
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: target + " no longer only adds lines to its source"})
			continue
		}
		path := filepath.Join(env.Home, companion)
		if err := appendLines(path, added); err != nil {
			return written, refused, err
		}
		written = append(written, path)
		x.Heading("chezmoi apply")
		if x.Interactive("chezmoi", "apply", "--force", target) != 0 {
			return written, refused, errors.New("chezmoi apply failed on " + target)
		}
	}
	return written, refused, nil
}

// appendLines appends lines to the file at path, creating it with mode
// 0600.
func appendLines(path string, added []string) error {
	text, err := os.ReadFile(path)
	created := errors.Is(err, os.ErrNotExist)
	if err != nil && !created {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	block := strings.Join(added, "\n") + "\n"
	if len(text) > 0 && !strings.HasSuffix(string(text), "\n") {
		block = "\n" + block
	}
	if _, err := f.WriteString(block); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if created {
		return os.Chmod(path, 0o600)
	}
	return nil
}

// sourcePath returns an item's source relative to the checkout.
func sourcePath(env *component.Env, item component.Item) (string, error) {
	return filepath.Rel(env.Repo, item.Source)
}

// Touches returns the sources adopting items writes, relative to the
// checkout.
func (c *Component) Touches(env *component.Env, items []component.Item) []string {
	var paths []string
	for _, item := range items {
		if rel, err := sourcePath(env, item); err == nil {
			paths = append(paths, rel)
		}
	}
	return paths
}

// Adopt writes items' targets into their sources under w's root: a plain
// file with chezmoi re-add, and a template or a modify_ script, which
// re-add skips, by an edit by hand in $EDITOR, after which it checks
// whether the target still differs.
func (c *Component) Adopt(x component.Executor, w component.StateWriter, env *component.Env, items []component.Item) ([]component.Refusal, error) {
	var plain []string
	var edited []component.Item
	for _, item := range items {
		switch sourceKind(item.Source) {
		case plainFile:
			plain = append(plain, targetPath(env, item))
		case editedFile:
			edited = append(edited, item)
		}
	}
	if len(plain) > 0 {
		err := w.Run(func(root string) error {
			args := append([]string{"--source", sourceDir(root), "re-add"}, plain...)
			if out, status := run.Capture(nil, "chezmoi", args...); status != 0 {
				return errors.New(run.Failure("chezmoi re-add", out, status))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, item := range edited {
		if err := editSource(x, w, env, item); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// editSource opens an item's source under w's root in $EDITOR, then asks
// chezmoi, reading that source, whether the target still differs, offering
// to edit again while it does.
func editSource(x component.Executor, w component.StateWriter, env *component.Env, item component.Item) error {
	rel, err := sourcePath(env, item)
	if err != nil {
		return err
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
			out, status := run.Capture(nil, "chezmoi", "--source", sourceDir(root), "status", target)
			switch {
			case status != 0:
				x.Warn("could not check " + target + " against its edited source: " + run.Failure("chezmoi status", out, status))
			case out != "":
				differs = out
			}
			return nil
		})
		if err != nil || differs == "" {
			return err
		}
		if !x.Confirm(target+" still differs from its edited source ("+strings.TrimSpace(differs)+"). Edit it again?", true) {
			x.Warn(target + " still differs from its source, so plan shows it again")
			return nil
		}
	}
}
