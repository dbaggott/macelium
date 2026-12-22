package dotfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// editedSinceSynced returns the env of a home where the file rel was edited
// since it was last synced at repo's HEAD, which it makes a git repo of.
func editedSinceSynced(t *testing.T, repo, rel string) *component.Env {
	t.Helper()
	home := t.TempDir()
	env := &component.Env{Home: home, Repo: repo, StateDir: filepath.Join(home, "state")}
	componenttest.Write(t, filepath.Join(home, rel), "edited\n")
	git(t, repo, "init", "-q")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "synced")
	record := syncrecord.New()
	record.Set(filepath.Join(home, rel), syncrecord.Entry{Commit: headOf(t, repo), Hash: "644:" + syncrecord.Of([]byte("synced\n"))})
	if err := record.Write(env.StateDir); err != nil {
		t.Fatal(err)
	}
	return env
}

func TestItemsCarryEveryField(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `[ "$*" != managed ] || printf '.zshrc\n.config/new\n.chezmoiscripts/run.sh\n'
[ "$1" != status ] || printf 'MM .zshrc\n A .config/new\n R .chezmoiscripts/run.sh\nwarning: config file template has changed, run chezmoi init to regenerate config file\n'`)
	repo := t.TempDir()
	componenttest.Write(t, repo+"/.chezmoiroot", "home\n")
	source := repo + "/home"
	env := editedSinceSynced(t, repo, ".zshrc")
	c := New()
	c.Check(env, false)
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
	if items[0].Current != "edited since it was last synced" || items[0].Declared != "to be changed" {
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
			componenttest.Write(t, home+"/source", tc.source)
			item := component.Item{Key: "dotfile:~/" + tc.target, Source: home + "/source"}
			got, ok := addedLines(localOf(tc.target).syntax, []byte(tc.text), item)
			if ok != tc.ok || (ok && !slices.Equal(got, tc.want)) {
				t.Errorf("got %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// A run that stopped before writing the target leaves its lines in both.
func TestKeepingLinesOnThisMacAddsNoLinesTheCompanionHas(t *testing.T) {
	home := t.TempDir()
	componenttest.Write(t, home+"/.zshrc", "source ~/.zshrc.local\nexport A=1\n")
	componenttest.Write(t, home+"/source", "source ~/.zshrc.local\n")
	item := component.Item{Key: "dotfile:~/.zshrc", Source: home + "/source"}
	componenttest.Write(t, home+"/.zshrc.local", "export A=1\nexport LATER=1\n")
	c := New().(*Component)
	c.snapshot = map[string]string{home + "/.zshrc": stateOf(home + "/.zshrc")}
	if _, _, err := c.Record(&componenttest.Executor{}, &component.Env{Home: home}, moving(item)); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(home + "/.zshrc.local"); string(got) != "export A=1\nexport LATER=1\n" {
		t.Errorf("the companion is %q", got)
	}
}

func TestFilesCompareWithThoseThatMatchAndAllowIgnoringAFile(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `case "$1" in status) printf 'MM .zshrc\n D .old\n R run.sh\n' ;; managed) printf '.zshrc\n.vimrc\n' ;; esac`)
	env := editedSinceSynced(t, t.TempDir(), ".zshrc")
	c := New()
	c.Check(env, false)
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
