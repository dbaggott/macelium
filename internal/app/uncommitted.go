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
// stop, so that the rest of the run works from committed files only. A git
// repo inside the checkout, which neither a commit nor a stash takes, stops
// the run. ok is false when the run stops, with its exit status.
func (s *Session) settleUncommitted() (status int, ok bool) {
	h, err := staterepo.FindHandChanges(s.repo)
	if err != nil {
		return s.stopBefore(&stopError{first: "couldn't read " + s.stateRepoName() + "'s uncommitted changes", detail: err.Error()}), false
	}
	if h == nil {
		return 0, true
	}
	if len(h.Nested) > 0 {
		is, it := " is a git repo of its own", "it"
		if len(h.Nested) > 1 {
			is, it = " are git repos of their own", "them"
		}
		return s.stopBefore(&stopError{
			first: strings.Join(h.Nested, ", ") + " in " + s.stateRepoName() + is,
			fix:   "macelium can neither commit nor stash " + it + ". Move " + it + " out of " + s.repo + ", or delete " + it + ".",
		}), false
	}
	review := reviewOf(s.repo, checkoutRemote(s.repo))
	p := s.ui()
	limit := 0
	if review.Visibility != "" && review.Visibility != "PUBLIC" {
		limit = ui.DiffLimit
	}
	// Below the diffs, so that they stay beside the question.
	notes := func() {
		if h.StagedOnly {
			p.Note("The files are as last committed: only what is staged differs, so there is nothing to commit.")
		}
		if review.Visibility == "PUBLIC" && !h.StagedOnly {
			p.Note("Public repo. Anyone can read it, and everything this pushes.")
		}
		if found := h.Allowlist(); len(found) > 0 && !h.StagedOnly {
			p.Warn("These changes edit the secret scan's allowlist: " + strings.Join(found, ", ") + ".")
		}
	}
	heading := " has changes that were never committed"
	if h.StagedOnly {
		heading = " has staged changes that were never committed"
	}
	s.println()
	h.List(p, s.stateRepoName()+heading)
	cut := h.Show(p, limit)
	notes()
	s.println()
	commit := term.Choice{Label: "Commit and push them, and go on", Key: 'c'}
	choices := []term.Choice{
		commit,
		{Label: "Stash them, and go on", Key: 's'},
		{Label: "Stop here", Key: 'x'},
	}
	withoutCommit := func() {
		choices = slices.DeleteFunc(choices, func(c term.Choice) bool { return c.Key == commit.Key })
	}
	if h.StagedOnly {
		withoutCommit()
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
			withoutCommit()
			continue
		case 's':
			return s.stashHand()
		}
		s.println(s.nothingChanged())
		s.recordEnd("Outcome: no changes made.")
		return 1, false
	}
}

// takeBack is the commit of changes made by hand to be taken back, because
// it and the commits never pushed before it, if any (others), could not be
// replayed on the upstream's newer commits, git's err saying why, or, with
// err nil, because the operator stopped before they were pushed.
type takeBack struct {
	err    error
	others bool
}

// commitHand commits the changes made by hand, with no review but the
// screen that showed them, then settles the commits never pushed. When
// they conflict with the upstream's newer commits, it takes the commit back,
// leaving the files and the index as they were, and returns that, with
// nothing said. Every other stop but a push that fails, which keeps the
// commit, takes it back too.
func (s *Session) commitHand(h *staterepo.HandChanges, review *staterepo.Review) (status int, ok bool, conflict *takeBack) {
	stop := func(err error) (int, bool, *takeBack) {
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
		switch {
		case errors.Is(readErr, os.ErrNotExist):
			if err := os.Remove(allowlist); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		case readErr == nil:
			return os.WriteFile(allowlist, before, 0o644)
		}
		return nil
	}
	cs, err := staterepo.OpenBehind(s.changeSetUI(), s.repo)
	if err != nil {
		return stop(err)
	}
	cs.Include(h.Paths...)
	err = cs.Commit(staterepo.Commit{
		Message: handMessage, Validate: validateStateFiles, Review: review, Shown: h.Tree, NoTrailer: true,
		Resume: "run macelium " + s.Sub + " again",
	})
	if err != nil {
		return stop(errors.Join(err, putBack(), index.Restore()))
	}
	s.checkoutMoved = true
	s.record("Committed the changes never committed")
	status, ok, back := s.settleUnpushed(head(s.repo))
	if back == nil {
		return status, ok, nil
	}
	s.checkoutMoved = moved
	if err := errors.Join(staterepo.TakeBack(s.repo, was, index), putBack()); err != nil {
		return s.stopBefore(&stopError{first: "couldn't take back the commit of " + s.stateRepoName() + "'s changes", detail: err.Error()}), false, nil
	}
	if back.err != nil {
		return 1, false, back
	}
	if !s.unanswered {
		s.println(s.nothingChanged())
		s.recordEnd("Outcome: no changes made.")
	}
	return 1, false, nil
}

// stashHand stashes the changes made by hand, says how to get them back,
// and loads the manifest again, which they may have changed. Anything the
// stash leaves stops the run.
func (s *Session) stashHand() (status int, ok bool) {
	if err := staterepo.Stash(s.repo, "macelium "+s.Sub+": changes made by hand"); err != nil {
		return s.stopBefore(&stopError{first: "couldn't stash " + s.stateRepoName() + "'s changes", detail: err.Error()}), false
	}
	s.println("Stashed. To get them back, run: git -C " + shellQuote(s.repo) + " stash pop --index")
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

// checkoutRemote returns the remote the checkout's branch pushes to, origin
// when it names none.
func checkoutRemote(repo string) string {
	branch, _ := run.Output("git", "-C", repo, "symbolic-ref", "-q", "--short", "HEAD")
	remote, _ := run.Output("git", "-C", repo, "config", "--get", "branch."+branch+".remote")
	if remote == "" {
		return "origin"
	}
	return remote
}
