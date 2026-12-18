package dotfiles

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/history"
)

func TestReadFileTargetAndReadShown(t *testing.T) {
	home := t.TempDir()
	real := filepath.Join(home, "dotfiles", "zshrc")
	other := filepath.Join(home, "dotfiles", "other")
	link := filepath.Join(home, ".zshrc")
	componenttest.Write(t, real, "a=1\n")
	componenttest.Write(t, other, "a=1\n")
	if err := os.Chmod(real, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(other, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dotfiles/zshrc", link); err != nil {
		t.Fatal(err)
	}

	ft, err := readFileTarget(link)
	if err != nil {
		t.Fatalf("readFileTarget: %v", err)
	}
	if !ft.isLink || ft.linkTo != "dotfiles/zshrc" || ft.mode.Perm() != 0o600 || string(ft.data) != "a=1\n" {
		t.Fatalf("unexpected fileTarget: %+v", ft)
	}

	c := &Component{snapshot: map[string]string{link: stateOf(link)}}
	if !c.asShown(link) {
		t.Fatal("asShown false before any edit")
	}
	if data, why, err := c.readShown(link); err != nil || why != "" || string(data) != "a=1\n" {
		t.Fatalf("readShown: %q, why=%q, err=%v", data, why, err)
	}

	// Edit through the link.
	componenttest.Write(t, real, "a=2\n")
	if _, why, err := c.readShown(link); err != nil || why != editedSince {
		t.Fatalf("after edit through link: why=%q, err=%v", why, err)
	}

	// Restore contents, but point the link elsewhere (even with identical contents & mode).
	componenttest.Write(t, real, "a=1\n")
	if err := os.Chmod(real, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("dotfiles/other", link); err != nil {
		t.Fatal(err)
	}
	if _, why, err := c.readShown(link); err != nil || why != editedSince {
		t.Fatalf("after repointing link: why=%q, err=%v", why, err)
	}

	// Broken link and link to dir are not file targets.
	broken := filepath.Join(home, ".broken")
	if err := os.Symlink("missing", broken); err != nil {
		t.Fatal(err)
	}
	if _, err := readFileTarget(broken); err == nil {
		t.Error("expected error for broken symlink")
	}
	dirLink := filepath.Join(home, ".dirlink")
	if err := os.Symlink("dotfiles", dirLink); err != nil {
		t.Fatal(err)
	}
	if _, err := readFileTarget(dirLink); err == nil {
		t.Error("expected error for directory symlink")
	}
}

func TestInNixStore(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "nix-store")
	prev := nixStoreDir
	nixStoreDir = store
	t.Cleanup(func() { nixStoreDir = prev })

	real := filepath.Join(store, "abc-hm", "zshrc")
	componenttest.Write(t, real, "a=1\n")

	direct := filepath.Join(dir, "direct")
	if err := os.Symlink(real, direct); err != nil {
		t.Fatal(err)
	}
	if !inNixStore(direct) {
		t.Error("direct link into nixStoreDir not detected")
	}

	hop := filepath.Join(dir, "hop")
	if err := os.Symlink(direct, hop); err != nil {
		t.Fatal(err)
	}
	if !inNixStore(hop) {
		t.Error("chained link into nixStoreDir not detected")
	}

	profileDir := filepath.Join(dir, "profile")
	if err := os.Symlink(filepath.Join(store, "abc-hm"), profileDir); err != nil {
		t.Fatal(err)
	}
	viaDir := filepath.Join(dir, "via-dir")
	if err := os.Symlink(filepath.Join(profileDir, "zshrc"), viaDir); err != nil {
		t.Fatal(err)
	}
	if !inNixStore(viaDir) {
		t.Error("link through symlinked directory into nixStoreDir not detected")
	}

	normalTarget := filepath.Join(dir, "dots", "zshrc")
	componenttest.Write(t, normalTarget, "a=1\n")
	normal := filepath.Join(dir, "normal")
	if err := os.Symlink(normalTarget, normal); err != nil {
		t.Fatal(err)
	}
	if inNixStore(normal) {
		t.Error("normal link falsely flagged as nix store")
	}
}

func TestDifferingStatusLinesFiltersEqualLinks(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"equal", "diffMode", "diffContent", "symSource"} {
		p := filepath.Join(home, "dots", name)
		componenttest.Write(t, p, "hello\n")
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("dots/"+name, filepath.Join(home, "."+name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(home, "dots", "diffMode"), 0o600); err != nil {
		t.Fatal(err)
	}

	componenttest.Stub(t, "chezmoi", `case "$1" in
  dump)
    printf '{"%s":{"type":"file","perm":420},"%s":{"type":"file","perm":420},"%s":{"type":"file","perm":420},"%s":{"type":"symlink"}}\n' ".equal" ".diffMode" ".diffContent" ".symSource"
    ;;
  cat)
    case "$2" in
      */.equal) printf 'hello\n' ;;
      */.diffContent) printf 'other\n' ;;
    esac
    ;;
esac`)

	out := " M .equal\n M .diffMode\n M .diffContent\n M .symSource\nwarning: stale config\n"
	lines, notes, err := differingStatusLines(home, "", out, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantLines := []string{" M .diffMode", " M .diffContent", " M .symSource"}
	if !slices.Equal(lines, wantLines) {
		t.Errorf("lines = %q, want %q", lines, wantLines)
	}
	if !slices.Equal(notes, []string{"warning: stale config", ""}) {
		t.Errorf("notes = %q", notes)
	}
}

func TestAppendLinesReplacesSymlinkLocalFileAndHistoryRestoresIt(t *testing.T) {
	home := t.TempDir()
	realLocal := filepath.Join(home, "dots", "zshrc.local")
	componenttest.Write(t, realLocal, "export OLD=1\n")
	localLink := filepath.Join(home, ".zshrc.local")
	if err := os.Symlink("dots/zshrc.local", localLink); err != nil {
		t.Fatal(err)
	}

	stateDir := t.TempDir()
	rec := history.New(home, stateDir)
	if err := appendLines(rec, localLink, []string{"export SECRET=hunter2"}, true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(localLink)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Fatalf("localLink mode = %v, want regular 0600", info.Mode())
	}
	got, err := os.ReadFile(localLink)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "export OLD=1\nexport SECRET=hunter2\n" {
		t.Fatalf("localLink = %q", got)
	}
	orig, err := os.ReadFile(realLocal)
	if err != nil {
		t.Fatal(err)
	}
	if string(orig) != "export OLD=1\n" {
		t.Fatalf("original target modified: %q", orig)
	}

	// History saved the symlink and restores it.
	if _, err := rec.End(history.Status{State: history.Finished}); err != nil {
		t.Fatal(err)
	}
	runs, err := history.Runs(stateDir)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	copy := runs[0].CopyOf(".zshrc.local")
	if copy.Link || copy.Path == "" {
		t.Fatalf("copy of .zshrc.local = %+v, want the saved symlink", copy)
	}
	if err := history.Put(copy.Path, localLink); err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(localLink); err != nil || to != "dots/zshrc.local" {
		t.Fatalf("restored link = %q, err = %v", to, err)
	}
}

func TestMatchFilesFindsSymlinkToFile(t *testing.T) {
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, "dots", "a"), "x\n")
	componenttest.Write(t, filepath.Join(home, ".config", "app", "regular.conf"), "x\n")
	if err := os.Symlink("../../dots/a", filepath.Join(home, ".config", "app", "linked.conf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(home, ".config", "app", "broken.conf")); err != nil {
		t.Fatal(err)
	}
	env := &component.Env{Home: home}
	got := matchFiles(env, ".config/app/*.conf")
	slices.Sort(got)
	want := []string{".config/app/linked.conf", ".config/app/regular.conf"}
	if !slices.Equal(got, want) {
		t.Errorf("matchFiles = %q, want %q", got, want)
	}
}
