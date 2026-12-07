package dotfiles

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
)

func TestItemsCarryEveryField(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `[ "$1" != status ] || printf 'MM .zshrc\n A .config/new\n R .chezmoiscripts/run.sh\nwarning: config file template has changed, run chezmoi init to regenerate config file\n'`)
	repo := t.TempDir()
	componenttest.Write(t, repo+"/.chezmoiroot", "home\n")
	source := repo + "/home"
	c := New()
	c.Check(&component.Env{Repo: repo}, false)
	want := []struct {
		kind    component.Kind
		key     string
		restore bool
	}{
		{component.Modified, "dotfile:~/.zshrc", true},
		{component.Missing, "dotfile:~/.config/new", true},
		{component.Pending, "dotfile:~/.chezmoiscripts/run.sh", true},
		{component.Modified, "dotfile:chezmoi-config", true},
	}
	items := componenttest.Items(c)
	if len(items) != len(want) {
		t.Fatalf("items %+v", items)
	}
	for i, w := range want {
		componenttest.AssertItem(t, items[i], "dotfiles", w.kind)
		if items[i].Key != w.key || strings.HasPrefix(componenttest.Offers(items[i]), "r") != w.restore || items[i].Source != source {
			t.Errorf("item %+v, want %+v", items[i], w)
		}
	}
	if _, ok := reconcile.Update(items[3]); !items[3].Prompts || ok {
		t.Errorf("the stale config's restore is left to be asked about on its own: %+v", items[3])
	}
	if items[0].Current != "edited since chezmoi last wrote it" || items[0].Declared != "to be changed" {
		t.Errorf("item %+v", items[0])
	}
}

func TestSourceKind(t *testing.T) {
	dir := t.TempDir()
	for name, want := range map[string]kind{
		"dot_zshrc":                plainFile,
		"private_dot_netrc":        plainFile,
		"dot_notes.tmpl.literal":   plainFile,
		"dot_greeting.tmpl":        editedFile,
		"modify_dot_settings.json": editedFile,
		"encrypted_dot_secret.age": otherSource,
		"create_dot_once":          otherSource,
		"symlink_dot_link":         otherSource,
		"run_setup.sh":             otherSource,
	} {
		componenttest.Write(t, dir+"/"+name, "x\n")
		if got := sourceKind(dir + "/" + name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	if got := sourceKind(dir + "/dot_external"); got != otherSource {
		t.Errorf("a source naming no file: %v", got)
	}
	if got := sourceKind(dir); got != otherSource {
		t.Errorf("a directory: %v", got)
	}
}

func TestAddedLines(t *testing.T) {
	for _, tc := range []struct {
		name, target, source, text string
		want                       []string
		ok                         bool
	}{
		{"added", ".zshrc", "a\nb\n", "a\nx\nb\ny\n", []string{"x", "y"}, true},
		{"removed", ".zshrc", "a\nb\n", "a\nx\n", []string{"x", "b"}, false},
		{"unchanged", ".zshrc", "a\n", "a\n", nil, false},
		{"gitconfig section", ".gitconfig", "[user]\n\tname = me\n[core]\n", "[user]\n\tname = me\n\temail = e\n[core]\n", []string{"[user]", "\temail = e"}, true},
		{"gitconfig before any section", ".gitconfig", "[user]\n", "x = 1\n[user]\n", nil, false},
		{"gitconfig new section", ".gitconfig", "[user]\n", "[user]\n[alias]\n\tst = status\n", []string{"[alias]", "\tst = status"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			componenttest.Write(t, home+"/"+tc.target, tc.text)
			componenttest.Write(t, home+"/source", tc.source)
			item := component.Item{Key: "dotfile:~/" + tc.target, Source: home + "/source"}
			got, ok := addedLines(&component.Env{Home: home}, item)
			if ok != tc.ok || (ok && !slices.Equal(got, tc.want)) {
				t.Errorf("got %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestKeepingLinesOnThisMacPutsTheCompanionBackWhenTheRestoreFails(t *testing.T) {
	for name, before := range map[string]*string{"existing": ptr("export OLD=1\n"), "new": nil} {
		t.Run(name, func(t *testing.T) {
			componenttest.Stub(t, "chezmoi", "exit 1")
			home := t.TempDir()
			componenttest.Write(t, home+"/.zshrc", "shared\nsource ~/.zshrc.local\nexport A=1\n")
			componenttest.Write(t, home+"/source", "shared\nsource ~/.zshrc.local\n")
			if before != nil {
				componenttest.Write(t, home+"/.zshrc.local", *before)
			}
			item := component.Item{Key: "dotfile:~/.zshrc", Source: home + "/source"}
			c, env, x := New().(*Component), &component.Env{Home: home}, &componenttest.Executor{}
			if written, _, err := c.Record(x, env, moving(item)); err != nil || len(written) != 1 {
				t.Fatalf("written %v, err %v", written, err)
			}
			c.FinishAdopting(x, env, moving(item))
			if len(x.Failure) != 1 {
				t.Errorf("failed %q", x.Failure)
			}
			got, rerr := os.ReadFile(home + "/.zshrc.local")
			switch {
			case before == nil && !errors.Is(rerr, os.ErrNotExist):
				t.Errorf("the companion it created is still there: %q", got)
			case before != nil && string(got) != *before:
				t.Errorf("the companion is %q, want %q", got, *before)
			}
		})
	}
}

func TestFinishAdoptingLeavesATargetEditedSinceItsLinesWereMoved(t *testing.T) {
	componenttest.Stub(t, "chezmoi", "exit 0")
	home := t.TempDir()
	componenttest.Write(t, home+"/.zshrc", "source ~/.zshrc.local\nexport A=1\n")
	componenttest.Write(t, home+"/source", "source ~/.zshrc.local\n")
	item := component.Item{Key: "dotfile:~/.zshrc", Source: home + "/source"}
	c, env, x := New().(*Component), &component.Env{Home: home}, &componenttest.Executor{}
	if _, _, err := c.Record(x, env, moving(item)); err != nil {
		t.Fatal(err)
	}
	componenttest.Write(t, home+"/.zshrc", "source ~/.zshrc.local\nexport A=1\nexport NEW=1\n")
	c.FinishAdopting(x, env, moving(item))
	if len(x.Failure) != 1 || !strings.Contains(x.Failure[0], editedMeanwhile) {
		t.Errorf("failed %q", x.Failure)
	}
	if _, err := os.Stat(home + "/.zshrc.local"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the companion stays: %v", err)
	}
}

// A run that stopped before writing the target leaves its lines in both.
func TestKeepingLinesOnThisMacAddsNoLinesTheCompanionEndsWith(t *testing.T) {
	home := t.TempDir()
	componenttest.Write(t, home+"/.zshrc", "source ~/.zshrc.local\nexport A=1\n")
	componenttest.Write(t, home+"/source", "source ~/.zshrc.local\n")
	item := component.Item{Key: "dotfile:~/.zshrc", Source: home + "/source"}
	for range 2 {
		if _, _, err := New().(*Component).Record(nil, &component.Env{Home: home}, moving(item)); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(home + "/.zshrc.local"); string(got) != "export A=1\n" {
		t.Errorf("the companion is %q", got)
	}
}

func ptr(s string) *string { return &s }

func TestDeployedKeepsOnlyManagedTargetsOfPathsUnderTheSourceDirectory(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	componenttest.Write(t, filepath.Join(root, ".chezmoiroot"), "home\n")
	componenttest.Stub(t, "chezmoi", `echo "$*" >>"`+root+`/calls"
case $1 in
target-path) shift; for s in "$@"; do echo "`+home+`/${s#`+root+`/home/}" | sed 's/dot_/./'; done ;;
managed) printf '.config\n.config/mise\n.config/mise/config.toml\n' ;;
esac`)
	for _, p := range []string{"Brewfile", "home/.chezmoidata.toml", "home/dot_config/mise/config.toml", "macos.sh"} {
		componenttest.Write(t, filepath.Join(root, p), "x\n")
	}
	// home/dot_gone is a source the change set deleted.
	got, err := Deployed(&component.Env{Home: home}, root, []string{"Brewfile", "home/.chezmoidata.toml", "home/dot_config/mise/config.toml", "home/dot_gone", "macos.sh"})
	want := []string{filepath.Join(home, ".config/mise/config.toml")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Deployed = %v, %v; want %v", got, err, want)
	}
	calls, _ := os.ReadFile(filepath.Join(root, "calls"))
	if want := "target-path " + root + "/home/.chezmoidata.toml " + root + "/home/dot_config/mise/config.toml\nmanaged\n"; string(calls) != want {
		t.Errorf("calls %q, want %q", calls, want)
	}
}

func TestDeployedRunsNoChezmoiForNoPathUnderTheSourceDirectory(t *testing.T) {
	root := t.TempDir()
	componenttest.Write(t, filepath.Join(root, ".chezmoiroot"), "home\n")
	componenttest.Stub(t, "chezmoi", "exit 1")
	if got, err := Deployed(&component.Env{Home: t.TempDir()}, root, []string{"Brewfile", "apps/x/adopt"}); err != nil || got != nil {
		t.Errorf("Deployed = %v, %v", got, err)
	}
}

func TestFilesCompareWithThoseThatMatchAndAllowIgnoringAFile(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `case "$1" in status) printf 'MM .zshrc\n D .old\n R run.sh\n' ;; managed) printf '.zshrc\n.vimrc\n' ;; esac`)
	c := New()
	c.Check(&component.Env{Repo: t.TempDir()}, false)
	check := c.Checks()[0]
	want := map[string]bool{"dotfile:~/.zshrc": false, "dotfile:~/.old": false, "dotfile:~/.vimrc": true}
	if len(check.Compared) != len(want) || len(check.Jobs) != 1 || check.Jobs[0].ID != "dotfile:~/run.sh" {
		t.Fatalf("%+v", check)
	}
	for _, item := range check.Compared {
		if item.Reconciled != want[item.ID] || item.Allows(component.RepoAsIs, component.MacIgnore) != (item.ID != "dotfile:~/.old") {
			t.Errorf("%+v", item)
		}
	}
	if costs := check.Compared[0].Costs(component.RepoAsIs, component.MacFollow); len(costs) != 1 || costs[0] != component.CostMacEdits {
		t.Errorf("costs %v", costs)
	}
}

// moving is item, decided to keep on this Mac only.
func moving(item component.Item) []component.Decision {
	return []component.Decision{componenttest.Decided(reconcile.Local, item, &component.Entry{}, &component.Entry{})}
}
