package staterepo

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/gitdiff"
)

// fakeUI answers the review with yes, unless no is set, running before first,
// and the remedy with choice. It records each review's
// default, and whether it cut a file short.
type fakeUI struct {
	componenttest.Executor
	no       bool
	before   func()
	choice   int
	defaults []bool
	cut      []bool
}

func (u *fakeUI) Ask(_ string, def bool, whole func()) (bool, bool) {
	u.defaults = append(u.defaults, def)
	u.cut = append(u.cut, whole != nil)
	if u.before != nil {
		u.before()
	}
	return !u.no, true
}
func (u *fakeUI) Value(_, def string) (string, bool)  { return def, true }
func (u *fakeUI) Choose(string, []string) (int, bool) { return u.choice, true }

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimRight(string(out), "\n")
}

func write(t *testing.T, path, content string) {
	t.Helper()
	componenttest.Write(t, path, content)
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A line that looks like a secret, and the fingerprints of what it is found as
// on the first line of home/dot_zshrc.
const (
	secretLine   = "export DB_PASSWORD=hunter2\n"
	fingerprints = "home/dot_zshrc:macelium-password-variable:1\nhome/dot_zshrc:generic-password:1\n"
)

// sandbox puts a git that records each git add and each scan, which alone
// passes -U0, first on PATH, with $STUB_LOG their log, and returns a
// checkout with one commit, pushed to the bare repo it clones, and the log.
func sandbox(t *testing.T) (root, log string) {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	write(t, filepath.Join(bin, "git"), "#!/bin/bash\nfor a; do [[ $a != add && $a != -U0 ]] || echo \"git $*\" >>\"$STUB_LOG\"; done\nexec "+realGit+" \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(dir, "calls.log")
	t.Setenv("STUB_LOG", log)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	bare, root := filepath.Join(dir, "state.git"), filepath.Join(dir, "state")
	git(t, dir, "init", "-q", "--bare", "-b", "main", bare)
	git(t, dir, "clone", "-q", bare, root)
	write(t, filepath.Join(root, "macelium.conf"), "contract 1\n")
	write(t, filepath.Join(root, "Brewfile"), "brew \"jq\"\n")
	git(t, root, "add", "macelium.conf", "Brewfile")
	git(t, root, "commit", "-q", "-m", "state")
	git(t, root, "push", "-q", "-u", "origin", "HEAD")
	write(t, log, "")
	return root, log
}

func author() *Author { return &Author{"Ann Lee", "ann@example.com"} }

// An edit made while the review waits is not in the commit, which is what
// gate 1 scanned before the review.
func TestAnEditDuringTheReviewStaysOutOfTheCommit(t *testing.T) {
	root, log := sandbox(t)
	brewfile := filepath.Join(root, "Brewfile")
	u := &fakeUI{before: func() {
		f, _ := os.OpenFile(os.Getenv("STUB_LOG"), os.O_APPEND|os.O_WRONLY, 0)
		_, _ = f.WriteString("review\n")
		_ = f.Close()
		write(t, brewfile, "brew \"jq\"\nbrew \"tree\"\nbrew \"late\"\n")
	}}
	c, err := Open(u, root, []string{"Brewfile"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Edit(func(root string) ([]string, error) {
		write(t, filepath.Join(root, "Brewfile"), "brew \"jq\"\nbrew \"tree\"\n")
		return []string{"Brewfile"}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state"}}); err != nil {
		t.Fatalf("%v\n%s", err, u.Output.String())
	}
	if got := git(t, root, "show", "HEAD:Brewfile"); got != "brew \"jq\"\nbrew \"tree\"" {
		t.Errorf("committed %q", got)
	}
	if got := git(t, root, "status", "--porcelain"); got != " M Brewfile" {
		t.Errorf("status %q", got)
	}
	calls := strings.Split(strings.TrimSpace(read(t, log)), "\n")
	scan := slices.IndexFunc(calls, func(c string) bool { return strings.HasPrefix(c, "git -C "+root+" diff --cached -U0 ") })
	review := slices.Index(calls, "review")
	if calls[0] != "git --literal-pathspecs -C "+root+" add -- Brewfile" || scan < 1 || review < scan {
		t.Errorf("calls %q", calls)
	}
}

// What is staged by hand while the review waits was not scanned, so it
// stops the commit.
func TestStagingDuringTheReviewStopsTheCommit(t *testing.T) {
	root, _ := sandbox(t)
	head := git(t, root, "rev-parse", "HEAD")
	c := edited(t, root, &fakeUI{before: func() {
		write(t, filepath.Join(root, "late"), "x\n")
		git(t, root, "add", "late")
	}})
	err := c.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state"}})
	if err == nil || !strings.Contains(err.Error(), "changed after it was scanned") {
		t.Errorf("err %v", err)
	}
	if got := git(t, root, "rev-parse", "HEAD"); got != head {
		t.Errorf("committed %s", got)
	}
}

// An amend's scan covers what HEAD's commit holds already, where the
// commit after it scans only what it adds.
func TestAnAmendIsScannedWhole(t *testing.T) {
	root, _ := sandbox(t)
	write(t, filepath.Join(root, "home/dot_zshrc"), secretLine)
	git(t, root, "add", "home/dot_zshrc")
	git(t, root, "commit", "-q", "-m", "secret")
	if err := edited(t, root, &fakeUI{}).Commit(Commit{Message: "m", Author: author(), Amend: true}); !errors.Is(err, ErrFound) {
		t.Errorf("amend: err %v", err)
	}
	git(t, root, "reset", "-q", "--hard")
	if err := edited(t, root, &fakeUI{}).Commit(Commit{Message: "m", Author: author()}); err != nil {
		t.Errorf("commit: %v", err)
	}
}

func TestTheAuthorIsTheGitIdentityInTheChezmoiData(t *testing.T) {
	for data, want := range map[string]string{
		`{"git_name": "Git", "git_email": "git@example.com", "name": "Old", "email": "old@example.com"}`: "Git <git@example.com>",
		`{"name": "Old", "email": "old@example.com"}`:                                                    "Old <old@example.com>",
	} {
		root, _ := sandbox(t)
		bin := t.TempDir()
		write(t, filepath.Join(bin, "chezmoi"), "#!/bin/bash\necho '"+data+"'\n")
		if err := os.Chmod(filepath.Join(bin, "chezmoi"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
		if err := edited(t, root, &fakeUI{}).Commit(Commit{Message: "m"}); err != nil {
			t.Fatal(err)
		}
		if got := git(t, root, "log", "-1", "--format=%an <%ae>"); got != want {
			t.Errorf("author %q, want %q", got, want)
		}
	}
}

// Gate 2 scans the commits no branch of the remote has, and passes over
// what one has already.
func TestGate2ScansWhatNoRemoteBranchHas(t *testing.T) {
	root, _ := sandbox(t)
	u := &fakeUI{}
	publish := func() error {
		c, err := Open(u, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		// before stops the push once the scan passes.
		return c.Publish(func() error { return errStop })
	}
	write(t, filepath.Join(root, "home/dot_zshrc"), secretLine)
	git(t, root, "add", "home/dot_zshrc")
	git(t, root, "commit", "-q", "-m", "secret")
	if err := publish(); !errors.Is(err, ErrFound) {
		t.Errorf("unpushed: err %v", err)
	}
	// A finding there is shown with how to go on, its secret masked.
	for _, want := range []string{
		"Finding:     export DB_PASSWORD=REDACTED\n",
		"If it is no secret, add these lines to " + root + "/.gitleaksignore, commit it, then ",
		"       home/dot_zshrc:macelium-password-variable:1\n",
	} {
		if !strings.Contains(u.Output.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, u.Output.String())
		}
	}
	if strings.Contains(u.Output.String(), "hunter2") {
		t.Errorf("output shows the secret:\n%s", u.Output.String())
	}
	git(t, root, "push", "-q")
	write(t, filepath.Join(root, "Brewfile"), "brew \"tree\"\n")
	git(t, root, "commit", "-q", "-am", "tree")
	if err := publish(); !errors.Is(err, errStop) {
		t.Errorf("pushed: err %v", err)
	}
}

var errStop = errors.New("stop")

func TestOpenRefusesUncommittedChangesToWhatItTouches(t *testing.T) {
	root, _ := sandbox(t)
	write(t, filepath.Join(root, "Brewfile"), "brew \"other\"\n")
	_, err := Open(&fakeUI{}, root, []string{"Brewfile", "macelium.conf"})
	if err == nil || !strings.HasSuffix(err.Error(), "uncommitted changes to what this change touches: Brewfile") {
		t.Errorf("err %v", err)
	}
	if _, err := Open(&fakeUI{}, root, []string{"macelium.conf"}); err != nil {
		t.Errorf("untouched path refused: %v", err)
	}
}

func TestOpenRefusesADetachedHead(t *testing.T) {
	root, _ := sandbox(t)
	git(t, root, "checkout", "-q", "--detach")
	if _, err := Open(&fakeUI{}, root, nil); err == nil || !strings.Contains(err.Error(), "not on a branch") {
		t.Errorf("err %v", err)
	}
}

func TestOpenRefusesACheckoutBehindItsUpstream(t *testing.T) {
	root, _ := sandbox(t)
	advance(t, root, "more", "x\n")
	if _, err := Open(&fakeUI{}, root, nil); err == nil || !strings.Contains(err.Error(), "behind its upstream") {
		t.Errorf("err %v", err)
	}
}

// advance pushes a commit of content to the file name from another clone.
func advance(t *testing.T, root, name, content string) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	git(t, filepath.Dir(root), "clone", "-q", filepath.Join(filepath.Dir(root), "state.git"), other)
	write(t, filepath.Join(other, name), content)
	git(t, other, "add", name)
	git(t, other, "commit", "-q", "-m", "from another machine")
	git(t, other, "push", "-q")
}

// A re-parse that fails discards the edits, a changed file and a new one,
// leaving git status as it was.
func TestAFailedReparseLeavesTheRepoAsItWas(t *testing.T) {
	root, log := sandbox(t)
	before := git(t, root, "status", "--porcelain", "--untracked-files=all")
	c, err := Open(&fakeUI{}, root, []string{"Brewfile", "macos.sh"})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Edit(func(root string) ([]string, error) {
		write(t, filepath.Join(root, "Brewfile"), "brew jq\n")
		write(t, filepath.Join(root, "macos.sh"), "x\n")
		return []string{"Brewfile", "macos.sh"}, nil
	})
	err = c.Commit(Commit{Message: "m", Author: author(), Validate: func(string, []string) error { return errors.New("Brewfile:1: bad") }})
	if err == nil || err.Error() != "Brewfile:1: bad; the change was discarded" {
		t.Errorf("err %v", err)
	}
	if after := git(t, root, "status", "--porcelain", "--untracked-files=all"); after != before {
		t.Errorf("status %q, was %q", after, before)
	}
	if read(t, log) != "" {
		t.Errorf("ran: %s", read(t, log))
	}
}

// Discard runs the undos after it reverts the paths, the last first, and
// reports one that fails; a second Discard, as after a failed re-parse,
// runs none, and neither does a Discard after the commit.
func TestDiscardRunsTheUndosOnceUnlessPushed(t *testing.T) {
	root, _ := sandbox(t)
	var ran []string
	open := func() *ChangeSet {
		ran = nil
		c := edited(t, root, &fakeUI{})
		c.OnDiscard(func() error {
			ran = append(ran, "first, status "+git(t, root, "status", "--porcelain"))
			return nil
		})
		c.OnDiscard(func() error {
			ran = append(ran, "second")
			return errors.New("no undo")
		})
		return c
	}
	want := []string{"second", "first, status "}

	c := open()
	if err := c.Discard(); err == nil || err.Error() != "reverting failed: no undo" {
		t.Errorf("err %v", err)
	}
	if err := c.Discard(); err != nil {
		t.Errorf("the second discard: %v", err)
	}
	if !slices.Equal(ran, want) {
		t.Errorf("discarded twice, ran %q", ran)
	}

	c = open()
	err := c.Commit(Commit{Message: "m", Author: author(), Validate: func(string, []string) error { return errors.New("bad") }})
	if err == nil || err.Error() != "bad, and reverting failed: no undo" {
		t.Errorf("err %v", err)
	}
	_ = c.Discard()
	if !slices.Equal(ran, want) {
		t.Errorf("after a failed re-parse, ran %q", ran)
	}

	c = open()
	if err := c.Commit(Commit{Message: "m", Author: author()}); err != nil {
		t.Fatal(err)
	}
	if err := c.Publish(nil); err != nil {
		t.Fatal(err)
	}
	_ = c.Discard()
	if len(ran) != 0 {
		t.Errorf("after the push, ran %q", ran)
	}
}

// Revert restores a path HEAD has, removes one it does not, staged or not,
// and takes them out of the change set, leaving its other paths.
func TestRevertTakesItsPathsOutOfTheChangeSet(t *testing.T) {
	root, _ := sandbox(t)
	c := edited(t, root, &fakeUI{})
	_, err := c.Run(func(root string) error {
		for _, p := range []string{"kept", "new", "staged"} {
			write(t, filepath.Join(root, p), "new\n")
		}
		git(t, root, "add", "staged")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Revert("Brewfile", "new", "staged"); err != nil || !slices.Equal(got, []string{"Brewfile", "new", "staged"}) {
		t.Fatalf("reverted %q, %v", got, err)
	}
	if got := read(t, filepath.Join(root, "Brewfile")); got != "brew \"jq\"\n" {
		t.Errorf("Brewfile %q", got)
	}
	if got := git(t, root, "status", "--porcelain"); got != "?? kept" {
		t.Errorf("status %q", got)
	}
	if got := c.Paths(); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("paths %q", got)
	}
	if err := c.Discard(); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "status", "--porcelain"); got != "" {
		t.Errorf("status after the discard %q", got)
	}
}

// globbed is sandbox with a pushed [B]rewfile, which as a glob matches
// Brewfile, and returns the checkout and that file's path.
func globbed(t *testing.T) (root, glob string) {
	t.Helper()
	root, _ = sandbox(t)
	glob = filepath.Join(root, "[B]rewfile")
	write(t, glob, "shared\n")
	git(t, root, "add", "--all")
	git(t, root, "commit", "-q", "-m", "glob")
	git(t, root, "push", "-q")
	return root, glob
}

// A path is no glob to the precondition, the commit or the unstaging: the
// operator's change to a file it would match stops nothing, stays out of
// the commit, and stays staged when the commit stops.
func TestAPathIsNotAGlob(t *testing.T) {
	root, glob := globbed(t)
	brewfile := filepath.Join(root, "Brewfile")
	write(t, brewfile, "the operator's\n")
	c, err := Open(&fakeUI{}, root, []string{"[B]rewfile"})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Edit(func(string) ([]string, error) {
		write(t, glob, "changed\n")
		return []string{"[B]rewfile"}, nil
	})
	git(t, root, "add", "Brewfile")
	if err := c.Commit(Commit{Message: "m", Author: author()}); err == nil {
		t.Fatal("committed with Brewfile staged")
	}
	if got := git(t, root, "diff", "--cached", "--name-only"); got != "Brewfile" {
		t.Errorf("staged %q", got)
	}
	git(t, root, "reset", "-q")
	if err := c.Commit(Commit{Message: "m", Author: author()}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "show", "--format=", "--name-only", "HEAD"); got != "[B]rewfile" {
		t.Errorf("committed %q", got)
	}
}

// Revert leaves a path changed before the writers ran, and one that the
// path it reverts matches as a glob.
func TestRevertLeavesWhatItWasNotAskedToOrDidNotWrite(t *testing.T) {
	root, glob := globbed(t)
	c := edited(t, root, &fakeUI{})
	conf := filepath.Join(root, "macelium.conf")
	write(t, conf, "the operator's\n")
	_, err := c.Run(func(string) error {
		write(t, glob, "changed\n")
		write(t, conf, "the operator's, changed again\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := c.Revert("[B]rewfile", "macelium.conf"); err != nil || !slices.Equal(got, []string{"[B]rewfile"}) {
		t.Fatalf("reverted %q, %v", got, err)
	}
	if got := git(t, root, "diff", "--name-only"); got != "Brewfile\nmacelium.conf" {
		t.Errorf("changed %q", got)
	}
	if got := c.Paths(); !slices.Equal(got, []string{"Brewfile"}) {
		t.Errorf("paths %q", got)
	}
}

// An external writer's change set is what was clean before it ran and is
// changed after.
func TestRunTakesWhatTheWriterChanged(t *testing.T) {
	root, _ := sandbox(t)
	write(t, filepath.Join(root, "notes"), "the operator's\n")
	c, err := Open(&fakeUI{}, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Run(func(root string) error {
		write(t, filepath.Join(root, "Brewfile"), "brew \"tree\"\n")
		write(t, filepath.Join(root, "apps/x/settings.json"), "{}\n")
		write(t, filepath.Join(root, "notes"), "changed again\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Paths(); !reflect.DeepEqual(got, []string{"Brewfile", "apps/x/settings.json"}) {
		t.Errorf("paths %q", got)
	}
}

// Run's undo puts back what its writer changed as it was before: a file an
// earlier writer had changed as that writer left it, still in the change set,
// one the operator had changed as they left it, out of it, and one that was
// clean as HEAD has it, out of it, with no folder it leaves empty.
func TestRunsUndoPutsBackWhatTheWriterChanged(t *testing.T) {
	root, _ := sandbox(t)
	notes := filepath.Join(root, "notes")
	write(t, notes, "the operator's\n")
	c, err := Open(&fakeUI{}, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(root, "home/.chezmoidata.toml")
	_ = c.Edit(func(string) ([]string, error) {
		write(t, data, "a = 1\n")
		return []string{"home/.chezmoidata.toml"}, nil
	})
	undo, err := c.Run(func(root string) error {
		write(t, data, "a = 1\nb = 2\n")
		write(t, notes, "changed again\n")
		write(t, filepath.Join(root, "Brewfile"), "brew \"tree\"\n")
		write(t, filepath.Join(root, "apps/x/settings.json"), "{}\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Paths(); !slices.Equal(got, []string{"Brewfile", "apps/x/settings.json", "home/.chezmoidata.toml"}) {
		t.Fatalf("paths before the undo %q", got)
	}
	want := []string{"Brewfile", "apps/x/settings.json", "home/.chezmoidata.toml", "notes"}
	if undone, err := undo(); err != nil || !slices.Equal(undone, want) {
		t.Fatalf("undid %q, %v", undone, err)
	}
	if got := read(t, data); got != "a = 1\n" {
		t.Errorf(".chezmoidata.toml %q", got)
	}
	if got := read(t, notes); got != "the operator's\n" {
		t.Errorf("notes %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "apps")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("apps/ is left: %v", err)
	}
	if got := git(t, root, "status", "--porcelain", "--untracked-files=all"); got != "?? home/.chezmoidata.toml\n?? notes" {
		t.Errorf("status %q", got)
	}
	if got := c.Paths(); !slices.Equal(got, []string{"home/.chezmoidata.toml"}) {
		t.Errorf("paths %q", got)
	}
}

// A writer that commits stops the change set, which names its commit and says
// whether the upstream has it.
func TestRunStopsAWriterThatCommits(t *testing.T) {
	for _, pushed := range []bool{false, true} {
		root, _ := sandbox(t)
		c, err := Open(&fakeUI{}, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Run(func(root string) error {
			write(t, filepath.Join(root, "Brewfile"), "brew \"tree\"\n")
			git(t, root, "commit", "-qam", "the writer's commit")
			if pushed {
				git(t, root, "push", "-q")
			}
			write(t, filepath.Join(root, "left"), "not committed\n")
			return nil
		})
		var committed *CommittedError
		if !errors.As(err, &committed) {
			t.Fatalf("pushed %v: %v", pushed, err)
		}
		if len(committed.Commits) != 1 || !strings.HasSuffix(committed.Commits[0], " the writer's commit") || committed.Pushed != pushed {
			t.Errorf("pushed %v: %+v", pushed, committed)
		}
		// What it left uncommitted, a discard reverts.
		if err := c.Discard(); err != nil {
			t.Fatal(err)
		}
		if status := git(t, root, "status", "--porcelain"); status != "" {
			t.Errorf("pushed %v: left %q", pushed, status)
		}
	}
}

// A finding stops the commit; the fingerprint remedy adds .gitleaksignore
// to the same commit.
func TestAFindingStopsTheCommitUntilItsFingerprintJoinsIt(t *testing.T) {
	root, _ := sandbox(t)
	edit := func(c *ChangeSet) {
		_ = c.Edit(func(root string) ([]string, error) {
			write(t, filepath.Join(root, "home/dot_zshrc"), secretLine)
			return []string{"home/dot_zshrc"}, nil
		})
	}
	u := &fakeUI{choice: 0}
	c, _ := Open(u, root, nil)
	edit(c)
	if err := c.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state"}}); !errors.Is(err, ErrFound) {
		t.Errorf("err %v", err)
	}
	if got := git(t, root, "status", "--porcelain", "--untracked-files=all"); got != "?? home/dot_zshrc" {
		t.Errorf("status %q", got)
	}

	u = &fakeUI{choice: 1}
	c, _ = Open(u, root, nil)
	c.Include("home/dot_zshrc")
	if err := c.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state"}}); err != nil {
		t.Fatalf("%v\n%s", err, u.Output.String())
	}
	if got := git(t, root, "show", "--format=", "--name-only", "HEAD"); got != ".gitleaksignore\nhome/dot_zshrc" {
		t.Errorf("committed %q", got)
	}
	if !strings.Contains(u.Output.String(), "This change edits the secret scan's allowlist: .gitleaksignore.\n") {
		t.Errorf("no allowlist line:\n%s", u.Output.String())
	}
}

// Declined after the fingerprint remedy, a change set discards the
// .gitleaksignore it wrote, which would stop every later commit.
func TestADeclinedFingerprintIsDiscarded(t *testing.T) {
	for _, held := range []string{"", "other:generic-api-key:1\n"} {
		root, _ := sandbox(t)
		ignore := filepath.Join(root, ".gitleaksignore")
		if held != "" {
			write(t, ignore, held)
			git(t, root, "add", ".gitleaksignore")
			git(t, root, "commit", "-q", "-m", "allowlist")
			git(t, root, "push", "-q")
		}
		c, err := Open(&fakeUI{choice: 1, no: true}, root, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = c.Edit(func(root string) ([]string, error) {
			write(t, filepath.Join(root, "home/dot_zshrc"), secretLine)
			return []string{"home/dot_zshrc"}, nil
		})
		if err := c.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state"}}); !errors.Is(err, ErrDeclined) {
			t.Fatalf("err %v", err)
		}
		if err := c.Discard(); err != nil {
			t.Fatal(err)
		}
		if got := git(t, root, "status", "--porcelain"); got != "" {
			t.Errorf("status %q", got)
		}
		if held != "" && read(t, ignore) != held {
			t.Errorf(".gitleaksignore %q", read(t, ignore))
		}

		if err := edited(t, root, &fakeUI{}).Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state"}}); err != nil {
			t.Errorf("a later commit: %v", err)
		}
	}
}

func TestTheReviewDefaultsToNoForAPublicRepo(t *testing.T) {
	root, _ := sandbox(t)
	u := &fakeUI{no: true}
	c, _ := Open(u, root, nil)
	_ = c.Edit(func(root string) ([]string, error) {
		write(t, filepath.Join(root, "Brewfile"), "brew \"tree\"\n")
		return []string{"Brewfile"}, nil
	})
	err := c.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state", Visibility: "PUBLIC"}})
	if !errors.Is(err, ErrDeclined) || !reflect.DeepEqual(u.defaults, []bool{false}) {
		t.Errorf("err %v, defaults %v", err, u.defaults)
	}
	if !strings.Contains(u.Output.String(), "Public repo, branch main.") {
		t.Errorf("output:\n%s", u.Output.String())
	}
	if got := git(t, root, "diff", "--cached", "--name-only"); got != "" {
		t.Errorf("left staged %q", got)
	}
}

// With KnownOnly, an unknown visibility defaults to no and says so, and a
// known private one to yes.
func TestAKnownOnlyReviewDefaultsToNoWhenTheVisibilityIsUnknown(t *testing.T) {
	for _, c := range []struct {
		visibility string
		def        bool
		says       string
	}{
		{"", false, "Visibility unknown, so this defaults to no"},
		{"PRIVATE", true, "Private repo, branch main."},
		{"PUBLIC", false, "Public repo, branch main."},
	} {
		root, _ := sandbox(t)
		u := &fakeUI{no: true}
		cs, _ := Open(u, root, nil)
		_ = cs.Edit(func(root string) ([]string, error) {
			write(t, filepath.Join(root, "Brewfile"), "brew \"tree\"\n")
			return []string{"Brewfile"}, nil
		})
		_ = cs.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state", Visibility: c.visibility, KnownOnly: true}})
		if !reflect.DeepEqual(u.defaults, []bool{c.def}) || !strings.Contains(u.Output.String(), c.says) {
			t.Errorf("%q: defaults %v, output:\n%s", c.visibility, u.defaults, u.Output.String())
		}
	}
}

// A long file is cut short only for a repo known not to be public.
func TestTheReviewShowsAllThatMayBePublic(t *testing.T) {
	for visibility, cut := range map[string]bool{"PRIVATE": true, "PUBLIC": false, "": false} {
		root, _ := sandbox(t)
		u := &fakeUI{no: true}
		cs, _ := Open(u, root, nil)
		_ = cs.Edit(func(root string) ([]string, error) {
			write(t, filepath.Join(root, "long file"), strings.Repeat("x\n", 40)+"last\n")
			return []string{"long file"}, nil
		})
		_ = cs.Commit(Commit{Message: "m", Author: author(), Review: &Review{Target: "me/state", Visibility: visibility}})
		out := u.Output.String()
		if !reflect.DeepEqual(u.cut, []bool{cut}) || strings.Contains(out, "  │ last\n") == cut {
			t.Errorf("%q: cut %v, output:\n%s", visibility, u.cut, out)
		}
		for _, want := range []string{"── Ready to push to me/state (1 file) ─", "  1.   long file   new   +41 −0\n", "── 1 of 1 · long file · new ─"} {
			if !strings.Contains(out, want) {
				t.Errorf("%q: no %q in:\n%s", visibility, want, out)
			}
		}
	}
}

// The commit runs the repo's own hooks, and none set for every repo.
func TestTheCommitRunsTheReposOwnHooks(t *testing.T) {
	root, _ := sandbox(t)
	global := filepath.Join(filepath.Dir(root), "global-hooks")
	write(t, filepath.Join(global, "pre-commit"), "#!/bin/sh\nexit 1\n")
	_ = os.Chmod(filepath.Join(global, "pre-commit"), 0o755)
	git(t, root, "config", "--global", "core.hooksPath", global)
	commit := func(entry string) error {
		c, _ := Open(&fakeUI{}, root, nil)
		_ = c.Edit(func(root string) ([]string, error) {
			write(t, filepath.Join(root, "Brewfile"), "brew \""+entry+"\"\n")
			return []string{"Brewfile"}, nil
		})
		return c.Commit(Commit{Message: "m", Author: author()})
	}
	if err := commit("tree"); err != nil {
		t.Errorf("a global hook ran: %v", err)
	}
	own := filepath.Join(root, ".git/hooks/pre-commit")
	write(t, own, "#!/bin/sh\nexit 1\n")
	_ = os.Chmod(own, 0o755)
	if err := commit("wget"); err == nil {
		t.Error("the repo's own hook did not run")
	}
}

func TestAllowlistChanges(t *testing.T) {
	diff := "diff --git a/.gitleaksignore b/.gitleaksignore\n+++ b/.gitleaksignore\n@@ -0,0 +1 @@\n+x\n" +
		"diff --git a/home/dot_zshrc b/home/dot_zshrc\n--- a/home/dot_zshrc\n@@ -0,0 +1 @@\n+export A=b # gitleaks:allow\n"
	if got := allowlistChanges(gitdiff.Parse(diff)); !reflect.DeepEqual(got, []string{".gitleaksignore", "a gitleaks:allow comment"}) {
		t.Errorf("got %q", got)
	}
	if got := allowlistChanges(gitdiff.Parse("diff --git a/Brewfile b/Brewfile\n@@ -0,0 +1 @@\n+brew \"x\"\n")); got != nil {
		t.Errorf("got %q", got)
	}
}

func edited(t *testing.T, root string, u *fakeUI) *ChangeSet {
	t.Helper()
	c, err := Open(u, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Edit(func(root string) ([]string, error) {
		write(t, filepath.Join(root, "Brewfile"), "brew \"tree\"\n")
		return []string{"Brewfile"}, nil
	})
	return c
}

func TestTheCommitRefusesWhatElseIsStaged(t *testing.T) {
	root, _ := sandbox(t)
	write(t, filepath.Join(root, "notes.txt"), "mine\n")
	git(t, root, "add", "notes.txt")
	c := edited(t, root, &fakeUI{})
	err := c.Commit(Commit{Message: "m", Author: author()})
	if err == nil || !strings.HasSuffix(err.Error(), "has staged changes outside this change: notes.txt") {
		t.Errorf("err %v", err)
	}
	if got := git(t, root, "diff", "--cached", "--name-only"); got != "notes.txt" {
		t.Errorf("staged %q", got)
	}
}

// Gate 1 reads the allowlist the commit holds, not one in the working tree
// alone.
func TestGate1ReadsTheAllowlistTheCommitHolds(t *testing.T) {
	root, _ := sandbox(t)
	write(t, filepath.Join(root, ".gitignore"), ".gitleaks*\n")
	git(t, root, "add", ".gitignore")
	git(t, root, "commit", "-q", "-m", "ignore")
	write(t, filepath.Join(root, ".gitleaksignore"), fingerprints)
	c, err := Open(&fakeUI{}, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Edit(func(root string) ([]string, error) {
		write(t, filepath.Join(root, "home/dot_zshrc"), secretLine)
		return []string{"home/dot_zshrc"}, nil
	})
	if err := c.Commit(Commit{Message: "m", Author: author()}); !errors.Is(err, ErrFound) {
		t.Errorf("err %v", err)
	}
}

func TestAnAmendTakesTheAuthorGiven(t *testing.T) {
	root, _ := sandbox(t)
	c := edited(t, root, &fakeUI{})
	if err := c.Commit(Commit{Message: "m", Author: author(), Amend: true}); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "log", "-1", "--format=%an <%ae>"); got != "Ann Lee <ann@example.com>" {
		t.Errorf("author %q", got)
	}
}
