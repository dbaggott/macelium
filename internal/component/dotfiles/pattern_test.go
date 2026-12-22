package dotfiles

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
)

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		p, rel string
		want   bool
	}{
		{".zsh/*", ".zsh/aliases.zsh", true},
		{".zsh/*", ".zsh/sub/aliases.zsh", false},
		{".zsh/**", ".zsh/sub/deeper/a.zsh", true},
		{".zsh/**", ".zsh/a.zsh", true},
		{".zsh/**/*.zsh", ".zsh/a.zsh", true},
		{".zsh/*.local.zsh", ".zsh/work.local.zsh", true},
		{".zsh/*.local.zsh", ".zsh/work.zsh", false},
		{".ssh/id_*", ".ssh/id_ed25519", true},
		{`a\*b`, "a*b", true},
		{`a\*b`, "axb", false},
		{".zshrc", ".zshrc", true},
		{"**/config", ".config/x/config", true},
	} {
		if got := matches(c.p, c.rel); got != c.want {
			t.Errorf("matches(%q, %q) = %v, want %v", c.p, c.rel, got, c.want)
		}
	}
}

func TestALineTakesInAFileInAnotherCaseOnlyWithCaseIgnored(t *testing.T) {
	was := paths.SetIgnoreCase(true)
	t.Cleanup(func() { paths.SetIgnoreCase(was) })
	for _, ignored := range []bool{true, false} {
		paths.SetIgnoreCase(ignored)
		if got := matches(".ssh/id_*", ".ssh/ID_ed25519"); got != ignored {
			t.Errorf("case ignored %v: matches %v", ignored, got)
		}
	}
}

func TestIndexFindsALineInAnotherCaseOnlyWithCaseIgnored(t *testing.T) {
	was := paths.SetIgnoreCase(true)
	t.Cleanup(func() { paths.SetIgnoreCase(was) })
	list := UserList{{Path: ".zshrc"}, {Path: ".Zsh/*"}}
	for ignored, want := range map[bool]int{true: 1, false: -1} {
		paths.SetIgnoreCase(ignored)
		if got := list.Index(".zsh/*"); got != want {
			t.Errorf("case ignored %v: index %d, want %d", ignored, got, want)
		}
	}
}

// A list a Linux machine wrote can hold two lines that a Mac takes for one.
func TestIndexPrefersTheLineInTheSameCase(t *testing.T) {
	was := paths.SetIgnoreCase(true)
	t.Cleanup(func() { paths.SetIgnoreCase(was) })
	list := UserList{{Path: ".Foo"}, {Path: ".foo"}}
	for path, want := range map[string]int{".Foo": 0, ".foo": 1, ".FOO": 0} {
		if got := list.Index(path); got != want {
			t.Errorf("%s: index %d, want %d", path, got, want)
		}
	}
}

func TestPatternShape(t *testing.T) {
	if !isPattern(".zsh/*") || isPattern(`a\*b`) || literal(`a\*b`) != "a*b" || escaped("a*b") != `a\*b` {
		t.Error("escapes")
	}
	if walkRoot(".zsh/sub/**") != ".zsh/sub" || walkRoot(".zsh/*.zsh") != ".zsh" || walkRoot("**") != "" {
		t.Errorf("walkRoot: %q %q %q", walkRoot(".zsh/sub/**"), walkRoot(".zsh/*.zsh"), walkRoot("**"))
	}
	if depth(".zsh/*") != 2 || depth(".zsh/**") != -1 {
		t.Error("depth")
	}
}

func TestMatchFilesFindsTheHomeFoldersOwnFiles(t *testing.T) {
	home := t.TempDir()
	for _, rel := range []string{".zshrc", ".bashrc", ".zsh/inner.rc", "notes"} {
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := matchFiles(&component.Env{Home: home}, ".*rc")
	slices.Sort(got)
	if want := []string{".bashrc", ".zshrc"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestMatchFilesFollowsALinkedFolderBeforeTheFirstStarOnly(t *testing.T) {
	home := t.TempDir()
	for _, rel := range []string{"dots/nvim/init.lua", "dots/nvim/lua/plugins.lua", "elsewhere/far.lua"} {
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{".config/nvim": "../dots/nvim", "dots/nvim/far": "../../elsewhere"} {
		path := filepath.Join(home, link)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, path); err != nil {
			t.Fatal(err)
		}
	}
	got := matchFiles(&component.Env{Home: home}, ".config/nvim/**")
	slices.Sort(got)
	if want := []string{".config/nvim/init.lua", ".config/nvim/lua/plugins.lua"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
