package dotfiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

const synced = "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n"

// mergeSetup writes a target edited to mac and its source edited to repo,
// both from synced, with synced kept as the target's base and recorded as
// what chezmoi last wrote.
func mergeSetup(t *testing.T, mac, repo string) (*Component, *component.Env, component.Item) {
	t.Helper()
	home, checkout := t.TempDir(), t.TempDir()
	env := &component.Env{Home: home, Repo: checkout, StateDir: filepath.Join(home, ".local/state/macelium")}
	target, source := filepath.Join(home, ".plain"), filepath.Join(checkout, "dot_plain")
	componenttest.Write(t, target, mac)
	componenttest.Write(t, source, repo)
	base, _ := basePath(env, target)
	if err := writePrivate(base, []byte(synced)); err != nil {
		t.Fatal(err)
	}
	c := &Component{written: map[string]string{target: hashOf([]byte(synced))}}
	return c, env, component.Item{Key: "dotfile:~/.plain", Target: target, Source: source}
}

func TestMergeWritesBothSidesEditsAndUndoPutsTheTargetBack(t *testing.T) {
	mac := "one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n"
	c, env, item := mergeSetup(t, mac, "one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\n")
	merged, refused, undo, err := c.Merge(env, []component.Item{item})
	if err != nil || len(merged) != 1 || len(refused) != 0 {
		t.Fatalf("merged %v, refused %v, err %v", merged, refused, err)
	}
	if got, _ := os.ReadFile(item.Target); string(got) != "one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\n" {
		t.Errorf("the target: %q", got)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(item.Target); string(got) != mac {
		t.Errorf("the target after undo: %q", got)
	}
}

func TestMergeRefusesOverlappingEditsAndAStaleBase(t *testing.T) {
	mac := "one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n"
	c, env, item := mergeSetup(t, mac, "one\ntheirs\nthree\nfour\nfive\nsix\nseven\neight\n")
	if merged, refused, _, err := c.Merge(env, []component.Item{item}); err != nil || len(merged) != 0 || len(refused) != 1 {
		t.Errorf("overlapping: merged %v, refused %v, err %v", merged, refused, err)
	}
	c, env, item = mergeSetup(t, mac, "one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\n")
	c.written[item.Target] = "0000"
	if merged, refused, _, err := c.Merge(env, []component.Item{item}); err != nil || len(merged) != 0 || len(refused) != 1 {
		t.Errorf("stale: merged %v, refused %v, err %v", merged, refused, err)
	}
	if got, _ := os.ReadFile(item.Target); string(got) != mac {
		t.Errorf("a refused target changed: %q", got)
	}
}

// A merge that is the source as it is stays on this Mac on undo: it holds
// both sides' edits, and adopting it changes nothing.
func TestMergeUndoKeepsAMergeThatIsTheSource(t *testing.T) {
	repo := "one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\n"
	c, env, item := mergeSetup(t, "one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n", repo)
	_, _, undo, err := c.Merge(env, []component.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := undo(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(item.Target); string(got) != repo {
		t.Errorf("the target after undo: %q", got)
	}
}

// Edits git merge-file cannot merge, as in a binary file, are an error,
// not an overlap.
func TestMergeTellsAnErrorFromAnOverlap(t *testing.T) {
	dir := t.TempDir()
	componenttest.Write(t, dir+"/base", "a\x00b\n")
	componenttest.Write(t, dir+"/mac", "a\x00c\n")
	componenttest.Write(t, dir+"/repo", "a\x00d\n")
	if _, conflicts, err := merge(dir+"/base", dir+"/mac", dir+"/repo"); err == nil || conflicts != 0 {
		t.Errorf("binary: %d conflicts, err %v", conflicts, err)
	}
	componenttest.Write(t, dir+"/base", "a\n")
	componenttest.Write(t, dir+"/mac", "b\n")
	componenttest.Write(t, dir+"/repo", "c\n")
	if _, conflicts, err := merge(dir+"/base", dir+"/mac", dir+"/repo"); err != nil || conflicts != 1 {
		t.Errorf("overlap: %d conflicts, err %v", conflicts, err)
	}
}

// A current base is kept as it is, and the base of a target whose source
// is no longer a plain file, or that chezmoi no longer manages, is removed.
func TestCaptureBasesRemovesTheBasesOfTargetsNoLongerPlainFiles(t *testing.T) {
	c, env, item := mergeSetup(t, synced, synced)
	secret, gone := filepath.Join(env.Home, ".secret"), filepath.Join(env.Home, ".gone")
	encrypted := filepath.Join(env.Repo, "encrypted_dot_secret.age")
	componenttest.Write(t, encrypted, "x")
	for _, target := range []string{secret, gone} {
		path, _ := basePath(env, target)
		if err := writePrivate(path, []byte("secret\n")); err != nil {
			t.Fatal(err)
		}
	}
	componenttest.Stub(t, "chezmoi", `printf '{".plain": {"absolute": "`+item.Target+`", "sourceAbsolute": "`+item.Source+`"}, ".secret": {"absolute": "`+secret+`", "sourceAbsolute": "`+encrypted+`"}}'`)
	captureBases(env, c.written)
	if _, ok := validBase(env, item.Target, c.written[item.Target]); !ok {
		t.Errorf("the plain file's base is gone")
	}
	for _, target := range []string{secret, gone} {
		if path, _ := basePath(env, target); fileExists(path) {
			t.Errorf("%s's base is kept", target)
		}
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestDiffFilesKeepsTheHunksAndCountsTheLines(t *testing.T) {
	dir := t.TempDir()
	componenttest.Write(t, dir+"/a", "one\ntwo\n")
	componenttest.Write(t, dir+"/b", "one\nTWO\nthree\n")
	d, err := diffFiles(dir+"/a", dir+"/b")
	if err != nil || d.Added != 2 || d.Removed != 1 || len(d.Lines) == 0 || d.Lines[0][:2] != "@@" {
		t.Errorf("got %+v, %v", d, err)
	}
	same, err := diffFiles(dir+"/a", dir+"/a")
	if err != nil || len(same.Lines) != 0 {
		t.Errorf("same files: %+v, %v", same, err)
	}
}
