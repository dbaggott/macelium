package app

import (
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
)

// changeSetUI is a session as a state repo change set talks through it.
// Each prompt says the run stopped when it gets no answer.
type changeSetUI struct{ executor }

var _ staterepo.UI = changeSetUI{}

func (r *Run) changeSetUI() changeSetUI { return changeSetUI{r.executor()} }

func (x changeSetUI) Ask(q string, def bool, whole func()) (bool, bool) {
	return x.s.askYesShowing(q, def, whole)
}
func (x changeSetUI) Value(q, def string) (string, bool) { return x.s.ask(q, def) }
func (x changeSetUI) Choose(q string, options []string) (int, bool) {
	return x.s.choose(q, term.NoDefault, options...)
}

// commitNew commits everything in a new state repo at path, never pushed,
// through a change set, amending the commit there is when there is one, so it
// always has one commit, and unsigned. target names where it goes. author nil
// takes the author from its chezmoi data, and review nil commits it with no
// review.
func (r *Run) commitNew(path, target string, author *staterepo.Author, review *staterepo.Review) (*staterepo.ChangeSet, error) {
	c, err := staterepo.Open(r.changeSetUI(), path, nil)
	if err != nil {
		return nil, err
	}
	paths, err := staterepo.Changed(path)
	if err != nil {
		return nil, err
	}
	c.Include(paths...)
	return c, c.Commit(staterepo.Commit{
		Message: "Create this state repo with macelium setup", Author: author, Amend: hasCommit(path), NoSign: true,
		Validate: validateStateFiles, Review: review, Target: target, Resume: "run macelium setup again",
	})
}

// validateStateFiles re-parses each of the paths, relative to the state
// repo at root, that macelium has a parser for: the manifest, and the parts
// the platform reads that it can parse, where a manifest that reads names them.
func validateStateFiles(root string, paths []string) error {
	parts, err := readManifest(root)
	for _, p := range paths {
		if p == "macelium.conf" && err != nil {
			return err
		}
	}
	// With no manifest to say which files are its parts, there is nothing more
	// to re-parse.
	if err != nil {
		return nil
	}
	for _, p := range paths {
		abs := filepath.Join(root, p)
		if _, err := os.Stat(abs); err != nil {
			continue
		}
		for part, check := range platform.Current().Parts {
			if check == nil || abs != filepath.Clean(parts.paths[part]) {
				continue
			}
			if err := check(abs); err != nil {
				return err
			}
		}
	}
	return nil
}
