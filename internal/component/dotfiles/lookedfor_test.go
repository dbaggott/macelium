package dotfiles

import (
	"os"
	"path"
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

	dangerousSuffixes := []string{
		".pem", ".key", ".p12", ".pfx", ".jks", ".keystore",
		".env", ".boltdb",
	}
	dangerousNames := []string{
		"auth.json", "mcp-auth.json", "token.json", "credentials.json",
		"hosts.yml", "service.json", "firebase-key.json", "google-services.json",
		"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa", ".netrc",
	}
	for _, a := range lookedFor {
		for _, f := range a.files {
			p := strings.ToLower(f.path)
			base := path.Base(p)
			if slices.Contains(local, f.path) {
				t.Errorf("%s is a machine-local override", f.path)
			}
			for _, ext := range dangerousSuffixes {
				if strings.HasSuffix(base, ext) {
					t.Errorf("%s matches secret/state suffix %s", f.path, ext)
				}
			}
			if slices.Contains(dangerousNames, base) || strings.HasPrefix(base, ".env.") {
				t.Errorf("%s is a credential or state file", f.path)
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
		syntax := bashSyntax
		if strings.HasPrefix(path, ".z") {
			syntax = zshSyntax
		}
		if l.path != path+".local" || l.loads() != want || l.syntax != syntax {
			t.Errorf("%s has %+v", path, l)
		}
	}
}

func TestLookedForIsSortedByName(t *testing.T) {
	names := make([]string, len(lookedFor))
	for i, a := range lookedFor {
		names[i] = strings.ToLower(a.name)
	}
	if !slices.IsSorted(names) {
		t.Errorf("lookedFor is not sorted by name: %q", names)
	}
}

func TestBuiltInHasEveryFileLookedForAtTheDefaultFolders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	var got, want []string
	for _, a := range BuiltIn() {
		got = append(got, a.Files...)
	}
	for _, a := range lookedFor {
		for _, f := range a.files {
			want = append(want, f.path)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDnbgSettingsFollowXDGConfigHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")
	for _, c := range []struct {
		name, xdg string
		want      []string
	}{
		{"unset or empty", "", []string{
			".config/dnbg-plugins/config.json",
			".config/dnbg-plugins/reviewer/config.json",
			".config/dnbg-plugins/author/config.json",
			".config/dnbg-plugins/orchestrator/config.json",
		}},
		{"in the home folder", filepath.Join(home, "xdg"), []string{
			"xdg/dnbg-plugins/config.json",
			"xdg/dnbg-plugins/reviewer/config.json",
			"xdg/dnbg-plugins/author/config.json",
			"xdg/dnbg-plugins/orchestrator/config.json",
		}},
		{"outside the home folder", filepath.Join(filepath.Dir(home), "elsewhere"), nil},
		{"relative", "xdg", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", c.xdg)
			var got []string
			for _, a := range BuiltIn() {
				if a.Name == "dnbg plugins" {
					got = append(got, a.Files...)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("looked for at %q, want %q", got, c.want)
			}
			def := ".config/dnbg-plugins/config.json"
			if IsBuiltIn(def) != slices.Contains(c.want, def) {
				t.Errorf("IsBuiltIn(%q) = %t", def, IsBuiltIn(def))
			}
		})
	}
}
