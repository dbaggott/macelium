package syncrecord

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/paths"
)

// A record comes back as written, keyed by path whatever the letter case where
// case is ignored.
func TestARecordComesBackAsWritten(t *testing.T) {
	was := paths.SetIgnoreCase(true)
	t.Cleanup(func() { paths.SetIgnoreCase(was) })
	dir := filepath.Join(t.TempDir(), "state")
	r := Read(dir)
	r.Set("/home/.zshrc", Entry{Commit: "c1", Hash: "644:aa"})
	r.Set("/home/.config", Entry{Commit: "c1"})
	r.Set("/home/.vimrc", Entry{Commit: "c0", Hash: "644:bb"})
	r.Delete("/home/.vimrc")
	if err := r.Write(dir); err != nil {
		t.Fatal(err)
	}
	got := Read(dir)
	if want := []string{"/home/.config", "/home/.zshrc"}; !slices.Equal(got.Paths(), want) {
		t.Errorf("paths %q, want %q", got.Paths(), want)
	}
	if e, ok := got.Get("/HOME/.ZSHRC"); !ok || e != (Entry{Commit: "c1", Hash: "644:aa"}) {
		t.Errorf("~/.zshrc: %+v, %v", e, ok)
	}
	if e, ok := got.Get("/home/.config"); !ok || e != (Entry{Commit: "c1"}) {
		t.Errorf("~/.config: %+v, %v", e, ok)
	}
	if info, err := os.Stat(File(dir)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v, err %v", info, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left beside it: %v", entries)
	}
}

// A file whose name holds a newline has no entry, and the rest are kept.
func TestAPathALineCannotHoldIsNotWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	r := New()
	r.Set("/home/.zshrc", Entry{Commit: "c1", Hash: "644:aa"})
	r.Set("/home/a\nb", Entry{Commit: "c1", Hash: "644:bb"})
	if err := r.Write(dir); err != nil {
		t.Fatal(err)
	}
	if got, want := Read(dir).Paths(), []string{"/home/.zshrc"}; !slices.Equal(got, want) {
		t.Errorf("paths %q, want %q", got, want)
	}
}

// A record that is absent, or can't be parsed in any part, is empty.
func TestARecordThatCannotBeReadIsEmpty(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"absent":          "",
		"another format":  "macelium sync record 2\nc\t644:aa\t/home/.zshrc\n",
		"a bad line":      header + "\nc\t644:aa\t/home/.zshrc\nnot a line\n",
		"a relative path": header + "\nc\t644:aa\t.zshrc\n",
	} {
		_ = os.Remove(File(dir))
		if text != "" {
			if err := os.WriteFile(File(dir), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if paths := Read(dir).Paths(); len(paths) != 0 {
			t.Errorf("%s: %q", name, paths)
		}
	}
	if paths := Read("").Paths(); len(paths) != 0 {
		t.Errorf("no state directory: %q", paths)
	}
}

// A file's hash has its mode and its contents', a symlink's where it leads,
// and a folder's nothing; what isn't there has none.
func TestHash(t *testing.T) {
	dir := t.TempDir()
	file, link, folder := filepath.Join(dir, "file"), filepath.Join(dir, "link"), filepath.Join(dir, "folder")
	if err := os.WriteFile(file, []byte("x\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("file", link); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if h, ok := Hash(file); !ok || h != "755:"+Of([]byte("x\n")) || Contents(h) != Of([]byte("x\n")) {
		t.Errorf("file: %q, %v", h, ok)
	}
	if h, ok := Hash(link); !ok || h != "symlink:"+Of([]byte("file")) || Contents(h) != "" {
		t.Errorf("symlink: %q, %v", h, ok)
	}
	if h, ok := Hash(folder); !ok || h != "" || Contents(h) != "" {
		t.Errorf("folder: %q, %v", h, ok)
	}
	if h, ok := Hash(filepath.Join(dir, "absent")); ok {
		t.Errorf("absent: %q", h)
	}
}
