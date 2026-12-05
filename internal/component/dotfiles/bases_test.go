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
	home := t.TempDir()
	env := &component.Env{Home: home, StateDir: filepath.Join(home, ".local/state/macelium")}
	target, source := filepath.Join(home, ".plain"), filepath.Join(t.TempDir(), "dot_plain")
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

// A base already current is not rewritten, and chezmoi is not asked for
// its source.
func TestCaptureBasesLeavesACurrentBaseAlone(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `echo called >>"$CALLS"`)
	calls := filepath.Join(t.TempDir(), "calls")
	t.Setenv("CALLS", calls)
	c, env, item := mergeSetup(t, synced, synced)
	captureBases(env, c.written)
	if _, err := os.Stat(calls); err == nil {
		t.Errorf("chezmoi ran for a current base")
	}
	if _, ok := validBase(env, item.Target, c.written[item.Target]); !ok {
		t.Errorf("the base is no longer current")
	}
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
