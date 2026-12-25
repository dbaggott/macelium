package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/run"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// A clone behind its upstream: the item and the commits Update pulls.
func TestBehindItemsCarryEveryFieldAndUpdatePullsThem(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	upstream, clone := filepath.Join(dir, "upstream"), filepath.Join(dir, "clone")
	git(t, dir, "init", "-q", "-b", "main", upstream)
	git(t, upstream, "commit", "-q", "--allow-empty", "-m", "first")
	git(t, dir, "clone", "-q", upstream, clone)
	git(t, upstream, "commit", "-q", "--allow-empty", "-m", "second")
	env := &component.Env{Repo: clone, RepoName: "state"}
	c := New().(*Component)
	c.Check(env, false)
	items := componenttest.Items(c)
	if len(items) != 1 {
		t.Fatalf("items %+v, check %+v", items, c.Checks()[0])
	}
	componenttest.AssertItem(t, items[0], "repo", component.Behind)
	if len(items[0].Key) != len("repo:commit:")+40 || !strings.HasSuffix(items[0].Summary, " second") || items[0].Declared != "in origin/main" {
		t.Errorf("item %+v", items[0])
	}
	if got := c.Summary(); got != " Behind origin/main by 1 commit." {
		t.Errorf("summary %q", got)
	}
	pulled, err := c.Update(env)
	if len(pulled) != 1 || !strings.HasSuffix(pulled[0], " second") || err != nil || c.Behind() {
		t.Errorf("update: pulled %q, err %v, still behind %v", pulled, err, c.Behind())
	}
	// git log lists the newest pulled commit first.
	git(t, upstream, "commit", "-q", "--allow-empty", "-m", "third")
	git(t, upstream, "commit", "-q", "--allow-empty", "-m", "fourth")
	c.Check(env, false)
	pulled, err = c.Update(env)
	if len(pulled) != 2 || !strings.HasSuffix(pulled[0], " fourth") || !strings.HasSuffix(pulled[1], " third") || err != nil || c.Behind() {
		t.Errorf("second update: pulled %q, err %v, still behind %v", pulled, err, c.Behind())
	}
}

// An ssh that prints a warning, then why it failed, to which git adds its own
// advice.
func TestAFailedFetchsOneLineHoldsTheCause(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	git(t, dir, "remote", "add", "origin", "git@git.example.org:me/state")
	ssh := filepath.Join(dir, "ssh")
	componenttest.Write(t, ssh, `#!/bin/sh
printf '%s\r\n' "Warning: Permanently added 'git.example.org' (ED25519) to the list of known hosts." >&2
printf '%s\r\n' "git@git.example.org: Permission denied (publickey)." >&2
exit 255
`)
	if err := os.Chmod(ssh, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSH_COMMAND", ssh)
	c := New().(*Component)
	c.Check(&component.Env{Repo: dir}, false)
	want := "`git fetch` exited 128: git@git.example.org: Permission denied (publickey)."
	if got := run.OneLine(c.behind.Detail); got != want {
		t.Errorf("one line %q, want %q", got, want)
	}
	if !strings.Contains(c.behind.Detail, "Warning: Permanently added") {
		t.Errorf("detail %q", c.behind.Detail)
	}
}
