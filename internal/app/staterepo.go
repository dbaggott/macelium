package app

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/staterepo"
)

// changeSetUI is a session as a state repo change set talks through it.
// Each prompt says the run stopped when it gets no answer.
type changeSetUI struct{ executor }

var _ staterepo.UI = changeSetUI{}

func (s *Session) changeSetUI() changeSetUI { return changeSetUI{s.executor()} }

func (x changeSetUI) Ask(q string, def bool) (bool, bool) { return x.s.askYes(q, def) }
func (x changeSetUI) Value(q, def string) (string, bool)  { return x.s.ask(q, def) }
func (x changeSetUI) Choose(q string, options []string) (int, bool) {
	answer, ok := x.s.choose(q, "", options...)
	if !ok {
		return 0, false
	}
	n, _ := strconv.Atoi(answer)
	return n - 1, true
}

// The message of the commit a capture makes.
const captureMessage = "Capture this Mac with macelium init"

// commitCapture commits everything in a repo captureMac wrote through a
// change set, amending the commit there is when there is one, so a repo not
// yet pushed always has one commit, and unsigned. author nil takes the
// author from the capture's chezmoi data. review nil commits with no
// review, when the commit is not published. resume says how to go on after
// a remedy for a secret found.
func (s *Session) commitCapture(path string, author *staterepo.Author, review *staterepo.Review, resume string) (*staterepo.ChangeSet, error) {
	c, err := staterepo.Open(s.changeSetUI(), path, nil)
	if err != nil {
		return nil, err
	}
	paths, err := staterepo.Changed(path)
	if err != nil {
		return nil, err
	}
	c.Include(paths...)
	_, status := run.Capture(nil, "git", "-C", path, "rev-parse", "-q", "--verify", "HEAD")
	return c, c.Commit(staterepo.Commit{
		Message: captureMessage, Author: author, Amend: status == 0, NoSign: true,
		Validate: validateStateFiles, Review: review, Resume: resume,
	})
}

// validateStateFiles re-parses each of the paths, relative to the state
// repo at root, that macelium has a parser for: the manifest, the settings
// list and the simple entries of the Brewfile, where a manifest that reads
// names them.
func validateStateFiles(root string, paths []string) error {
	parts, why := readManifest(root)
	for _, p := range paths {
		if p == "macelium.conf" && why != "" {
			return errors.New(why)
		}
	}
	// With no manifest to say which files are the Brewfile and the
	// settings list, there is nothing more to re-parse.
	if why != "" {
		return nil
	}
	for _, p := range paths {
		abs := filepath.Join(root, p)
		if _, err := os.Stat(abs); err != nil {
			continue
		}
		switch abs {
		case filepath.Clean(parts["brewfile"]):
			if err := brew.CheckEntries(abs); err != nil {
				return err
			}
		case filepath.Clean(parts["settings"]):
			if _, why := settings.Load(abs, ""); why != "" {
				return errors.New(why)
			}
		}
	}
	return nil
}
