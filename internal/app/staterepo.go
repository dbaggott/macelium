package app

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
)

// changeSetUI is a session as a state repo change set talks through it.
// Each prompt says the run stopped when it gets no answer.
type changeSetUI struct{ executor }

var _ staterepo.UI = changeSetUI{}

func (s *Session) changeSetUI() changeSetUI { return changeSetUI{s.executor()} }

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
func (s *Session) commitNew(path, target string, author *staterepo.Author, review *staterepo.Review) (*staterepo.ChangeSet, error) {
	c, err := staterepo.Open(s.changeSetUI(), path, nil)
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
// repo at root, that macelium has a parser for: the manifest, the settings
// list and the simple entries of the Brewfile, where a manifest that reads
// names them.
func validateStateFiles(root string, paths []string) error {
	parts, err := readManifest(root)
	for _, p := range paths {
		if p == "macelium.conf" && err != nil {
			return err
		}
	}
	// With no manifest to say which files are the Brewfile and the
	// settings list, there is nothing more to re-parse.
	if err != nil {
		return nil
	}
	for _, p := range paths {
		abs := filepath.Join(root, p)
		if _, err := os.Stat(abs); err != nil {
			continue
		}
		switch abs {
		case filepath.Clean(parts.paths["brewfile"]):
			if err := brew.CheckEntries(abs); err != nil {
				return err
			}
		case filepath.Clean(parts.paths["settings"]):
			if _, why := settings.Load(abs, "", nil); why != "" {
				return errors.New(why)
			}
		}
	}
	return nil
}
