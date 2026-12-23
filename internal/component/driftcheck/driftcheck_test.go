package driftcheck

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
)

// The stand-ins' chezmoi manages the files in $SHARED, whose sources have the
// same names, and systemctl keeps whether the timer runs in $UNITS, failing
// without it as with no user session.
const (
	chezmoiStub = `case "$1" in
source-path) f=$SHARED/${2#"$HOME"/}; [ -e "$f" ] && echo "$f" ;;
cat) cat "$SHARED/${2#"$HOME"/}" ;;
esac`
	systemctlStub = `echo "systemctl $*" >>"$CALLS"
[ -d "$UNITS" ] || exit 1
case "$2" in
enable) touch "$UNITS/enabled" ;;
restart) touch "$UNITS/active" ;;
show)
  if [ -e "$UNITS/active" ]; then echo ActiveState=active; else echo ActiveState=inactive; fi
  if [ -e "$UNITS/enabled" ]; then echo UnitFileState=enabled; else echo UnitFileState=; fi ;;
esac`
)

var places = Places{Command: ".local/bin/macelium", Logs: ".local/state/macelium/logs"}

// machine is a home folder whose login shell is login, holding files, with a
// state repo and a systemd user session.
func machine(t *testing.T, login string, files map[string]string) (*Component, *component.Env) {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	home, repo, units := filepath.Join(dir, "home"), filepath.Join(dir, "repo"), filepath.Join(dir, "units")
	for _, d := range []string{home, repo, units} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("SHARED", repo)
	t.Setenv("UNITS", units)
	t.Setenv("CALLS", filepath.Join(dir, "calls"))
	componenttest.Stub(t, "chezmoi", chezmoiStub)
	componenttest.Stub(t, "systemctl", systemctlStub)
	componenttest.Stub(t, "loginctl", `echo "loginctl $*" >>"$CALLS"; exit "${LINGER_STATUS:-0}"`)
	for rel, text := range files {
		componenttest.Write(t, filepath.Join(home, rel), text)
	}
	dotfiles.SetLoadersAreAbsent(true)
	t.Cleanup(func() { dotfiles.SetLoadersAreAbsent(false) })
	return New(places, func() (string, error) { return login, nil }), &component.Env{Home: home, Repo: repo, StateDir: filepath.Join(home, ".local/state/macelium")}
}

// found returns the check's items, each as it is listed.
func found(t *testing.T, c *Component, env *component.Env) []string {
	t.Helper()
	c.Check(env, false)
	if c.check.Result == component.Error {
		t.Fatalf("check failed: %s", c.check.Detail)
	}
	lines := []string{}
	for _, item := range c.check.Items {
		called, status, _ := c.Describe(env, item)
		lines = append(lines, called+" | "+status)
	}
	return lines
}

func restore(t *testing.T, c *Component, env *component.Env) *componenttest.Executor {
	t.Helper()
	x := &componenttest.Executor{}
	if err := c.Restore(x, env, nil); err != nil {
		t.Fatal(err)
	}
	return x
}

func expect(t *testing.T, when string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) && len(got)+len(want) > 0 {
		t.Errorf("%s: found %q, want %q", when, got, want)
	}
}

func text(t *testing.T, env *component.Env, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(env.Home, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWhatIsMissingIsInstalledAndPutBack(t *testing.T) {
	c, env := machine(t, "/usr/bin/zsh", map[string]string{".zshrc": "mine\n", ".bashrc": "mine\n"})
	timer, zsh := "drift timer | missing", "drift message | missing from new zsh shells"
	expect(t, "at first", found(t, c, env), zsh, "drift message | missing from new bash shells", timer)
	for _, item := range c.check.Items {
		if !item.Silent || item.Kind != component.Missing {
			t.Errorf("%s: %+v", item.Key, item)
		}
	}
	restore(t, c, env)
	expect(t, "once installed", found(t, c, env))

	if got := text(t, env, ".zshrc"); got != "mine\n[ ! -r ~/.zshrc.local ] || . ~/.zshrc.local\n" {
		t.Errorf(".zshrc: %q", got)
	}
	before := text(t, env, ".zshrc.local")
	componenttest.Write(t, filepath.Join(env.Home, ".zshrc.local"), "alias a=b\n")
	expect(t, "without the line in .zshrc.local", found(t, c, env), zsh)
	restore(t, c, env)
	if got := text(t, env, ".zshrc.local"); got != "alias a=b\n"+before {
		t.Errorf(".zshrc.local: %q", got)
	}

	componenttest.Write(t, filepath.Join(env.Home, partsDir, "drift.zsh"), "an older macelium's\n")
	expect(t, "with an older part", found(t, c, env), "drift message | out of date in new zsh shells")
	restore(t, c, env)

	if err := os.Remove(filepath.Join(os.Getenv("UNITS"), "active")); err != nil {
		t.Fatal(err)
	}
	expect(t, "with the timer stopped", found(t, c, env), timer)
	restore(t, c, env)
	componenttest.Write(t, filepath.Join(env.Home, unitDir, timerUnit), "an older macelium's\n")
	expect(t, "with an older timer", found(t, c, env), "drift timer | out of date")
	restore(t, c, env)
	expect(t, "at the end", found(t, c, env))
}

func TestWhatIsInstalledFollowsWhereMaceliumIs(t *testing.T) {
	c, env := machine(t, "/bin/zsh", map[string]string{".bashrc": "mine\n", ".config/fish/config.fish": "mine\n"})
	restore(t, c, env)
	c.places = Places{Command: "elsewhere/macelium", Logs: "its/logs"}
	expect(t, "once macelium moved", found(t, c, env),
		"drift message | out of date in new zsh shells", "drift message | out of date in new bash shells",
		"drift message | out of date in new fish shells", "drift timer | out of date")
	restore(t, c, env)
	expect(t, "once installed again", found(t, c, env))
	for rel, home := range map[string]string{
		partsDir + "/drift.zsh": "~/", partsDir + "/drift.bash": "~/", partsDir + "/drift.fish": "~/",
		unitDir + "/" + serviceUnit: "%h/",
	} {
		got := text(t, env, rel)
		for _, want := range []string{home + "elsewhere/macelium", home + "its/logs/drift.log"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s doesn't name %s", rel, want)
			}
		}
		for _, stale := range []string{places.Command, places.Logs, "@"} {
			if strings.Contains(got, stale) {
				t.Errorf("%s has %s", rel, stale)
			}
		}
	}
}

func TestBashLoadsItInTheLoginFileItReads(t *testing.T) {
	c, env := machine(t, "/bin/bash", nil)
	restore(t, c, env)
	if got := text(t, env, ".profile"); got != "[ ! -r ~/.profile.local ] || . ~/.profile.local\n" {
		t.Errorf("the .profile created: %q", got)
	}
	expect(t, "with .profile", found(t, c, env))
	// As a run that writes the state repo's does before this component's Restore.
	componenttest.Write(t, filepath.Join(env.Home, ".bash_profile"), "new\n")
	expect(t, "with a .bash_profile since", found(t, c, env), "drift message | missing from new bash shells")
	restore(t, c, env)
	expect(t, "once put back", found(t, c, env))
	if got := text(t, env, ".bash_profile"); !strings.Contains(got, ".bash_profile.local") {
		t.Errorf(".bash_profile: %q", got)
	}
}

func TestFishLoadsItFromAFileOfItsOwn(t *testing.T) {
	c, env := machine(t, "/usr/bin/fish", nil)
	restore(t, c, env)
	expect(t, "once installed", found(t, c, env))
	if !strings.Contains(text(t, env, fishLoader), "source ~/"+partsDir+"/drift.fish") {
		t.Error("the loader doesn't source the part")
	}
	entries, err := os.ReadDir(env.Home)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".config" && e.Name() != ".local" {
			t.Errorf("wrote ~/%s", e.Name())
		}
	}
}

// Only the state repo can change a shared startup file, so its own item asks,
// and the message's is listed and can't be decided.
func TestASharedStartupFileIsLeftToTheStateRepo(t *testing.T) {
	c, env := machine(t, "/bin/zsh", map[string]string{".zshrc": "shared\n"})
	componenttest.Write(t, filepath.Join(env.Repo, ".zshrc"), "shared\n")
	restore(t, c, env)
	if got := text(t, env, ".zshrc"); got != "shared\n" {
		t.Errorf(".zshrc: %q", got)
	}
	expect(t, "with the part installed", found(t, c, env),
		"drift message | not loaded: ~/.zshrc doesn't load ~/.zshrc.local",
		"~/.zshrc | doesn't load ~/.zshrc.local")
	stuck, asked := c.check.Items[0], c.check.Items[1]
	if !stuck.Silent || componenttest.Offers(stuck) != "" {
		t.Errorf("the message's item: silent %v, offers %q", stuck.Silent, componenttest.Offers(stuck))
	}
	if asked.Silent || componenttest.Offers(asked) != "m" {
		t.Errorf("the file's item: silent %v, offers %q", asked.Silent, componenttest.Offers(asked))
	}

	const loads = "shared\n[ ! -r ~/.zshrc.local ] || . ~/.zshrc.local\n"
	componenttest.Write(t, filepath.Join(env.Repo, ".zshrc"), loads)
	componenttest.Write(t, filepath.Join(env.Home, ".zshrc"), loads)
	expect(t, "once it loads it", found(t, c, env))
}

// A folder in the way of ~/.zshrc.local, which even root can't write to.
func TestWhatCannotBeInstalledStopsNothingElse(t *testing.T) {
	c, env := machine(t, "/bin/zsh", map[string]string{".bashrc": "mine\n"})
	if err := os.Mkdir(filepath.Join(env.Home, ".zshrc.local"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := c.Restore(&componenttest.Executor{}, env, nil); err == nil || !strings.Contains(err.Error(), ".zshrc.local") {
		t.Errorf("the failure: %v", err)
	}
	if !strings.Contains(text(t, env, ".bashrc.local"), "drift.bash") {
		t.Error("bash's part isn't loaded")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("UNITS"), "active")); err != nil {
		t.Error("the timer isn't running")
	}
}

func TestWithNoSystemdSessionThereIsNoTimer(t *testing.T) {
	c, env := machine(t, "/bin/zsh", nil)
	if err := os.Remove(os.Getenv("UNITS")); err != nil {
		t.Fatal(err)
	}
	expect(t, "at first", found(t, c, env), "drift message | missing from new zsh shells")
	restore(t, c, env)
	expect(t, "once installed", found(t, c, env))
	if _, err := os.Stat(filepath.Join(env.Home, unitDir)); err == nil {
		t.Error("wrote the units")
	}
}

func TestARefusedLingerIsANote(t *testing.T) {
	c, env := machine(t, "/bin/zsh", nil)
	if x := restore(t, c, env); strings.Contains(x.Output.String(), "logged in") {
		t.Errorf("with lingering allowed: %s", x.Output.String())
	}
	t.Setenv("LINGER_STATUS", "1")
	if err := os.Remove(filepath.Join(os.Getenv("UNITS"), "active")); err != nil {
		t.Fatal(err)
	}
	x := restore(t, c, env)
	if out := x.Output.String(); !strings.Contains(out, "The drift check runs only while you're logged in. To run it always: ") || !strings.Contains(out, "sudo loginctl enable-linger ") {
		t.Errorf("the note: %s", out)
	}
	if len(x.Failure)+len(x.Warnings) > 0 {
		t.Errorf("failures %q, warnings %q", x.Failure, x.Warnings)
	}
}
