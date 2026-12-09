package dotfiles

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
)

// ListFile is the file, at the state repo's root, that holds the user's part of
// the catalog. Its name starts with a dot, so chezmoi never deploys it.
const ListFile = ".macelium-catalog"

const listHeader = "# The files you added to macelium's catalog. Don't edit this by hand: run\n" +
	"# `macelium config catalog add <path>` or `macelium config catalog remove <path>`.\n"

// UserList is the user's part of the catalog, by path from the home directory:
// true for a path macelium looks for, and false for a retired one, which was
// removed. No entry is a path it was never told of.
type UserList map[string]bool

// The words that start a line of ListFile.
const (
	addedWord   = "added"
	removedWord = "removed"
)

// CanList reports whether a line of ListFile, and of this Mac's record of what
// it ignores, can hold rel, a clean path from the home directory.
func CanList(rel string) bool {
	return filepath.IsLocal(rel) && rel != "." && filepath.Clean(rel) == rel && ignored.Dotfile(rel).Key != ""
}

// ReadList returns the user's part of the catalog in the state repo at repo,
// empty without one.
func ReadList(repo string) (UserList, error) {
	file := filepath.Join(repo, ListFile)
	text, err := component.ReadText(file)
	if err != nil {
		return nil, err
	}
	list := UserList{}
	for i, line := range strings.Split(text, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		word, path, _ := strings.Cut(line, " ")
		rel, fromHome := strings.CutPrefix(path, "~/")
		_, repeated := list[rel]
		if word != addedWord && word != removedWord || !fromHome || !CanList(rel) || repeated {
			return nil, fmt.Errorf("couldn't read the catalog: %s:%d: not a line macelium wrote: %s", file, i+1, line)
		}
		list[rel] = word == addedWord
	}
	return list, nil
}

// String returns the list as ListFile holds it.
func (l UserList) String() string {
	var b strings.Builder
	b.WriteString(listHeader)
	for _, rel := range slices.Sorted(maps.Keys(l)) {
		word := removedWord
		if l[rel] {
			word = addedWord
		}
		b.WriteString(word + " ~/" + rel + "\n")
	}
	return b.String()
}

// Added returns the paths the user added that are not built in, sorted.
func (l UserList) Added() []string { return l.paths(true) }

// retired returns the retired paths that are not built in, sorted.
func (l UserList) retired() []string { return l.paths(false) }

func (l UserList) paths(active bool) []string {
	var paths []string
	for _, rel := range slices.Sorted(maps.Keys(l)) {
		if l[rel] == active && !IsBuiltIn(rel) {
			paths = append(paths, rel)
		}
	}
	return paths
}
