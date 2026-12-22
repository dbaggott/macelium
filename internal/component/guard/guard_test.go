package guard

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/wording"
)

// newRepo returns a new repo's work tree, with git's global config empty.
func newRepo(t *testing.T) string {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := filepath.Join(dir, "repo")
	git(t, dir, "init", "-q", repo)
	return repo
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// folders is where the tests' hooks look for macelium after PATH.
const folders = "/opt/homebrew/bin:/usr/local/bin"

func check(t *testing.T, repo string) (*Component, []component.Item) {
	t.Helper()
	c := New(folders)
	c.Check(&component.Env{Repo: repo}, false)
	if c.Guard().Result == component.Error {
		t.Fatalf("check failed: %s", c.Guard().Detail)
	}
	return c, componenttest.Items(c)
}

func TestEachDifferenceIsAnItemThatReinstallingResolves(t *testing.T) {
	repo := newRepo(t)
	hooks := filepath.Join(repo, ".git", "hooks")
	c, items := check(t, repo)
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	for _, item := range items {
		componenttest.AssertItem(t, item, "guard", component.Missing)
		if componenttest.Offers(item) != "r" {
			t.Errorf("%+v offers no restore", item)
		}
	}
	x := &componenttest.Executor{}
	if err := c.Restore(x, &component.Env{Repo: repo}, componenttest.Decide(reconcile.Follow, items...)); err != nil {
		t.Fatal(err)
	}
	if _, items := check(t, repo); len(items) != 0 {
		t.Fatalf("after the restore: %+v", items)
	}

	path := filepath.Join(hooks, "pre-push")
	for change, want := range map[string]string{
		"unmarked":       Replaced,
		"version":        "macelium-guard v0",
		"damaged marker": fmt.Sprintf("macelium-guard v%d-local", Version),
		"content":        wording.Fill(Edited),
		"mode":           "not executable",
	} {
		text := Script("pre-push", folders)
		switch change {
		case "unmarked":
			text = "#!/bin/sh\nexit 0\n"
		case "version":
			text = strings.Replace(text, fmt.Sprint(markerPrefix, Version), markerPrefix+"0", 1)
		case "damaged marker":
			text = strings.Replace(text, fmt.Sprint(markerPrefix, Version), fmt.Sprint(markerPrefix, Version, "-local"), 1)
		case "content":
			text += "exit 0\n"
		}
		componenttest.Write(t, path, text)
		mode := os.FileMode(0o755)
		if change == "mode" {
			mode = 0o644
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		c, items := check(t, repo)
		if len(items) != 1 || items[0].Current != want || items[0].Key != "guard:hook:pre-push" {
			t.Fatalf("%s: items %+v", change, items)
		}
		componenttest.AssertItem(t, items[0], "guard", component.Modified)
		if err := c.Restore(x, &component.Env{Repo: repo}, componenttest.Decide(reconcile.Follow, items...)); err != nil {
			t.Fatalf("%s: %v", change, err)
		}
		// Only a hook without the marker is the operator's, to keep.
		if paths.Exists(path+".local") != (change == "unmarked") {
			t.Errorf("%s: pre-push.local exists: %v", change, paths.Exists(path+".local"))
		}
		_ = os.Remove(path + ".local")
		if _, items := check(t, repo); len(items) != 0 {
			t.Errorf("%s: after the restore: %+v", change, items)
		}
	}
}

// A symlink that leads nowhere is the operator's, as any other hook there.
func TestReinstallingMovesADanglingSymlinkAside(t *testing.T) {
	repo := newRepo(t)
	path := filepath.Join(repo, ".git", "hooks", "pre-commit")
	if err := os.Symlink(filepath.Join(repo, "gone"), path); err != nil {
		t.Fatal(err)
	}
	_, items := check(t, repo)
	if len(items) != 2 || items[0].Current != Replaced {
		t.Fatalf("items %+v", items)
	}
	if _, err := New(folders).Install(&componenttest.Executor{}, &component.Env{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(path + ".local"); err != nil || target != filepath.Join(repo, "gone") {
		t.Errorf("pre-commit.local: %q, %v", target, err)
	}
}

func TestReinstallingMovesAHookNotMaceliumsAsideOnce(t *testing.T) {
	repo := newRepo(t)
	path := filepath.Join(repo, ".git", "hooks", "pre-commit")
	componenttest.Write(t, path, "#!/bin/sh\necho own\n")
	x := &componenttest.Executor{}
	if _, err := New(folders).Install(x, &component.Env{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path + ".local"); string(data) != "#!/bin/sh\necho own\n" {
		t.Errorf("pre-commit.local %q", data)
	}
	if data, _ := os.ReadFile(path); string(data) != Script("pre-commit", folders) {
		t.Errorf("pre-commit %q", data)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("pre-commit's mode: %v %v", info, err)
	}
	// Another of the operator's own, with a pre-commit.local there already.
	componenttest.Write(t, path, "#!/bin/sh\necho another\n")
	_, err := New(folders).Install(x, &component.Env{Repo: repo})
	if err == nil || !strings.Contains(err.Error(), "merge them into "+path+".local") {
		t.Errorf("err %v", err)
	}
	if _, items := check(t, repo); len(items) != 1 || !strings.Contains(items[0].Summary, "merge them into "+path+".local") {
		t.Errorf("items %+v", items)
	}
	if data, _ := os.ReadFile(path); string(data) != "#!/bin/sh\necho another\n" {
		t.Errorf("pre-commit changed: %q", data)
	}
}

func TestHooksDir(t *testing.T) {
	repo := newRepo(t)
	outside := filepath.Join(filepath.Dir(repo), "outside")
	for _, tc := range []struct {
		name, scope, value, path, foreign string
	}{
		{"unset", "", "", filepath.Join(repo, ".git", "hooks"), ""},
		{"local, outside", "--local", outside, outside, ""},
		{"local, inside", "--local", ".githooks", filepath.Join(repo, ".githooks"), "inside the work tree"},
		{"local, the git directory's", "--local", ".git/hooks", filepath.Join(repo, ".git", "hooks"), ""},
		{"global", "--global", outside, outside, "git's global config"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Unset in each, failing when it was not set.
			_ = exec.Command("git", "-C", repo, "config", "--local", "--unset-all", "core.hooksPath").Run()
			_ = exec.Command("git", "-C", repo, "config", "--global", "--unset-all", "core.hooksPath").Run()
			if tc.scope != "" {
				git(t, repo, "config", tc.scope, "core.hooksPath", tc.value)
			}
			d, err := HooksDir(repo)
			if err != nil {
				t.Fatal(err)
			}
			if d.Path != tc.path || (tc.foreign == "") != (d.Foreign == "") || !strings.Contains(d.Foreign, tc.foreign) {
				t.Errorf("%+v", d)
			}
			_, items := check(t, repo)
			for _, item := range items {
				if (componenttest.Offers(item) == "r") == (tc.foreign != "") {
					t.Errorf("%+v", item)
				}
			}
		})
	}
}

func TestCheckWithoutACheckoutFails(t *testing.T) {
	c := New(folders)
	c.Check(&component.Env{RepoDetail: "no checkout"}, false)
	if c.Guard().Result != component.Error || c.Guard().Detail != "no checkout" {
		t.Errorf("%+v", c.Guard())
	}
}

// A reinstall that loses and moves nothing is silent; one that replaces the
// operator's hook or edits is asked about alone; one whose install always
// fails is blocked.
func TestOnlyAReinstallThatLosesNothingIsSilent(t *testing.T) {
	repo := newRepo(t)
	hooks := filepath.Join(repo, ".git", "hooks")
	c, items := check(t, repo)
	for _, item := range items {
		if !item.Silent || item.Blocked {
			t.Errorf("missing: %+v", item)
		}
	}
	if err := c.Restore(&componenttest.Executor{}, &component.Env{Repo: repo}, componenttest.Decide(reconcile.Follow, items...)); err != nil {
		t.Fatal(err)
	}
	pre, push := filepath.Join(hooks, "pre-commit"), filepath.Join(hooks, "pre-push")
	if err := os.Chmod(pre, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(push, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, items = check(t, repo)
	if len(items) != 2 || !items[0].Silent || items[0].Alone || items[1].Silent || !items[1].Alone || items[1].Blocked {
		t.Errorf("not executable, then not macelium's: %+v", items)
	}
	if err := os.WriteFile(push+".local", []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pre, []byte(strings.Replace(Script("pre-commit", folders), "\n", "\n# edited\n", 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	_, items = check(t, repo)
	if len(items) != 2 || items[0].Silent || !items[0].Alone || items[0].Current != wording.Fill(Edited) || !items[1].Blocked || items[1].Silent {
		t.Errorf("changed, then not macelium's with a .local: %+v", items)
	}
}
