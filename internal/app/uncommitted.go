package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/secrets"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// handMessage is the message of the commit of changes made by hand.
const handMessage = "Commit changes made by hand"

// settleUncommitted shows the changes in the checkout that were never
// committed, if any, and asks to commit and push them, to stash them, or to
// stop, so that the rest of the run works from committed files only. ok is
// false when the run stops, with its exit status.
func (s *Session) settleUncommitted() (status int, ok bool) {
	h, err := staterepo.FindHandChanges(s.repo)
	if err != nil {
		return s.stopBefore(&stopError{first: "couldn't read " + s.stateRepoName() + "'s uncommitted changes", detail: err.Error()}), false
	}
	if h == nil {
		return 0, true
	}
	review := s.handReview()
	p := s.ui()
	limit := 0
	if review.Visibility != "" && review.Visibility != "PUBLIC" {
		limit = ui.DiffLimit
	}
	// Below the diffs, so that they stay beside the question.
	notes := func() {
		if review.Visibility == "PUBLIC" {
			p.Note("Public repo. Anyone can read it, and everything this pushes.")
		}
		if found := h.Allowlist(); len(found) > 0 {
			p.Warn("These changes edit the secret scan's allowlist: " + strings.Join(found, ", ") + ".")
		}
	}
	s.println()
	h.List(p, s.stateRepoName()+" has changes that were never committed")
	cut := h.Show(p, limit)
	notes()
	s.println()
	commit := term.Choice{Label: "Commit and push them, and go on", Key: 'c'}
	choices := []term.Choice{
		commit,
		{Label: "Stash them, and go on", Key: 's'},
		{Label: "Stop here", Key: 'x'},
	}
	for {
		menu := term.Menu{Choices: choices, Default: term.NoDefault}
		if cut {
			menu.Choices = append(slices.Clone(choices), wholeDiffChoice)
		}
		i, ok := s.pickOrStop(menu)
		if !ok {
			return 1, false
		}
		if i == len(choices) {
			h.Show(p, 0)
			notes()
			s.println()
			cut = false
			continue
		}
		s.record("Changes never committed: " + choices[i].Label)
		switch choices[i].Key {
		case 'c':
			status, ok, conflict := s.commitHand(h, review)
			if conflict == nil {
				return status, ok
			}
			these := "These changes conflict"
			if conflict.others {
				these = "These changes, or the commits never pushed before them, conflict"
			}
			s.println("\n" + these + " with newer commits in " + s.stateRepoName() + ", so they weren't committed:")
			s.println(component.Indent(conflict.err.Error()) + "\n")
			s.record("Not committed: they conflict with newer commits")
			choices = slices.DeleteFunc(choices, func(c term.Choice) bool { return c.Key == commit.Key })
			cut = false
			continue
		case 's':
			return s.stashHand()
		}
		s.println(s.nothingChanged())
		s.recordEnd("Outcome: no changes made.")
		return 1, false
	}
}

// handReview is the review of the commit of changes made by hand, as an
// adoption's: see adoptReview.
func (s *Session) handReview() *staterepo.Review {
	branch, _ := run.Output("git", "-C", s.repo, "symbolic-ref", "-q", "--short", "HEAD")
	remote, _ := run.Output("git", "-C", s.repo, "config", "--get", "branch."+branch+".remote")
	if remote == "" {
		remote = "origin"
	}
	url := pushURL(s.repo, remote)
	return &staterepo.Review{Target: url, KnownOnly: true, Visibility: visibility(url)}
}

// conflict is the commits to push conflicting with the upstream's newer
// ones: git's error, and whether there were commits never pushed besides
// the one just made, which may be what conflicts.
type conflict struct {
	err    error
	others bool
}

// commitHand commits the changes made by hand, with no review but the
// screen that showed them, then settles the commits never pushed. When
// they can't be put on top of the upstream's newer commits, it takes the
// commit back, leaving the files and the index as they were, and returns
// that as conflict, with nothing said. Any other stop leaves them as they
// were too, but a push that fails, which keeps the commit.
func (s *Session) commitHand(h *staterepo.HandChanges, review *staterepo.Review) (status int, ok bool, c *conflict) {
	stop := func(err error) (int, bool, *conflict) {
		first, detail, _ := strings.Cut(err.Error(), "\n")
		return s.stopBefore(&stopError{first: "nothing was committed: " + first, detail: detail}), false, nil
	}
	was, moved := head(s.repo), s.checkoutMoved
	index, err := staterepo.CopyIndex(s.repo)
	if err != nil {
		return stop(err)
	}
	defer index.Drop()
	// Including a line that looks like a secret adds to the allowlist,
	// which may hold edits of the operator's own.
	allowlist := filepath.Join(s.repo, secrets.IgnoreFile)
	before, readErr := os.ReadFile(allowlist)
	putBack := func() error {
		var err error
		switch {
		case errors.Is(readErr, os.ErrNotExist):
			err = os.Remove(allowlist)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		case readErr == nil:
			err = os.WriteFile(allowlist, before, 0o644)
		}
		return errors.Join(err, index.Restore())
	}
	cs, err := staterepo.OpenBehind(s.changeSetUI(), s.repo)
	if err != nil {
		return stop(err)
	}
	cs.Include(h.Paths...)
	err = cs.Commit(staterepo.Commit{
		Message: handMessage, Validate: validateStateFiles, Review: review, Shown: h.Tree, NoTrailer: true,
		Resume: "run macelium resolve again",
	})
	if err != nil {
		return stop(errors.Join(err, putBack()))
	}
	s.checkoutMoved = true
	s.record("Committed the changes never committed")
	status, ok, c = s.settleUnpushed(head(s.repo))
	if c != nil {
		s.checkoutMoved = moved
		if err := staterepo.TakeBack(s.repo, was, index); err != nil {
			return s.stopBefore(&stopError{first: "couldn't take back the commit of " + s.stateRepoName() + "'s changes", detail: err.Error()}), false, nil
		}
		if err := putBack(); err != nil {
			return stop(err)
		}
	}
	return status, ok, c
}

// stashHand stashes the changes made by hand, says how to get them back,
// and loads the manifest again, which they may have changed. Anything the
// stash leaves, such as a git repo inside the checkout, stops the run.
func (s *Session) stashHand() (status int, ok bool) {
	if err := staterepo.Stash(s.repo, "macelium resolve: changes made by hand"); err != nil {
		return s.stopBefore(&stopError{first: "couldn't stash " + s.stateRepoName() + "'s changes", detail: err.Error()}), false
	}
	s.println("Stashed. To get them back, run: git -C " + s.repo + " stash pop --index")
	s.record("Stashed the changes never committed")
	s.useMovedCheckout()
	left, err := staterepo.Changed(s.repo)
	if err != nil {
		return s.stopBefore(err), false
	}
	if len(left) > 0 {
		return s.stopBefore(&stopError{first: "git didn't stash " + strings.Join(left, ", "), fix: "Commit, move or delete them in " + s.repo + "."}), false
	}
	return 0, true
}
