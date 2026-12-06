package chezmoistate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestNeverWritten(t *testing.T) {
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	for _, d := range []string{"home-dir", "becomes-file", "source-dir"} {
		if err := os.Mkdir(at(d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	componenttest.Write(t, at("file"), "mine\n")
	componenttest.Write(t, at("source-file"), "repo\n")
	componenttest.Stub(t, "chezmoi", `case $2 in */home-dir) echo "`+at("source-dir")+`" ;; *) echo "`+at("source-file")+`" ;; esac`)
	recorded := map[string]Entry{at("written"): {}}
	componenttest.Write(t, at("written"), "x\n")
	for _, tc := range []struct {
		name, code, target string
		want               bool
	}{
		{"a file", " M", "file", true},
		{"a file the repo removes", " D", "file", true},
		{"a file edited since chezmoi wrote it", "MM", "file", false},
		{"a file with an entry and no hash", " M", "written", false},
		{"a file not on this Mac", " M", "absent", false},
		{"a directory that stays one", " M", "home-dir", false},
		{"a directory the repo removes", " D", "home-dir", true},
		{"a directory the repo has a file in place of", " M", "becomes-file", true},
	} {
		if got := NeverWritten(recorded, tc.code, at(tc.target)); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
