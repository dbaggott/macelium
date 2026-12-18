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
	if !ft.isLink() || ft.linkTo != "dotfiles/zshrc" || ft.mode.Perm() != 0o600 || string(ft.data) != "a=1\n" {
		t.Fatalf("unexpected fileTarget: %+v", ft)
	}

	c := &Component{}
	c.snapshot = map[string]string{link: c.shownState(link)}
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
	store := useNixStore(t)
	dir := filepath.Dir(store)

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
		t.Error("link into nixStoreDir through another link not detected")
	}

	relative := filepath.Join(store, "..", "relative")
	if err := os.Symlink("nix-store/abc-hm/zshrc", relative); err != nil {
		t.Fatal(err)
	}
	if !inNixStore(relative) {
		t.Error("relative link into nixStoreDir not detected")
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

// useNixStore points nixStoreDir at a folder of its own for the test.
func useNixStore(t *testing.T) string {
	store := filepath.Join(t.TempDir(), "nix-store")
	prev := nixStoreDir
	nixStoreDir = store
	t.Cleanup(func() { nixStoreDir = prev })
	return store
}

func TestKindOf(t *testing.T) {
	store := useNixStore(t)
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, "dots", "a"), "x\n")
	componenttest.Write(t, filepath.Join(store, "abc-hm", "a"), "x\n")
	if err := os.MkdirAll(filepath.Join(store, "abc-hm", "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, to := range map[string]string{
		"linked":      "dots/a",
		"broken":      "missing",
		"folder-link": "dots",
		"store":       filepath.Join(store, "abc-hm", "a"),
		"store-dir":   filepath.Join(store, "abc-hm", "dir"),
	} {
		if err := os.Symlink(to, filepath.Join(home, name)); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]targetKind{
		"dots/a": regularTarget, "dots": notFile, "absent": notFile,
		"linked": linkedTarget, "broken": notFile, "folder-link": notFile,
		"store": linkedTarget, "store-dir": notFile,
	} {
		if got := kindOf(filepath.Join(home, name)); got != want {
			t.Errorf("kindOf(%s) = %d, want %d", name, got, want)
		}
		if got := adoptable(filepath.Join(home, name)); got != (want == regularTarget || want == linkedTarget) {
			t.Errorf("adoptable(%s) = %v", name, got)
		}
	}
	if ft, err := readFileTarget(filepath.Join(home, "store")); err != nil || ft.kind != linkedTarget || string(ft.data) != "x\n" {
		t.Errorf("readFileTarget of a store link = %+v, %v, want it read through as linkedTarget", ft, err)
	}
}

func TestAppendLinesAdoptsALocalFileLinkedIntoTheNixStore(t *testing.T) {
	store := useNixStore(t)
	home := t.TempDir()
	inStore := filepath.Join(store, "abc-hm", "zshrc.local")
	componenttest.Write(t, inStore, "export HM=1\n")
	if err := os.Chmod(inStore, 0o444); err != nil {
		t.Fatal(err)
	}
	localLink := filepath.Join(home, ".zshrc.local")
	if err := os.Symlink(inStore, localLink); err != nil {
		t.Fatal(err)
	}
	rec := history.New(home, t.TempDir())
	if err := appendLines(rec, localLink, []string{"export SECRET=1"}, true); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(localLink)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		t.Errorf("the .local file = %v, %v, want a regular file at mode 600", info.Mode(), err)
	}
	if got, _ := os.ReadFile(localLink); string(got) != "export HM=1\nexport SECRET=1\n" {
		t.Errorf("the .local file = %q", got)
	}
	if got, _ := os.ReadFile(inStore); string(got) != "export HM=1\n" {
		t.Errorf("the store file = %q", got)
	}
}

func TestMatchFilesFindsSymlinksToFilesInTheNixStoreToo(t *testing.T) {
	store := useNixStore(t)
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, "dots", "a"), "x\n")
	componenttest.Write(t, filepath.Join(store, "abc-hm", "app.conf"), "x\n")
	componenttest.Write(t, filepath.Join(home, ".config", "app", "regular.conf"), "x\n")
	if err := os.Symlink(filepath.Join(store, "abc-hm", "app.conf"), filepath.Join(home, ".config", "app", "store.conf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../dots/a", filepath.Join(home, ".config", "app", "linked.conf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(home, ".config", "app", "broken.conf")); err != nil {
		t.Fatal(err)
	}
	env := &component.Env{Home: home}
	got := matchFiles(env, ".config/app/*.conf")
	slices.Sort(got)
	want := []string{".config/app/linked.conf", ".config/app/regular.conf", ".config/app/store.conf"}
	if !slices.Equal(got, want) {
		t.Errorf("matchFiles = %q, want %q", got, want)
	}
}

func TestShownStateReadsThroughOnlyALinkTheStateRepoDoesNotGive(t *testing.T) {
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, "dotfiles", "zshrc"), "a=1\n")
	link := filepath.Join(home, ".zshrc")
	if err := os.Symlink("dotfiles/zshrc", link); err != nil {
		t.Fatal(err)
	}
	c := &Component{}
	if got := c.shownState(link); !isLinked(got) {
		t.Errorf("shownState of a link to a file = %q, want its file's state", got)
	}
	c.repoLinks = map[string]bool{link: true}
	if got, want := c.shownState(link), stateOf(link); got != want {
		t.Errorf("shownState of the state repo's own link = %q, want %q", got, want)
	}
}

func TestNotRepeatedLeavesOutALinkToAFileManagedOrFound(t *testing.T) {
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, ".config", "zsh", "zshrc"), "a=1\n")
	componenttest.Write(t, filepath.Join(home, ".config", "app", "one.conf"), "one\n")
	componenttest.Write(t, filepath.Join(home, "dotfiles", "vimrc"), "set nu\n")
	for link, to := range map[string]string{
		".zshrc":                ".config/zsh/zshrc",
		".config/app/link.conf": "one.conf",
		".vimrc":                "dotfiles/vimrc",
	} {
		if err := os.Symlink(to, filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
	}
	got := notRepeated(home, []string{".zshrc", ".config/app/one.conf", ".config/app/link.conf", ".vimrc"}, []string{".config/zsh/zshrc"})
	if want := []string{".config/app/one.conf", ".vimrc"}; !slices.Equal(got, want) {
		t.Errorf("notRepeated = %q, want %q", got, want)
	}
}
