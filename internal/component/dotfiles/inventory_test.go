package dotfiles

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

func TestInventoryClassifiesEachFileWithItsApp(t *testing.T) {
	home, repo, apps := t.TempDir(), t.TempDir(), t.TempDir()
	componenttest.Stub(t, "chezmoi", `case "$1 $2" in
	"status --recursive=false") printf 'MM .zshrc\n A .config/one/settings\n M .zshrc.local\nM  .vimrc\n M .bashrc\nwarning: a note\n' ;;
	"managed "|"managed --include=files,symlinks") printf '.zshrc\n.vimrc\n.bashrc\n.config/one/settings\n.zshrc.local\n.gitconfig.local\n' ;;
	esac`)
	for _, rel := range []string{".zshrc", ".vimrc", ".bashrc", ".tmux.conf", ".inputrc", ".old", ".never", ".foo.local", ".bashrc.local", ".config/macelium/config"} {
		componenttest.Write(t, filepath.Join(home, rel), "x\n")
	}
	componenttest.Write(t, filepath.Join(repo, ListFile), "removed ~/.old\nremoved ~/.never\nadded ~/.foo.local\nadded ~/.bashrc.local\nadded ~/.config/macelium/config\n")
	// .zshrc was edited since it was synced, .old and .gone were synced and
	// are no longer in the state repo, and .gone is gone from this Mac too.
	// .tmux.conf was synced at a commit HEAD does not reach, of a history
	// rewritten since, so it has no entry.
	git(t, repo, "init", "-q")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "rewritten")
	rewritten := headOf(t, repo)
	git(t, repo, "commit", "-q", "--amend", "--allow-empty", "-m", "synced")
	state := filepath.Join(home, "state")
	record := syncrecord.Read(state)
	for _, rel := range []string{".zshrc", ".old", ".gone"} {
		record.Set(filepath.Join(home, rel), syncrecord.Entry{Commit: headOf(t, repo), Hash: "644:" + syncrecord.Of([]byte("synced\n"))})
	}
	record.Set(filepath.Join(home, ".tmux.conf"), syncrecord.Entry{Commit: rewritten, Hash: "644:" + syncrecord.Of([]byte("x\n"))})
	if err := record.Write(state); err != nil {
		t.Fatal(err)
	}
	componenttest.Write(t, filepath.Join(apps, "one", "targets"), "~/.config/one/settings\n")
	componenttest.Write(t, filepath.Join(apps, "one", "adopt"), "true\n")
	componenttest.Write(t, ignored.File(home), "file:.inputrc\n")
	why := func(string) string { return "" }
	env := &component.Env{Home: home, Repo: repo, Apps: apps, StateDir: state, NeverShared: component.NeverShared{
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
		{Rel: ".bashrc", Class: ClassManaged, Status: " M", File: true, Unwritten: true},
		{Rel: ".vimrc", Class: ClassManaged, File: true},
		{Rel: ".old", Class: ClassDropped, File: true, AddBack: true},
		{Rel: ".inputrc", Class: ClassNew, File: true, Ignored: true},
		{Rel: ".tmux.conf", Class: ClassNew, File: true},
		{Rel: ".foo.local", Class: ClassNew, File: true},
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
