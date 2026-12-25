package dotfiles

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
)

// ListFile is the file, at the state repo's root, that holds the user's part of
// the catalog. Its name starts with a dot, so chezmoi never deploys it.
const ListFile = ".macelium-catalog"

// PatternContract is the first state repo contract whose catalog takes
// patterns and exclusions. Before it, every line names one file, whatever
// characters its path has.
const PatternContract = 3

const listHeader = "# The files you added to macelium's catalog. Don't edit this by hand: run\n" +
	"# `macelium config catalog add <path>` or `macelium config catalog remove <path>`.\n"

const marksHeader = "# Which OS files are for, as `macelium config catalog os <path> macos|linux|both` says.\n"

// Line is a line of the catalog: Path, from the home directory, names a file
// or is a pattern (pattern.go), and Exclude takes what it matches out.
type Line struct {
	Path    string
	Exclude bool
}

// Shown returns the line as the operator types and sees it.
func (l Line) Shown() string {
	if l.Exclude {
		return "!~/" + l.Path
	}
	return "~/" + l.Path
}

// IsPattern reports whether the line matches more than one path.
func (l Line) IsPattern() bool { return isPattern(l.Path) }

// File returns the path, from the home directory, of the one file a line that
// is no pattern names.
func (l Line) File() string { return literal(l.Path) }

// FileLine returns the line naming the file rel, from the home directory,
// alone, as an exclusion when exclude is.
func FileLine(rel string, exclude bool) Line { return Line{Path: escaped(rel), Exclude: exclude} }

// UserList is the user's part of the catalog, its lines in order: of the lines
// that match a file, the last decides.
type UserList []Line

// The words that start a line of ListFile. A removed line is from before
// PatternContract, and means only that its path is not in the catalog.
const (
	addedWord    = "added"
	excludedWord = "excluded"
	removedWord  = "removed"
)

// CanList reports whether a line of ListFile, and of this Mac's record of what
// it ignores, can hold rel, a clean path from the home directory.
func CanList(rel string) bool {
	return filepath.IsLocal(rel) && rel != "." && filepath.Clean(rel) == rel && ignored.Dotfile(rel).Key != ""
}

// SharedList is what ListFile holds: the user's part of the catalog, and which
// OS the user says files and scripts are for. One path can be in both.
type SharedList struct {
	Lines UserList
	Marks Marks
}

// ReadList returns what the state repo at repo has in ListFile, empty without
// one.
func ReadList(repo string) (SharedList, error) {
	file := filepath.Join(repo, ListFile)
	text, err := component.ReadText(file)
	if err != nil {
		return SharedList{}, err
	}
	contract := repoContract(repo)
	patterns := contract >= PatternContract
	var list SharedList
	seen, marked := map[string]bool{}, map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		word, path, _ := strings.Cut(line, " ")
		rel, fromHome := strings.CutPrefix(path, "~/")
		o, marks := ParseOS(word)
		marks = marks && contract >= OSContract
		known := marks || word == addedWord || word == removedWord || patterns && word == excludedWord
		among := seen
		if marks {
			among = marked
		}
		if !known || !fromHome || !CanList(rel) || among[rel] {
			return SharedList{}, fmt.Errorf("couldn't read the catalog: %s:%d: not a line macelium wrote: %s", file, i+1, line)
		}
		among[rel] = true
		if marks {
			list.Marks = append(list.Marks, Mark{Path: rel, OS: o})
			continue
		}
		if !patterns {
			rel = escaped(rel)
		}
		if word != removedWord {
			list.Lines = append(list.Lines, Line{Path: rel, Exclude: word == excludedWord})
		}
	}
	return list, nil
}

// String returns the list as ListFile holds it.
func (l SharedList) String() string {
	var b strings.Builder
	b.WriteString(listHeader)
	for _, line := range l.Lines {
		word := addedWord
		if line.Exclude {
			word = excludedWord
		}
		b.WriteString(word + " ~/" + line.Path + "\n")
	}
	if len(l.Marks) > 0 {
		b.WriteString(marksHeader)
	}
	for _, m := range l.Marks {
		b.WriteString(markWords[m.OS] + " ~/" + m.Path + "\n")
	}
	return b.String()
}

// contract returns the oldest contract that reads the list, or 0 for any.
func (l SharedList) contract() int {
	switch {
	case len(l.Marks) > 0:
		return OSContract
	case l.Lines.NeedsPatterns():
		return PatternContract
	}
	return 0
}

// NeedsPatterns reports whether the list has a line that only PatternContract
// reads: a pattern, an exclusion, or a path with a character a pattern escapes.
func (l UserList) NeedsPatterns() bool {
	return slices.ContainsFunc(l, func(line Line) bool {
		return line.Exclude || line.IsPattern() || line.Path != literal(line.Path)
	})
}

// Index returns the index of the line for path, from the home directory as a
// line holds it, or -1. A line in the same letter case comes before one in
// another, since a list written where case counts can hold both.
func (l UserList) Index(path string) int {
	if i := slices.IndexFunc(l, func(line Line) bool { return line.Path == path }); i >= 0 {
		return i
	}
	path = paths.FoldCase(path)
	return slices.IndexFunc(l, func(line Line) bool { return paths.FoldCase(line.Path) == path })
}

// Added returns the lines the user added, as shown, but for the paths the
// built-in catalog has.
func (l UserList) Added() []string {
	var shown []string
	for _, line := range l {
		if line.Exclude || line.IsPattern() || !IsBuiltIn(literal(line.Path)) {
			shown = append(shown, line.Shown())
		}
	}
	return shown
}

// Catalog is the whole catalog: the built-in files, then the user's lines.
type Catalog []Line

// NewCatalog returns the catalog with the user's lines, list.
func NewCatalog(list UserList) Catalog {
	var c Catalog
	for _, a := range BuiltIn() {
		for _, rel := range a.Files {
			c = append(c, Line{Path: escaped(rel)})
		}
	}
	return append(c, list...)
}

// Decider returns the last line that matches rel, a file's path from the
// home directory, and whether one does.
func (c Catalog) Decider(rel string) (Line, bool) {
	for i := len(c) - 1; i >= 0; i-- {
		if matches(c[i].Path, rel) {
			return c[i], true
		}
	}
	return Line{}, false
}

// Has reports whether the catalog takes in rel, a file's path from the home
// directory.
func (c Catalog) Has(rel string) bool {
	line, ok := c.Decider(rel)
	return ok && !line.Exclude
}

// Match is a path the catalog has macelium look at, from the home directory,
// with the pattern line that takes it in, or "" for a line naming it alone.
type Match struct {
	Rel, Pattern string
}

// Matches returns the paths, from the home directory, that the catalog has
// macelium look at on this Mac, in the order of the lines that find them, but
// for macelium's own and those left off this machine (osRules): each a line
// names alone, whether or not this Mac has it, and each regular file a pattern
// matches.
func (c Catalog) Matches(env *component.Env) ([]Match, error) {
	rules, err := readOSRules(env)
	if err != nil {
		return nil, err
	}
	var found []Match
	seen := map[string]bool{}
	for _, line := range c {
		if line.Exclude {
			continue
		}
		var rels []string
		if line.IsPattern() {
			rels = matchFiles(env, line.Path)
		} else if rel := literal(line.Path); !env.NeverShared.Has(filepath.Join(env.Home, rel)) {
			rels = []string{rel}
		}
		for _, rel := range rels {
			decider, ok := c.Decider(rel)
			same := paths.Comparable(filepath.Join(env.Home, rel), false)
			if !ok || decider.Exclude || seen[same] || rules.forOtherOS(rel) {
				continue
			}
			seen[same] = true
			m := Match{Rel: rel}
			if decider.IsPattern() {
				m.Pattern = decider.Path
			}
			found = append(found, m)
		}
	}
	return found, nil
}

// OtherOSOf returns the other OS when every file on this machine that the
// pattern line p matches and the catalog takes in is for that one alone
// (osRules), so that Matches has none of them, or "", as when there is no such
// file.
func (c Catalog) OtherOSOf(env *component.Env, p string) (OS, error) {
	rules, err := readOSRules(env)
	if err != nil {
		return "", err
	}
	var other OS
	for _, rel := range matchFiles(env, p) {
		switch {
		case !c.Has(rel):
		case !rules.forOtherOS(rel):
			return "", nil
		default:
			other = rules.osOf(rel)
		}
	}
	return other, nil
}
