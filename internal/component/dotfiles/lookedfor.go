package dotfiles

import (
	"path"
	"strings"
)

// syntax is how a dotfile is written, which says what a line in it means once
// moved to another file.
type syntax int

const (
	shellSyntax syntax = iota
	gitconfigSyntax
)

// gitconfigPath is the file whose git name and email macelium keeps.
const gitconfigPath = ".gitconfig"

// app is an app whose files are offered for the state repo when it lacks them.
type app struct {
	name  string
	files []dotfile
}

// dotfile is a file, from the home directory, and its .local file, if it has
// one.
type dotfile struct {
	path  string
	local dotLocal
}

// dotLocal is the file, from the home directory, that holds this Mac's own
// lines of a dotfile. The dotfile ends with loads, which loads it, so that they
// come last. Both are in syntax.
type dotLocal struct {
	path, loads string
	syntax      syntax
}

var lookedFor = []app{
	{"zsh", []dotfile{{".zshrc", dotLocal{".zshrc.local", "[[ -r ~/.zshrc.local ]] && source ~/.zshrc.local", shellSyntax}}}},
	{"git", []dotfile{{gitconfigPath, dotLocal{".gitconfig.local", "[include]\n\tpath = ~/.gitconfig.local", gitconfigSyntax}}}},
	{"mise", []dotfile{{path: ".config/mise/config.toml"}}},
}

// localOf returns the .local file of the file rel, with no path when it has
// none.
func localOf(rel string) dotLocal {
	for _, a := range lookedFor {
		for _, f := range a.files {
			if f.path == rel {
				return f.local
			}
		}
	}
	return dotLocal{}
}

// shown returns the .local file as the operator sees it, or "" for none.
func (l dotLocal) shown() string {
	if l.path == "" {
		return ""
	}
	return path.Join("~", l.path)
}

// LocalFiles returns every .local file, as the operator sees it.
func LocalFiles() []string {
	var shown []string
	for _, a := range lookedFor {
		for _, f := range a.files {
			if f.local.path != "" {
				shown = append(shown, f.local.shown())
			}
		}
	}
	return shown
}

// loader names what loads the .local file.
func (l dotLocal) loader() string {
	if l.syntax == gitconfigSyntax {
		return "a section"
	}
	return "a line"
}

// loadedBy returns a dotfile's content with what loads its .local file at its
// end, when it has one and does not already.
func (l dotLocal) loadedBy(content string) string {
	content = strings.TrimRight(content, "\n")
	var nonBlank []string
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) != "" {
			nonBlank = append(nonBlank, line)
		}
	}
	n := len(strings.Split(l.loads, "\n"))
	if l.path == "" || strings.Join(nonBlank[max(0, len(nonBlank)-n):], "\n") == l.loads {
		return content
	}
	if l.syntax == gitconfigSyntax {
		content += "\n"
	}
	return content + "\n" + l.loads
}
