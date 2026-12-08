//go:build harness

package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/term"
)

// These give Apply outcomes directly, with no menu but the commit's review, on
// a Mac whose Homebrew and settings keep what is done to them.

// outcomeMac is such a Mac, with c as its one component.
type outcomeMac struct {
	*Session
	out *bytes.Buffer
}

// newOutcomeMac returns a Mac with a state repo of files, hello installed, and
// the setting com.example.mac speed at 64.
func newOutcomeMac(t *testing.T, c component.Component, files map[string]string) outcomeMac {
	t.Helper()
	s, out := harnessSession(t)
	dir := t.TempDir()
	homebrew, err := os.ReadFile("../../tests/fixtures/homebrew")
	if err != nil {
		t.Fatal(err)
	}
	componenttest.Stub(t, "brew", "exit 1")
	if err := os.WriteFile(filepath.Join(strings.Split(os.Getenv("PATH"), ":")[0], "brew"), homebrew, 0o755); err != nil {
		t.Fatal(err)
	}
	brew.Applications = filepath.Join(dir, "Applications")
	t.Cleanup(func() { brew.Applications = "/nonexistent" })
	for name, value := range map[string]string{
		"HOMEBREW_MAC": filepath.Join(dir, "homebrew"), "HOMEBREW_CASKS": filepath.Join(dir, "casks"), "STUB_CASK_LIST": filepath.Join(dir, "cask.json"),
		"MACELIUM_HARNESS_APPLICATIONS": brew.Applications,
		"HOMEBREW_BUNDLE_BREW_SKIP":     "", "HOMEBREW_BUNDLE_CASK_SKIP": "", "HOMEBREW_BUNDLE_TAP_SKIP": "", "HOMEBREW_BUNDLE_MAS_SKIP": "", "HOMEBREW_BUNDLE_NO_UPGRADE": "",
	} {
		t.Setenv(name, value)
	}
	componenttest.Write(t, os.Getenv("HOMEBREW_MAC")+"/formulae", "hello\n")
	componenttest.Write(t, os.Getenv("HOMEBREW_CASKS"), "example-app|Example App|2.0||An example|com.example.app|\n")
	componenttest.Write(t, os.Getenv("STUB_CASK_LIST"), `[{"token": "example-app", "artifacts": [{"app": ["Example App.app"], "target": "/Applications/Example App.app"}]}]`)
	speed := filepath.Join(dir, "speed")
	componenttest.Write(t, speed, "64")
	componenttest.Stub(t, "defaults", `case "$1 $2" in
"write com.example.mac") shift 4; printf %s "$1" >'`+speed+`' ;;
"export com.example.mac") echo "<plist version=\"1.0\"><dict><key>speed</key><integer>$(cat '`+speed+`')</integer></dict></plist>" ;;
*) echo '<plist version="1.0"><dict/></plist>' ;;
esac`)
	approveCommit(t, s, out)
	for name, text := range files {
		componenttest.Write(t, filepath.Join(s.repo, name), text)
	}
	for _, args := range [][]string{
		{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "files"}, {"push", "-q"},
	} {
		if output, err := exec.Command("git", append([]string{"-C", s.repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	s.findCheckout()
	s.components = []component.Component{c}
	return outcomeMac{s, out}
}

// find runs the checks, and returns the one item found.
func (m outcomeMac) find(t *testing.T) component.Item {
	t.Helper()
	m.runChecks(true, component.Machine)
	items := m.triageItems()
	if len(items) != 1 {
		t.Fatalf("%d items: %+v, checks %+v\n%s", len(items), items, m.checkTable(), m.out)
	}
	return items[0]
}

// read returns a file's text, "" for none.
func read(t *testing.T, path string) string {
	t.Helper()
	text, err := component.ReadText(path)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// installed returns the formulae and casks Homebrew has.
func installed(t *testing.T) string {
	return strings.Join(strings.Fields(read(t, os.Getenv("HOMEBREW_MAC")+"/formulae")+read(t, os.Getenv("HOMEBREW_MAC")+"/casks")), " ")
}

// handApp puts Example App in Applications by hand, of another version than
// its cask's.
func handApp(t *testing.T) {
	componenttest.Write(t, filepath.Join(brew.Applications, "Example App.app/Contents/Info.plist"),
		`<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.app</string><key>CFBundleShortVersionString</key><string>1.0</string></dict></plist>`)
}

// R11 of https://github.com/dbaggott/macelium/issues/176, for packages. The
// merged row is TestTheStateRepoIsPublishedBeforeThisMacsRecords's, and the
// values' are TestEachOutcomeOfASettingSavedInBoth's.
func TestApplyCarriesOutEachOutcome(t *testing.T) {
	const hello, wget, app = "brew \"hello\"\n", "brew \"hello\"\nbrew \"wget\"\n", "brew \"hello\"\ncask \"example-app\"\n"
	const entryRecord, appRecord = "cask:example-app\tcask example-app\n", "app:com.example.app\tExample App\n"
	for _, tt := range []struct {
		name string
		// What this Mac has: wget installed, or Example App by hand.
		wget, app             bool
		brewfile, local, skip string
		outcome               component.Outcome
		wantRepo, wantLocal   string
		wantIgnored, wantHas  string
	}{
		{name: "add to the repo", wget: true, brewfile: hello, outcome: reconcile.Share, wantRepo: wget, wantHas: "hello wget"},
		{name: "keep on this Mac only", wget: true, brewfile: hello, outcome: reconcile.Local, wantRepo: hello, wantLocal: "brew \"wget\"\n", wantHas: "hello wget"},
		{name: "uninstall", wget: true, brewfile: hello, outcome: reconcile.Follow, wantRepo: hello, wantHas: "hello"},
		{name: "install", brewfile: wget, outcome: reconcile.Follow, wantRepo: wget, wantHas: "hello wget"},
		{name: "go back to the recorded version", brewfile: hello, local: "brew \"wget\"\n", outcome: reconcile.Recorded, wantRepo: hello, wantLocal: "brew \"wget\"\n", wantHas: "hello wget"},
		{name: "follow a repo without what is local", brewfile: hello, local: "brew \"wget\"\n", outcome: reconcile.Follow, wantRepo: hello, wantHas: "hello"},
		{name: "leave a shared item off", brewfile: wget, outcome: reconcile.Ignore, wantRepo: wget, wantIgnored: "brew:wget\tformula wget\n", wantHas: "hello"},
		{name: "remove from the repo", brewfile: wget, outcome: reconcile.Remove, wantRepo: hello, wantHas: "hello"},
		{name: "remove a local entry's shared one too", brewfile: wget, local: "brew \"wget\", args: [\"x\"]\n", outcome: reconcile.Remove, wantRepo: hello, wantHas: "hello"},
		{name: "remove an app with a copy here", app: true, brewfile: app, outcome: reconcile.RemoveIgnored, wantRepo: hello, wantIgnored: appRecord, wantHas: "hello"},
		{name: "replace a copy", app: true, brewfile: app, outcome: reconcile.Follow, wantRepo: app, wantHas: "hello example-app"},
		{name: "keep a copy of a listed app", app: true, brewfile: app, outcome: reconcile.Ignore, wantRepo: app, wantIgnored: entryRecord, wantHas: "hello"},
		{name: "add an app, and replace the copy", app: true, brewfile: hello, outcome: reconcile.Share, wantRepo: app, wantHas: "hello example-app"},
		{name: "add an app, but keep the copy", app: true, brewfile: hello, outcome: reconcile.ShareIgnored, wantRepo: app, wantIgnored: entryRecord, wantHas: "hello"},
		{name: "ignore an app", app: true, brewfile: hello, outcome: reconcile.Ignore, wantRepo: hello, wantIgnored: appRecord, wantHas: "hello"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newOutcomeMac(t, brew.New(), map[string]string{"Brewfile": tt.brewfile})
			if tt.wget {
				componenttest.Write(t, os.Getenv("HOMEBREW_MAC")+"/formulae", "hello\nwget\n")
			}
			if tt.app {
				handApp(t)
			}
			if tt.local != "" {
				componenttest.Write(t, brew.LocalBrewfile(m.home), tt.local)
			}
			item := m.find(t)
			if !item.Compared.Allows(tt.outcome.Repo, tt.outcome.Mac) {
				t.Fatalf("not allowed: %+v", item.Compared.Allowed)
			}
			if !m.execute([]component.Decision{{Item: item, Outcome: tt.outcome}}) || m.failedSteps() > 0 {
				t.Fatalf("stopped, or failed\n%s", m.out)
			}
			for what, got := range map[string][2]string{
				"Brewfile":       {read(t, filepath.Join(m.repo, "Brewfile")), tt.wantRepo},
				"Brewfile.local": {read(t, brew.LocalBrewfile(m.home)), tt.wantLocal},
				"ignored":        {read(t, ignored.File(m.home)), tt.wantIgnored},
				"installed":      {installed(t), tt.wantHas},
			} {
				if got[0] != got[1] {
					t.Errorf("%s %q, want %q\n%s", what, got[0], got[1], m.out)
				}
			}
			m.runChecks(true, component.Machine)
			if items := m.triageItems(); len(items) > 0 || m.diffStatus() != 0 {
				t.Errorf("status %d, still found %+v", m.diffStatus(), items)
			}
		})
	}
}

// No screen offers an ignored item.
func TestFollowingTheRepoClearsAnIgnoredItemsRecord(t *testing.T) {
	m := newOutcomeMac(t, brew.New(), map[string]string{"Brewfile": "brew \"hello\"\nbrew \"wget\"\n"})
	componenttest.Write(t, ignored.File(m.home), "brew:wget\n")
	m.runChecks(true, component.Machine)
	var decisions []component.Decision
	for _, check := range m.checkTable() {
		for _, c := range check.Compared {
			if c.ID == "brew:wget" {
				decisions = append(decisions, component.Decision{Item: component.Item{Component: "brew", Kind: component.Missing, Key: "brew:formula:wget", Compared: &c}, Outcome: reconcile.Follow})
			}
		}
	}
	if len(decisions) != 1 || !m.execute(decisions) {
		t.Fatalf("decisions %+v\n%s", decisions, m.out)
	}
	if text := read(t, ignored.File(m.home)); text != "" || installed(t) != "hello wget" {
		t.Errorf("ignored %q, installed %q\n%s", text, installed(t), m.out)
	}
}

func TestEachOutcomeOfASettingSavedInBoth(t *testing.T) {
	const line = "setting com.example.mac speed int "
	for letter, tt := range map[byte]struct{ label, value, local, repo string }{
		'o': {"Use 48, saved for this Mac only", "48", line + "48\n", line + "36\n"},
		'r': {"Use 36, saved in state", "36", "", line + "36\n"},
		'l': {"Use 64, and save it for this Mac only", "64", line + "64\n", line + "36\n"},
		'm': {"Use 64, and save it in state", "64", "", line + "64\n"},
	} {
		t.Run(string(letter), func(t *testing.T) {
			m := newOutcomeMac(t, &macos.Component{}, map[string]string{"macos.sh": line + "36\n"})
			componenttest.Write(t, settings.LocalList(m.home), line+"48\n")
			componenttest.Stub(t, "killall", "exit 1")
			choices := reconcile.Offers(m.find(t))
			i := slices.IndexFunc(choices, func(d component.Decision) bool { return reconcile.Key(d) == letter })
			if i < 0 || reconcile.Label(choices[i], "state", 80) != tt.label {
				t.Fatalf("choice %d of %+v", i, choices)
			}
			if !m.execute(choices[i : i+1]) {
				t.Fatalf("stopped\n%s", m.out)
			}
			if local, repo := read(t, settings.LocalList(m.home)), read(t, filepath.Join(m.repo, "macos.sh")); local != tt.local || repo != tt.repo {
				t.Errorf("macos.local.sh %q, macos.sh %q", local, repo)
			}
			m.runChecks(true, component.Machine)
			if m.diffStatus() != 0 || m.checkTable()[0].Compared[0].Mac.Value != tt.value {
				t.Errorf("status %d, value %+v", m.diffStatus(), m.checkTable()[0].Compared[0].Mac)
			}
		})
	}
}

func TestAnUndecidedItemIsUntouchedAndShowsAgain(t *testing.T) {
	m := newOutcomeMac(t, brew.New(), map[string]string{"Brewfile": "brew \"hello\"\nbrew \"wget\"\n"})
	item := m.find(t)
	if !m.execute([]component.Decision{{Item: item}}) {
		t.Fatalf("stopped\n%s", m.out)
	}
	if has, text := installed(t), read(t, ignored.File(m.home)); has != "hello" || text != "" {
		t.Errorf("installed %q, ignored %q", has, text)
	}
	if again := m.find(t); again.Key != item.Key {
		t.Errorf("found %+v", again)
	}
}

func TestADeclinedGoAheadChangesNothing(t *testing.T) {
	m := newOutcomeMac(t, brew.New(), map[string]string{"Brewfile": "brew \"hello\"\nbrew \"wget\"\n"})
	for _, answer := range []byte{'r', 'm', 'i'} {
		m.each = eachAnswers(string(answer))
		m.out.Reset()
		m.find(t)
		answers := []byte{'e', 'n'}
		m.pick = func(menu term.Menu) (int, bool) {
			key := answers[0]
			answers = answers[1:]
			return slices.IndexFunc(menu.Choices, func(c term.Choice) bool { return c.Key == key }), true
		}
		if decisions, status, ok := m.triage(); ok || status != 0 || len(decisions) > 0 {
			t.Errorf("%c: decisions %+v, status %d", answer, decisions, status)
		}
		if has, text, repo := installed(t), read(t, ignored.File(m.home)), read(t, filepath.Join(m.repo, "Brewfile")); has != "hello" || text != "" || repo != "brew \"hello\"\nbrew \"wget\"\n" {
			t.Errorf("%c: installed %q, ignored %q, Brewfile %q", answer, has, text, repo)
		}
	}
}
