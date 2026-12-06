// Package gitdiff reads a diff in git's format, without color.
package gitdiff

import (
	"strconv"
	"strings"
	"unicode"
)

// File is one file's part of a diff: its path, the header lines that say
// more than which file it is, such as a mode or a binary file's, its hunks'
// lines, and how many lines they add and remove.
type File struct {
	Path           string
	Header         []string
	Lines          []string
	Added, Removed int
	New, Deleted   bool
}

// Name is the file's path as it is shown, quoted when it holds a control
// character, which a terminal would act on.
func (f File) Name() string {
	if strings.ContainsFunc(f.Path, unicode.IsControl) {
		return strconv.Quote(f.Path)
	}
	return f.Path
}

// Parse returns each file's part of a diff, in order.
func Parse(diff string) []File {
	var files []File
	var f *File
	inHunk := false
	// A line of a file's own is led by a space, so an empty one is only what
	// follows the diff's last newline.
	for _, line := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
		if names, ok := strings.CutPrefix(line, "diff --git "); ok {
			files = append(files, File{Path: samePath(names)})
			f, inHunk = &files[len(files)-1], false
			continue
		}
		if f == nil {
			continue
		}
		inHunk = inHunk || strings.HasPrefix(line, "@@")
		if !inHunk {
			f.header(line)
			continue
		}
		switch {
		case strings.HasPrefix(line, "+"):
			f.Added++
		case strings.HasPrefix(line, "-"):
			f.Removed++
		}
		f.Lines = append(f.Lines, line)
	}
	return files
}

// header takes a line before the file's first hunk.
func (f *File) header(line string) {
	for _, side := range []struct{ label, prefix string }{{"--- ", "a/"}, {"+++ ", "b/"}} {
		if name, ok := strings.CutPrefix(line, side.label); ok {
			// git ends a name that holds a space with a tab.
			if p, ok := strings.CutPrefix(unquote(strings.TrimSuffix(name, "\t")), side.prefix); ok {
				f.Path = p
			}
			return
		}
	}
	if strings.HasPrefix(line, "index ") {
		return
	}
	f.New = f.New || strings.HasPrefix(line, "new file mode ")
	f.Deleted = f.Deleted || strings.HasPrefix(line, "deleted file mode ")
	f.Header = append(f.Header, line)
}

// samePath returns the path a diff --git line names on both its sides, a/
// and b/, or "" when they differ, as a rename's do. The sides are equally
// long, which tells them apart in a path with spaces.
func samePath(names string) string {
	half := len(names) / 2
	if len(names)%2 == 0 || names[half] != ' ' {
		return ""
	}
	a, inA := strings.CutPrefix(unquote(names[:half]), "a/")
	b, inB := strings.CutPrefix(unquote(names[half+1:]), "b/")
	if !inA || !inB || a != b {
		return ""
	}
	return b
}

// unquote returns a path as a git diff header names it, unquoted: git
// quotes a path with a quote or a byte outside printable ASCII in it, C
// style, which Go's quoting reads.
func unquote(path string) string {
	if strings.HasPrefix(path, `"`) {
		if p, err := strconv.Unquote(path); err == nil {
			return p
		}
	}
	return path
}
