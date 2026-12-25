// Package staterepo is the one path every write to the state repo takes: a
// change set. It runs, in order, the preconditions, the edits, their
// validation, staging, the scan of what is staged, the review of the staged
// diff, the commit, the scan of what the push sends, and the publish.
// Nothing is staged after the scan, so an edit made while the review waits
// stays out of the commit, and one staged by hand meanwhile stops it. No other code runs git add, git commit or git push in
// the state repo.
package staterepo

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/repo"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/secrets"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/wording"
)

var (
	// ErrDeclined is a change set the operator declined at the review.
	ErrDeclined = errors.New("declined at the review")
	// ErrNoAnswer is a prompt that got no answer. The UI has said so.
	ErrNoAnswer = errors.New("no answer")
	// ErrFound is a secret a gate found, which stops the commit or the push
	// whatever the operator answers. The findings and their remedies have
	// been shown.
	ErrFound = errors.New("betterleaks found what look like secrets")
)

// PushError is a git push that failed, with what git printed, with no URL's
// credentials.
type PushError struct{ Target, Output string }

func (e *PushError) Error() string {
	return strings.TrimSuffix("git push to "+e.Target+" failed:\n"+component.Indent(e.Output), ":\n  ")
}

// UI is what a change set talks to the operator through.
type UI interface {
	component.Executor
	// Ask asks a yes-or-no question, offering too, unless whole is nil, to
	// show the whole diff, with whole. ok is false when no answer came.
	Ask(question string, def bool, whole func()) (yes, ok bool)
	// Value asks for a value, offering def.
	Value(question, def string) (string, bool)
	// Choose asks for one of options and returns its index.
	Choose(question string, options []string) (int, bool)
}

// ChangeSet is one write to the state repo. Root is its working root, the
// checkout, which every writer edits under and every git command and scan
// runs in, and Branch its branch.
type ChangeSet struct {
	Root, Branch, Remote string

	ui UI
	// paths are what the commit takes, relative to the root; edited are
	// those this change set's writers changed, which Discard reverts.
	paths, edited []string
	// accepted are the lines that look like secrets that the operator chose to
	// include.
	accepted []acceptedLines
	// undos are what Discard, or a push that fails, runs, once.
	undos []func() error
	// resume says how to go on once a remedy is made, and target names
	// where the change set publishes to.
	resume, target string
	// pushTimeout bounds the push, when it is set (BoundPush).
	pushTimeout time.Duration
}

// BoundPush has Publish's push fail when it runs past timeout, or when git
// would ask for credentials on the terminal, which no one may answer; a
// timeout of 0 leaves it unbounded. The push runs in its own process group,
// so that the timeout ends ssh too.
func (c *ChangeSet) BoundPush(timeout time.Duration) { c.pushTimeout = timeout }

// Open checks the preconditions for a change set at root that will touch
// the paths named, relative to root: root is on a branch; a branch with an
// upstream has been fetched and is not behind it; and
// none of the paths has uncommitted changes. A branch with no upstream yet,
// as a new state repo's, skips the upstream checks.
func Open(ui UI, root string, touches []string) (*ChangeSet, error) {
	return open(ui, root, touches, false)
}

// OpenBehind is Open for a commit that is put on top of the upstream's newer
// commits before it is pushed, so a branch that is behind is no problem.
func OpenBehind(ui UI, root string) (*ChangeSet, error) {
	return open(ui, root, nil, true)
}

func open(ui UI, root string, touches []string, behind bool) (*ChangeSet, error) {
	branch, status := run.Output("git", "-C", root, "symbolic-ref", "-q", "--short", "HEAD")
	if status != 0 {
		return nil, fmt.Errorf("%s is not on a branch", root)
	}
	c := &ChangeSet{Root: root, Branch: branch, Remote: "origin", ui: ui, resume: "try again"}
	if _, status := run.Output("git", "-C", root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); status == 0 {
		remote, _ := run.Output("git", "-C", root, "config", "--get", "branch."+branch+".remote")
		if remote != "" {
			c.Remote = remote
		}
		if err := upToDate(root, behind); err != nil {
			return nil, err
		}
	}
	c.target = c.Remote
	if err := c.Touch(touches); err != nil {
		return nil, err
	}
	return c, nil
}

// Touch checks that none of paths, relative to the root, has uncommitted
// changes the change set did not make, before it touches them.
func (c *ChangeSet) Touch(paths []string) error {
	dirty, err := Uncommitted(c.Root, paths)
	if err != nil {
		return err
	}
	dirty = slices.DeleteFunc(dirty, func(p string) bool { return slices.Contains(c.paths, p) })
	if len(dirty) > 0 {
		return fmt.Errorf("%s has uncommitted changes to what this change touches: %s", c.Root, strings.Join(dirty, ", "))
	}
	return nil
}

// Uncommitted returns which of paths, relative to root, hold uncommitted
// changes, none with no path named.
func Uncommitted(root string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	return changed(root, paths...)
}

// upToDate fetches the checkout, failing, unless behind allows it, when it is
// behind its upstream: what it lacks was not there when the changes were
// decided.
func upToDate(root string, behind bool) error {
	r := repo.New().(*repo.Component)
	r.Check(&component.Env{Repo: root}, false)
	if check := r.Checks()[0]; check.Result == component.Error {
		return errors.New(check.Detail)
	}
	if r.Behind() && !behind {
		return fmt.Errorf("%s is behind its upstream", root)
	}
	return nil
}

// changed returns which of the paths under root, all of them with none
// named, differ from HEAD or are untracked, sorted.
func changed(root string, paths ...string) ([]string, error) {
	args := []string{"--literal-pathspecs", "-C", root, "status", "--porcelain", "-z", "--untracked-files=all", "--"}
	out, status := run.Output("git", append(args, paths...)...)
	if status != 0 {
		return nil, fmt.Errorf("git status in %s failed", root)
	}
	var names []string
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		if len(e) < 4 {
			continue
		}
		names = append(names, e[3:])
		// A rename's entry is followed by the name it had, which changed
		// too, as a copy's is by the name it was copied from, which did not.
		if e[0] == 'R' || e[0] == 'C' || e[1] == 'R' || e[1] == 'C' {
			i++
			if (e[0] == 'R' || e[1] == 'R') && i < len(entries) && entries[i] != "" {
				names = append(names, entries[i])
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

// Changed returns every path under root that differs from HEAD or is
// untracked, sorted.
func Changed(root string) ([]string, error) { return changed(root) }

// Include adds paths, relative to the root, that were changed before the
// change set opened, such as a new state repo's, to what it commits. Discard
// leaves them as they are.
func (c *ChangeSet) Include(paths ...string) {
	c.paths = union(c.paths, paths)
}

// Edit runs an in-process writer, which edits under the root and returns
// the paths it changed, relative to the root.
func (c *ChangeSet) Edit(write func(root string) ([]string, error)) error {
	paths, err := write(c.Root)
	c.edited = union(c.edited, paths)
	c.paths = union(c.paths, paths)
	return err
}

// Run runs an external writer, such as an app's adopt or $EDITOR, which
// edits under the root it is given. What it changed is every path that was
// clean before it ran and is changed after. A writer that commits, as a git
// hook or a chezmoi config can have it do, fails with a *CommittedError, so
// that nothing more is committed past the review.
//
// undo puts back every file the writer changed as it was before Run, and
// returns them: one that was clean as HEAD has it, out of the change set, and
// one that was already changed as it was, in the change set or not.
func (c *ChangeSet) Run(write func(root string) error) (undo func() (undone []string, err error), err error) {
	head := c.head()
	before, err := changed(c.Root)
	if err != nil {
		return nil, err
	}
	// A path that was clean HEAD restores, so only the changed ones are read.
	// A folder git lists whole, such as a nested repository, is not.
	var saved []snapshot
	for _, p := range before {
		if strings.HasSuffix(p, "/") {
			continue
		}
		s, err := snap(c.Root, p)
		if err != nil {
			return nil, err
		}
		saved = append(saved, s)
	}
	werr := write(c.Root)
	after, err := changed(c.Root)
	var added []string
	if err == nil {
		dirty := map[string]bool{}
		for _, p := range before {
			dirty[p] = true
		}
		for _, p := range after {
			if !dirty[p] {
				added = append(added, p)
			}
		}
		c.edited = union(c.edited, added)
		c.paths = union(c.paths, added)
	}
	undo = func() ([]string, error) {
		undone, rerr := c.Revert(added...)
		var failed []string
		for _, s := range saved {
			if put, err := s.restore(c.Root); err != nil {
				failed = append(failed, err.Error())
			} else if put {
				undone = append(undone, s.path)
			}
		}
		return undone, errors.Join(rerr, revertFailure(failed))
	}
	if now := c.head(); now != head {
		return undo, errors.Join(c.committed(head, now), werr, err)
	}
	return undo, errors.Join(err, werr)
}

// snapshot is a path, relative to a root, as it was: its bytes and mode, the
// target of a symbolic link, or absent.
type snapshot struct {
	path   string
	absent bool
	mode   os.FileMode
	data   []byte
	link   string
}

func snap(root, path string) (snapshot, error) {
	full := filepath.Join(root, path)
	info, err := os.Lstat(full)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return snapshot{path: path, absent: true}, nil
	case err != nil:
		return snapshot{}, err
	case info.Mode()&os.ModeSymlink != 0:
		link, err := os.Readlink(full)
		return snapshot{path: path, mode: info.Mode(), link: link}, err
	}
	data, err := os.ReadFile(full)
	return snapshot{path: path, mode: info.Mode().Perm(), data: data}, err
}

// restore puts s's path under root back as s has it, reporting whether it
// was not already.
func (s snapshot) restore(root string) (put bool, err error) {
	if now, err := snap(root, s.path); err == nil && now.same(s) {
		return false, nil
	}
	full := filepath.Join(root, s.path)
	if err := os.RemoveAll(full); err != nil {
		return false, errors.New(s.path + ": " + err.Error())
	}
	if s.absent {
		removeEmptyParents(root, full)
		return true, nil
	}
	err = os.MkdirAll(filepath.Dir(full), 0o755)
	switch {
	case err != nil:
	case s.link != "":
		err = os.Symlink(s.link, full)
	default:
		if err = os.WriteFile(full, s.data, s.mode); err == nil {
			err = os.Chmod(full, s.mode)
		}
	}
	if err != nil {
		return false, errors.New(s.path + ": " + err.Error())
	}
	return true, nil
}

func (s snapshot) same(t snapshot) bool {
	return s.absent == t.absent && s.mode == t.mode && s.link == t.link && bytes.Equal(s.data, t.data)
}

// head returns the commit HEAD names, or "" for none.
func (c *ChangeSet) head() string {
	head, _ := run.Output("git", "-C", c.Root, "rev-parse", "-q", "--verify", "HEAD")
	return head
}

// CommittedError is a writer that moved the checkout's HEAD, from was to now,
// committing outside the change set.
type CommittedError struct {
	Root string
	// Commits are those now has and was lacks, as git log --oneline shows
	// them, and Pushed is whether the upstream has now.
	Commits []string
	Pushed  bool
	was     string
	now     string
}

func (e *CommittedError) Error() string {
	if len(e.Commits) == 0 {
		return e.Root + " moved from commit " + cmp.Or(e.was, "none") + " to " + cmp.Or(e.now, "none") + " while the change was written"
	}
	msg := "a commit was made in " + e.Root + " while the change was written, past the review and the scan for secrets:\n" +
		component.Indent(strings.Join(e.Commits, "\n"))
	if e.Pushed {
		msg += "\nIt is pushed already."
	}
	return msg
}

// committed returns the error of a writer that moved HEAD from was to now.
func (c *ChangeSet) committed(was, now string) *CommittedError {
	e := &CommittedError{Root: c.Root, was: was, now: now}
	if now == "" {
		return e
	}
	span := now
	if was != "" {
		span = was + ".." + now
	}
	if out, status := run.Output("git", "-C", c.Root, "log", "--no-show-signature", "--format=%h %s", span); status == 0 && out != "" {
		e.Commits = strings.Split(out, "\n")
	}
	if _, status := run.Output("git", "-C", c.Root, "rev-parse", "-q", "--verify", "@{upstream}"); status == 0 {
		_, status := run.Output("git", "-C", c.Root, "merge-base", "--is-ancestor", now, "@{upstream}")
		e.Pushed = status == 0
	}
	return e
}

// Paths returns what the change set commits, relative to the root.
func (c *ChangeSet) Paths() []string { return append([]string(nil), c.paths...) }

// OnDiscard registers what undoes a writer's effect outside the root, such
// as on chezmoi's state, for Discard to run.
func (c *ChangeSet) OnDiscard(undo func() error) {
	c.undos = append(c.undos, undo)
}

// acceptedLines are lines of the file at path, by number, as they were
// accepted, with what the review lists for them.
type acceptedLines struct {
	path  string
	text  map[int]string
	shown []string
}

// Accept records that the operator chose to include the lines numbered of the
// file at path, relative to the root, which look like secrets. The commit then
// adds the fingerprint of a finding on those lines alone to secrets.IgnoreFile, and its
// review lists them, as shown has them, and defaults to no.
func (c *ChangeSet) Accept(path string, numbers []int, shown []string) {
	a := acceptedLines{path: path, text: map[int]string{}, shown: shown}
	lines := c.fileLines(path)
	for _, n := range numbers {
		if n <= len(lines) {
			a.text[n] = lines[n-1]
		}
	}
	c.accepted = append(c.accepted, a)
}

func (c *ChangeSet) fileLines(path string) []string {
	data, _ := os.ReadFile(filepath.Join(c.Root, path))
	return strings.Split(string(data), "\n")
}

// acceptedFingerprints returns the fingerprints of the findings that only
// accepted lines, unchanged since, are in.
func (c *ChangeSet) acceptedFingerprints(f *Findings) []string {
	var out []string
	for _, l := range f.found {
		for _, a := range c.accepted {
			if a.path != l.File {
				continue
			}
			lines := c.fileLines(a.path)
			all := l.First > 0 && l.Last >= l.First
			for n := l.First; n <= l.Last && all; n++ {
				text, ok := a.text[n]
				all = ok && n <= len(lines) && lines[n-1] == text
			}
			if fp := l.Fingerprint(); all && !slices.Contains(out, fp) {
				out = append(out, fp)
			}
		}
	}
	return out
}

// includeAnyway adds fingerprints to the root's secrets.IgnoreFile, which
// joins the change set.
func (c *ChangeSet) includeAnyway(fingerprints []string) error {
	return c.Edit(func(root string) ([]string, error) {
		return []string{secrets.IgnoreFile}, appendLines(filepath.Join(root, secrets.IgnoreFile), fingerprints)
	})
}

// Discard reverts what the change set's writers changed to HEAD, in the
// index and the working tree, leaving the repo as it was before them, then
// runs the undos they registered, the last first.
func (c *ChangeSet) Discard() error {
	var failed []string
	for _, p := range c.edited {
		if err := c.revert(p); err != nil {
			failed = append(failed, err.Error())
		}
	}
	return revertFailure(append(failed, c.undoOutside()...))
}

// undoOutside runs the undos the writers registered, the last first, and
// returns why any failed.
func (c *ChangeSet) undoOutside() []string {
	var failed []string
	undos := c.undos
	c.undos = nil
	for _, undo := range slices.Backward(undos) {
		if err := undo(); err != nil {
			failed = append(failed, err.Error())
		}
	}
	return failed
}

// Revert reverts those of paths, relative to the root, that the change
// set's writers changed to HEAD, in the index and the working tree, and
// takes them out of the change set, returning them. It leaves any other
// path as it is, and one it fails to revert in the change set.
func (c *ChangeSet) Revert(paths ...string) (reverted []string, err error) {
	var failed []string
	for _, p := range paths {
		if !slices.Contains(c.edited, p) {
			continue
		}
		if err := c.revert(p); err != nil {
			failed = append(failed, err.Error())
			continue
		}
		is := func(q string) bool { return q == p }
		c.edited = slices.DeleteFunc(c.edited, is)
		c.paths = slices.DeleteFunc(c.paths, is)
		reverted = append(reverted, p)
	}
	return reverted, revertFailure(failed)
}

// revert restores path from HEAD, or removes it when HEAD does not have it.
func (c *ChangeSet) revert(path string) error {
	if _, status := run.Capture(nil, "git", "-C", c.Root, "cat-file", "-e", "HEAD:"+path); status == 0 {
		if out, status := run.Capture(nil, "git", "--literal-pathspecs", "-C", c.Root, "restore", "--source=HEAD", "--staged", "--worktree", "--", path); status != 0 {
			return errors.New(path + ": " + out)
		}
		return nil
	}
	_, _ = run.Capture(nil, "git", "--literal-pathspecs", "-C", c.Root, "rm", "-q", "--cached", "--ignore-unmatch", "--", path)
	if err := os.Remove(filepath.Join(c.Root, path)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New(path + ": " + err.Error())
	}
	removeEmptyParents(c.Root, filepath.Join(c.Root, path))
	return nil
}

// removeEmptyParents removes the folders above path, a file removed under
// root, that it leaves empty, since chezmoi makes an empty source folder on
// this Mac. os.Remove fails on a folder that is not empty.
func removeEmptyParents(root, path string) {
	for dir := filepath.Dir(path); dir != root && strings.HasPrefix(dir, root+string(filepath.Separator)) && os.Remove(dir) == nil; {
		dir = filepath.Dir(dir)
	}
}

func revertFailure(failed []string) error {
	if len(failed) == 0 {
		return nil
	}
	return errors.New("reverting failed: " + strings.Join(failed, "; "))
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range append(append([]string(nil), a...), b...) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// Author is who a commit is authored and committed by.
type Author struct{ Name, Email string }

// Review is what the review before the commit shows about where the commit
// goes: Target names the repo, and Visibility is GitHub's, PUBLIC or
// PRIVATE, or "" off GitHub. The review defaults to yes, but for a PUBLIC
// repo, or, with KnownOnly, for one whose visibility is "". Notes are lines to
// look out for that the diff does not say.
type Review struct {
	Target, Visibility string
	KnownOnly          bool
	Notes              []string
}

// Commit is how a change set commits.
type Commit struct {
	Message string
	// Author nil takes the state repo's chezmoi data's name and email,
	// asking for either it lacks.
	Author *Author
	// Amend replaces HEAD's commit, so a repo not yet pushed keeps one.
	Amend bool
	// NoSign commits unsigned whatever git's config says.
	NoSign bool
	// Validate re-parses the change set's paths, relative to the root,
	// failing on the first that does not parse.
	Validate func(root string, paths []string) error
	// Review nil commits with no review.
	Review *Review
	// Shown is the tree the operator has already seen the diff of, whose
	// commit then takes no review. What is staged differing from it, as when
	// an accepted secret's fingerprint joins it, is reviewed.
	Shown string
	// NoTrailer leaves off the Macelium-Mac trailer, for a commit of changes
	// macelium did not write, which undoing would destroy.
	NoTrailer bool
	// Target names where the commit goes, with no review to.
	Target string
	// Resume says how to go on once a remedy is made, such as "run macelium
	// setup again".
	Resume string
}

// Commit validates, stages, scans, reviews and commits the change set. A
// re-parse that fails discards what its writers changed, and leaves paths
// it only included as they are. Any other stop
// before the commit unstages the change set, leaving its changes in the
// working tree.
func (c *ChangeSet) Commit(opts Commit) error {
	if opts.Resume != "" {
		c.resume = opts.Resume
	}
	if opts.Review != nil {
		c.target = opts.Review.Target
	} else if opts.Target != "" {
		c.target = opts.Target
	}
	if opts.Validate != nil && len(c.paths) > 0 {
		if err := opts.Validate(c.Root, c.paths); err != nil {
			if len(c.edited) == 0 {
				return err
			}
			if derr := c.Discard(); derr != nil {
				return fmt.Errorf("%v, and %v", err, derr)
			}
			return fmt.Errorf("%v; the change was discarded", err)
		}
	}
	committed := false
	defer func() {
		if !committed {
			c.unstage()
		}
	}()
	if err := c.nothingElseStaged(); err != nil {
		return err
	}
	// What gate 1 scanned.
	var scanned string
	included := map[string]bool{}
	for {
		if paths, err := c.stageable(); err != nil {
			return err
		} else if len(paths) > 0 && c.ui.Interactive("git", append([]string{"--literal-pathspecs", "-C", c.Root, "add", "--"}, paths...)...) != 0 {
			return fmt.Errorf("git add in %s failed", c.Root)
		}
		c.ui.UI().Step("Scanning the staged changes in " + c.Root + " for secrets (betterleaks)")
		tree, err := c.stagedTree()
		if err != nil {
			return err
		}
		scanned = tree
		f, err := c.gate1(tree, opts.Amend)
		if err != nil {
			return err
		}
		if f == nil {
			c.ui.UI().StepDone("No secrets detected in the staged changes.")
			break
		}
		// One still found once its fingerprint is added is like any other.
		if fps := slices.DeleteFunc(c.acceptedFingerprints(f), func(fp string) bool { return included[fp] }); len(fps) > 0 {
			for _, fp := range fps {
				included[fp] = true
			}
			if err := c.includeAnyway(fps); err != nil {
				return err
			}
			continue
		}
		// A false positive's fingerprint joins this change set and shows in
		// the review, so only a reviewed commit offers it.
		again, err := c.remedy(f, opts.Review != nil)
		if err != nil {
			return err
		}
		if !again {
			return ErrFound
		}
	}
	if opts.Review != nil && scanned != opts.Shown {
		yes, ok, err := c.review(opts)
		switch {
		case err != nil:
			return err
		case !ok:
			return ErrNoAnswer
		case !yes:
			return ErrDeclined
		}
	}
	name, email := "", ""
	if opts.Author != nil {
		name, email = opts.Author.Name, opts.Author.Email
	} else {
		var ok bool
		if name, email, ok = c.author(); !ok {
			return fmt.Errorf("%s: %w", noAuthor, ErrNoAnswer)
		}
	}
	if staged, err := c.stagedTree(); err != nil {
		return err
	} else if staged != scanned {
		return fmt.Errorf("what is staged in %s changed after it was scanned", c.Root)
	}
	c.ui.UI().Step("Committing " + c.Root)
	args := []string{"-C", c.Root, "-c", "user.name=" + name, "-c", "user.email=" + email}
	if opts.NoSign {
		args = append(args, "-c", "commit.gpgsign=false")
	}
	if hooks, ok := c.ownHooks(); ok {
		args = append(args, "-c", "core.hooksPath="+hooks)
	}
	args = append(args, "commit", "-q")
	if opts.Amend {
		args = append(args, "--amend", "--reset-author")
	}
	message := opts.Message
	if !opts.NoTrailer {
		message += "\n\n" + macTrailer + ": " + computerName()
	}
	args = append(args, "-m", message)
	if c.ui.Interactive("git", args...) != 0 {
		return fmt.Errorf("git commit in %s failed", c.Root)
	}
	committed = true
	return nil
}

// stageable returns the change set's paths that git add can stage: those
// in the working tree or the index. A path in neither has its deletion
// staged already, and git add fails on it.
func (c *ChangeSet) stageable() ([]string, error) {
	if len(c.paths) == 0 {
		return nil, nil
	}
	out, status := run.Output("git", append([]string{"--literal-pathspecs", "-C", c.Root, "ls-files", "-z", "--"}, c.paths...)...)
	if status != 0 {
		return nil, fmt.Errorf("git ls-files in %s failed", c.Root)
	}
	return addable(c.Root, out, c.paths), nil
}

// addable returns the paths under root that are in the working tree or in
// indexed, git ls-files -z's output for them against an index: those git
// add can stage in that index.
func addable(root, indexed string, paths []string) []string {
	in := map[string]bool{}
	for _, p := range strings.Split(indexed, "\x00") {
		in[p] = true
	}
	var stage []string
	for _, p := range paths {
		if _, err := os.Lstat(filepath.Join(root, p)); err == nil || in[p] {
			stage = append(stage, p)
		}
	}
	return stage
}

// nothingElseStaged fails when the index holds changes to paths outside
// the change set, which its commit would otherwise take.
func (c *ChangeSet) nothingElseStaged() error {
	out, status := run.Output("git", "-C", c.Root, "diff", "--cached", "--name-only", "-z")
	if status != 0 {
		return fmt.Errorf("git diff --cached in %s failed", c.Root)
	}
	ours := map[string]bool{}
	for _, p := range c.paths {
		ours[p] = true
	}
	var other []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" && !ours[p] {
			other = append(other, p)
		}
	}
	if len(other) > 0 {
		return fmt.Errorf("%s has staged changes outside this change: %s", c.Root, strings.Join(other, ", "))
	}
	return nil
}

// ownHooks returns the hooks directory the repo's own config sets, or, when
// it sets none, the repo's .git/hooks, so that the commit runs the repo's
// own hooks and none set globally for every repo.
func (c *ChangeSet) ownHooks() (string, bool) {
	if _, status := run.Output("git", "-C", c.Root, "config", "--local", "--get", "core.hooksPath"); status == 0 {
		return "", false
	}
	dir, status := run.Output("git", "-C", c.Root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if status != 0 {
		return "", false
	}
	return filepath.Join(dir, "hooks"), true
}

// unstage takes the change set's paths out of the index, back to HEAD's,
// leaving the working tree as it is.
func (c *ChangeSet) unstage() {
	if len(c.paths) == 0 {
		return
	}
	if _, status := run.Capture(nil, "git", "-C", c.Root, "rev-parse", "-q", "--verify", "HEAD"); status == 0 {
		_, _ = run.Capture(nil, "git", append([]string{"--literal-pathspecs", "-C", c.Root, "reset", "-q", "--"}, c.paths...)...)
		return
	}
	_, _ = run.Capture(nil, "git", append([]string{"--literal-pathspecs", "-C", c.Root, "rm", "-r", "-q", "--cached", "--ignore-unmatch", "--"}, c.paths...)...)
}

// gate1 scans what the commit would hold, tree being the index's.
func (c *ChangeSet) gate1(tree string, amend bool) (*Findings, error) {
	if !amend {
		return ScanStaged(c.Root)
	}
	parent, _ := run.Output("git", "-C", c.Root, "rev-parse", "-q", "--verify", "HEAD^")
	return ScanAmended(c.Root, tree, parent)
}

// stagedTree returns the ID of the tree the index holds.
func (c *ChangeSet) stagedTree() (string, error) {
	tree, status := run.Output("git", "-C", c.Root, "write-tree")
	if status != 0 {
		return "", fmt.Errorf("git write-tree in %s failed", c.Root)
	}
	return tree, nil
}

// review lists the files the staged diff changes, shows each one's part,
// where it goes and how, and asks whether to commit and publish it,
// defaulting as Review says, or to no when it includes lines that look like
// secrets. A long part is cut short, and shown whole on
// request, only for a repo known not to be public.
func (c *ChangeSet) review(opts Commit) (yes, ok bool, err error) {
	args := []string{"-C", c.Root, "diff", "--cached", "--no-color", "--no-ext-diff", "--no-renames", "--submodule=short", "--src-prefix=a/", "--dst-prefix=b/"}
	if opts.Amend {
		base, err := c.amendBase()
		if err != nil {
			return false, false, err
		}
		args = append(args, base)
	}
	diff, status := run.Capture(nil, "git", args...)
	if status != 0 {
		return false, false, fmt.Errorf("git diff --cached in %s failed:\n%s", c.Root, diff)
	}
	r := opts.Review
	p, files := c.ui.UI(), gitdiff.Parse(diff)
	listFiles(p, "Ready to push to "+r.Target, files)
	show := func(limit int) bool { return showFiles(p, files, limit) }
	var accepted []string
	for _, a := range c.accepted {
		accepted = append(accepted, a.shown...)
	}
	public := r.Visibility == "PUBLIC"
	limit := 0
	if r.Visibility != "" && !public {
		limit = ui.DiffLimit
	}
	// Below the diff, so that they stay beside the question.
	closing := func() {
		switch {
		case public:
			p.Note("Public repo, branch " + c.Branch + ". Anyone can read it, and everything this pushes.")
		case r.Visibility != "":
			p.Note(r.Visibility[:1] + strings.ToLower(r.Visibility[1:]) + " repo, branch " + c.Branch + ".")
		case r.KnownOnly:
			p.Note("Branch " + c.Branch + ". Visibility unknown, so this defaults to no: " + r.Target + " is not on github.com, or gh could not say.")
		default:
			p.Note("Branch " + c.Branch + ".")
		}
		for _, note := range r.Notes {
			p.Warn(note)
		}
		if len(accepted) == 0 {
			p.Done("betterleaks found no secrets in these changes.")
		}
		if found := allowlistChanges(files); len(found) > 0 {
			p.Warn("This change edits the secret scan's allowlist: " + strings.Join(found, ", ") + ".")
		}
		if len(accepted) > 0 {
			p.Warn("You chose to include " + SecretsPhrase(len(accepted)) + ":")
			fmt.Fprintln(c.ui.Out(), component.Indent(component.Indent(strings.Join(accepted, "\n"))))
		}
	}
	var whole func()
	if show(limit) {
		whole = func() {
			show(0)
			closing()
		}
	}
	closing()
	def := len(accepted) == 0 && !public && (r.Visibility != "" || !r.KnownOnly)
	yes, ok = c.ui.Ask("Commit this and push it to "+r.Target+"?", def, whole)
	return yes, ok, nil
}

// listFiles draws a rule titled heading, with the count of files, then a
// row for each file.
func listFiles(p ui.Printer, heading string, files []gitdiff.File) {
	count := strconv.Itoa(len(files)) + " files"
	if len(files) == 1 {
		count = "1 file"
	}
	p.Rule(heading + " (" + count + ")")
	rows := make([][]string, len(files))
	for i, f := range files {
		rows[i] = []string{strconv.Itoa(i+1) + ".", f.Name(), fileChange(f), p.Paint(fmt.Sprintf("+%d −%d", f.Added, f.Removed), ui.Repo)}
	}
	p.Rows(rows)
}

// showFiles shows each file's part of a diff, at most limit lines of each
// when limit is not 0, and reports whether it cut any short.
func showFiles(p ui.Printer, files []gitdiff.File, limit int) (cut bool) {
	for i, f := range files {
		p.Rule(fmt.Sprintf("%d of %d · %s · %s", i+1, len(files), f.Name(), fileChange(f)))
		cut = p.CommitDiff(f, limit) || cut
	}
	return cut
}

// SecretsPhrase counts n lines that look like secrets.
func SecretsPhrase(n int) string {
	if n == 1 {
		return "1 line that looks like a secret"
	}
	return strconv.Itoa(n) + " lines that look like secrets"
}

// fileChange says what a commit does to a file.
func fileChange(f gitdiff.File) string {
	switch {
	case f.New:
		return "new"
	case f.Deleted:
		return "removed"
	}
	return "changed"
}

// amendBase returns what an amended commit's diff is against: HEAD's
// parent, or the empty tree for a root commit.
func (c *ChangeSet) amendBase() (string, error) {
	if _, status := run.Capture(nil, "git", "-C", c.Root, "rev-parse", "-q", "--verify", "HEAD^"); status == 0 {
		return "HEAD^", nil
	}
	tree, status := run.Output("git", "-C", c.Root, "hash-object", "-t", "tree", "/dev/null")
	if status != 0 {
		return "", fmt.Errorf("git hash-object in %s failed", c.Root)
	}
	return tree, nil
}

// The markers that keep betterleaks from reporting a finding on their line.
var allowSignatures = []string{"betterleaks:allow", "gitleaks:allow"}

// allowlistChanges returns what in a diff changes the secret scan's
// allowlist: secrets.IgnoreFile, when it touches it, and "a <signature>
// comment" for each allow signature a line it adds or removes holds.
func allowlistChanges(files []gitdiff.File) []string {
	var found []string
	comments := map[string]bool{}
	for _, f := range files {
		if filepath.Base(f.Path) == secrets.IgnoreFile {
			found = append(found, f.Name())
		}
		for _, line := range f.Lines {
			if strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-") {
				for _, sig := range allowSignatures {
					comments[sig] = comments[sig] || strings.Contains(line, sig)
				}
			}
		}
	}
	for _, sig := range allowSignatures {
		if comments[sig] {
			found = append(found, "a "+sig+" comment")
		}
	}
	return found
}

// remedy shows a finding. With offer, it asks whether to stop or to include
// the lines anyway, which adds each finding's fingerprint to the root's
// secrets.IgnoreFile, joining it to the change set, and reports again. Without,
// it says how to go on.
func (c *ChangeSet) remedy(f *Findings, offer bool) (again bool, err error) {
	out := c.ui.Out()
	fmt.Fprintf(out, "%s\n\n", f.Report)
	fmt.Fprintln(c.ui.Err(), "betterleaks found what look like secrets, shown above redacted. Nothing is committed or pushed while a finding stands.")
	ignore := filepath.Join(c.Root, secrets.IgnoreFile)
	if !offer {
		fmt.Fprintln(out, "To go on, either:")
		fmt.Fprintf(out, wording.Fill("  1) Take the secret out, such as into ~/.zshrc.local or ~/.gitconfig.local, which stay on this {machine}, then %s.\n"), c.resume)
		fmt.Fprintf(out, "  2) If it is no secret, add these lines to %s, commit it, then %s:\n", ignore, c.resume)
		for _, fp := range f.Fingerprints {
			fmt.Fprintf(out, "       %s\n", fp)
		}
		return false, nil
	}
	choice, ok := c.ui.Choose("Include these lines?", []string{
		"Stop here",
		"Include them anyway, and add their fingerprints to " + secrets.IgnoreFile,
	})
	if !ok {
		return false, ErrNoAnswer
	}
	if choice != 1 {
		return false, nil
	}
	err = c.includeAnyway(f.Fingerprints)
	return err == nil, err
}

// appendLines appends lines to a file, after a newline when it lacks a
// final one.
func appendLines(path string, lines []string) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(old)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += strings.Join(lines, "\n") + "\n"
	return os.WriteFile(path, []byte(text), 0o644)
}

// ChezmoiData returns the chezmoi data the state repo at root gives every
// machine, as JSON.
func ChezmoiData(root string) string {
	// A config file that does not exist keeps this Mac's chezmoi config
	// out. It is in the git directory, which a worktree's .git file only
	// names.
	gitDir, status := run.Output("git", "-C", root, "rev-parse", "--absolute-git-dir")
	if status != 0 {
		gitDir = filepath.Join(root, ".git")
	}
	data, _ := chezmoi.Data("--source", root, "--config", gitDir+"/no-chezmoi-config.toml", "--format", "json")
	return data
}

const noAuthor = "The state repo's chezmoi data names no author for its commit"

// SharedAuthor returns the git name and email the state repo at root gives
// every machine in its chezmoi data, either empty where it gives none.
func SharedAuthor(root string) (name, email string) {
	data := ChezmoiData(root)
	// A state repo created before 0.41.0 has them as name and email.
	return cmp.Or(ChezmoiString(data, "git_name"), ChezmoiString(data, "name")),
		cmp.Or(ChezmoiString(data, "git_email"), ChezmoiString(data, "email"))
}

// author returns the name and email the state repo's chezmoi data gives
// every machine, asking for either it lacks, offering git's global config.
func (c *ChangeSet) author() (name, email string, ok bool) {
	name, email = SharedAuthor(c.Root)
	if name == "" || email == "" {
		// To the terminal, as the questions go, since the UI may hold back Out.
		term.WriteTTY("\n" + noAuthor + ".\n")
	}
	for name == "" {
		def, _ := run.Output("git", "config", "--global", "--includes", "user.name")
		if name, ok = c.ui.Value("Git name", def); !ok {
			return
		}
	}
	for email == "" {
		def, _ := run.Output("git", "config", "--global", "--includes", "user.email")
		if email, ok = c.ui.Value("Git email", def); !ok {
			return
		}
	}
	return name, email, true
}

// Publish scans the commits the remote lacks and, when they hold no
// secret, runs before, unless it is nil, such as to create the remote, then
// pushes the branch to the remote, setting its upstream. An error from
// before stops it with nothing pushed, and git's is a *PushError. When it
// fails, it runs the undos the writers registered, keeping the commit.
func (c *ChangeSet) Publish(before func() error) error {
	if err := c.publish(before); err != nil {
		if failed := c.undoOutside(); len(failed) > 0 {
			return fmt.Errorf("%w; %w", err, revertFailure(failed))
		}
		return err
	}
	c.undos = nil
	return nil
}

func (c *ChangeSet) publish(before func() error) error {
	c.ui.UI().Step("Scanning the commits " + c.target + " lacks for secrets (betterleaks)")
	f, err := ScanUnpushed(c.Root, c.Remote)
	if err != nil {
		return err
	}
	if f != nil {
		_, _ = c.remedy(f, false)
		return ErrFound
	}
	c.ui.UI().StepDone("No secrets detected in the commits to push.")
	if before != nil {
		if err := before(); err != nil {
			return err
		}
	}
	c.ui.UI().Step("Pushing " + c.Root + " to " + c.target)
	if out, status := c.push(); status != 0 {
		return &PushError{c.target, run.HideCredentials(out)}
	}
	return nil
}

// push pushes the branch to the remote, setting its upstream, within
// pushTimeout when it is set, and returns what git printed and its status.
func (c *ChangeSet) push() (string, int) {
	args := []string{"-C", c.Root, "push", "-u", c.Remote, "HEAD"}
	if c.pushTimeout == 0 {
		return run.Capture(nil, "git", args...)
	}
	var out bytes.Buffer
	status, timedOut := run.Bounded(c.pushTimeout, func(cmd *exec.Cmd) {
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		cmd.Stdout, cmd.Stderr = &out, &out
	}, "git", args...)
	printed := strings.TrimRight(out.String(), "\n")
	if timedOut {
		return strings.TrimLeft(printed+"\n", "\n") + fmt.Sprintf("git push ran past its %s timeout", c.pushTimeout), 1
	}
	return printed, status
}
