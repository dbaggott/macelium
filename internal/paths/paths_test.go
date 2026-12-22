package paths

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFoldCaseHoldsEqualWhatEqualFoldDoes(t *testing.T) {
	was := SetIgnoreCase(true)
	t.Cleanup(func() { SetIgnoreCase(was) })
	names := []string{".zshrc", ".ZSHRC", "ΟΔΟΣ", "οδος", "οδοσ", "É", "é", "e", "İ", "i", "I", "ı", "K", "\u212a", "k"}
	for _, a := range names {
		for _, b := range names {
			if got, want := FoldCase(a) == FoldCase(b), strings.EqualFold(a, b); got != want {
				t.Errorf("%s and %s: one %v, want %v", a, b, got, want)
			}
		}
	}
	if got := FoldCase("/Users/Me/.ZSHRC"); got != "/users/me/.zshrc" {
		t.Errorf("folded to %s", got)
	}
}

func TestPathsDifferingOnlyInCaseAreOneFileOnlyWithCaseIgnored(t *testing.T) {
	was := ignoreCase
	t.Cleanup(func() { SetIgnoreCase(was) })
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ignored := range []bool{true, false} {
		SetIgnoreCase(ignored)
		for _, whole := range []bool{true, false} {
			for a, b := range map[string]string{
				"dir":         "DIR",
				"dir/absent":  "dir/ABSENT",
				"absent/file": "ABSENT/file",
			} {
				a, b := Comparable(filepath.Join(home, a), whole), Comparable(filepath.Join(home, b), whole)
				if (a == b) != ignored {
					t.Errorf("case ignored %v, whole %v: %s and %s", ignored, whole, a, b)
				}
			}
		}
	}
}
