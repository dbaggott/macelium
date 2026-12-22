package chezmoi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// logged has SetCommand run a stand-in for chezmoi that logs each call's
// number of arguments, and returns what reads the log.
func logged(t *testing.T) func() []string {
	t.Helper()
	dir := t.TempDir()
	log, stub := filepath.Join(dir, "log"), filepath.Join(dir, "chezmoi")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\necho \"$1 $2 $3 $#\" >>"+log+"\necho out\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	was := command
	t.Cleanup(func() { SetCommand(was) })
	SetCommand(stub)
	return func() []string {
		data, _ := os.ReadFile(log)
		return strings.Fields(strings.ReplaceAll(string(data), " ", ","))
	}
}

func TestNoTargetsRunNothing(t *testing.T) {
	calls := logged(t)
	Status(nil, "--exclude=scripts")
	Diff(nil)
	Apply(func(string, ...string) int { t.Error("apply ran"); return 0 }, nil, "--force")
	if got := calls(); len(got) != 0 {
		t.Errorf("ran %q", got)
	}
}

func TestManyTargetsTakeSeveralCalls(t *testing.T) {
	calls := logged(t)
	targets := make([]string, 5000)
	for i := range targets {
		targets[i] = "/" + strings.Repeat("a", 99)
	}
	out, _, status := Status(targets, "--exclude=scripts")
	if status != 0 || out != "out\nout" {
		t.Errorf("status %d, output %q", status, out)
	}
	if got := calls(); len(got) != 2 || !strings.HasPrefix(got[0], "status,--exclude=scripts,--recursive=false,") {
		t.Errorf("ran %q", got)
	}
}
