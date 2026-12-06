package app

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSyncCapturedLeavesAFileChangedSinceTheCapture(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	calls := filepath.Join(home, "calls")
	write := func(path, content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(bin, "chezmoi"), "#!/bin/sh\necho \"$*\" >>'"+calls+"'\n", 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	write(filepath.Join(home, ".zshrc"), "edited since\n", 0o644)
	write(filepath.Join(home, ".gitconfig"), "as captured\n", 0o644)

	s := &Session{home: home, Out: io.Discard, Err: io.Discard, capturedFiles: map[string]string{".zshrc": "as captured", ".gitconfig": "as captured"}}
	s.syncCaptured()
	got, _ := os.ReadFile(calls)
	if want := "apply --force --recursive=false " + filepath.Join(home, ".gitconfig") + "\n"; string(got) != want {
		t.Errorf("chezmoi ran with %q, want %q", got, want)
	}
}
