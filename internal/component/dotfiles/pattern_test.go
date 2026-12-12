package dotfiles

import "testing"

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
		{".ssh/id_*", ".ssh/ID_ed25519", true},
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
