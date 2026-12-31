package history

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// onlyRun returns the one run with a record in home's state folder.
func onlyRun(t *testing.T, home string) Run {
	t.Helper()
	runs, err := Runs(filepath.Join(home, ".local/state/macelium"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %+v, %v", runs, err)
	}
	return runs[0]
}

func TestTheRecordHasAnEntryForEachChange(t *testing.T) {
	r, home := newRecord(t)
	r.Command, r.Version, r.Repo.Before = "resolve", "1.2.3", "abc"
	replaced, removed, created := filepath.Join(home, ".replaced"), filepath.Join(home, ".removed"), filepath.Join(home, ".created")
	write(t, replaced, "old")
	write(t, removed, "old")
	u := r.Save(
		Change{Path: replaced, Effect: Replace, By: "dotfiles", Why: Asked},
		Change{Path: removed, Effect: Remove, By: "dotfiles", Why: Followed},
		Change{Path: created, Effect: Replace, By: "dotfiles", Why: Followed},
	)
	if u.Err() != nil {
		t.Fatal(u.Err())
	}
	write(t, replaced, "new")
	write(t, created, "new")
	if err := os.Remove(removed); err != nil {
		t.Fatal(err)
	}
	if _, err := r.End(Status{State: Finished}); err != nil {
		t.Fatal(err)
	}
	run := onlyRun(t, home)
	if run.Command != "resolve" || run.Version != "1.2.3" || run.Repo.Before != "abc" || run.Ended == nil || run.Status.State != Finished || run.Interrupted() || run.Failed() {
		t.Errorf("the run is %+v", run)
	}
	want := []Entry{
		{Path: ".created", Effect: Create, By: "dotfiles", Why: Followed, Outcome: Changed},
		{Path: ".removed", Effect: Remove, By: "dotfiles", Why: Followed, Outcome: Changed, Copy: true},
		{Path: ".replaced", Effect: Replace, By: "dotfiles", Why: Asked, Outcome: Changed, Copy: true},
	}
	if len(run.Entries) != len(want) {
		t.Fatalf("the entries are %+v", run.Entries)
	}
	for i, e := range run.Entries {
		if e != want[i] {
			t.Errorf("entry %d is %+v, not %+v", i, e, want[i])
		}
	}
}

func TestARunThatOnlyCreatesHasARecordAndNoCopies(t *testing.T) {
	r, home := newRecord(t)
	created := filepath.Join(home, ".created")
	r.Save(changes(created)...)
	write(t, created, "new")
	if copies, err := r.End(Status{State: Finished}); err != nil || copies != (Copies{}) {
		t.Fatalf("kept %+v, %v", copies, err)
	}
	run := onlyRun(t, home)
	if len(run.Entries) != 1 || run.Entries[0].Effect != Create || run.Entries[0].Outcome != Changed {
		t.Errorf("the entries are %+v", run.Entries)
	}
	if _, err := os.Lstat(filepath.Join(run.folder, "files")); !os.IsNotExist(err) {
		t.Errorf("made files/: %v", err)
	}
}

func TestAKilledRunLeavesItsEntriesPending(t *testing.T) {
	r, home := newRecord(t)
	file := filepath.Join(home, ".file")
	write(t, file, "old")
	r.Save(changes(file)...)
	// Killed here: End never runs.
	run := onlyRun(t, home)
	if !run.Interrupted() || run.Entries[0].Outcome != Pending || !run.Entries[0].Copy {
		t.Errorf("the run is %+v", run)
	}
	if got := run.CopyOf(".file"); got.Path == "" {
		t.Errorf("no copy: %+v", got)
	}
}

func TestASavedFileLeftForAReasonKeepsItsEntryAndNoCopy(t *testing.T) {
	r, home := newRecord(t)
	file := filepath.Join(home, ".file")
	write(t, file, "old")
	r.Save(changes(file)...)
	r.Left(file, "chezmoi apply failed")
	if _, err := r.End(Status{State: Failed, Failed: []string{"Write files"}}); err != nil {
		t.Fatal(err)
	}
	run := onlyRun(t, home)
	if e := run.Entries[0]; e.Outcome != Left || e.Reason != "chezmoi apply failed" || e.Copy {
		t.Errorf("the entry is %+v", e)
	}
	if !run.Failed() || run.Interrupted() {
		t.Errorf("the run is %+v", run)
	}
}

func TestAnUnsavedPathIsLeftWithItsReason(t *testing.T) {
	r, home := newRecord(t)
	local := filepath.Join(home, ".local")
	write(t, filepath.Join(local, "file"), "x")
	if r.Save(changes(local)...).Err() == nil {
		t.Fatal("saved the folder the copies are in")
	}
	if _, err := r.End(Status{State: Finished}); err != nil {
		t.Fatal(err)
	}
	if e := onlyRun(t, home).Entries[0]; e.Outcome != Left || e.Copy || e.Reason != "no copy could be saved: macelium keeps its copies inside it" {
		t.Errorf("the entry is %+v", e)
	}
}

func TestCopyOfAPathInsideASavedFolderOrSymlink(t *testing.T) {
	r, home := newRecord(t)
	dir, link := filepath.Join(home, ".config/app"), filepath.Join(home, ".nvim")
	write(t, filepath.Join(dir, "a"), "a")
	if err := os.Symlink("elsewhere", link); err != nil {
		t.Fatal(err)
	}
	r.Save(changes(dir, link)...)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if _, err := r.End(Status{State: Finished}); err != nil {
		t.Fatal(err)
	}
	run := onlyRun(t, home)
	e, ok := run.Holding(".config/app/a")
	if !ok || e.Path != ".config/app" {
		t.Fatalf("held by %+v, %v", e, ok)
	}
	if got := run.CopyOf(".config/app/a"); got.Path != filepath.Join(run.folder, "files/.config/app/a") {
		t.Errorf("the copy is %+v", got)
	}
	if got := run.CopyOf(".config/app/b"); got != (Copy{}) {
		t.Errorf("a file the folder didn't hold has a copy: %+v", got)
	}
	if got := run.CopyOf(".nvim/init.lua"); !got.Link {
		t.Errorf("the copy is %+v", got)
	}
	if err := os.RemoveAll(filepath.Join(run.folder, "files")); err != nil {
		t.Fatal(err)
	}
	if got := run.CopyOf(".nvim"); !got.Expired {
		t.Errorf("the copy is %+v", got)
	}
}

func TestHoldingAndCopyOfTakeTheInnermostEntry(t *testing.T) {
	run := Run{folder: t.TempDir(), Entries: []Entry{
		{Path: ".d", Effect: Replace, Outcome: Left, Reason: "no copy could be saved"},
		{Path: ".d/f", Effect: Edit, Outcome: Changed, Copy: true},
	}}
	write(t, filepath.Join(run.folder, "files/.d/f"), "old")
	if e, _ := run.Holding(".d/f"); e.Path != ".d/f" {
		t.Errorf("held by %+v", e)
	}
	if c := run.CopyOf(".d/f"); c.Path == "" || c.Of != ".d/f" {
		t.Errorf("the copy is %+v", c)
	}
}

func TestPutFolderKeepsEveryFolderModeAndRelinks(t *testing.T) {
	dir := t.TempDir()
	from, path := filepath.Join(dir, "from"), filepath.Join(dir, "link")
	write(t, filepath.Join(from, "open/a"), "a")
	write(t, filepath.Join(from, "private/b"), "b")
	write(t, filepath.Join(from, ".git/HEAD"), "ref")
	for _, link := range [][2]string{{"in", "open/a"}, {"out", "../elsewhere"}} {
		if err := os.Symlink(link[1], filepath.Join(from, link[0])); err != nil {
			t.Fatal(err)
		}
	}
	modes := map[string]os.FileMode{".": 0o750, "open": 0o755, "private": 0o700}
	for rel, mode := range modes {
		if err := os.Chmod(filepath.Join(from, rel), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("from", path); err != nil {
		t.Fatal(err)
	}
	relink := func(p, _, to string) string {
		if filepath.Base(p) == "out" {
			return "/abs/" + to
		}
		return to
	}
	if err := PutFolder(from, path, nil, relink); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		t.Fatalf("%s is %v, %v", path, info, err)
	}
	for rel, mode := range modes {
		if info, err := os.Stat(filepath.Join(path, rel)); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v, not %o", rel, info, err, mode)
		}
	}
	for rel, want := range map[string]string{"open/a": "a", "private/b": "b", ".git/HEAD": "ref"} {
		if got, err := os.ReadFile(filepath.Join(path, rel)); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", rel, got, err)
		}
	}
	for link, want := range map[string]string{"in": "open/a", "out": "/abs/../elsewhere"} {
		if got, err := os.Readlink(filepath.Join(path, link)); err != nil || got != want {
			t.Errorf("%s leads to %q, %v", link, got, err)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("left beside it: %v", entries)
	}
}

func TestPutFolderThatFailsLeavesWhatWasThere(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "link")
	if err := os.Symlink("nowhere", path); err != nil {
		t.Fatal(err)
	}
	if err := PutFolder(filepath.Join(dir, "missing"), path, nil, nil); err == nil {
		t.Fatal("no error")
	}
	if to, err := os.Readlink(path); err != nil || to != "nowhere" {
		t.Errorf("%s leads to %q, %v", path, to, err)
	}
}

func TestCutOffIsTheNewestApplyingRunWithNoEndUntilTold(t *testing.T) {
	r, home := newRecord(t)
	state := filepath.Join(home, ".local/state/macelium")
	r.Command = "resolve"
	r.StartStep(Step{Name: "before applying"})
	if runs, err := Runs(state); len(runs) != 0 || err != nil {
		t.Fatalf("a run not applying recorded a step: %+v, %v", runs, err)
	}
	r.Applying()
	r.StartStep(Step{Name: "brew bundle", Packages: []string{"orbstack"}})
	run, ok := CutOff(state)
	if !ok || run.Command != "resolve" || run.Step == nil || run.Step.Name != "brew bundle" || !slices.Equal(run.Step.Packages, []string{"orbstack"}) {
		t.Fatalf("cut off in a step: %+v, %v", run, ok)
	}
	r.EndStep()
	if run, ok = CutOff(state); !ok || run.Step != nil {
		t.Fatalf("cut off between steps: %+v, %v", run, ok)
	}
	if err := run.MarkTold(); err != nil {
		t.Fatal(err)
	}
	if run, ok := CutOff(state); ok {
		t.Errorf("told, but cut off: %+v", run)
	}
	if run := onlyRun(t, home); !run.Interrupted() || run.Applying == nil || run.Command != "resolve" {
		t.Errorf("told, the run is %+v", run)
	}
}

func TestCutOffIsNoOlderRunThanTheLastToApply(t *testing.T) {
	first, home := newRecord(t)
	first.Applying()
	state := filepath.Join(home, ".local/state/macelium")
	second := New(home, state)
	second.Applying()
	if _, err := second.End(Status{State: Finished}); err != nil {
		t.Fatal(err)
	}
	if run, ok := CutOff(state); ok {
		t.Errorf("cut off: %+v", run)
	}
}

func TestCutOffGoesByWhenRunsAppliedAndNotWhenTheyStarted(t *testing.T) {
	waited, home := newRecord(t)
	state := filepath.Join(home, ".local/state/macelium")
	waited.Command = "resolve"
	overtook := New(home, state)
	overtook.Applying()
	if _, err := overtook.End(Status{State: Finished}); err != nil {
		t.Fatal(err)
	}
	waited.Applying()
	if run, ok := CutOff(state); !ok || run.Command != "resolve" {
		t.Errorf("cut off: %+v, %v", run, ok)
	}
}

func TestAnApplyingRunThatChangedNoFileEnds(t *testing.T) {
	r, home := newRecord(t)
	r.Applying()
	if copies, err := r.End(Status{State: Finished}); err != nil || copies != (Copies{}) {
		t.Fatalf("copies %+v, %v", copies, err)
	}
	if run := onlyRun(t, home); run.Ended == nil || run.Applying == nil || run.Interrupted() || len(run.Entries) != 0 {
		t.Errorf("the run is %+v", run)
	}
}
