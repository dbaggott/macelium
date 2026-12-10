package history

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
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

func TestSaveSkipsWhatIsInsideASavedPathAndWhatIsNotThere(t *testing.T) {
	r, home := newRecord(t)
	dir := filepath.Join(home, ".dir")
	write(t, filepath.Join(dir, "a"), "a")
	if u := r.Save(changes(filepath.Join(dir, "a"), dir, filepath.Join(home, ".absent"), "/etc/hosts")...); u.Err() != nil {
		t.Fatal(u.Err())
	}
	if len(r.saved) != 1 || r.saved[0] != dir {
		t.Errorf("saved %v", r.saved)
	}
}

func TestSavedFolderWithALockedFileCanBeDeleted(t *testing.T) {
	r, home := newRecord(t)
	locked, pipe := filepath.Join(home, "dir/sub/locked"), filepath.Join(home, "dir/pipe")
	write(t, locked, "x")
	if err := unix.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Chflags(locked, undeletable); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Chflags(locked, 0) })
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
	if !same(to, from) {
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
	stateDir := t.TempDir()
	now := time.Now()
	gone, expired, recent := now.AddDate(0, 0, -RecordDays-1).Format(runName), now.AddDate(0, 0, -Days-1).Format(runName), now.AddDate(0, 0, -Days+1).Format(runName)
	for _, name := range []string{gone, expired, recent} {
		write(t, filepath.Join(Dir(stateDir), name, "files/x"), "x")
		write(t, filepath.Join(Dir(stateDir), name, recordFile), "{}")
	}
	if err := Prune(stateDir, now); err != nil {
		t.Fatal(err)
	}
	runs, _ := os.ReadDir(Dir(stateDir))
	if len(runs) != 2 || runs[0].Name() != expired || runs[1].Name() != recent {
		t.Fatalf("the runs' folders: %v", runs)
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
