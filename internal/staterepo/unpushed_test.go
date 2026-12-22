package staterepo

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// commitBrewfile commits content to root's Brewfile, as macelium does.
func commitBrewfile(t *testing.T, root, content string) *ChangeSet {
	t.Helper()
	c, err := Open(&fakeUI{}, root, []string{"Brewfile"})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Edit(func(root string) ([]string, error) {
		write(t, filepath.Join(root, "Brewfile"), content)
		return []string{"Brewfile"}, nil
	})
	if err := c.Commit(Commit{Message: "Add tree", Author: author()}); err != nil {
		t.Fatal(err)
	}
	return c
}

func unpushed(t *testing.T, root string) *Unpushed {
	t.Helper()
	u, err := FindUnpushed(root)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestEveryCommitNamesThisMac(t *testing.T) {
	root, _ := sandbox(t)
	for _, tt := range []struct{ scutil, want string }{{"echo \"Ann's  Mac\"", "Ann's Mac"}, {"exit 1", ""}} {
		componenttest.Stub(t, "scutil", tt.scutil)
		commitBrewfile(t, root, "brew \"tree\" # "+tt.scutil+"\n")
		got := git(t, root, "log", "-1", "--format=%(trailers:key=Macelium-Mac,valueonly)")
		if got == "" || tt.want != "" && got != tt.want {
			t.Errorf("scutil %q: the trailer is %q", tt.scutil, got)
		}
	}
}

func TestUndoIsOnlyForCommitsMaceliumMadeWithTheirFilesClean(t *testing.T) {
	root, _ := sandbox(t)
	if u := unpushed(t, root); len(u.Commits) != 0 {
		t.Fatalf("%+v", u)
	}
	git(t, root, "config", "log.showSignature", "true")
	commitBrewfile(t, root, "brew \"tree\"\n")
	write(t, filepath.Join(root, "macelium.conf"), "contract 1\n# mine\n")
	u := unpushed(t, root)
	if len(u.Commits) != 1 || !u.Undoable || !strings.HasSuffix(u.Commits[0].Line, " Add tree") {
		t.Fatalf("%+v", u)
	}
	write(t, filepath.Join(root, "Brewfile"), "brew \"edited\"\n")
	if unpushed(t, root).Undoable {
		t.Error("offered undo over an uncommitted edit")
	}
	git(t, root, "checkout", "-q", "Brewfile")
	if err := u.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(root, "Brewfile")); got != "brew \"jq\"\n" {
		t.Errorf("Brewfile %q", got)
	}
	if got := read(t, filepath.Join(root, "macelium.conf")); !strings.Contains(got, "# mine") {
		t.Errorf("the other edit is gone: %q", got)
	}
	commitBrewfile(t, root, "brew \"tree\"\n")
	git(t, root, "commit", "-q", "--allow-empty", "-m", "by hand")
	if unpushed(t, root).Undoable {
		t.Error("offered undo of a commit made by hand")
	}
}

func TestReplayPutsTheCommitsOnTopOfTheUpstreams(t *testing.T) {
	root, _ := sandbox(t)
	commitBrewfile(t, root, "brew \"jq\"\nbrew \"tree\"\n")
	advance(t, root, "more", "x\n")
	git(t, root, "fetch", "-q")
	write(t, filepath.Join(root, "macelium.conf"), "contract 1\n# mine\n")
	u := unpushed(t, root)
	if err := u.Replay(); err != nil {
		t.Fatal(err)
	}
	if err := u.Push(&fakeUI{}, "state", "try again"); err != nil {
		t.Fatal(err)
	}
	if got := git(t, root, "log", "--format=%s", "@{upstream}"); got != "Add tree\nfrom another machine\nstate" {
		t.Errorf("pushed %q", got)
	}
	if got := git(t, root, "status", "--porcelain"); got != " M macelium.conf" {
		t.Errorf("status %q", got)
	}
}

func TestAReplayThatConflictsLeavesTheCheckoutAsItWas(t *testing.T) {
	root, _ := sandbox(t)
	commitBrewfile(t, root, "brew \"tree\"\n")
	advance(t, root, "Brewfile", "brew \"wget\"\n")
	git(t, root, "fetch", "-q")
	state := func() string {
		return git(t, root, "rev-parse", "HEAD") + git(t, root, "status", "--porcelain") + git(t, root, "worktree", "list") + git(t, root, "branch")
	}
	before := state()
	if err := unpushed(t, root).Replay(); err == nil {
		t.Error("no conflict")
	}
	if got := state(); got != before {
		t.Errorf("the checkout changed from %q to %q", before, got)
	}
}

// A push that fails keeps the commit, and undoes what the writers did outside
// the repo.
func TestAPushThatFailsKeepsTheCommitAndRunsTheUndos(t *testing.T) {
	root, _ := sandbox(t)
	c := commitBrewfile(t, root, "brew \"tree\"\n")
	undone := 0
	c.OnDiscard(func() error { undone++; return nil })
	write(t, filepath.Join(filepath.Dir(root), "state.git/hooks/pre-receive"), "#!/bin/sh\necho no >&2\nexit 1\n")
	if err := os.Chmod(filepath.Join(filepath.Dir(root), "state.git/hooks/pre-receive"), 0o755); err != nil {
		t.Fatal(err)
	}
	var pe *PushError
	if err := c.Publish(nil); !errors.As(err, &pe) || !strings.Contains(pe.Output, "no") {
		t.Errorf("err %v", err)
	}
	if undone != 1 || len(unpushed(t, root).Commits) != 1 {
		t.Errorf("undone %d, unpushed %+v", undone, unpushed(t, root).Commits)
	}
}
