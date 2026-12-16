package gitdiff

import (
	"slices"
	"strings"
	"testing"
)

// A file with no hunk, as an empty or a binary one, has no ---/+++ lines to
// name it.
func TestParseNamesEachFile(t *testing.T) {
	for diff, want := range map[string]string{
		"diff --git a/f b/f\nnew file mode 100644\nindex 0..1\n":                              "f",
		"diff --git a/my b/x b/my b/x\nold mode 100644\nnew mode 100755\n":                    "my b/x",
		"diff --git \"a/caf\\303\\251\" \"b/caf\\303\\251\"\nnew file mode 100644\n":          "café",
		"diff --git a/my f b/my f\n--- a/my f\t\n+++ b/my f\t\n@@ -1 +1 @@\n-a\n+b\n":         "my f",
		"diff --git a/old b/newer\n--- a/old\n+++ b/newer\n@@ -1 +1 @@\n-a\n+b\n":             "newer",
		"diff --git a/gone b/gone\ndeleted file mode 100644\n--- a/gone\n+++ /dev/null\n@@\n": "gone",
	} {
		if files := Parse(diff); len(files) != 1 || files[0].Path != want {
			t.Errorf("%q: got %+v, want %q", diff, files, want)
		}
	}
	if got := (File{Path: "a\x1b[2Kb"}).Name(); got != `"a\x1b[2Kb"` {
		t.Errorf("a control character is shown as %s", got)
	}
	if files := Parse(""); files != nil {
		t.Errorf("no diff: got %+v", files)
	}
}

func TestInvertIsTheDiffTheOtherWayRound(t *testing.T) {
	for _, tt := range []struct{ name, diff, want string }{
		{"a run of both", "old mode 100644\nnew mode 100755\n--- a/f\n+++ b/f\n@@ -1,4 +1,3 @@ ctx\n a\n-b\n-c\n+d\n e",
			"old mode 100755\nnew mode 100644\n@@ -1,3 +1,4 @@ ctx\n a\n-d\n+b\n+c\n e"},
		{"runs apart", "--- a/f\n+++ b/f\n@@ -1 +1,2 @@\n+x\n a\n@@ -9,2 +10 @@\n a\n-y", "@@ -1,2 +1 @@\n-x\n a\n@@ -10 +9,2 @@\n a\n+y"},
		{"no newline at the end", "--- a/f\n+++ b/f\n@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b", "@@ -1 +1 @@\n-b\n+a\n\\ No newline at end of file"},
		{"a new file", "new file mode 100644\n--- /dev/null\n+++ b/f\n@@ -0,0 +1 @@\n+a", "deleted file mode 100644\n@@ -1 +0,0 @@\n-a"},
	} {
		f := Parse("diff --git a/f b/f\n" + tt.diff + "\n")[0]
		got := f.Invert()
		if shown := strings.Join(append(slices.Clone(got.Header), got.Lines...), "\n"); shown != tt.want {
			t.Errorf("%s: got\n%s\nwant\n%s", tt.name, shown, tt.want)
		}
		if got.Added != f.Removed || got.Removed != f.Added || got.New != f.Deleted || got.Deleted != f.New {
			t.Errorf("%s: got %+v from %+v", tt.name, got, f)
		}
	}
}
