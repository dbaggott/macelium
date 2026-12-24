package history

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/testneeds"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// changes returns a replace of each of paths.
func changes(paths ...string) []Change {
	var cs []Change
	for _, p := range paths {
		cs = append(cs, Change{Path: p, Effect: Replace, By: "test", Why: Followed})
	}
	return cs
}

func newRecord(t *testing.T) (*Record, string) {
	home := t.TempDir()
	return New(home, filepath.Join(home, ".local/state/macelium")), home
}

func TestEndKeepsOnlyTheCopiesOfWhatChanged(t *testing.T) {
	r, home := newRecord(t)
	changed, same, link := filepath.Join(home, ".changed"), filepath.Join(home, ".same"), filepath.Join(home, ".link")
	write(t, changed, "old")
	write(t, same, "same")
	if err := os.Symlink("elsewhere", link); err != nil {
		t.Fatal(err)
	}
	if u := r.Save(changes(changed, same, link)...); u.Err() != nil {
		t.Fatal(u.Err())
	}
	write(t, changed, "new")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	copies, err := r.End(Status{State: Finished})
	if err != nil || copies.Files != 2 {
		t.Fatalf("kept %d files, %v", copies.Files, err)
	}
	if got, _ := os.ReadFile(filepath.Join(copies.Folder, ".changed")); string(got) != "old" {
		t.Errorf("the copy holds %q", got)
	}
	if to, _ := os.Readlink(filepath.Join(copies.Folder, ".link")); to != "elsewhere" {
		t.Errorf("the copy of the symlink leads to %q", to)
	}
	if _, err := os.Lstat(filepath.Join(copies.Folder, ".same")); !os.IsNotExist(err) {
		t.Errorf("kept a copy of what is as it was: %v", err)
	}
}

func TestEndKeepsTheRecordOfARunThatChangedNothing(t *testing.T) {
	r, home := newRecord(t)
	file := filepath.Join(home, ".file")
	write(t, file, "x")
	r.Save(changes(file)...)
	if copies, err := r.End(Status{State: Finished}); err != nil || copies != (Copies{}) {
		t.Fatalf("kept %+v, %v", copies, err)
	}
	runs, err := Runs(filepath.Join(home, ".local/state/macelium"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %+v, %v", runs, err)
	}
	if e := runs[0].Entries[0]; e.Outcome != Left || e.Copy || e.Reason != "" {
		t.Errorf("the entry is %+v", e)
	}
	if _, err := os.Lstat(filepath.Join(runs[0].folder, "files")); !os.IsNotExist(err) {
		t.Errorf("left files/: %v", err)
	}
}

func TestSaveCopiesNothingInsideASavedPathOrNotThere(t *testing.T) {
	r, home := newRecord(t)
	dir := filepath.Join(home, ".dir")
	write(t, filepath.Join(dir, "a"), "a")
	if u := r.Save(changes(filepath.Join(dir, "a"), dir, filepath.Join(home, ".absent"), "/etc/hosts")...); u.Err() != nil {
		t.Fatal(u.Err())
	}
	if len(r.saved) != 1 || r.saved[0] != dir {
		t.Errorf("saved %v", r.saved)
	}
	if len(r.entries) != 3 || r.entries[2].Path != ".dir/a" || r.entries[2].Copy || r.entries[2].Effect != Replace {
		t.Errorf("the entries are %+v", r.entries)
	}
}

func TestEachChangeInsideANewFolderHasItsOwnEntry(t *testing.T) {
	r, home := newRecord(t)
	dir := filepath.Join(home, ".config/new")
	made, failed := filepath.Join(dir, "made"), filepath.Join(dir, "failed")
	r.Save(Change{Path: dir, Effect: Create, By: "dotfiles", Why: Followed},
		Change{Path: made, Effect: Create, By: "dotfiles", Why: Asked},
		Change{Path: failed, Effect: Create, By: "dotfiles", Why: Asked})
	write(t, made, "new")
	r.Left(failed, "chezmoi apply failed")
	if _, err := r.End(Status{State: Failed}); err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{Path: ".config/new", Effect: Create, By: "dotfiles", Why: Followed, Outcome: Changed},
		{Path: ".config/new/failed", Effect: Create, By: "dotfiles", Why: Asked, Outcome: Left, Reason: "chezmoi apply failed"},
		{Path: ".config/new/made", Effect: Create, By: "dotfiles", Why: Asked, Outcome: Changed},
	}
	if got := onlyRun(t, home).Entries; !slices.Equal(got, want) {
		t.Errorf("the entries are %+v", got)
	}
}

func TestAChangeInsideASavedFolderIsSettledByTheFoldersCopy(t *testing.T) {
	r, home := newRecord(t)
	dir := filepath.Join(home, ".dir")
	edited, same, added := filepath.Join(dir, "edited"), filepath.Join(dir, "same"), filepath.Join(dir, "added")
	write(t, edited, "old")
	write(t, same, "same")
	r.Save(changes(dir, edited, same, added)...)
	write(t, edited, "new")
	write(t, added, "new")
	if _, err := r.End(Status{State: Finished}); err != nil {
		t.Fatal(err)
	}
	got := map[string]Entry{}
	for _, e := range onlyRun(t, home).Entries {
		got[e.Path] = e
	}
	if e := got[".dir"]; e.Outcome != Changed || !e.Copy {
		t.Errorf("the folder is %+v", e)
	}
	if e := got[".dir/edited"]; e.Outcome != Changed || e.Effect != Replace || e.Copy {
		t.Errorf("the edited file is %+v", e)
	}
	if e := got[".dir/same"]; e.Outcome != Left {
		t.Errorf("the unchanged file is %+v", e)
	}
	if e := got[".dir/added"]; e.Outcome != Changed || e.Effect != Create {
		t.Errorf("the added file is %+v", e)
	}
}

func TestLeftSettlesThePathsLatestEntry(t *testing.T) {
	r, home := newRecord(t)
	r.entries = []Entry{{Path: ".f", Outcome: Left, Reason: "no copy could be saved"}, {Path: ".f", Copy: true, Outcome: Pending}}
	r.Left(filepath.Join(home, ".f"), "chezmoi apply failed")
	if r.entries[0].Reason != "no copy could be saved" || r.entries[1].Reason != "chezmoi apply failed" {
		t.Errorf("the entries are %+v", r.entries)
	}
}

func TestLandsOnFollowsSymlinksToWhereAMissingPathWouldBe(t *testing.T) {
	r, home := newRecord(t)
	elsewhere := t.TempDir()
	if real, err := filepath.EvalSymlinks(elsewhere); err == nil {
		elsewhere = real
	}
	for link, to := range map[string]string{".linked": elsewhere, ".dangling": filepath.Join(elsewhere, "missing"), ".relative": "../" + filepath.Base(home) + "/.linked", ".loop": ".loop"} {
		if err := os.Symlink(to, filepath.Join(home, link)); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{
		".linked/sub/file":   filepath.Join(elsewhere, "sub/file"),
		".dangling/file":     filepath.Join(elsewhere, "missing/file"),
		".relative/sub/file": filepath.Join(elsewhere, "sub/file"),
		".absent/file":       filepath.Join(home, ".absent/file"),
	} {
		if got, err := r.LandsOn(filepath.Join(home, path)); err != nil || got != want {
			t.Errorf("%s lands on %s, %v", path, got, err)
		}
	}
	if got, err := r.LandsOn(filepath.Join(home, ".loop/file")); err == nil {
		t.Errorf("a symlink loop lands on %s", got)
	}
}

func TestSavedFolderWithALockedFileCanBeDeleted(t *testing.T) {
	testneeds.Mac(t, "chflags to lock a file")
	r, home := newRecord(t)
	locked, pipe := filepath.Join(home, "dir/sub/locked"), filepath.Join(home, "dir/pipe")
	write(t, locked, "x")
	if err := unix.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("chflags", "uchg,uappnd", locked).Run(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("chflags", "0", locked).Run() })
	if u := r.Save(changes(filepath.Join(home, "dir"))...); u.Err() != nil {
		t.Fatal(u.Err())
	}
	if got, _ := os.ReadFile(filepath.Join(r.folder, "files/dir/sub/locked")); string(got) != "x" {
		t.Errorf("the copy holds %q", got)
	}
	if err := os.RemoveAll(r.folder); err != nil {
		t.Error(err)
	}
}

func TestSaveRefusesTheFolderTheCopiesAreIn(t *testing.T) {
	r, home := newRecord(t)
	local := filepath.Join(home, ".local")
	write(t, filepath.Join(local, "file"), "x")
	u := r.Save(changes(local)...)
	if u.Why(filepath.Join(local, "file")) == nil || u.Why(local+"x") != nil {
		t.Errorf("unsaved %v", u.why)
	}
}

func TestSaveRefusesAFolderThatHoldsTheCopiesThroughASymlink(t *testing.T) {
	r, home := newRecord(t)
	dots := filepath.Join(home, "dots")
	write(t, filepath.Join(dots, "local/file"), "x")
	if err := os.Symlink("dots/local", filepath.Join(home, ".local")); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(changes(dots)...).Why(dots); err == nil || err.Error() != "macelium keeps its copies inside it" {
		t.Errorf("saved %v: %v", r.saved, err)
	}
}

func TestCopyBytesKeepsTheMode(t *testing.T) {
	from, to := filepath.Join(t.TempDir(), "from"), filepath.Join(t.TempDir(), "to")
	write(t, from, "x")
	if err := os.Chmod(from, 0o540); err != nil {
		t.Fatal(err)
	}
	if err := copyBytes(from, to); err != nil {
		t.Fatal(err)
	}
	if !Same(to, from) {
		t.Error("the copy differs")
	}
}

func TestRunsInTheSameSecondKeepTheirOwnCopies(t *testing.T) {
	_, home := newRecord(t)
	stateDir := filepath.Join(home, ".local/state/macelium")
	file := filepath.Join(home, "file")
	for _, data := range []string{"one", "two", "three"} {
		r := New(home, stateDir)
		write(t, file, data)
		r.Save(changes(file)...)
		write(t, file, "changed")
		copies, _ := r.End(Status{State: Finished})
		if got, _ := os.ReadFile(filepath.Join(copies.Folder, "file")); string(got) != data {
			t.Errorf("the copy of %q holds %q", data, got)
		}
	}
	if runs, _ := os.ReadDir(Dir(stateDir)); len(runs) != 3 {
		t.Errorf("the runs' folders: %v", runs)
	}
}

func TestPruneDeletesCopiesAfterTheDaysAndRecordsAfterTheRecordDays(t *testing.T) {
	for _, days := range []int{30, 400} {
		stateDir := t.TempDir()
		now := time.Now()
		gone, expired, recent := now.AddDate(0, 0, -RecordDays(days)-2).Format(runName), now.AddDate(0, 0, -days-1).Format(runName), now.AddDate(0, 0, -days+1).Format(runName)
		for _, name := range []string{gone, expired, recent} {
			write(t, filepath.Join(Dir(stateDir), name, "files/x"), "x")
			write(t, filepath.Join(Dir(stateDir), name, recordFile), "{}")
		}
		if err := Prune(stateDir, now, days); err != nil {
			t.Fatal(err)
		}
		runs, _ := os.ReadDir(Dir(stateDir))
		want := []string{expired, recent}
		if days > MinRecordDays {
			// The record is kept as long as the copies, so the expired run is
			// gone with its record.
			want = []string{recent}
		}
		var got []string
		for _, run := range runs {
			got = append(got, run.Name())
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%d days: the runs' folders: %v", days, got)
		}
		if days > MinRecordDays {
			continue
		}
		if _, err := os.Lstat(filepath.Join(Dir(stateDir), expired, "files")); !os.IsNotExist(err) {
			t.Errorf("kept the expired copies: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(Dir(stateDir), expired, recordFile)); err != nil {
			t.Errorf("deleted the record: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(Dir(stateDir), recent, "files/x")); err != nil {
			t.Errorf("deleted recent copies: %v", err)
		}
	}
}

func TestARunsFirstEntryPrunesOnlyWhenTheDaysAreKnown(t *testing.T) {
	for _, known := range []bool{false, true} {
		home := t.TempDir()
		stateDir := filepath.Join(home, ".local/state/macelium")
		old := time.Now().AddDate(0, 0, -100).Format(runName)
		write(t, filepath.Join(Dir(stateDir), old, "files/x"), "x")
		r := New(home, stateDir)
		r.Days = func() (int, bool) { return 90, known }
		write(t, filepath.Join(home, ".list"), "old")
		if err := r.SaveFile(Change{Path: filepath.Join(home, ".list"), Effect: Edit, By: "test", Why: Followed}); err != nil {
			t.Fatal(err)
		}
		_, err := os.Lstat(filepath.Join(Dir(stateDir), old, "files/x"))
		if pruned := os.IsNotExist(err); pruned != known {
			t.Errorf("days known %v: pruned %v", known, pruned)
		}
	}
}

func TestSaveFileThroughAHomeFolderThatIsASymlink(t *testing.T) {
	real := t.TempDir()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(real, home); err != nil {
		t.Fatal(err)
	}
	r := New(home, filepath.Join(home, ".local/state/macelium"))
	write(t, filepath.Join(real, ".list"), "old")
	if err := r.SaveFile(Change{Path: filepath.Join(home, ".list"), Effect: Edit, By: "test", Why: Followed}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(real, ".list"), "new")
	if copies, err := r.End(Status{State: Finished}); err != nil || copies.Files != 1 {
		t.Errorf("kept %d files, %v", copies.Files, err)
	}
}

func TestEndLeavesNoEmptyFoldersOfCopiesItDeleted(t *testing.T) {
	r, home := newRecord(t)
	same, changed := filepath.Join(home, ".config/a/x"), filepath.Join(home, ".zshrc")
	write(t, same, "x")
	write(t, changed, "old")
	r.Save(changes(same, changed)...)
	write(t, changed, "new")
	copies, _ := r.End(Status{State: Finished})
	if _, err := os.Lstat(filepath.Join(copies.Folder, ".config")); !os.IsNotExist(err) {
		t.Errorf("left .config: %v", err)
	}
}
