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
func (r *Run) settleUncommitted() (status int, ok bool) {
	h, err := staterepo.FindHandChanges(r.repo)
	if err != nil {
		return r.stopBefore(&stopError{first: "couldn't read " + r.stateRepoName() + "'s uncommitted changes", detail: err.Error()}), false
	}
	if h == nil {
		return 0, true
	}
	if len(h.Nested) > 0 {
		is, it := " is a git repo of its own", "it"
		if len(h.Nested) > 1 {
			is, it = " are git repos of their own", "them"
		}
		return r.stopBefore(&stopError{
			first: strings.Join(h.Nested, ", ") + " in " + r.stateRepoName() + is,
			fix:   "macelium can neither commit nor stash " + it + ". Move " + it + " out of " + r.repo + ", or delete " + it + ".",
		}), false
	}
	review := reviewOf(r.repo, checkoutRemote(r.repo))
	p := r.ui()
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
	r.println()
	h.List(p, r.stateRepoName()+heading)
	cut := h.Show(p, limit)
	notes()
	r.println()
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
		i, ok := r.pickOrStop(menu)
		if !ok {
			return 1, false
		}
		if i == len(choices) {
			h.Show(p, 0)
			notes()
			r.println()
			cut = false
			continue
		}
		r.record("Changes never committed: " + choices[i].Label)
		switch choices[i].Key {
		case 'c':
			status, ok, conflict := r.commitHand(h, review)
			if conflict == nil {
				return status, ok
			}
			these := "These changes conflict"
			if conflict.others {
				these = "These changes, or the commits never pushed before them, conflict"
			}
			r.println("\n" + these + " with newer commits in " + r.stateRepoName() + ", so they weren't committed:")
			r.println(component.Indent(conflict.err.Error()) + "\n")
			r.record("Not committed: they conflict with newer commits")
			withoutCommit()
			continue
		case 's':
			return r.stashHand()
		}
		r.println(r.nothingChanged())
		r.recordEnd("Outcome: no changes made.")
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
func (r *Run) commitHand(h *staterepo.HandChanges, review *staterepo.Review) (status int, ok bool, conflict *takeBack) {
	stop := func(err error) (int, bool, *takeBack) {
		first, detail, _ := strings.Cut(err.Error(), "\n")
		return r.stopBefore(&stopError{first: "nothing was committed: " + first, detail: detail}), false, nil
	}
	was, moved := head(r.repo), r.checkoutMoved
	index, err := staterepo.CopyIndex(r.repo)
	if err != nil {
		return stop(err)
	}
	defer index.Drop()
	// Including a line that looks like a secret adds to the allowlist,
	// which may hold edits of the operator's own.
	allowlist := filepath.Join(r.repo, secrets.IgnoreFile)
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
	cs, err := staterepo.OpenBehind(r.changeSetUI(), r.repo)
	if err != nil {
		return stop(err)
	}
	cs.Include(h.Paths...)
	err = cs.Commit(staterepo.Commit{
		Message: handMessage, Validate: validateStateFiles, Review: review, Shown: h.Tree, NoTrailer: true,
		Resume: "run macelium " + r.Sub + " again",
	})
	if err != nil {
		return stop(errors.Join(err, putBack(), index.Restore()))
	}
	r.checkoutMoved = true
	r.record("Committed the changes never committed")
	status, ok, back := r.settleUnpushed(head(r.repo))
	if back == nil {
		return status, ok, nil
	}
	r.checkoutMoved = moved
	if err := errors.Join(staterepo.TakeBack(r.repo, was, index), putBack()); err != nil {
		return r.stopBefore(&stopError{first: "couldn't take back the commit of " + r.stateRepoName() + "'s changes", detail: err.Error()}), false, nil
	}
	if back.err != nil {
		return 1, false, back
	}
	if !r.unanswered {
		r.println(r.nothingChanged())
		r.recordEnd("Outcome: no changes made.")
	}
	return 1, false, nil
}

// stashHand stashes the changes made by hand, says how to get them back,
// and loads the manifest again, which they may have changed. Anything the
// stash leaves stops the run.
func (r *Run) stashHand() (status int, ok bool) {
	if err := staterepo.Stash(r.repo, "macelium "+r.Sub+": changes made by hand"); err != nil {
		return r.stopBefore(&stopError{first: "couldn't stash " + r.stateRepoName() + "'s changes", detail: err.Error()}), false
	}
	r.println("Stashed. To get them back, run: git -C " + shellQuote(r.repo) + " stash pop --index")
	r.record("Stashed the changes never committed")
	r.useMovedCheckout()
	left, err := staterepo.Changed(r.repo)
	if err != nil {
		return r.stopBefore(err), false
	}
	if len(left) > 0 {
		return r.stopBefore(&stopError{first: "git didn't stash " + strings.Join(left, ", "), fix: "Commit, move or delete them in " + r.repo + "."}), false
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
