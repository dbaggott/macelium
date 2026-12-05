// Package staterepo is the one path every write to the state repo takes: a
// change set. It runs, in order, the preconditions, the edits, their
// validation, staging, the review of the staged diff, the scan of what is
// staged, the commit, the scan of what the push sends, and the publish.
// Nothing is staged after the review, so an edit made while it waits stays
// out of the commit. No other code runs git add, git commit or git push in
// the state repo.
package staterepo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/repo"
	"github.com/dbaggott/macelium/internal/run"
)

// The publish modes: Push pushes the change set's branch to its remote,
// and PR builds the change set on a new branch in a temporary worktree,
// pushes that branch and opens a pull request for it.
const (
	Push = "push"
	PR   = "pr"
)

var (
	// ErrDeclined is a change set the operator declined at the review.
	ErrDeclined = errors.New("declined at the review")
	// ErrNoAnswer is a prompt that got no answer. The UI has said so.
	ErrNoAnswer = errors.New("no answer")
	// ErrFound is a secret a gate found, which stops the commit or the push
	// whatever the operator answers. The findings and their remedies have
	// been shown.
	ErrFound = errors.New("gitleaks found what look like secrets")
	// ErrMoveToOverlay is ErrFound when the operator chose to move the
	// secret to this Mac's local overlay, which the caller can offer to do.
	ErrMoveToOverlay = fmt.Errorf("%w, to move to this Mac's local overlay", ErrFound)
)

// UI is what a change set talks to the operator through.
type UI interface {
	component.Executor
	// Ask asks a yes-or-no question. ok is false when no answer came.
	Ask(question string, def bool) (yes, ok bool)
	// Value asks for a value, offering def.
	Value(question, def string) (string, bool)
	// Choose asks for one of options and returns its index.
	Choose(question string, options []string) (int, bool)
}

// ChangeSet is one write to the state repo. Root is its working root, the
// tree every writer edits under and every git command and scan runs in: the
// checkout, or in PR mode a temporary worktree of it, whose branch is
// Branch. PRRepo, when set, is the [HOST/]OWNER/REPO a PR mode change set
// opens its pull request in, and PRURL the pull request it opened.
type ChangeSet struct {
	Root, Branch, Remote, Mode string
	PRRepo, PRURL              string

	ui UI
	// paths are what the commit takes, relative to the root; edited are
	// those this change set's writers changed, which Discard reverts.
	paths, edited []string
	// resume says how to go on once a remedy is made, and target names
	// where the change set publishes to.
	resume, target string
	// In PR mode: the checkout the worktree is of, the branch the pull
	// request merges into, the directory holding the worktree, the commit
	// message, which titles the pull request, and whether the commit was
	// made and pushed.
	checkout, base, tempDir, message string
	committed, pushed                bool
}

// Open checks the preconditions for a change set at root that will touch
// the paths named, relative to root: root is on a branch; a branch with an
// upstream has been fetched and is not behind it, offering to pull; and
// none of the paths has uncommitted changes. A branch with no upstream yet,
// as init and setup's first push write, skips the upstream checks.
func Open(ui UI, root string, touches []string) (*ChangeSet, error) {
	branch, status := run.Output("git", "-C", root, "symbolic-ref", "-q", "--short", "HEAD")
	if status != 0 {
		return nil, fmt.Errorf("%s is not on a branch", root)
	}
	c := &ChangeSet{Root: root, Branch: branch, Remote: "origin", Mode: Push, ui: ui, resume: "try again"}
	if _, status := run.Output("git", "-C", root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); status == 0 {
		remote, _ := run.Output("git", "-C", root, "config", "--get", "branch."+branch+".remote")
		if remote != "" {
			c.Remote = remote
		}
		if err := upToDate(ui, root); err != nil {
			return nil, err
		}
	}
	c.target = c.Remote
	if len(touches) > 0 {
		dirty, err := changed(root, touches...)
		if err != nil {
			return nil, err
		}
		if len(dirty) > 0 {
			return nil, fmt.Errorf("%s has uncommitted changes to what this change touches: %s", root, strings.Join(dirty, ", "))
		}
	}
	return c, nil
}

// OpenPR opens a PR mode change set on the checkout: Open's
// preconditions on the checkout, which must have an upstream, then a new
// branch, macelium/<short hostname>-<yyyymmdd-hhmmss>, from the upstream,
// in a temporary worktree that is the change set's root. The checkout's
// HEAD, index and working tree are left as they are. Close removes the
// worktree.
func OpenPR(ui UI, checkout string, touches []string) (*ChangeSet, error) {
	c, err := Open(ui, checkout, touches)
	if err != nil {
		return nil, err
	}
	upstream, status := run.Output("git", "-C", checkout, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}")
	if status != 0 {
		return nil, fmt.Errorf("%s's branch %s has no upstream, which publish pr opens its pull request against", checkout, c.Branch)
	}
	base, ok := strings.CutPrefix(upstream, c.Remote+"/")
	if !ok {
		return nil, fmt.Errorf("%s's upstream %s is not a branch of its remote %s", checkout, upstream, c.Remote)
	}
	host, _ := os.Hostname()
	host, _, _ = strings.Cut(host, ".")
	branch := "macelium/" + host + "-" + time.Now().Format("20060102-150405")
	dir, err := os.MkdirTemp("", "macelium-pr-")
	if err != nil {
		return nil, err
	}
	// The worktree's path as git and its commands see it, since the
	// temporary directory may be under a symlink.
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	root := filepath.Join(dir, "state")
	if out, status := run.Capture(nil, "git", "-C", checkout, "worktree", "add", "-q", "--no-track", "-b", branch, root, upstream); status != 0 {
		_ = os.RemoveAll(dir)
		return nil, errors.New(run.Failure("git worktree add", out, status))
	}
	c.Root, c.Branch, c.Mode = root, branch, PR
	c.checkout, c.base, c.tempDir = checkout, base, dir
	return c, nil
}

// Close removes a PR mode change set's worktree, and its branch unless it
// holds a commit not pushed, which stays in the checkout. It does nothing
// in push mode.
func (c *ChangeSet) Close() error {
	if c.Mode != PR || c.tempDir == "" {
		return nil
	}
	var failed []string
	if out, status := run.Capture(nil, "git", "-C", c.checkout, "worktree", "remove", "--force", c.Root); status != 0 {
		failed = append(failed, run.Failure("git worktree remove", out, status))
	}
	if !c.committed || c.pushed {
		if out, status := run.Capture(nil, "git", "-C", c.checkout, "branch", "-q", "-D", c.Branch); status != 0 {
			failed = append(failed, run.Failure("git branch -D", out, status))
		}
	}
	if err := os.RemoveAll(c.tempDir); err != nil {
		failed = append(failed, err.Error())
	}
	c.tempDir = ""
	if len(failed) > 0 {
		return errors.New("removing the worktree of " + c.Branch + " failed: " + strings.Join(failed, "; "))
	}
	return nil
}

// Pushed reports whether Publish pushed the change set's branch.
func (c *ChangeSet) Pushed() bool { return c.pushed }

// Where names where the change set's commit is: its root in push mode, and
// in PR mode its branch in the checkout, since the worktree is removed.
func (c *ChangeSet) Where() string {
	if c.Mode == PR {
		return "branch " + c.Branch + " of " + c.checkout
	}
	return c.Root
}

// upToDate fetches the checkout and, when it is behind its upstream, offers
// the pull apply offers, failing unless the checkout ends up level.
func upToDate(ui UI, root string) error {
	r := repo.New().(*repo.Component)
	env := &component.Env{Repo: root}
	r.Check(env, false)
	if check := r.Checks()[0]; check.Result == component.Error {
		return errors.New(check.Detail)
	}
	if !r.Behind() {
		return nil
	}
	if _, ok := r.Update(ui, env); !ok {
		return fmt.Errorf("pulling into %s failed", root)
	}
	if r.Behind() {
		return fmt.Errorf("%s is behind its upstream: pull first", root)
	}
	return nil
}

// changed returns which of the paths under root, all of them with none
// named, differ from HEAD or are untracked, sorted.
func changed(root string, paths ...string) ([]string, error) {
	args := []string{"-C", root, "status", "--porcelain", "-z", "--untracked-files=all", "--"}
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
		// A rename's entry is followed by the name it had.
		if e[0] == 'R' || e[0] == 'C' || e[1] == 'R' || e[1] == 'C' {
			i++
		}
	}
	sort.Strings(names)
	return names, nil
}

// Changed returns every path under root that differs from HEAD or is
// untracked, sorted.
func Changed(root string) ([]string, error) { return changed(root) }

// Include adds paths, relative to the root, that were changed before the
// change set opened, such as a capture's, to what it commits. Discard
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

// Run runs an external writer, such as chezmoi re-add or an app's adopt,
// which edits under the root it is given. What it changed is every path
// that was clean before it ran and is changed after.
func (c *ChangeSet) Run(write func(root string) error) error {
	before, err := changed(c.Root)
	if err != nil {
		return err
	}
	werr := write(c.Root)
	after, err := changed(c.Root)
	if err != nil {
		return err
	}
	dirty := map[string]bool{}
	for _, p := range before {
		dirty[p] = true
	}
	var paths []string
	for _, p := range after {
		if !dirty[p] {
			paths = append(paths, p)
		}
	}
	c.edited = union(c.edited, paths)
	c.paths = union(c.paths, paths)
	return werr
}

// Paths returns what the change set commits, relative to the root.
func (c *ChangeSet) Paths() []string { return append([]string(nil), c.paths...) }

// Discard reverts what the change set's writers changed to HEAD, in the
// index and the working tree, leaving the repo as it was before them.
func (c *ChangeSet) Discard() error {
	var failed []string
	for _, p := range c.edited {
		if _, status := run.Capture(nil, "git", "-C", c.Root, "cat-file", "-e", "HEAD:"+p); status == 0 {
			if out, status := run.Capture(nil, "git", "-C", c.Root, "restore", "--source=HEAD", "--staged", "--worktree", "--", p); status != 0 {
				failed = append(failed, p+": "+out)
			}
			continue
		}
		_, _ = run.Capture(nil, "git", "-C", c.Root, "rm", "-q", "--cached", "--ignore-unmatch", "--", p)
		if err := os.Remove(filepath.Join(c.Root, p)); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = append(failed, p+": "+err.Error())
		}
	}
	if len(failed) > 0 {
		return errors.New("reverting failed: " + strings.Join(failed, "; "))
	}
	return nil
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
// repo, or, with KnownOnly, for one whose visibility is "".
type Review struct {
	Target, Visibility string
	KnownOnly          bool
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
	// Review nil commits with no review, for a commit this change set does
	// not publish.
	Review *Review
	// Resume says how to go on once a remedy is made, such as "run macelium
	// setup again".
	Resume string
}

// Commit validates, stages, reviews, scans and commits the change set. A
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
	for {
		if len(c.paths) > 0 && c.ui.Interactive("git", append([]string{"-C", c.Root, "add", "--"}, c.paths...)...) != 0 {
			return fmt.Errorf("git add in %s failed", c.Root)
		}
		if opts.Review != nil {
			yes, ok, err := c.review(opts)
			if err != nil {
				return err
			}
			if !ok {
				return ErrNoAnswer
			}
			if !yes {
				return ErrDeclined
			}
		}
		if err := c.allowlistStaged(); err != nil {
			return err
		}
		c.ui.Heading("Scanning the staged changes in " + c.Root + " for secrets (gitleaks)")
		f, err := ScanStaged(c.Root)
		if err != nil {
			return c.showFailure(err)
		}
		if f == nil {
			fmt.Fprintln(c.ui.Out(), "No secrets detected in the staged changes.")
			break
		}
		// A false positive's fingerprint joins this change set and goes
		// through the review again, so only a reviewed commit offers it.
		again, err := c.remedy(f, opts.Review != nil)
		if err != nil {
			return err
		}
		if !again {
			return ErrFound
		}
	}
	name, email := "", ""
	if opts.Author != nil {
		name, email = opts.Author.Name, opts.Author.Email
	} else {
		var ok bool
		if name, email, ok = c.author(); !ok {
			return ErrNoAnswer
		}
	}
	c.ui.Heading("Committing " + c.Root)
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
	args = append(args, "-m", opts.Message)
	if c.ui.Interactive("git", args...) != 0 {
		return fmt.Errorf("git commit in %s failed", c.Root)
	}
	committed = true
	c.committed, c.message = true, opts.Message
	return nil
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
		_, _ = run.Capture(nil, "git", append([]string{"-C", c.Root, "reset", "-q", "--"}, c.paths...)...)
		return
	}
	_, _ = run.Capture(nil, "git", append([]string{"-C", c.Root, "rm", "-r", "-q", "--cached", "--ignore-unmatch", "--"}, c.paths...)...)
}

// review shows the staged diff, where it goes and how, and asks whether to
// commit and publish it, defaulting as Review says.
func (c *ChangeSet) review(opts Commit) (yes, ok bool, err error) {
	args := []string{"-C", c.Root, "diff", "--cached", "--no-color", "--no-ext-diff"}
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
	out := c.ui.Out()
	r := opts.Review
	c.ui.Heading("Review: what this commits to " + r.Target)
	if diff == "" {
		fmt.Fprintln(out, "(no changes)")
	} else {
		fmt.Fprintln(out, diff)
	}
	fmt.Fprintf(out, "\nPublishes to %s, branch %s, by %s.\n", r.Target, c.Branch, c.Mode)
	public := r.Visibility == "PUBLIC"
	switch {
	case public:
		fmt.Fprintf(out, "Visibility: PUBLIC. Anyone can read %s, and everything this pushes.\n", r.Target)
	case r.Visibility != "":
		fmt.Fprintf(out, "Visibility: %s.\n", r.Visibility)
	case r.KnownOnly:
		fmt.Fprintf(out, "Visibility: unknown, so this defaults to no: %s is not on github.com, or gh could not say.\n", r.Target)
	}
	if files := allowlistChanges(diff); len(files) > 0 {
		fmt.Fprintf(out, "This change edits the secret scan's allowlist: %s.\n", strings.Join(files, ", "))
	}
	def := !public && (r.Visibility != "" || !r.KnownOnly)
	yes, ok = c.ui.Ask("Commit this and push it to "+r.Target+"?", def)
	return yes, ok, nil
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

// The files gitleaks reads its allowlist from, at the scanned tree's root.
var allowlistFiles = []string{".gitleaksignore", ".gitleaks.toml"}

// allowlistChanges returns what in a diff changes the secret scan's
// allowlist: each allowlist file it touches, and "a gitleaks:allow comment"
// when a line it adds or removes holds one.
func allowlistChanges(diff string) []string {
	var found []string
	comment := false
	for _, line := range strings.Split(diff, "\n") {
		if name, ok := strings.CutPrefix(line, "diff --git a/"); ok {
			name, _, _ = strings.Cut(name, " b/")
			for _, f := range allowlistFiles {
				if filepath.Base(name) == f {
					found = append(found, name)
				}
			}
			continue
		}
		if strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---") {
			continue
		}
		if (strings.HasPrefix(line, "+") || strings.HasPrefix(line, "-")) && strings.Contains(line, "gitleaks:allow") {
			comment = true
		}
	}
	if comment {
		found = append(found, "a gitleaks:allow comment")
	}
	return found
}

// allowlistStaged fails when an allowlist file in the working tree differs
// from the index: gitleaks reads the working tree's, so gate 1 would scan
// with an allowlist the commit does not hold.
func (c *ChangeSet) allowlistStaged() error {
	out, status := run.Output("git", append([]string{"-C", c.Root, "status", "--porcelain", "--ignored", "--"}, allowlistFiles...)...)
	if status != 0 {
		return fmt.Errorf("git status in %s failed", c.Root)
	}
	var unstaged []string
	for _, line := range strings.Split(out, "\n") {
		if len(line) > 3 && line[1] != ' ' {
			unstaged = append(unstaged, line[3:])
		}
	}
	if len(unstaged) > 0 {
		return fmt.Errorf("%s has changes to the secret scan's allowlist that are not staged, which gitleaks would read: %s", c.Root, strings.Join(unstaged, ", "))
	}
	return nil
}

// allowlistCommitted fails when an allowlist file in the working tree
// differs from HEAD, for gate 2, which scans what is committed.
func (c *ChangeSet) allowlistCommitted() error {
	out, status := run.Output("git", append([]string{"-C", c.Root, "status", "--porcelain", "--ignored", "--"}, allowlistFiles...)...)
	if status != 0 {
		return fmt.Errorf("git status in %s failed", c.Root)
	}
	if out != "" {
		return fmt.Errorf("%s has changes to the secret scan's allowlist that are not committed, which gitleaks would read: %s", c.Root, strings.ReplaceAll(out, "\n", ", "))
	}
	return nil
}

// remedy shows a finding and the three remedies. With offer, it asks which
// to take, and on the fingerprint remedy adds each finding's fingerprint to
// the root's .gitleaksignore, joining it to the change set, and reports
// again; on the overlay remedy it returns ErrMoveToOverlay. Without, it says
// how to take each.
func (c *ChangeSet) remedy(f *Findings, offer bool) (again bool, err error) {
	out := c.ui.Out()
	fmt.Fprintf(out, "%s\n\n", f.Report)
	fmt.Fprintln(c.ui.Err(), "gitleaks found what look like secrets, shown above redacted. Nothing is committed or pushed while a finding stands.")
	resume := c.resume
	ignore := filepath.Join(c.Root, ".gitleaksignore")
	options := []string{
		"Remove the secret from its file, then " + resume + ".",
		"Move it to this Mac's local overlay, such as ~/.zshrc.local or ~/.gitconfig.local, which stay on this Mac, then " + resume + ".",
		"Mark it a false positive: add its fingerprint to " + ignore + ", which joins this commit, shows in the review, and is scanned again.",
	}
	if !offer {
		fmt.Fprintln(out, "To go on, either:")
		for i, o := range options[:2] {
			fmt.Fprintf(out, "  %d) %s\n", i+1, o)
		}
		fmt.Fprintf(out, "  3) Mark it a false positive: add these lines to %s, then %s:\n", ignore, resume)
		for _, fp := range f.Fingerprints {
			fmt.Fprintf(out, "       %s\n", fp)
		}
		return false, nil
	}
	// The menu cuts its labels to the terminal's width, so each remedy is
	// spelled out above it and named there in short.
	fmt.Fprintln(out, "To go on, either:")
	for _, o := range options {
		fmt.Fprintf(out, "  - %s\n", o)
	}
	choice, ok := c.ui.Choose("Which remedy?", []string{"Remove the secret", "Move it to this Mac's local overlay", "Mark it a false positive"})
	if !ok {
		return false, ErrNoAnswer
	}
	if choice == 1 {
		return false, ErrMoveToOverlay
	}
	if choice != 2 {
		return false, nil
	}
	if err := appendLines(ignore, f.Fingerprints); err != nil {
		return false, err
	}
	c.Include(".gitleaksignore")
	return true, nil
}

// showFailure prints what a failed scan printed, and returns its error.
func (c *ChangeSet) showFailure(err error) error {
	var failure *ScanFailure
	if errors.As(err, &failure) && failure.Output != "" {
		fmt.Fprintln(c.ui.Err(), failure.Output)
	}
	return err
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

// author returns the name and email the state repo's chezmoi data gives
// every machine, asking for either it lacks, offering git's global config.
func (c *ChangeSet) author() (name, email string, ok bool) {
	// A config file that does not exist keeps this Mac's chezmoi config
	// out. It is in the git directory, which a worktree's .git file only
	// names.
	gitDir, status := run.Output("git", "-C", c.Root, "rev-parse", "--absolute-git-dir")
	if status != 0 {
		gitDir = filepath.Join(c.Root, ".git")
	}
	data, _ := run.Output("chezmoi", "data", "--source", c.Root, "--config", gitDir+"/no-chezmoi-config.toml", "--format", "json")
	name, email = chezmoiString(data, "name"), chezmoiString(data, "email")
	if name == "" || email == "" {
		fmt.Fprintln(c.ui.Out(), "The state repo's chezmoi data names no author for its commit.")
	}
	for name == "" {
		def, _ := run.Output("git", "config", "--global", "--includes", "user.name")
		if name, ok = c.ui.Value("Name", def); !ok {
			return
		}
	}
	for email == "" {
		def, _ := run.Output("git", "config", "--global", "--includes", "user.email")
		if email, ok = c.ui.Value("Email", def); !ok {
			return
		}
	}
	return name, email, true
}

// Publish scans the commits the remote lacks and, when they hold no
// secret, publishes them: with publish, by running it, and otherwise by
// pushing the branch to the remote, setting its upstream in push mode, and
// in PR mode then opening a pull request for it with gh pr create, setting
// PRURL.
func (c *ChangeSet) Publish(publish func() error) error {
	if err := c.allowlistCommitted(); err != nil {
		return err
	}
	c.ui.Heading("Scanning the commits " + c.target + " lacks for secrets (gitleaks)")
	f, err := ScanUnpushed(c.Root, c.Remote)
	if err != nil {
		return c.showFailure(err)
	}
	if f != nil {
		_, _ = c.remedy(f, false)
		return ErrFound
	}
	fmt.Fprintln(c.ui.Out(), "No secrets detected in the commits to push.")
	if publish != nil {
		return publish()
	}
	c.ui.Heading("Pushing " + c.Where() + " to " + c.target)
	// A PR mode branch is removed once pushed, so it takes no upstream.
	args := []string{"-C", c.Root, "push", "-u", c.Remote, "HEAD"}
	if c.Mode == PR {
		args = []string{"-C", c.Root, "push", c.Remote, "HEAD"}
	}
	if c.ui.Interactive("git", args...) != 0 {
		return errors.New("git push to " + c.target + " failed")
	}
	c.pushed = true
	if c.Mode != PR {
		return nil
	}
	return c.openPR()
}

// openPR opens the pull request of the branch pushed, into the base, titled
// and described by the commit's message, and sets PRURL to the URL gh
// prints.
func (c *ChangeSet) openPR() error {
	c.ui.Heading("Opening a pull request of " + c.Branch + " into " + c.base)
	title, body, _ := strings.Cut(c.message, "\n")
	args := []string{"pr", "create", "--head", c.Branch, "--base", c.base, "--title", title, "--body", strings.TrimSpace(body)}
	if c.PRRepo != "" {
		args = append(args, "--repo", c.PRRepo)
	}
	out, status := run.CaptureIn(c.Root, nil, "gh", args...)
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "https://") {
			c.PRURL = strings.TrimSpace(line)
		}
	}
	if status != 0 || c.PRURL == "" {
		return fmt.Errorf("pushed %s to %s, but no pull request was opened: %s", c.Branch, c.target, run.Failure("gh pr create", out, status))
	}
	fmt.Fprintln(c.ui.Out(), "Opened "+c.PRURL)
	return nil
}
