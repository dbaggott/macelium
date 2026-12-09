package dotfiles

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
)

const synced = "one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n"

// clock is the last commit's time, in seconds, so that git log's order,
// newest first, is the order the commits were made in.
var clock = 1_700_000_000

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	clock++
	cmd.Env = append(os.Environ(), fmt.Sprintf("GIT_COMMITTER_DATE=%d +0000", clock))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// commit commits content to the file name in repo.
func commit(t *testing.T, repo, name, content string) {
	t.Helper()
	componenttest.Write(t, filepath.Join(repo, name), content)
	git(t, repo, "add", name)
	git(t, repo, "commit", "-q", "-m", "edit "+name)
}

// mergeSetup writes a target edited to mac and its source edited to repo,
// both from synced, with synced committed in the checkout and recorded as
// what chezmoi last wrote.
func mergeSetup(t *testing.T, mac, repo string) (*Component, *component.Env, component.Item) {
	t.Helper()
	home, checkout := t.TempDir(), t.TempDir()
	env := &component.Env{Home: home, Repo: checkout, StateDir: filepath.Join(home, "state")}
	target, source := filepath.Join(home, ".plain"), filepath.Join(checkout, "dot_plain")
	componenttest.Write(t, target, mac)
	git(t, checkout, "init", "-q", "-b", "main")
	commit(t, checkout, "dot_plain", synced)
	componenttest.Write(t, source, repo)
	c := &Component{written: map[string]string{target: hashOf([]byte(synced))}}
	return c, env, component.Item{Key: "dotfile:~/.plain", Target: target, Source: source}
}

// editor is a component.StateWriter that edits the checkout in place.
type editor struct {
	component.StateWriter
	root  string
	wrote []string
}

func (e *editor) Edit(write func(root string) ([]string, error)) error {
	paths, err := write(e.root)
	e.wrote = append(e.wrote, paths...)
	return err
}

func TestMergeWritesTheStateRepoThenWriteFilesWritesTheTarget(t *testing.T) {
	const mac, both = "one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n", "one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\n"
	c, env, item := mergeSetup(t, mac, "one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\n")
	rel := strings.TrimPrefix(item.Target, env.Home+"/")
	componenttest.Stub(t, "chezmoi", `case $1 in
managed) echo "`+rel+`" ;;
status) cmp -s "`+item.Source+`" "`+item.Target+`" || echo "MM `+rel+`" ;;
apply) cp "`+item.Source+`" "$4" ;;
esac`)
	c.snapshot = map[string]string{item.Target: stateOf(item.Target)}
	w := &editor{root: env.Repo}
	merged, refused, err := c.Merge(w, env, []component.Decision{{Item: item, Outcome: reconcile.Merge}})
	if err != nil || len(merged) != 1 || len(refused) != 0 {
		t.Fatalf("merged %v, refused %v, err %v", merged, refused, err)
	}
	if got, _ := os.ReadFile(item.Source); string(got) != both || len(w.wrote) != 1 {
		t.Errorf("the source: %q, wrote %q", got, w.wrote)
	}
	if got, _ := os.ReadFile(item.Target); string(got) != mac {
		t.Errorf("the target before the push: %q", got)
	}
	// Edited meanwhile, it is left as it is.
	componenttest.Write(t, item.Target, mac+"nine\n")
	x := &componenttest.Executor{}
	c.WriteFiles(x, env, merged)
	if got, _ := os.ReadFile(item.Target); string(got) != mac+"nine\n" || len(x.Failure) != 1 {
		t.Errorf("the edited target: %q, failed %q", got, x.Failure)
	}
	componenttest.Write(t, item.Target, mac)
	c.WriteFiles(&componenttest.Executor{}, env, merged)
	if got, _ := os.ReadFile(item.Target); string(got) != both {
		t.Errorf("the target: %q", got)
	}
}

func TestMergeRefusesOverlappingEditsAndAMissingBase(t *testing.T) {
	mac := "one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n"
	c, env, item := mergeSetup(t, mac, "one\ntheirs\nthree\nfour\nfive\nsix\nseven\neight\n")
	if merged, refused, err := c.Merge(&editor{root: env.Repo}, env, []component.Decision{{Item: item, Outcome: reconcile.Merge}}); err != nil || len(merged) != 0 || len(refused) != 1 {
		t.Errorf("overlapping: merged %v, refused %v, err %v", merged, refused, err)
	}
	c, env, item = mergeSetup(t, mac, "one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\n")
	c.written[item.Target] = "0000"
	if merged, refused, err := c.Merge(&editor{root: env.Repo}, env, []component.Decision{{Item: item, Outcome: reconcile.Merge}}); err != nil || len(merged) != 0 || len(refused) != 1 {
		t.Errorf("no base: merged %v, refused %v, err %v", merged, refused, err)
	}
	if got, _ := os.ReadFile(item.Target); string(got) != mac {
		t.Errorf("a refused target changed: %q", got)
	}
}

// A merge that is the source as it is commits nothing, and still goes to
// this Mac.
func TestAMergeThatIsTheSourceChangesNoFileOfTheStateRepo(t *testing.T) {
	c, env, item := mergeSetup(t, "one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n", "one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\n")
	w := &editor{root: env.Repo}
	if merged, _, err := c.Merge(w, env, []component.Decision{{Item: item, Outcome: reconcile.Merge}}); err != nil || len(merged) != 1 || len(w.wrote) != 0 {
		t.Errorf("merged %v, wrote %q, err %v", merged, w.wrote, err)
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

// The base is found wherever the source's history has it, and the
// temporary file it is written to is private, has the target's name, and
// goes when removed.
func TestBaseFileFindsWhatWasLastSyncedInHistory(t *testing.T) {
	v2, v3 := synced+"nine\n", synced+"nine\nten\n"
	for name, history := range map[string]func(t *testing.T, repo string){
		"only in the first commit": func(t *testing.T, repo string) {
			commit(t, repo, "dot_plain", synced)
		},
		"older than the version before the last edit": func(t *testing.T, repo string) {
			commit(t, repo, "dot_plain", synced)
			commit(t, repo, "dot_plain", v2)
			commit(t, repo, "dot_plain", v3)
		},
		"under the source's old name": func(t *testing.T, repo string) {
			commit(t, repo, "private_dot_plain", synced)
			commit(t, repo, "private_dot_plain", v2)
			git(t, repo, "mv", "private_dot_plain", "dot_plain")
			git(t, repo, "commit", "-q", "-m", "rename")
			commit(t, repo, "dot_plain", v3)
		},
		"only on an unmerged branch": func(t *testing.T, repo string) {
			commit(t, repo, "dot_plain", v2)
			git(t, repo, "switch", "-q", "-c", "try")
			commit(t, repo, "dot_plain", synced)
			git(t, repo, "switch", "-q", "main")
			commit(t, repo, "dot_plain", v3)
		},
		// Following renames, git looks only for old_plain on every branch
		// once it meets the rename, so it misses the branch's version.
		"on a branch under the current name, with a later rename to it": func(t *testing.T, repo string) {
			commit(t, repo, "old_plain", v2)
			git(t, repo, "switch", "-q", "-c", "try")
			git(t, repo, "rm", "-q", "old_plain")
			commit(t, repo, "dot_plain", synced)
			git(t, repo, "switch", "-q", "main")
			git(t, repo, "mv", "old_plain", "dot_plain")
			git(t, repo, "commit", "-q", "-m", "rename")
			commit(t, repo, "dot_plain", v3)
		},
		"made by a merge": func(t *testing.T, repo string) {
			commit(t, repo, "dot_plain", "first\n")
			git(t, repo, "switch", "-q", "-c", "side")
			commit(t, repo, "dot_plain", v2)
			git(t, repo, "switch", "-q", "main")
			commit(t, repo, "dot_plain", v3)
			git(t, repo, "merge", "-q", "--no-commit", "-s", "ours", "side")
			commit(t, repo, "dot_plain", synced)
		},
		"on a deleted side branch whose merge kept the other side": func(t *testing.T, repo string) {
			commit(t, repo, "dot_plain", v2)
			git(t, repo, "switch", "-q", "-c", "side")
			commit(t, repo, "dot_plain", synced)
			commit(t, repo, "dot_plain", "last\n")
			git(t, repo, "switch", "-q", "main")
			commit(t, repo, "dot_plain", v3)
			git(t, repo, "merge", "-q", "-s", "ours", "-m", "merge", "side")
			git(t, repo, "branch", "-q", "-D", "side")
		},
	} {
		t.Run(name, func(t *testing.T) {
			tmp, repo := t.TempDir(), t.TempDir()
			t.Setenv("TMPDIR", tmp)
			git(t, repo, "init", "-q", "-b", "main")
			git(t, repo, "config", "log.follow", "true")
			git(t, repo, "config", "log.showRoot", "false")
			git(t, repo, "config", "log.diffMerges", "combined")
			history(t, repo)
			path, remove, ok := baseFile(&component.Env{Repo: repo}, "/home/.plain", filepath.Join(repo, "dot_plain"), hashOf([]byte(synced)))
			if !ok {
				t.Fatal("no base")
			}
			if got, _ := os.ReadFile(path); string(got) != synced || filepath.Base(path) != ".plain" {
				t.Errorf("%s holds %q", path, got)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("%v, err %v", info, err)
			}
			remove()
			assertEmpty(t, tmp)
		})
	}
}

func TestRemoveSavedBasesLeavesTheRestOfTheStateDirectory(t *testing.T) {
	// Run where a relative dotfile-bases/ would be found.
	t.Chdir(t.TempDir())
	componenttest.Write(t, "dotfile-bases/.plain", synced)
	removeSavedBases(&component.Env{})
	if _, err := os.Stat("dotfile-bases/.plain"); err != nil {
		t.Errorf("with no state directory: %v", err)
	}
	dir := t.TempDir()
	componenttest.Write(t, dir+"/dotfile-bases/.config/app/plain", synced)
	removeSavedBases(&component.Env{StateDir: dir})
	assertEmpty(t, dir)
	componenttest.Write(t, dir+"/last-check", "")
	removeSavedBases(&component.Env{StateDir: dir})
	if _, err := os.Stat(dir + "/last-check"); err != nil {
		t.Error(err)
	}
}

func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("%s holds %v, err %v", dir, entries, err)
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
