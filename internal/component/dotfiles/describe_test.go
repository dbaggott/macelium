package dotfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/gitdiff"
)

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
// is edited on both sides when what chezmoi last wrote is not what it would
// write now.
func TestDescribeNamesWhichSideChanged(t *testing.T) {
	sum := sha256.Sum256([]byte("written\n"))
	written := hex.EncodeToString(sum[:])
	componenttest.Stub(t, "chezmoi", `case "$1" in
state) printf '{"entryState": {"/home/.same": {"contentsSHA256": "`+written+`"}, "/home/.both": {"contentsSHA256": "`+written+`"}}}' ;;
cat) if [ "$2" = /home/.same ]; then printf 'written\n'; else printf 'changed\n'; fi ;;
esac`)
	env := &component.Env{Home: "/home", RepoName: "dotstate"}
	c := &Component{}
	for _, tc := range []struct{ line, name, status string }{
		{" M .a", "~/.a", "changed in dotstate"},
		{"MM .same", "~/.same", "edited on this Mac"},
		{"MM .both", "~/.both", "edited on both sides"},
		{"MM .unrecorded", "~/.unrecorded", "edited on this Mac"},
		{" A .new", "~/.new", "new in dotstate"},
		{" D .gone", "~/.gone", "removed in dotstate"},
		{"DA .deleted", "~/.deleted", "deleted on this Mac"},
		{" R .run.sh", "~/.run.sh", "script to run"},
		{"AM .odd", "~/.odd", "created since chezmoi last wrote it, to be changed"},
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
