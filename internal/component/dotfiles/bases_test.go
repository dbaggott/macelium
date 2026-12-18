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
	"github.com/dbaggott/macelium/internal/syncrecord"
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

// headOf returns the commit repo's HEAD names.
func headOf(t *testing.T, repo string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// mergeSetup writes a target edited to mac and its source edited to repo,
// both from synced, with synced committed in the checkout and recorded as
// synced there.
func mergeSetup(t *testing.T, mac, repo string) (*Component, *component.Env, component.Item) {
	t.Helper()
	home, checkout := t.TempDir(), t.TempDir()
	env := &component.Env{Home: home, Repo: checkout, StateDir: filepath.Join(home, "state")}
	target, source := filepath.Join(home, ".plain"), filepath.Join(checkout, "dot_plain")
	componenttest.Write(t, target, mac)
	git(t, checkout, "init", "-q", "-b", "main")
	commit(t, checkout, "dot_plain", synced)
	componenttest.Write(t, source, repo)
	record := syncrecord.New()
	record.Set(target, syncrecord.Entry{Commit: headOf(t, checkout), Hash: "644:" + hashOf([]byte(synced))})
	c := &Component{record: record, repo: map[string]repoState{}, sides: map[string]Sides{}, sourceShown: map[string]string{}, unwritten: map[string]bool{}, edits: map[string][]int{}}
	return c, env, component.Item{Key: "dotfile:~/.plain", Target: target, Source: source}
}

// What was synced is the source in the sync record's commit, or, for a file
// with no source now or one renamed since, whichever file there has its hash; the temporary file it
// is written to is private, has the target's name, and goes when removed.
func TestSyncedFileIsWhatTheRecordedCommitHad(t *testing.T) {
	tmp, repo := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	env := &component.Env{Repo: repo}
	git(t, repo, "init", "-q", "-b", "main")
	commit(t, repo, "dot_other", "other\n")
	commit(t, repo, "dot_plain", synced)
	entry := syncrecord.Entry{Commit: headOf(t, repo), Hash: "644:" + hashOf([]byte(synced))}
	commit(t, repo, "dot_plain", synced+"nine\n")
	git(t, repo, "rm", "-q", "dot_plain")
	git(t, repo, "commit", "-q", "-m", "drop")
	for _, source := range []string{"dot_plain", "executable_dot_plain", ""} {
		path, remove, ok := syncedFile(env, entry, "/home/.plain", source)
		if !ok {
			t.Fatalf("source %q: none", source)
		}
		if got, _ := os.ReadFile(path); string(got) != synced || filepath.Base(path) != ".plain" {
			t.Errorf("%s holds %q", path, got)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%v, err %v", info, err)
		}
		remove()
		assertEmpty(t, tmp)
	}
	for _, e := range []syncrecord.Entry{{Commit: entry.Commit, Hash: "644:0000"}, {Commit: "0123456789012345678901234567890123456789", Hash: entry.Hash}} {
		if _, _, ok := syncedFile(env, e, "/home/.plain", "dot_plain"); ok {
			t.Errorf("%+v: found one", e)
		}
	}
	if _, _, ok := syncedFile(env, syncrecord.Entry{Commit: entry.Commit, Hash: "644:0000"}, "/home/.plain", ""); ok {
		t.Error("found one with no file of the hash")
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
