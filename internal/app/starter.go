package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/forge"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// A new state repo starts with the files macelium needs and nothing of this
// Mac's but the git name and email asked for. resolve's questions fill it.

// askValue asks on the terminal, again while the reply and the default are
// both empty, and returns the reply, or the default for an empty one.
// It fails at end-of-file.
func askValue(question, def string) (string, bool) {
	for {
		answer, ok := term.Prompt(ui.Prompt(question, def))
		if !ok {
			term.WriteTTY("\n")
			return "", false
		}
		if answer == "" {
			answer = def
		}
		if answer != "" {
			return answer, true
		}
	}
}

// defaultAuthor returns the name and email to offer: git's, or else the
// account the default forge is signed in to's.
func defaultAuthor() (name, email string) {
	name, _ = run.Output("git", "config", "--global", "--includes", "user.name")
	email, _ = run.Output("git", "config", "--global", "--includes", "user.email")
	if name != "" && email != "" {
		return
	}
	accountName, accountEmail, err := forge.Default().Account()
	if err != nil {
		return
	}
	if name == "" {
		name = accountName
	}
	if email == "" {
		email = accountEmail
	}
	return
}

// askAuthor asks the git name and email a new state repo starts with. With
// no answer, it says the run stopped.
func (r *Run) askAuthor() (*staterepo.Author, bool) {
	name, email := defaultAuthor()
	r.println("\nYour git name and email, for macelium's commits and the git config your machines share.")
	name, ok := askValue("Git name", name)
	if ok {
		email, ok = askValue("Git email", email)
	}
	if !ok {
		r.stopUnanswered()
		return nil, false
	}
	return &staterepo.Author{Name: name, Email: email}, true
}

// stateFile is a file of the state repo, by its path there and its content.
type stateFile struct {
	path    string
	content []byte
}

// authorLine matches each line of a starter file that gives the git name or
// email.
var authorLine = regexp.MustCompile(`(?m)^(git_name|git_email) = "(?:[^"\\]|\\.)*"$`)

// starterFiles returns a new state repo's files, macelium.conf last, so that
// a checkout that has it has them all.
func starterFiles(author staterepo.Author) []stateFile {
	files := []stateFile{
		{".chezmoiroot", []byte("home\n")},
		{"AGENTS.md", []byte(stateDoc("AGENTS.md"))},
		{"CLAUDE.md", []byte(stateDoc("CLAUDE.md"))},
		{readme, []byte(userReadme())},
		{"Brewfile", []byte(brew.SelfLine + "\n")},
		{"macos.sh", []byte("# The macOS settings every machine has, a declaration a line:\n# https://github.com/dbaggott/macelium#configuration-reference\n")},
		{"home/.chezmoi.toml.tmpl", []byte("{{- /* macelium finds the state repo through chezmoi source-path, so the\n       config names this checkout as chezmoi's source. */ -}}\nsourceDir = {{ .chezmoi.workingTree | quote }}\n")},
		{"home/.chezmoidata.toml", []byte("# Values every machine shares: the author of macelium's commits, and the\n# name and email of the ~/.gitconfig it adds. Templates read them as\n# {{ .git_name }} and {{ .git_email }}. One machine's differences go in\n# ~/.gitconfig.local and ~/.zshrc.local, never here.\ngit_name = " + settings.Quote(author.Name) + "\ngit_email = " + settings.Quote(author.Email) + "\n")},
	}
	files = append(files, readmeImages...)
	return append(files, stateFile{"macelium.conf", []byte(fmt.Sprintf("# The manifest: https://github.com/dbaggott/macelium#configuration-reference\ncontract %d\n", baseContract))})
}

// writeStarter writes a new state repo's files at path, a missing or empty
// directory, which it makes a git repo, or a clone of an empty repo.
func (s *Session) writeStarter(path string, author staterepo.Author) error {
	if _, ok := gitTopLevel(path); !ok && s.interactive("git", "init", "-q", "-b", "main", path) != 0 {
		return fmt.Errorf("git init %s failed", path)
	}
	for _, f := range starterFiles(author) {
		file := filepath.Join(path, f.path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, f.content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// onlyStarter reports whether the checkout at path, never pushed, holds a new
// state repo's files and nothing else, in at most one commit, whatever git
// name and email they give.
func onlyStarter(path string) bool {
	if n, status := run.Output("git", "-C", path, "rev-list", "--count", "HEAD"); status == 0 && n != "1" {
		return false
	}
	listed, status := run.Output("git", "-C", path, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if status != 0 {
		return false
	}
	have := strings.FieldsFunc(listed, func(r rune) bool { return r == 0 })
	anyAuthor := func(content string) string { return authorLine.ReplaceAllString(content, "$1") }
	want := map[string]string{}
	for _, f := range starterFiles(staterepo.Author{}) {
		want[f.path] = anyAuthor(string(f.content))
	}
	for _, file := range have {
		content, ok := want[file]
		if !ok {
			return false
		}
		got, err := os.ReadFile(filepath.Join(path, file))
		if err != nil || anyAuthor(string(got)) != content {
			return false
		}
	}
	return len(have) == len(want)
}
