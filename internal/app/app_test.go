package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ui"
)

// A section's choices name how many of its items they update, add or ignore
// and where, and warn when some is a file edited on both sides.
func TestBulkLabelNamesTheItemsAndWarnsOfLostEdits(t *testing.T) {
	files := noun{"file", "files"}
	restore, adopt := component.Restore, component.AdoptAll
	for _, c := range []struct {
		r          component.Resolution
		n, askable int
		bothSides  bool
		want       string
	}{
		{restore, 3, 3, false, "Update all 3 files on this Mac from macelium-state"},
		{adopt, 3, 3, false, "Update all 3 files in macelium-state from this Mac"},
		{restore, 1, 1, false, "Update this file on this Mac from macelium-state"},
		{adopt, 1, 1, false, "Update this file in macelium-state from this Mac"},
		{restore, 2, 3, false, "Update 2 files on this Mac from macelium-state, and go through the other 1"},
		{adopt, 2, 3, false, "Update 2 files in macelium-state from this Mac, and go through the other 1"},
		{restore, 1, 3, false, "Update 1 file on this Mac from macelium-state, and go through the other 2"},
		{adopt, 1, 3, false, "Update 1 file in macelium-state from this Mac, and go through the other 2"},
		{restore, 3, 3, true, "Update all 3 files on this Mac from macelium-state (⚠ loses edits on this Mac)"},
		{adopt, 3, 3, true, "Update all 3 files in macelium-state from this Mac (⚠ loses edits in macelium-state)"},
		{restore, 1, 1, true, "Update this file on this Mac from macelium-state (⚠ loses edits on this Mac)"},
		{adopt, 2, 3, true, "Update 2 files in macelium-state from this Mac, and go through the other 1 (⚠ loses edits in macelium-state)"},
	} {
		if got := bulkLabel(c.r, "macelium-state", files, c.n, c.askable, false, c.bothSides); got != c.want {
			t.Errorf("bulkLabel(%s, %d of %d, %v) = %q, want %q", c.r, c.n, c.askable, c.bothSides, got, c.want)
		}
	}
	if got := bulkLabel(restore, "s", itemNoun(&unnamedComponent{}), 1, 1, false, false); got != "Update this item on this Mac from s" {
		t.Errorf("a component outside sectionNames: %q", got)
	}
	for _, c := range []struct {
		r          component.Resolution
		n, askable int
		want       string
	}{
		{adopt, 9, 9, "Add all 9 files to macelium-state"},
		{adopt, 1, 1, "Add this file to macelium-state"},
		{adopt, 4, 9, "Add 4 files to macelium-state, and go through the other 5"},
		{component.Ignore, 9, 9, "Ignore all 9 files on this Mac"},
		{component.Ignore, 4, 9, "Ignore 4 files on this Mac, and go through the other 5"},
	} {
		if got := bulkLabel(c.r, "macelium-state", files, c.n, c.askable, c.r == adopt, false); got != c.want {
			t.Errorf("bulkLabel(%s, %d of %d) of new items = %q, want %q", c.r, c.n, c.askable, got, c.want)
		}
	}
}

// unnamedComponent is a component outside sectionNames.
type unnamedComponent struct{ component.Component }

func (*unnamedComponent) Name() string { return "other" }

// A choice's key and color name the version it keeps: r and blue for the
// state repo's, o and yellow for an override's, m and l and yellow for
// this Mac's.
func TestChoiceKeysAndColorsNameTheVersionKept(t *testing.T) {
	for _, c := range []struct {
		r          component.Resolution
		overridden bool
		key, color string
	}{
		{component.Restore, false, "r", ui.Repo},
		{component.Restore, true, "o", ui.Mac},
		{component.RestoreShared, true, "r", ui.Repo},
		{component.AdoptAll, false, "m", ui.Mac},
		{component.AdoptAll, true, "m", ui.Mac},
		{component.AdoptLocal, false, "l", ui.Mac},
		{component.AdoptLocal, true, "l", ui.Mac},
		{component.Ignore, false, "i", ui.Mac},
		{component.MergeBoth, false, "b", ""},
		{component.Skip, true, "s", ""},
	} {
		if key, color := choiceKey(c.r, c.overridden), sideColor(c.r, c.overridden); key != c.key || color != c.color {
			t.Errorf("%s (overridden %v): key %q color %q, want %q %q", c.r, c.overridden, key, color, c.key, c.color)
		}
	}
}

func TestShellQuoteIsBashsPrintfQ(t *testing.T) {
	for _, s := range []string{
		"", "plain", "two words", "`git fetch` exited 128: fatal: it's gone", "a=b,c:d", "~home", "#hash", "x~y#z",
		"tab\there", "line\nbreak", `back\slash "quoted" $var *glob? [x] {y} (z) <a> |&; !^`, "ünïcode",
		"Homebrew → upgrades — it's\\ \x1b\a\v\x7f",
	} {
		cmd := exec.Command("/bin/bash", "-c", `printf %q "$1"`, "_", s)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		want, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := shellQuote(s); got != string(want) {
			t.Errorf("shellQuote(%q) = %s, bash gives %s", s, got, want)
		}
	}
}

func TestParseStateRepoTakesOwnerRepoOrAGitURL(t *testing.T) {
	for _, c := range []struct {
		arg                     string
		ok, github              bool
		host, repoPath, url, nm string
	}{
		{"me/state", true, true, "github.com", "me/state", "https://github.com/me/state", "me/state"},
		{"me/state.git", true, true, "github.com", "me/state", "https://github.com/me/state", "me/state"},
		{"git@github.com:Me/State.git", true, true, "github.com", "Me/State", "git@github.com:Me/State.git", "Me/State"},
		{"https://git.example.org/me/state.git", true, false, "git.example.org", "me/state", "https://git.example.org/me/state.git", "https://git.example.org/me/state.git"},
		{"ssh://git@git.example.org:2222/me/state", true, false, "git.example.org", "me/state", "ssh://git@git.example.org:2222/me/state", "ssh://git@git.example.org:2222/me/state"},
		{"state", false, false, "", "", "", ""},
		{"https://github.com/me/state/extra", false, true, "", "", "", ""},
		{"ftp://git.example.org/me/state", false, false, "", "", "", ""},
	} {
		r, ok := parseStateRepo(c.arg)
		if ok != c.ok {
			t.Errorf("%s: ok %v", c.arg, ok)
			continue
		}
		if ok && ((r.forge != nil) != c.github || r.host != c.host || r.repoPath != c.repoPath || r.url != c.url || r.name != c.nm) {
			t.Errorf("%s: got %+v", c.arg, r)
		}
	}
	r, _ := parseStateRepo("me/state")
	if !r.names("git@github.com:ME/STATE.git") || r.names("https://github.com/me/other") {
		t.Error("names compares GitHub's paths in any case, and only them")
	}
}

func TestForgeOfFindsGitHubInEachURLForm(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/me/state":          "me/state",
		"https://GitHub.com/me/state.git":      "me/state",
		"ssh://git@github.com/me/state.git":    "me/state",
		"git@github.com:me/state.git":          "me/state",
		"github-work:me/state":                 "",
		"https://git.example.org/me/state.git": "",
		"/Users/me/state.git":                  "",
	} {
		f, path := forgeOf(url)
		if (f != nil) != (want != "") || f != nil && path != want {
			t.Errorf("%s: forge %v, path %q", url, f, path)
		}
	}
}

func TestBrewFailureHintsNameAppManagementAndTheLeftoverCopy(t *testing.T) {
	cases := []struct {
		name   string
		output []string
		want   []string
	}{
		{"an unrelated failure", []string{"Upgrading wget", "Error: wget: Download failed"}, nil},
		{"a refused delete", []string{
			"chown: /Applications/Shottr.app/Contents: Operation not permitted",
			"Error: shottr: Permission denied @ apply2files - /Applications/Shottr.app/Contents/CodeResources",
		}, []string{"App Management"}},
		{"a leftover copy", []string{
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
		}, []string{"mv /opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app ~/.Trash/"}},
		{"two leftover copies, one twice", []string{
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
			"Error: tom: It seems there is already an App at '/opt/homebrew/Caskroom/tom/1.0/Tom's App.app'.",
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
		}, []string{"Shottr.app ~/.Trash/", `Tom\'s\ App.app ~/.Trash/`}},
		{"a permission failure outside /Applications", []string{
			"Error: Permission denied @ rb_sysopen - /opt/homebrew/var/x",
			"xattr: /System/Applications/Mail.app: Operation not permitted",
			"chown: /Users/me/Applications/x.app: Operation not permitted",
		}, nil},
	}
	for _, c := range cases {
		got := brewFailureHints(c.output, func() string { return "Ghostty" })
		if len(got) != len(c.want) {
			t.Errorf("%s: hints %q, want %d", c.name, got, len(c.want))
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s: hint %q lacks %q", c.name, got[i], w)
			}
		}
	}
}

func TestValidateStateFilesReparsesWhatTheManifestNames(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("macelium.conf", "contract 1\nbrewfile Brewfile.mac\n")
	write("Brewfile.mac", "brew \"jq\n")
	write("Brewfile", "brew \"jq\n")
	write("macos.sh", "echo hi\n")
	if err := validateStateFiles(root, []string{"Brewfile"}); err != nil {
		t.Errorf("a Brewfile the manifest does not name: %v", err)
	}
	for _, p := range []string{"Brewfile.mac", "macos.sh"} {
		if err := validateStateFiles(root, []string{p}); err == nil {
			t.Errorf("%s: no error", p)
		}
	}
	write("macelium.conf", "contract 1\nnonsense\n")
	if err := validateStateFiles(root, []string{"macelium.conf"}); err == nil || !strings.Contains(err.Error(), "holds more than declarations") {
		t.Errorf("macelium.conf: %v", err)
	}
}

// The summary's upgrade names wrap at a comma, and a name too long for a
// line has one of its own.
func TestWrapNamesBreaksAtCommas(t *testing.T) {
	for _, c := range []struct {
		names []string
		width int
		want  []string
	}{
		{[]string{"bat", "glab", "uv"}, 80, []string{"bat, glab, uv"}},
		{[]string{"bat", "glab", "uv"}, 10, []string{"bat, glab,", "uv"}},
		{[]string{"bat", "intellij-idea", "uv"}, 8, []string{"bat,", "intellij-idea,", "uv"}},
		{nil, 80, nil},
	} {
		if got := wrapNames(c.names, c.width); !slices.Equal(got, c.want) {
			t.Errorf("wrapNames(%q, %d) = %q, want %q", c.names, c.width, got, c.want)
		}
	}
}

// The summary names a tap's formula by its short name, unless another
// upgrade shares it.
func TestUpgradeNamesKeepATapOnlyWhenShortNamesClash(t *testing.T) {
	item := func(key string) component.Item { return component.Item{Key: key} }
	got := upgradeNames([]component.Item{
		item("brew:formula:stripe/stripe-cli/stripe"), item("brew:formula:a/tap/foo"),
		item("brew:formula:b/tap/foo"), item("brew:cask:zen"),
	})
	want := []string{"stripe", "a/tap/foo", "b/tap/foo", "zen"}
	if !slices.Equal(got, want) {
		t.Errorf("upgradeNames = %q, want %q", got, want)
	}
}

// Only a line that can leave a zshrc or a gitconfig without breaking it, or
// the file it goes to, stands alone.
func TestStandsAlone(t *testing.T) {
	for _, c := range []struct {
		gitconfig bool
		content   string
		line      int
		want      bool
	}{
		{false, "export GITHUB_TOKEN=abc", 1, true},
		{false, "export GITHUB_TOKEN=$(security find-generic-password -s gh -w)", 1, true},
		{false, "export GITHUB_TOKEN=${OTHER:-abc}", 1, true},
		{false, "export GITHUB_TOKEN=$(\n  security find-generic-password -s gh -w\n)", 1, false},
		{false, "export API_KEYS=(\n  abc\n)", 1, false},
		{false, "export GITHUB_TOKEN=${OTHER:-\nabc}", 1, false},
		{false, "export GITHUB_TOKEN=`\n  cat token\n`", 1, false},
		{false, "export GITHUB_TOKEN=abc; cat <<EOF\ntext\nEOF", 1, false},
		{false, "export GITHUB_TOKEN=\"abc\ndef\"", 1, false},
		{false, "export GITHUB_TOKEN=abc && \n  echo set", 1, false},
		{false, "[[ -n $work ]] &&\nexport GITHUB_TOKEN=abc\necho set", 2, false},
		{false, "  export GITHUB_TOKEN=abc", 1, false},
		{true, "\textraHeader = \"Authorization: (abc\"", 1, true},
		{true, "\textraHeader = abc\\\n\tdef", 1, false},
	} {
		if got := standsAlone(c.gitconfig, strings.Split(c.content, "\n"), c.line); got != c.want {
			t.Errorf("standsAlone(%v, %q, %d) = %v", c.gitconfig, c.content, c.line, got)
		}
	}
}
