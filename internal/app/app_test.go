package app

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/testneeds"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/wording"
)

// The tests expect the macOS flow, whatever they run on.
func init() { platform.Use("darwin") }

func TestReconcileKnowsMaceliumsOwnPackage(t *testing.T) {
	if reconcile.Self != brew.SelfFormula {
		t.Errorf("Self is %q, want %q", reconcile.Self, brew.SelfFormula)
	}
}

// The README macelium writes carries the hash of its own text, which taking
// the hash out and hashing again reproduces.
func TestUserReadmeCarriesItsOwnHash(t *testing.T) {
	if template := stateDoc(readme); !strings.Contains(template, readmeHashMark) {
		t.Fatalf("README template has no hash line:\n%s", template)
	}
	text := userReadme()
	hash := readmeHashIn(text)
	if hash == "" || readmeHashOf(readmeWithoutHash(text)) != hash {
		t.Errorf("README hash %q does not match its text", hash)
	}
	if strings.Contains(text, readmeHashMark) {
		t.Error("README still holds the template's empty hash line")
	}
}

// A choice's color is that of the version it keeps: blue for the state
// repo's, and yellow for this Mac's and for one saved for this Mac only.
func TestChoiceColorsNameTheVersionKept(t *testing.T) {
	for keys, want := range map[string]string{"ru": ui.Repo, "oml": ui.Mac, "bsi": ""} {
		for _, key := range []byte(keys) {
			if got := sideColor(key); got != want {
				t.Errorf("%c: color %q, want %q", key, got, want)
			}
		}
	}
}

// A choice's label has where it lands in bold, whichever word the computer
// goes by.
func TestChoicesMarkWhereTheyLand(t *testing.T) {
	t.Cleanup(func() { wording.SetMachine("Mac") })
	const repo = "macelium-state"
	s := &Session{repoName: repo}
	setting := component.Item{Noun: component.Setting, Compared: &component.Compared{
		Mac:  &component.Entry{Value: "64", Exception: &component.Exception{As: component.AsLocal, Value: "48"}},
		Repo: &component.Entry{Value: "36"},
	}}
	for word, here := range map[string]string{"Mac": "this Mac", "machine": "this machine"} {
		wording.SetMachine(word)
		check := func(c term.Choice, want string) {
			t.Helper()
			if !strings.Contains(c.Label, want) || !slices.Contains(c.Marks, term.Mark{Text: want, Bold: true}) {
				t.Errorf("%q marks %+v, want %q in bold", c.Label, c.Marks, want)
			}
		}
		for outcome, want := range map[component.Outcome]string{
			reconcile.Follow: here, reconcile.Recorded: here, reconcile.Ignore: here,
			reconcile.Local: here + " only", reconcile.Share: repo,
		} {
			d := component.Decision{Item: setting, Outcome: outcome}
			check(s.choice(reconcile.Label(d, repo, 80), reconcile.Key(d)), want)
		}
		each := s.choice(reconcile.ChangedLabel(repo, 2, 1, reconcile.Split{}, 80), reconcile.Changed)
		check(each, here)
		check(each, repo)
	}
}

func TestShellQuoteIsBashsPrintfQ(t *testing.T) {
	testneeds.Mac(t, "macOS's bash 3.2")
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

func TestAPatternIgnoredInAnotherCaseIsNoLongerIgnoredOnlyWithCaseIgnored(t *testing.T) {
	was := paths.SetIgnoreCase(true)
	t.Cleanup(func() { paths.SetIgnoreCase(was) })
	for _, caseIgnored := range []bool{true, false} {
		paths.SetIgnoreCase(caseIgnored)
		home := t.TempDir()
		s := &Session{home: home, history: history.New(home, stateDir(home)), Out: io.Discard}
		if _, err := ignored.Add(s.history, home, []component.Ignored{ignored.Pattern(".Zsh/*")}); err != nil {
			t.Fatal(err)
		}
		if err := s.stopIgnoringPattern(dotfiles.Line{Path: ".zsh/*"}); err != nil {
			t.Fatal(err)
		}
		if keys, err := ignored.Keys(home); err != nil || (len(keys) == 0) != caseIgnored {
			t.Errorf("case ignored %v: still ignores %q, %v", caseIgnored, keys, err)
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
		{"https://me:tok123@git.example.org/me/state.git", true, false, "git.example.org", "me/state", "https://me:tok123@git.example.org/me/state.git", "https://git.example.org/me/state.git"},
		{"https://tok123@github.com/me/state", true, true, "github.com", "me/state", "https://tok123@github.com/me/state", "me/state"},
		{"https://me:my secret@git.example.org/me/state", false, false, "", "", "", ""},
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

// On Linux an SSH URL is read with git alone, whoever hosts it, and names the
// same repo as before.
func TestParseStateRepoOnLinuxTakesAnSSHURLAsPlainGit(t *testing.T) {
	t.Cleanup(func() { platform.Use("darwin") })
	platform.Use("linux")
	for arg, forged := range map[string]bool{
		"me/state": true, "https://github.com/me/state": true,
		"git@github.com:me/state": false, "ssh://git@github.com/me/state.git": false,
	} {
		r, ok := parseStateRepo(arg)
		if !ok || (r.forge != nil) != forged || r.repoPath != "me/state" {
			t.Errorf("%s: %v, %+v", arg, ok, r)
		}
		if !forged && r.name != arg {
			t.Errorf("%s: named %s", arg, r.name)
		}
		if !r.names("https://github.com/ME/state") || r.names("https://github.com/me/other") || r.names("https://git.example.org/me/state") {
			t.Errorf("%s: names compares GitHub's paths in any case, and only them", arg)
		}
	}
	if _, ok := parseStateRepo("git@github.com:state"); ok {
		t.Error("takes a path that is no GitHub repo's")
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
		ended  []string
	}{
		{"an unrelated failure", []string{"Upgrading wget", "Error: wget: Download failed"}, nil, nil},
		{"a refused delete", []string{
			"chown: /Applications/Shottr.app/Contents: Operation not permitted",
			"Error: shottr: Permission denied @ apply2files - /Applications/Shottr.app/Contents/CodeResources",
		}, []string{"App Management"}, nil},
		{"a leftover copy", []string{
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
		}, []string{"mv /opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app ~/.Trash/"}, nil},
		{"two leftover copies, one twice", []string{
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
			"Error: tom: It seems there is already an App at '/opt/homebrew/Caskroom/tom/1.0/Tom's App.app'.",
			"Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'.",
		}, []string{"Shottr.app ~/.Trash/", `Tom\'s\ App.app ~/.Trash/`}, nil},
		{"a permission failure outside /Applications", []string{
			"Error: Permission denied @ rb_sysopen - /opt/homebrew/var/x",
			"xattr: /System/Applications/Mail.app: Operation not permitted",
			"chown: /Users/me/Applications/x.app: Operation not permitted",
		}, nil, nil},
		{"a stopped ssh", nil, []string{"ssh-add"}, []string{"git", "ssh"}},
		{"another stopped program", nil, []string{"vim needed an answer"}, []string{"vim"}},
	}
	for _, c := range cases {
		got := brewFailureHints(c.output, c.ended, func() string { return "Ghostty" })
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

// An item's heading draws the state repo's name in color in its status alone,
// since the status is what names it: a path that holds the same word is not
// colored, and a status that names it nowhere leaves the heading uncolored.
func TestItemHeadingColorsTheStateRepoNameOnlyInItsStatus(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	p := ui.New(new(strings.Builder), true)
	s := &Session{repoName: "config"}
	const path = "~/.config/config/settings"
	for _, c := range []struct{ status, want string }{
		{"no longer in config", path + " · no longer in " + ui.Repo + "config" + ui.Reset + ui.Bold},
		{"deleted on this Mac", path + " · deleted on this Mac"},
	} {
		if got := s.itemHeading(p, path, c.status); got != c.want {
			t.Errorf("status %q: heading %q, want %q", c.status, got, c.want)
		}
	}
}

func TestClockGivesTheDateOnlyWhenItIsNotToday(t *testing.T) {
	now := time.Date(2026, 12, 11, 17, 30, 0, 0, time.Local)
	if got := clock(time.Date(2026, 12, 11, 10, 2, 0, 0, time.Local), now); got != "10:02" {
		t.Errorf("today: %q", got)
	}
	if got := clock(time.Date(2026, 12, 10, 23, 59, 0, 0, time.Local), now); got != "Dec 10 23:59" {
		t.Errorf("yesterday: %q", got)
	}
}

func TestNixStoreNoteCountsTheLinksIntoTheStore(t *testing.T) {
	for _, c := range []struct {
		store, of int
		want      string
	}{
		{1, 1, "It leads into /nix/store. If home-manager still manages it, its next switch fails, or moves the file aside, until you remove it from your home-manager configuration."},
		{1, 3, "1 of them leads into /nix/store. If home-manager still manages it, its next switch fails, or moves the file aside, until you remove it from your home-manager configuration."},
		{2, 3, "2 of them lead into /nix/store. If home-manager still manages them, its next switch fails, or moves the files aside, until you remove them from your home-manager configuration."},
		{2, 2, "2 of them lead into /nix/store. If home-manager still manages them, its next switch fails, or moves the files aside, until you remove them from your home-manager configuration."},
	} {
		if got := nixStoreNote(c.store, c.of); got != c.want {
			t.Errorf("nixStoreNote(%d, %d) = %q", c.store, c.of, got)
		}
	}
}
