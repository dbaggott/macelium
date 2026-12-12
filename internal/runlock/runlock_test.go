package runlock

import (
	"errors"
	"os"
	"strconv"
	"testing"
)

func TestTakeWritesTheHolderAndRefusesASecondTakeThatDoesNotWait(t *testing.T) {
	home := t.TempDir()
	t.Setenv(HolderVar, "")
	if err := Take(home, "resolve", func(Holder, bool) bool { t.Fatal("waited on a free lock"); return false }); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(HolderVar); got != strconv.Itoa(os.Getpid()) {
		t.Errorf("%s = %q", HolderVar, got)
	}
	var saw Holder
	var known bool
	err := Take(home, "diff", func(h Holder, k bool) bool { saw, known = h, k; return false })
	if !errors.Is(err, ErrHeld) {
		t.Fatalf("second take: %v", err)
	}
	if !known || saw.Command != "resolve" || saw.PID != os.Getpid() || saw.Started.IsZero() {
		t.Errorf("holder %+v, known %v", saw, known)
	}
}

func TestReadOfAnUnreadableOrEndedHolderIsUnknown(t *testing.T) {
	for _, text := range []string{"", "resolve\n", "resolve\nx\n2026-12-11T10:02:00Z\n", "resolve\n999999\n2026-12-11T10:02:00Z\n", "resolve\n1\nnot a time\n"} {
		home := t.TempDir()
		if err := os.MkdirAll(home+"/.local/state/macelium", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(File(home), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if h, known := Read(home); known {
			t.Errorf("%q read as %+v", text, h)
		}
	}
}
