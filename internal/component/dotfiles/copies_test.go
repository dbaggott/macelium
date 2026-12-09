package dotfiles

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestSaveCopiesOfAFolderCanBeDeleted(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, StateDir: filepath.Join(home, "state")}
	locked, pipe := filepath.Join(home, "dir/locked"), filepath.Join(home, "dir/pipe")
	componenttest.Write(t, locked, "x")
	if err := unix.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Chflags(locked, undeletable); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Chflags(locked, 0) })
	copies, failed := saveCopies(env, []string{locked, filepath.Join(home, "dir")})
	if copies.Files != 1 || len(failed) != 0 {
		t.Fatalf("saved %d files, failed %v", copies.Files, failed)
	}
	if got, _ := os.ReadFile(filepath.Join(copies.Folder, "dir/locked")); string(got) != "x" {
		t.Errorf("the copy holds %q", got)
	}
	if err := os.RemoveAll(copies.Folder); err != nil {
		t.Error(err)
	}
}

func TestSaveCopiesRefusesTheFolderTheyAreIn(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, StateDir: filepath.Join(home, ".local/state/macelium")}
	local := filepath.Join(home, ".local")
	componenttest.Write(t, filepath.Join(local, "file"), "x")
	copies, failed := saveCopies(env, []string{local})
	if copies.Files != 0 || failed.why(filepath.Join(local, "file")) == nil || failed.why(local+"x") != nil {
		t.Errorf("saved %d files, failed %v", copies.Files, failed)
	}
}

func TestCopyBytesKeepsTheMode(t *testing.T) {
	from, to := filepath.Join(t.TempDir(), "from"), filepath.Join(t.TempDir(), "to")
	componenttest.Write(t, from, "x")
	if err := os.Chmod(from, 0o540); err != nil {
		t.Fatal(err)
	}
	if err := copyBytes(from, to); err != nil {
		t.Fatal(err)
	}
	if stateOf(to) != stateOf(from) {
		t.Errorf("copied as %s, from %s", stateOf(to), stateOf(from))
	}
}
