package dotfiles

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/syncrecord"
	"github.com/dbaggott/macelium/internal/wording"
)

// The tests expect a Mac's wording, whatever they run on.
func init() { wording.SetMachine("Mac") }

// Each file's part is keyed by its path on this Mac, with its git header
// lines left out, its sides labeled, and its lines counted.
func TestSplitDiffLabelsTheSidesAndCountsTheLines(t *testing.T) {
	diff := "diff --git a/.zshrc b/.zshrc\n" +
		"index 111..222 100644\n" +
		"--- a/.zshrc\n" +
		"+++ b/.zshrc\n" +
		"@@ -1,3 +1,2 @@\n" +
		" keep\n" +
		"-idea() {\n" +
		"--- not a header\n" +
		"+new\n" +
		"diff --git a/.config/new b/.config/new\n" +
		"new file mode 100644\n" +
		"index 000..333\n" +
		"--- /dev/null\n" +
		"+++ b/.config/new\n" +
		"@@ -0,0 +1 @@\n" +
		"+hello\n"
	got := splitDiff("/home", diff)
	want := map[string]gitdiff.File{
		"/home/.zshrc": {
			Path:    ".zshrc",
			Lines:   []string{"@@ -1,3 +1,2 @@", " keep", "-idea() {", "--- not a header", "+new"},
			Added:   1,
			Removed: 2,
		},
		"/home/.config/new": {
			Path:   ".config/new",
			Header: []string{"new file mode 100644"},
			Lines:  []string{"@@ -0,0 +1 @@", "+hello"},
			Added:  1,
			New:    true,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// git quotes a path with a byte outside printable ASCII in it.
func TestSplitDiffUnquotesAQuotedPath(t *testing.T) {
	diff := "diff --git \"a/caf\\303\\251\" \"b/caf\\303\\251\"\n" +
		"--- \"a/caf\\303\\251\"\n" +
		"+++ \"b/caf\\303\\251\"\n" +
		"@@ -1 +1 @@\n" +
		"-old\n" +
		"+new\n"
	if _, ok := splitDiff("/home", diff)["/home/café"]; !ok {
		t.Errorf("no diff for café: %+v", splitDiff("/home", diff))
	}
}

// A target's status names which side changed. A target edited on this Mac
// is edited on both sides when what was last synced is not what the state
// repo gives it now, and one deleted here says when removing it from the
// state repo would lose a change there.
func TestDescribeNamesWhichSideChanged(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `case "$1" in
cat) case "$2" in /home/.same|/home/.deleted) printf 'written\n' ;; *) printf 'changed\n' ;; esac ;;
esac`)
	env := &component.Env{Home: "/home", RepoName: "dotstate"}
	record := syncrecord.New()
	for _, rel := range []string{".same", ".both", ".deleted", ".changed"} {
		record.Set("/home/"+rel, syncrecord.Entry{Commit: "c", Hash: "644:" + syncrecord.Of([]byte("written\n"))})
	}
	c := &Component{record: record, repo: map[string]repoState{}}
	for _, tc := range []struct{ line, name, status string }{
		{" M .a", "~/.a", "changed in dotstate"},
		{"MM .same", "~/.same", "edited on this Mac"},
		{"MM .both", "~/.both", "edited on both sides"},
		{"MM .unrecorded", "~/.unrecorded", "edited on this Mac"},
		{" A .new", "~/.new", "new in dotstate"},
		{" D .gone", "~/.gone", "removed in dotstate"},
		{"DA .deleted", "~/.deleted", "deleted on this Mac"},
		{"DA .changed", "~/.changed", "deleted on this Mac; dotstate" + ChangedSince},
		{" R .run.sh", "~/.run.sh", "script to run"},
		{"MD .odd", "~/.odd", "edited since it was last synced, to be removed"},
	} {
		item := component.Item{Component: name, Summary: tc.line, Target: "/home/" + tc.line[3:]}
		gotName, gotStatus, ok := c.Describe(env, item)
		if !ok || gotName != tc.name || gotStatus != tc.status {
			t.Errorf("%q: got %q, %q, %v; want %q, %q", tc.line, gotName, gotStatus, ok, tc.name, tc.status)
		}
	}
	if gotName, gotStatus, _ := c.Describe(env, staleConfig("/repo")); gotName != "chezmoi's config" || gotStatus != "from an older config template" {
		t.Errorf("the stale config: got %q, %q", gotName, gotStatus)
	}
}

// Only a file whose mode the record and the source's name agree on has an
// unchanged source.
func TestWhetherASourcesModeIsAsSynced(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct {
		source, mode string
		want         bool
	}{
		{"dot_f", "644", true},
		{"executable_f", "644", false},
		{"f", "755", false},
		{"executable_f.tmpl", "755", true},
		{"private_executable_dot_f", "700", true},
		{"private_f", "644", false},
		{"readonly_f", "444", true},
		{"my_executable_f", "644", true},
		{"f_gone", "", false},
	} {
		source := filepath.Join(dir, tt.source)
		if tt.mode != "" {
			if err := os.WriteFile(source, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := modeAsSynced(source, syncrecord.Entry{Hash: tt.mode + ":x"}); got != tt.want {
			t.Errorf("%s synced at %s: %v, want %v", tt.source, tt.mode, got, tt.want)
		}
	}
	if modeAsSynced(filepath.Join(dir, "dot_f"), syncrecord.Entry{Hash: "symlink:x"}) {
		t.Error("a symlink's mode is as synced")
	}
}
