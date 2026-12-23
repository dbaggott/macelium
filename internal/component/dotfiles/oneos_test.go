package dotfiles

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// on runs the test as on o.
func on(t *testing.T, o OS) {
	t.Helper()
	was := thisOS
	t.Cleanup(func() { SetOS(was) })
	SetOS(o)
}

func TestAFileForTheOtherOSIsLeftOffInEitherDirection(t *testing.T) {
	was := lookedFor
	t.Cleanup(func() { lookedFor = was })
	lookedFor = append(slices.Clone(lookedFor), app{"Linux app", only(Linux, plain(".config/linux-app"))})
	for rel, want := range map[string]OS{
		"Library": MacOS, "Library/Preferences/x.plist": MacOS, ".yabairc": MacOS, ".config/linux-app": Linux,
		"Libraryish": "", ".Library/x": "", ".zshrc": "", ".config/yabai": "",
	} {
		for _, this := range []OS{MacOS, Linux} {
			on(t, this)
			if got := (osRules{}).forOtherOS(rel); got != (want != "" && want != this) {
				t.Errorf("%s: %s left off: %v", this, rel, got)
			}
		}
	}
	home := t.TempDir()
	for this, offered := range map[OS]string{MacOS: ".yabairc", Linux: ".config/linux-app"} {
		on(t, this)
		var found []string
		matches, err := NewCatalog(nil).Matches(&component.Env{Home: home})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			if m.Rel == ".yabairc" || m.Rel == ".config/linux-app" {
				found = append(found, m.Rel)
			}
		}
		if !slices.Equal(found, []string{offered}) {
			t.Errorf("%s: offers %q", this, found)
		}
	}
}

func TestUnsuitedLines(t *testing.T) {
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, "omz/oh-my-zsh.sh"), "")
	t.Setenv("UNSET_HERE", "")
	omz, p10k := "Oh My Zsh", "Powerlevel10k"
	for _, c := range []struct {
		rel   string
		text  string
		gives []string
		lines []string
		loads []Load
	}{
		{text: "a\n  source /opt/homebrew/x\nhelper = osxkeychain\npath=/home/linuxbrew", lines: []string{"source /opt/homebrew/x", "helper = osxkeychain"}},
		{text: `source "$ZSH/oh-my-zsh.sh"`, loads: []Load{{omz, `source "$ZSH/oh-my-zsh.sh"`}}},
		{text: "export ZSH=\"$HOME/omz\"\nsource $ZSH/oh-my-zsh.sh"},
		{text: "ZSH=~/omz\n. $ZSH/oh-my-zsh.sh"},
		{text: ". ~/.oh-my-zsh/oh-my-zsh.sh", gives: []string{".oh-my-zsh"}},
		{text: ". ~/.oh-my-zsh/oh-my-zsh.sh", gives: []string{".oh-my-zsh/custom/a.zsh"}, loads: []Load{{omz, ". ~/.oh-my-zsh/oh-my-zsh.sh"}}},
		{text: "export ZSH=$UNSET_HERE/omz\nsource $ZSH/oh-my-zsh.sh"},
		{text: "[[ -r $ZSH/oh-my-zsh.sh ]] && source $ZSH/oh-my-zsh.sh"},
		{text: `ZSH_THEME="powerlevel10k/powerlevel10k"`, loads: []Load{{p10k, `ZSH_THEME="powerlevel10k/powerlevel10k"`}}},
		{text: `ZSH_THEME="powerlevel10k/powerlevel10k"`, gives: []string{".oh-my-zsh/custom/themes/powerlevel10k/powerlevel10k.zsh-theme"}},
		{text: "source ~/powerlevel10k/powerlevel10k.zsh-theme", loads: []Load{{p10k, "source ~/powerlevel10k/powerlevel10k.zsh-theme"}}},
		{text: "[[ ! -f ~/.p10k.zsh ]] || source ~/.p10k.zsh"},
		{text: "# source $ZSH/oh-my-zsh.sh"},
		{rel: ".zshrc", text: "[[ $OSTYPE == darwin* ]] && source $ZSH/oh-my-zsh.sh"},
		{rel: ".zshrc", text: "if [ `uname` = Darwin ]; then\n  source $ZSH/oh-my-zsh.sh\nfi"},
		{rel: ".zshrc", text: "if [ `uname` = Linux ]; then\n  source $ZSH/oh-my-zsh.sh\nfi", loads: []Load{{omz, "source $ZSH/oh-my-zsh.sh"}}},
	} {
		on(t, Linux)
		got := unsuited(home, c.rel, c.text, func() []string { return c.gives })
		if want := (Unsuited{OS: MacOS, Lines: c.lines, Loads: c.loads}); !reflect.DeepEqual(got, want) {
			t.Errorf("%q, given %q:\n%+v, want\n%+v", c.text, c.gives, got, want)
		}
	}
	on(t, MacOS)
	if got := unsuited(home, "", "/opt/homebrew\n/home/linuxbrew/bin", func() []string { return nil }); got.OS != Linux || !slices.Equal(got.Lines, []string{"/home/linuxbrew/bin"}) {
		t.Errorf("on a Mac: %+v", got)
	}
}
