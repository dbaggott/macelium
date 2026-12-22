package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/wording"
)

// The tests expect a Mac's wording, whatever they run on.
func init() { wording.SetMachine("Mac") }

// styled is a Go string literal's styling: a color, or the mark of a step,
// a rule, a gutter, a warning or something done.
var styled = regexp.MustCompile(`\\(033|x1b|u001b)\[[0-9;]*m|==> |──|│|⚠|✔`)

// The other packages style what they print through this one. The banner is
// a drawing, with colors of its own.
func TestOnlyThisPackageStylesOutput(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path == filepath.Join("..", "ui") {
			return filepath.SkipDir
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || path == filepath.Join("..", "term", "banner.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "//") && styled.MatchString(line) {
				t.Errorf("%s:%d styles its output itself, not through internal/ui: %s", path, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func printed(print func(Printer)) string {
	var out strings.Builder
	print(New(&out, false))
	return out.String()
}

// A line of the file that reads like a diff's header is shown as it is.
func TestSidesDiffSaysWhoseLinesAreWhose(t *testing.T) {
	f := gitdiff.Parse("diff --git a/f b/f\nold mode 100644\nnew mode 100755\n--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n--- a/f\n+++ b/f\n")[0]
	got := printed(func(p Printer) { p.SidesDiff(f, "state", 0) })
	want := "  │ old mode 100644\n  │ new mode 100755\n  │ - only on this Mac   + only in state\n  │ line 1\n  │ --- a/f\n  │ +++ b/f\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCommitDiffShowsANewFilesContentAndAnEditedOnesChanges(t *testing.T) {
	files := gitdiff.Parse("diff --git a/new b/new\nnew file mode 100755\n--- /dev/null\n+++ b/new\n@@ -0,0 +1,2 @@\n+one\n++two\n\\ No newline at end of file\n" +
		"diff --git a/old b/old\n--- a/old\n+++ b/old\n@@ -3 +3 @@ ctx\n-a\n+b\n")
	got := printed(func(p Printer) {
		p.CommitDiff(files[0], 0)
		p.CommitDiff(files[1], 2)
	})
	want := "  │ new file mode 100755\n  │ one\n  │ +two\n  │ line 3 · in ctx\n  │ -a\n  │ … 1 more lines\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// NO_COLOR leaves the bold.
func TestNoColorKeepsBold(t *testing.T) {
	for noColor, want := range map[string]string{"": "\n\033[1m==> x\033[0m\n\033[38;5;34m✔\033[0m y\n", "1": "\n\033[1m==> x\033[0m\n✔ y\n"} {
		t.Setenv("NO_COLOR", noColor)
		var out strings.Builder
		p := New(&out, true)
		p.Step("x")
		p.StepDone("y")
		if out.String() != want {
			t.Errorf("NO_COLOR=%q: got %q, want %q", noColor, out.String(), want)
		}
	}
}

// A hunk's header gives way to where it starts, and its context.
func TestHunkLocation(t *testing.T) {
	for header, want := range map[string]string{
		`@@ -34,8 +34,7 @@     "dnbg-workflow@dnbg": {`: `line 34 · in "dnbg-workflow@dnbg": {`,
		"@@ -1,2 +3 @@":   "line 3",
		"@@ -5,2 +0,0 @@": "line 5",
		"not a header @@": "not a header @@",
	} {
		if got := hunkLocation(header); got != want {
			t.Errorf("%q: got %q, want %q", header, got, want)
		}
	}
}
