package dotfiles

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// editWriter is a state writer whose edits stay.
type editWriter struct {
	component.StateWriter
	root string
}

func (w editWriter) Edit(write func(root string) ([]string, error)) error {
	_, err := write(w.root)
	return err
}
func (editWriter) OnDiscard(func() error)             {}
func (editWriter) Revert(...string) ([]string, error) { return nil, nil }

// stateRepo gives the test a home directory of its own, and a state repo with
// one commit, which chezmoi reads with config added to its own. It looks for
// files alone, and keeps temporary files in temp.
func stateRepo(t *testing.T, config string, files ...string) (env *component.Env, temp string) {
	t.Helper()
	home, repo, temp := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("TMPDIR", temp)
	componenttest.Write(t, home+"/.config/chezmoi/chezmoi.toml", "sourceDir = \""+repo+"\"\n"+config)
	componenttest.Write(t, repo+"/.chezmoiroot", "home\n")
	componenttest.Write(t, repo+"/home/.chezmoiignore", "{{ .ignore }}\n")
	gitOutput(t, repo, "init", "-q")
	gitOutput(t, repo, "config", "user.name", "Test")
	gitOutput(t, repo, "config", "user.email", "test@example.com")
	gitOutput(t, repo, "add", ".chezmoiroot", "home/.chezmoiignore")
	gitOutput(t, repo, "commit", "-q", "-m", "first")
	was := lookedFor
	t.Cleanup(func() { lookedFor = was })
	var found []dotfile
	for _, file := range files {
		found = append(found, dotfile{path: file})
	}
	lookedFor = []app{{"test", found}}
	return &component.Env{Home: home, Repo: repo}, temp
}

func gitOutput(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

// checked returns a component whose full Check passed, and the decisions that
// add each new file it found.
func checked(t *testing.T, env *component.Env) (*Component, []component.Decision) {
	t.Helper()
	c := New().(*Component)
	c.Check(env, true)
	if check := c.Checks()[0]; check.Result == component.Error {
		t.Fatal(check.Detail)
	}
	return c, componenttest.Decide(reconcile.Share, componenttest.Items(c)...)
}

func assertNoneLeft(t *testing.T, temp string) {
	t.Helper()
	if left, err := os.ReadDir(temp); err != nil || len(left) > 0 {
		t.Errorf("temporary files left: %v, %v", left, err)
	}
}

// What chezmoi reads as an instruction in a source's name, a file's bytes and
// its mode all survive, and no setting of chezmoi's commits or encrypts it.
func TestAddedFilesComeBackAsTheyWere(t *testing.T) {
	files := map[string]struct {
		content string
		mode    os.FileMode
	}{
		"run.sh":     {"#!/bin/sh\n", 0o755},
		"modify_z":   {"z\n", 0o644},
		"private_x":  {"x\n\n\n", 0o644},
		"t.tmpl":     {"{{ t }}", 0o644},
		".empty":     {"", 0o644},
		".dir/owner": {"o", 0o700},
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	env, temp := stateRepo(t, `
[data]
ignore = "nothing"
[add]
encrypt = true
[git]
autoCommit = true
[hooks.add.post]
command = "false"
`, names...)
	for name, f := range files {
		file := filepath.Join(env.Home, name)
		componenttest.Write(t, file, f.content)
		if err := os.Chmod(file, f.mode); err != nil {
			t.Fatal(err)
		}
	}
	c, decisions := checked(t, env)
	// What goes in is what was shown.
	if err := os.WriteFile(env.Home+"/modify_z", []byte("later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(env.Home+"/run.sh", 0o644); err != nil {
		t.Fatal(err)
	}
	if refused, err := c.Adopt(&componenttest.Executor{}, editWriter{root: env.Repo}, env, decisions); err != nil || len(refused) > 0 || len(decisions) != len(files) {
		t.Fatalf("%d decisions, refused %+v, %v", len(decisions), refused, err)
	}
	assertNoneLeft(t, temp)
	if commits := strings.TrimSpace(gitOutput(t, env.Repo, "rev-list", "--count", "HEAD")); commits != "1" {
		t.Errorf("%s commits", commits)
	}
	there := t.TempDir()
	out, err := exec.Command("chezmoi", "apply", "--destination", there, "--persistent-state", t.TempDir()+"/state").CombinedOutput()
	if err != nil {
		t.Fatalf("chezmoi apply: %v: %s", err, out)
	}
	for name, f := range files {
		file := filepath.Join(there, name)
		data, err := os.ReadFile(file)
		if err != nil || string(data) != f.content {
			t.Errorf("%s holds %q, %v", name, data, err)
			continue
		}
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != f.mode {
			t.Errorf("%s has mode %v, %v", name, info.Mode(), err)
		}
	}
}

// A folder its owner can't write to is no harder to delete.
func TestNamingLeavesNoCopy(t *testing.T) {
	for _, fails := range []bool{false, true} {
		env, temp := stateRepo(t, "")
		locked := env.Home + "/.locked"
		componenttest.Write(t, locked+"/file", "x\n")
		if err := os.Chmod(locked, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
		if fails {
			componenttest.Stub(t, "chezmoi", "exit 1")
		}
		if name, err := sourceNameOf(env.Home, ".locked/file", "", addedFile{source: "x\n"}); (err != nil) != fails || !fails && name != "readonly_dot_locked/file" {
			t.Errorf("named %q, %v", name, err)
		}
		assertNoneLeft(t, temp)
	}
}

// A link borrows the mode of the file it leads to, with owner write added; a
// regular file keeps its own.
func TestNamingAddsOwnerWriteToALinksMode(t *testing.T) {
	for _, c := range []struct {
		mode os.FileMode
		link bool
		want string
	}{
		{0o444, true, "dot_a"},
		{0o600, true, "private_dot_a"},
		{0o400, true, "private_dot_a"},
		{0o444, false, "readonly_dot_a"},
	} {
		env, _ := stateRepo(t, "")
		file := env.Home + "/.a"
		if c.link {
			file = env.Home + "/dots/a"
			if err := os.Symlink("dots/a", env.Home+"/.a"); err != nil {
				t.Fatal(err)
			}
		}
		componenttest.Write(t, file, "x\n")
		if err := os.Chmod(file, c.mode); err != nil {
			t.Fatal(err)
		}
		if name, err := sourceNameOf(env.Home, ".a", "", addedFile{source: "x\n"}); err != nil || name != c.want {
			t.Errorf("%o, link %v: named %q, %v, want %q", c.mode, c.link, name, err, c.want)
		}
	}
}

func TestSuggestsModesThatKeepAFileExecutable(t *testing.T) {
	for mode, want := range map[os.FileMode]string{0o640: "600 or 644", 0o750: "700 or 755", 0o755: "", 0o644: "", 0o700: "", 0o555: ""} {
		home := t.TempDir()
		componenttest.Write(t, home+"/file", "x\n")
		if err := os.Chmod(home+"/file", mode); err != nil {
			t.Fatal(err)
		}
		if _, why := targetsFrom(home, "", "file", func(string) bool { return false }); (why == "") != (want == "") || !strings.Contains(why, want) {
			t.Errorf("%o: %q", mode, why)
		}
	}
}
