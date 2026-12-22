package paths

import (
	"os"
	"path/filepath"
	"testing"
)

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
