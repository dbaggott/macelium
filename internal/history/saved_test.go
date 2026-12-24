package history

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// at returns the run and path of each copy.
func at(saved []Saved) []string {
	var names []string
	for _, s := range saved {
		names = append(names, s.Run+" "+s.Path)
	}
	return names
}

func TestAllSavedHasEachEntrysCopyWholeAndFilesWithNoEntry(t *testing.T) {
	state := t.TempDir()
	dir := Dir(state)
	write(t, filepath.Join(dir, "2026-12-08-153012", "run.json"),
		`{"entries": [{"path": ".folder", "copy": true}, {"path": ".new", "copy": false}]}`)
	write(t, filepath.Join(dir, "2026-12-08-153012/files/.folder/a"), "a")
	write(t, filepath.Join(dir, "2026-12-08-153012/files/.folder/sub/b"), "b")
	write(t, filepath.Join(dir, "2026-12-08-153012/files/.config/stray"), "s")
	write(t, filepath.Join(dir, "2026-12-09-153012", "run.json"), "not JSON")
	write(t, filepath.Join(dir, "2026-12-09-153012/files/.zshrc"), "z")
	write(t, filepath.Join(dir, "other/files/.zshrc"), "z")

	saved, err := AllSaved(state)
	if err == nil {
		t.Error("said nothing of the record that can't be read")
	}
	want := []string{"2026-12-09-153012 .zshrc", "2026-12-08-153012 .config/stray", "2026-12-08-153012 .folder"}
	if got := at(saved); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if files, err := saved[2].Files(); err != nil || len(files) != 2 {
		t.Errorf("the folder's files: %q, %v", files, err)
	}
}

func TestADeletedCopyIsToldFromAnExpiredOne(t *testing.T) {
	r, home := newRecord(t)
	path, other := filepath.Join(home, ".config/app/conf"), filepath.Join(home, ".other")
	write(t, path, "old")
	write(t, other, "old")
	if err := r.Save(changes(path, other)...).Err(); err != nil {
		t.Fatal(err)
	}
	write(t, path, "new")
	write(t, other, "new")
	if _, err := r.End(Status{State: Finished}); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(home, ".local/state/macelium")
	saved, err := AllSaved(state)
	if err != nil || len(saved) != 2 {
		t.Fatalf("saved %q, %v", at(saved), err)
	}
	// Both, so that nothing but the files folder itself is left.
	for _, s := range saved {
		if err := s.Delete(); err != nil {
			t.Fatal(err)
		}
	}
	run := onlyRun(t, home)
	if c := run.CopyOf(".config/app/conf"); !c.Deleted || c.Expired || c.Path != "" {
		t.Errorf("after deleting it, the copy is %+v", c)
	}
	files := filepath.Join(run.folder, "files")
	if left, err := os.ReadDir(files); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
	if err := os.Remove(files); err != nil {
		t.Fatal(err)
	}
	if c := run.CopyOf(".config/app/conf"); !c.Expired || c.Deleted {
		t.Errorf("once expired, the copy is %+v", c)
	}
}

// A copy half deleted under its own name could be put back in part.
func TestADeleteCutShortIsNoCopyAndIsFinishedLater(t *testing.T) {
	for name, finish := range map[string]func(state string) error{
		"by AllSaved": func(state string) error { _, err := AllSaved(state); return err },
		"by Prune":    func(state string) error { return Prune(state, time.Now(), 36500) },
	} {
		state := t.TempDir()
		folder := filepath.Join(Dir(state), "2026-12-08-153012")
		write(t, filepath.Join(folder, "run.json"), `{"entries": [{"path": ".folder", "copy": true}]}`)
		write(t, filepath.Join(folder, "files/.other"), "kept")
		write(t, filepath.Join(folder, deleting, "a"), "left")
		if err := finish(state); err != nil {
			t.Fatal(err)
		}
		if !absent(filepath.Join(folder, deleting)) {
			t.Errorf("%s: what was left is there", name)
		}
		if saved, err := AllSaved(state); err != nil || !slices.Equal(at(saved), []string{"2026-12-08-153012 .other"}) {
			t.Errorf("%s: saved %q, %v", name, at(saved), err)
		}
	}
}
