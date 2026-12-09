package dotfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEveryFileLookedForHasASource(t *testing.T) {
	data, err := os.ReadFile("testdata/sources.tsv")
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.HasPrefix(line, "#") || line == "path\tsource" {
			continue
		}
		path, source, _ := strings.Cut(line, "\t")
		if sources[path] != "" {
			t.Errorf("%s has two records", path)
		}
		sources[path] = source
	}
	for _, a := range lookedFor {
		for _, f := range a.files {
			if !strings.HasPrefix(sources[f.path], "https://") {
				t.Errorf("%s has no source, or is listed twice: %q", f.path, sources[f.path])
			}
			delete(sources, f.path)
			if !filepath.IsLocal(f.path) || filepath.Clean(f.path) != f.path {
				t.Errorf("%s is not a path from the home directory", f.path)
			}
			if localOf(f.path).path != f.local.path {
				t.Errorf("%s has another entry", f.path)
			}
		}
	}
	for path := range sources {
		t.Errorf("%s has a record and no entry", path)
	}
}

func TestLooksForTheSettingsOfCommonTools(t *testing.T) {
	var names, local []string
	for _, a := range lookedFor {
		if slices.Contains(names, a.name) || len(a.files) == 0 {
			t.Errorf("%s is listed twice, or has no files", a.name)
		}
		names = append(names, a.name)
		for _, f := range a.files {
			if f.local.path != "" {
				local = append(local, f.local.path)
			}
		}
	}
	if len(names) < 40 || len(names) > 50 {
		t.Errorf("%d tools", len(names))
	}
	for _, name := range []string{"zsh", "bash", "fish", "git", "ssh", "Ghostty", "Starship", "direnv", "btop", "VS Code", "Claude Code", "mise"} {
		if !slices.Contains(names, name) {
			t.Errorf("%s is missing", name)
		}
	}
	// One Mac's lines, a git identity nothing keeps, and one Mac's state.
	never := append(local, ".config/git/config", ".claude/settings.json", ".codex/config.toml", ".claude.json")
	for _, a := range lookedFor {
		for _, f := range a.files {
			if slices.Contains(never, f.path) {
				t.Errorf("%s is looked for", f.path)
			}
		}
	}
	for _, path := range []string{".config/git/ignore", ".ssh/config", ".claude/CLAUDE.md"} {
		if !slices.ContainsFunc(lookedFor, func(a app) bool {
			return slices.ContainsFunc(a.files, func(f dotfile) bool { return f.path == path })
		}) {
			t.Errorf("%s is not looked for", path)
		}
	}
	startup := []string{
		".zshenv", ".zprofile", ".zshrc", ".zlogin", ".zlogout",
		".bashrc", ".bash_profile", ".bash_login", ".profile", ".bash_logout",
	}
	for _, path := range startup {
		l := localOf(path)
		want := "[[ -r ~/" + path + ".local ]] && source ~/" + path + ".local"
		if path == ".profile" {
			want = "[ -r ~/.profile.local ] && . ~/.profile.local"
		}
		if l.path != path+".local" || l.loads != want || l.syntax != shellSyntax {
			t.Errorf("%s has %+v", path, l)
		}
	}
}
