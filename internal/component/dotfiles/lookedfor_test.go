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
	if len(names) < 40 {
		t.Errorf("%d tools", len(names))
	}
	for _, name := range []string{"Zsh", "Bash", "fish", "Git", "SSH", "Ghostty", "Starship", "direnv", "btop", "VS Code", "Claude Code", "mise"} {
		if !slices.Contains(names, name) {
			t.Errorf("%s is missing", name)
		}
	}
	// One Mac's lines; a git identity nothing keeps; settings mixed with one
	// Mac's state or with API keys; and the settings of gh and k9s, whose
	// folders they create with modes macelium won't open to more users.
	never := append(local, ".config/git/config", ".claude/settings.json", ".codex/config.toml", ".claude.json",
		".config/zed/settings.json", ".gemini/settings.json", ".config/opencode/opencode.json", ".config/opencode/opencode.jsonc",
		".config/gh/config.yml",
		"Library/Application Support/k9s/config.yaml", ".config/k9s/config.yaml")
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
		want := "[ ! -r ~/" + path + ".local ] || . ~/" + path + ".local"
		if l.path != path+".local" || l.loads() != want || l.syntax != shellSyntax {
			t.Errorf("%s has %+v", path, l)
		}
	}
}

func TestDnbgSettingsFollowXDGConfigHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")
	for _, c := range []struct{ name, xdg, want string }{
		{"unset or empty", "", ".config/dnbg-plugins/config.json"},
		{"in the home folder", filepath.Join(home, "xdg"), "xdg/dnbg-plugins/config.json"},
		{"outside the home folder", filepath.Join(filepath.Dir(home), "elsewhere"), ""},
		{"relative", "xdg", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", c.xdg)
			var got []string
			for _, a := range BuiltIn() {
				if a.Name == "dnbg plugins" {
					got = append(got, a.Files...)
				}
			}
			if strings.Join(got, " ") != c.want {
				t.Errorf("looked for at %q, want %q", got, c.want)
			}
			if def := ".config/dnbg-plugins/config.json"; IsBuiltIn(def) != (c.want == def) {
				t.Errorf("IsBuiltIn(%q) = %t", def, IsBuiltIn(def))
			}
		})
	}
}
