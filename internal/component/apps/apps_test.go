package apps

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// stateRepo makes a state repo of files, committing those in commit.
func stateRepo(t *testing.T, files map[string]string, commit ...string) string {
	t.Helper()
	repo, _ := filepath.EvalSymlinks(t.TempDir())
	for path, content := range files {
		componenttest.Write(t, filepath.Join(repo, path), content)
	}
	git(t, repo, "init", "-q")
	git(t, repo, append([]string{"add"}, commit...)...)
	git(t, repo, "commit", "-q", "-m", "state")
	return repo
}

// The hash a machine keeps must be the one the shell version of macelium
// recorded, or every machine reruns its hooks on upgrading.
func TestHashIsTheShellVersions(t *testing.T) {
	repo := stateRepo(t, map[string]string{
		"apps/one/after-apply": "echo one\n",
		"apps/one/watches":     "config/one\n  spaced/path  \n",
		"apps/two/after-apply": "echo two\n",
		"config/one/a":         "first\n",
		"config/one/b c":       "second\n",
		"spaced/path":          "x",
		"unwatched":            "y",
	}, "apps", "config/one/a")
	got, ok := Hash(&component.Env{Repo: repo, Apps: repo + "/apps"})
	if !ok {
		t.Fatal(got)
	}
	// What the shell version ran, on the same files.
	listed, err := exec.Command("git", "-C", repo, "-c", "core.quotePath=false", "ls-files", "--cached", "--others", "--exclude-standard", "--",
		"apps/*/after-apply", "apps/*/watches", "config/one", "spaced/path").Output()
	if err != nil {
		t.Fatal(err)
	}
	// The shell version hashed each listed path, a line each.
	paths := strings.Split(strings.TrimRight(string(listed), "\n"), "\n")
	script := `cd "$1" && shift && shasum -a 256 -- "$@" | shasum -a 256 | cut -d ' ' -f 1`
	want, err := exec.Command("/bin/bash", append([]string{"-c", script, "_", repo}, paths...)...).Output()
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.TrimSpace(string(want)) {
		t.Errorf("hash %s, the shell version's %s", got, want)
	}
}

func TestItemsCarryEveryField(t *testing.T) {
	repo := stateRepo(t, map[string]string{"apps/one/after-apply": "true\n"}, "apps")
	env := &component.Env{Repo: repo, Apps: repo + "/apps", StateDir: t.TempDir()}
	c := New()
	for _, recorded := range []string{"", "an older hash\n"} {
		if recorded != "" {
			componenttest.Write(t, filepath.Join(env.StateDir, "apps-hooks.sha256"), recorded)
		}
		c.Check(env, false)
		items := componenttest.Items(c)
		if len(items) != 1 {
			t.Fatalf("items %+v, want 1", items)
		}
		componenttest.AssertItem(t, items[0], "apps", component.Pending)
		if componenttest.Offers(items[0]) != "r" || items[0].Source != env.Apps {
			t.Errorf("%+v: want a restore, from %s", items[0], env.Apps)
		}
	}
	if err := c.(component.Restorer).Restore(&componenttest.Executor{}, env, componenttest.Decide(reconcile.Follow, componenttest.Items(c)...)); err != nil {
		t.Fatal(err)
	}
	if c.Check(env, false); c.Checks()[0].Result != component.Clean {
		t.Errorf("after a run, %+v", c.Checks()[0])
	}
	if _, err := os.Stat(filepath.Join(env.StateDir, "apps-hooks.sha256")); err != nil {
		t.Error(err)
	}
}

// A hook is not run when the package its app is named for failed, or when
// the dotfiles did and it watches a file, and the hooks then stay pending.
func TestAHookThatNeedsAFailedStepIsNotRun(t *testing.T) {
	repo := stateRepo(t, map[string]string{
		"apps/figma/after-apply": "true\n", "apps/one/after-apply": "true\n",
		"apps/two/after-apply": "true\n", "apps/two/watches": "config\n", "config": "x\n",
	}, "apps", "config")
	env := &component.Env{Repo: repo, Apps: repo + "/apps", StateDir: t.TempDir(), Unwritten: map[string]bool{"/home/.zshrc": true}}
	c := New()
	c.Check(env, false)
	x := &componenttest.Executor{Failure: []string{"cask me/tap/Figma: download failed"}}
	if err := c.(component.Restorer).Restore(x, env, componenttest.Decide(reconcile.Follow, componenttest.Items(c)...)); err != nil {
		t.Fatal(err)
	}
	if want := []string{"figma's after-apply hook", "two's after-apply hook"}; !slices.Equal(x.Unrun, want) {
		t.Errorf("not run %q, want %q", x.Unrun, want)
	}
	if c.Check(env, false); c.Checks()[0].Result != component.Drift {
		t.Error("the hooks are no longer pending")
	}
}

// Hooks run when they are pending, to restore an app's item, and after a
// commit that changes one.
func TestEachRunOfAHookNamesTheAppsIgnoredItems(t *testing.T) {
	// Not one from the environment macelium was run in.
	t.Setenv("MACELIUM_IGNORED", "stale")
	ran := filepath.Join(t.TempDir(), "ran")
	hook := `echo "$(basename "$(dirname "$0")")=$MACELIUM_IGNORED" >>"` + ran + "\"\n"
	repo := stateRepo(t, map[string]string{
		"apps/one/after-apply": hook, "apps/two/after-apply": hook,
		"apps/one/check": "printf 'a\\tx\\nb:c\\tx\\nshown\\tx\\n'\nexit 2\n",
	}, "apps")
	env := &component.Env{Home: t.TempDir(), Repo: repo, Apps: repo + "/apps", StateDir: t.TempDir()}
	componenttest.Write(t, ignored.File(env.Home), "app-item:one:a\napp-item:one:b:c\napp-item:other:d\nbrew:wget\n")
	c, x := New(), &componenttest.Executor{}
	restore := func(key string) func() error {
		return func() error {
			c.Check(env, false)
			items := slices.DeleteFunc(componenttest.Items(c), func(item component.Item) bool { return item.Key != key })
			if len(items) != 1 {
				t.Fatalf("no %s", key)
			}
			return c.(component.Restorer).Restore(x, env, componenttest.Decide(reconcile.Follow, items...))
		}
	}
	const one, two = "one=a\nb:c\n", "two=\n"
	for _, run := range []struct {
		name string
		run  func() error
		want string
	}{
		{"pending", restore(pendingKey), one + two},
		{"an item's restore", restore("app:one:shown"), one},
		{"after a commit", func() error { return Converge(x, env, []string{"apps/one/after-apply"}) }, one},
	} {
		componenttest.Write(t, ran, "")
		if err := run.run(); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(ran); string(got) != run.want {
			t.Errorf("%s: ran %q, want %q", run.name, got, run.want)
		}
	}

	componenttest.Write(t, ran, "")
	componenttest.Write(t, ignored.File(env.Home), "unreadable\n")
	if err := Converge(x, env, []string{"apps/one/after-apply"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(ran); len(got) > 0 || !slices.Contains(x.Unrun, "one's after-apply hook") {
		t.Errorf("with an unreadable record: ran %q, not run %q", got, x.Unrun)
	}
}

func TestTargetsReadsEachAppsList(t *testing.T) {
	home, apps := t.TempDir(), t.TempDir()
	componenttest.Write(t, filepath.Join(apps, "one", "targets"), "# a comment\n~/.config/a\n\n  .b  \n/abs/c\n")
	componenttest.Write(t, filepath.Join(apps, "two", "targets"), "~/.config/a\n~/d\n")
	// An app with no adopt adopts for no target.
	componenttest.Write(t, filepath.Join(apps, "three", "targets"), "~/e\n")
	for _, app := range []string{"one", "two"} {
		componenttest.Write(t, filepath.Join(apps, app, "adopt"), "true\n")
	}
	got := Targets(&component.Env{Home: home, Apps: apps})
	want := map[string]Target{
		filepath.Join(home, ".config/a"): {App: "one", Listed: "~/.config/a"},
		filepath.Join(home, ".b"):        {App: "one", Listed: ".b"},
		"/abs/c":                         {App: "one", Listed: "/abs/c"},
		filepath.Join(home, "d"):         {App: "two", Listed: "~/d"},
	}
	if len(got) != len(want) {
		t.Fatalf("targets %+v, want %+v", got, want)
	}
	for path, w := range want {
		w.Path = path
		if got[path] != w {
			t.Errorf("%s: %+v, want %+v", path, got[path], w)
		}
	}
}

func TestRunLocalReturnsThePathsListedAndRemovesTheList(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	path := filepath.Join(dir, "adopt-local")
	componenttest.Write(t, path, `echo "$MACELIUM_WRITTEN" >`+filepath.Join(dir, "list")+`
printf '%s\n' "~/a" $'/b/../c\r' note "" rel/d "~/" >>"$MACELIUM_WRITTEN"
printf /e >>"$MACELIUM_WRITTEN"
echo "~/said"
exit 3
`)
	x := &componenttest.Executor{}
	written, err := runLocal(x, path, dir, "k", home)
	if err == nil || !strings.Contains(err.Error(), "exited 3") {
		t.Errorf("err %v, want it to say it exited 3", err)
	}
	want := []string{filepath.Join(home, "a"), "/c", "/e"}
	if strings.Join(written, "|") != strings.Join(want, "|") {
		t.Errorf("written %q, want %q", written, want)
	}
	got := x.Output.String()
	for _, w := range []string{"~/said\n", `"note"`, `"rel/d"`, `"~/"`} {
		if !strings.Contains(got, w) {
			t.Errorf("output %q, want %s: the script's stdout, and a warning for each line that is no path", got, w)
		}
	}
	listed, _ := os.ReadFile(filepath.Join(dir, "list"))
	if _, err := os.Stat(strings.TrimSpace(string(listed))); !os.IsNotExist(err) {
		t.Errorf("the list %q stayed: %v", listed, err)
	}
}

func TestRunLocalTakesARemovedListForNone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "drop-local")
	componenttest.Write(t, path, "echo \"~/a\" >>\"$MACELIUM_WRITTEN\"\nrm \"$MACELIUM_WRITTEN\"\n")
	written, err := runLocal(&componenttest.Executor{}, path, dir, "k", t.TempDir())
	if err != nil || len(written) != 0 {
		t.Errorf("written %q, err %v: want none and no error", written, err)
	}
}
