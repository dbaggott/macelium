package dotfiles

import (
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
)

// A catalog line names files from the home directory, gitignore-style: a *
// matches any run of characters in one folder or file name, a ** folder
// matches any depth of folders, none included, and a \ makes the character
// after it plain. Any other character is itself, its letter case ignored where
// a path's is. A line matches files only, never a folder, so ~/.zsh/* is the
// folder's own files and ~/.zsh/** every file below it.

// isPattern reports whether a catalog line's path has a * that matches more
// than itself.
func isPattern(p string) bool {
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case '\\':
			i++
		case '*':
			return true
		}
	}
	return false
}

// literal returns the path a catalog line names when it is no pattern.
func literal(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '\\' && i+1 < len(p) {
			i++
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

// escaped returns a file's path as a catalog line that names it alone.
func escaped(rel string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`).Replace(rel)
}

// matches reports whether the catalog line's path p matches rel, a file's
// path from the home directory.
func matches(p, rel string) bool {
	return matchNames(strings.Split(paths.FoldCase(p), "/"), strings.Split(paths.FoldCase(rel), "/"))
}

func matchNames(pattern, names []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			for i := 0; i <= len(names); i++ {
				if matchNames(pattern[1:], names[i:]) {
					return true
				}
			}
			return false
		}
		if len(names) == 0 || !matchName(pattern[0], names[0]) {
			return false
		}
		pattern, names = pattern[1:], names[1:]
	}
	return len(names) == 0
}

// matchName reports whether one name of a pattern matches name.
func matchName(pattern, name string) bool {
	switch {
	case pattern == "":
		return name == ""
	case pattern[0] == '*':
		for i := 0; i <= len(name); i++ {
			if matchName(pattern[1:], name[i:]) {
				return true
			}
		}
		return false
	case pattern[0] == '\\' && len(pattern) > 1:
		pattern = pattern[1:]
	}
	return name != "" && pattern[0] == name[0] && matchName(pattern[1:], name[1:])
}

// walkRoot returns the folder, from the home directory, under which every
// file the pattern p matches is: its names before the first with a *.
func walkRoot(p string) string {
	names := strings.Split(p, "/")
	for i, n := range names {
		if isPattern(n) {
			return literal(strings.Join(names[:i], "/"))
		}
	}
	return literal(filepath.Dir(p))
}

// depth returns how many names deep under the home directory the files the
// pattern p matches are, or -1 for any depth.
func depth(p string) int {
	names := strings.Split(p, "/")
	for _, n := range names {
		if n == "**" {
			return -1
		}
	}
	return len(names)
}

// matchFiles returns the regular files on this Mac, from the home directory,
// that the pattern p matches, leaving out macelium's own. It follows a symlink
// to a folder in the names before its first *, and no other, and passes over
// a folder it can't read.
func matchFiles(env *component.Env, p string) []string {
	start := filepath.Join(env.Home, walkRoot(p))
	// Walked where it leads, each path found named through start.
	walked := start
	if isLink(start) {
		if real, err := filepath.EvalSymlinks(start); err == nil {
			walked = real
		}
	}
	limit := depth(p)
	var found []string
	_ = filepath.WalkDir(walked, func(path string, d fs.DirEntry, err error) error {
		path = start + strings.TrimPrefix(path, walked)
		if err != nil {
			if d != nil && d.IsDir() && path != start {
				return fs.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(env.Home, path)
		if d.IsDir() {
			if path != start && (env.NeverShared.Has(path) || limit >= 0 && strings.Count(rel, "/")+1 >= limit) {
				return fs.SkipDir
			}
			return nil
		}
		if adoptable(path) && matches(p, rel) && !env.NeverShared.Has(path) {
			found = append(found, rel)
		}
		return nil
	})
	return found
}
