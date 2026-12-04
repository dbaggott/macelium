package dotfiles

import (
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestItemsCarryEveryField(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `[ "$1" = status ] && printf 'MM .zshrc\n A .config/new\n R .chezmoiscripts/run.sh\nwarning: config file template has changed, run chezmoi init to regenerate config file\n'`)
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
		if items[i].Key != w.key || items[i].Offers(component.Restore) != w.restore || items[i].Source != source {
			t.Errorf("item %+v, want %+v", items[i], w)
		}
	}
	if !items[3].Prompts || items[3].Decided() {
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

func TestAdoptLocalPutsTheCompanionBackWhenTheRestoreFails(t *testing.T) {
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
			written, _, err := New().(*Component).AdoptLocal(&componenttest.Executor{}, &component.Env{Home: home}, []component.Item{item})
			if err == nil || len(written) != 0 {
				t.Fatalf("written %v, err %v", written, err)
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

func ptr(s string) *string { return &s }
