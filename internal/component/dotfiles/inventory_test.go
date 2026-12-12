package dotfiles

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
)

func TestInventoryClassifiesEachFileWithItsApp(t *testing.T) {
	home, repo, apps := t.TempDir(), t.TempDir(), t.TempDir()
	componenttest.Stub(t, "chezmoi", `case "$1 $2" in
	"status ") printf 'MM .zshrc\n A .config/one/settings\n M .zshrc.local\nwarning: a note\n' ;;
	"managed --include=files,symlinks") printf '.zshrc\n.vimrc\n.config/one/settings\n.zshrc.local\n.gitconfig.local\n' ;;
	esac`)
	for _, rel := range []string{".zshrc", ".vimrc", ".tmux.conf", ".inputrc", ".old", ".foo.local", ".bashrc.local", ".config/macelium/config"} {
		componenttest.Write(t, filepath.Join(home, rel), "x\n")
	}
	componenttest.Write(t, filepath.Join(repo, ListFile), "removed ~/.old\nadded ~/.foo.local\nadded ~/.bashrc.local\nadded ~/.config/macelium/config\n")
	componenttest.Write(t, filepath.Join(apps, "one", "targets"), "~/.config/one/settings\n")
	componenttest.Write(t, filepath.Join(apps, "one", "adopt"), "true\n")
	componenttest.Write(t, ignored.File(home), "file:.inputrc\n")
	why := func(string) string { return "" }
	env := &component.Env{Home: home, Repo: repo, Apps: apps, NeverShared: component.NeverShared{
		component.NewOwn(filepath.Join(home, ".config/macelium"), true, why),
		component.NewOwn(filepath.Join(home, ".zshrc.local"), false, why),
		component.NewOwn(filepath.Join(home, ".bashrc.local"), false, why),
		component.NewOwn(filepath.Join(home, ".gitconfig.local"), false, why),
	}}
	inv, err := Inventory(env)
	if err != nil {
		t.Fatal(err)
	}
	want := []File{
		{Rel: ".zshrc", Class: ClassManaged, Status: "MM", File: true},
		{Rel: ".config/one/settings", Class: ClassManaged, Status: " A", File: true, App: "one"},
		{Rel: ".vimrc", Class: ClassManaged, File: true},
		{Rel: ".inputrc", Class: ClassNew, File: true, Ignored: true},
		{Rel: ".tmux.conf", Class: ClassNew, File: true},
		{Rel: ".foo.local", Class: ClassNew, File: true},
		{Rel: ".old", Class: ClassUntracked, File: true},
	}
	if !slices.Equal(inv.Files, want) {
		t.Errorf("files\n%+v\nwant\n%+v", inv.Files, want)
	}
	if want := []string{".zshrc.local", ".gitconfig.local"}; !slices.Equal(inv.Held, want) {
		t.Errorf("held %q, want %q", inv.Held, want)
	}
	if want := []string{"warning: a note"}; !slices.Equal(inv.Notes, want) {
		t.Errorf("notes %q, want %q", inv.Notes, want)
	}
}
