package dotfiles

import (
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
)

// on runs the test as on o.
func on(t *testing.T, o OS) {
	t.Helper()
	was := thisOS
	t.Cleanup(func() { SetOS(was) })
	SetOS(o)
}

func TestAFileForTheOtherOSIsLeftOffInEitherDirection(t *testing.T) {
	rules := osRules{marks: Marks{{".config/linux-app", Linux}}}
	for rel, want := range map[string]OS{
		"Library": MacOS, "Library/Preferences/x.plist": MacOS, ".config/linux-app": Linux,
		"Libraryish": "", ".Library/x": "", ".zshrc": "", ".yabairc": "",
	} {
		for _, this := range []OS{MacOS, Linux} {
			on(t, this)
			if got := rules.forOtherOS(rel); got != (want != "" && want != this) {
				t.Errorf("%s: %s left off: %v", this, rel, got)
			}
		}
	}
	const library = "Library/Application Support/Code/User/settings.json"
	home := t.TempDir()
	for this, offered := range map[OS][]string{MacOS: {library, ".yabairc"}, Linux: {".yabairc"}} {
		on(t, this)
		var found []string
		matches, err := NewCatalog(nil).Matches(&component.Env{Home: home})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			if m.Rel == ".yabairc" || m.Rel == library {
				found = append(found, m.Rel)
			}
		}
		if !slices.Equal(found, offered) {
			t.Errorf("%s: offers %q", this, found)
		}
	}
}
