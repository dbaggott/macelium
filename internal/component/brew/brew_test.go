package brew

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// A brew with a formula and a cask installed, whose bundle
// check finds jq missing, and, without --no-upgrade, wget outdated too.
const brewStub = `
case "$2" in
--formula) echo '{"formulae": [{"name": "hello", "full_name": "hello", "tap": "homebrew/core", "installed": [{"installed_on_request": true}]}]}'; exit ;;
dump) [ "$3" = --vscode ] || printf 'brew "hello"\ncask "firefox"\n'; exit ;;
check)
  echo '→ Formula jq needs to be installed.'
  echo '→ VSCode Extension ms-python.python needs to be installed.'
  case " $* " in *" --no-upgrade "*) ;; *) echo '→ Formula wget needs to be installed or updated.' ;; esac
  exit 1 ;;
esac` + readsBrewfile

func TestItemsCarryEveryField(t *testing.T) {
	componenttest.Stub(t, "brew", brewStub)
	home := t.TempDir()
	env := &component.Env{Home: home, Repo: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"wget\"\ncask \"other\"\n")
	componenttest.Write(t, LocalBrewfile(home), "brew \"jq\"\nvscode \"ms-python.python\"\n")
	c := New()
	c.Check(env, true)
	checks := c.Checks()
	if len(checks) != 3 || checks[0].Name != "brew" || checks[1].Name != "missing" || checks[2].Name != "outdated" || !checks[2].Advisory {
		t.Fatalf("checks %+v", checks)
	}
	want := []struct {
		kind                component.Kind
		key, offers, source string
		local               bool
	}{
		{component.Unlisted, "brew:cask:firefox", "mlu", env.Brewfile, false},
		{component.Unlisted, "brew:formula:hello", "mlu", env.Brewfile, false},
		{component.Missing, "brew:formula:jq", "ol", LocalBrewfile(home), true},
		{component.Missing, "brew:vscode-extension:ms-python.python", "ol", LocalBrewfile(home), true},
		{component.Outdated, "brew:formula:wget", "r", env.Brewfile, false},
	}
	items := componenttest.Items(c)
	if len(items) != len(want) {
		t.Fatalf("items %+v", items)
	}
	for i, w := range want {
		item := items[i]
		componenttest.AssertItem(t, item, "brew", w.kind)
		if item.Key != w.key || componenttest.Offers(item) != w.offers || item.Source != w.source || item.Local != w.local {
			t.Errorf("item %+v, want %+v", item, w)
		}
	}
	if items[2].Current != "not installed" || items[2].Summary != "Formula jq needs to be installed." {
		t.Errorf("missing %+v", items[2])
	}
	c.Check(env, false)
	if len(c.Checks()) != 2 {
		t.Errorf("without full, checks %+v", c.Checks())
	}
}

func TestCheckEntriesRefusesAnUnterminatedName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Brewfile")
	componenttest.Write(t, path, "# taps\ntap \"a/b\"\nbrew 'jq', link: false\ncask \"firefox\" if OS.mac?\nmas \"Xcode\", id: 1\n%w[jq tree].each do |pkg|\n  brew pkg\nend\n")
	if err := CheckEntries(path); err != nil {
		t.Errorf("err %v", err)
	}
	componenttest.Write(t, path, "brew \"jq\"\n  cask \"firefox\n")
	if err := CheckEntries(path); err == nil || !strings.HasSuffix(err.Error(), ":2: not a simple Brewfile entry:   cask \"firefox") {
		t.Errorf("err %v", err)
	}
}

func TestAppBundleTakesTheTargetOrTheAppsName(t *testing.T) {
	for _, tc := range []struct{ artifact, want string }{
		{`{"app": ["Google Chrome.app"], "target": "/Applications/Google Chrome.app"}`, "Google Chrome.app"},
		{`{"app": ["Chrome.app", {"target": "Google Chrome.app"}]}`, "Google Chrome.app"},
		{`{"app": ["Zen.app"]}`, "Zen.app"},
		{`{"binary": ["zen"]}`, ""},
		{`{"app": []}`, ""},
	} {
		var a map[string]json.RawMessage
		if err := json.Unmarshal([]byte(tc.artifact), &a); err != nil {
			t.Fatal(err)
		}
		if got := appBundle(a); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.artifact, got, tc.want)
		}
	}
}

// The upgrades held back go in brew bundle's skip lists, under the names
// brew bundle check gave them, only when the upgrades run.
func TestPrepareRestoreSkipsTheUpgradesHeldBack(t *testing.T) {
	for _, upgrade := range []bool{true, false} {
		for _, v := range []string{"HOMEBREW_BUNDLE_BREW_SKIP", "HOMEBREW_BUNDLE_CASK_SKIP", "HOMEBREW_BUNDLE_NO_UPGRADE"} {
			t.Setenv(v, "")
			_ = os.Unsetenv(v)
		}
		upgrades := []component.Decision{{Item: component.Item{Summary: "Formula jq"}, Run: upgrade}}
		for _, held := range []string{"Formula someone/tap/hello", "Cask zen", "npm Package left-pad"} {
			upgrades = append(upgrades, component.Decision{Item: component.Item{Summary: held}})
		}
		new(Component).PrepareRestore(upgrades)
		brews, casks, noUpgrade := os.Getenv("HOMEBREW_BUNDLE_BREW_SKIP"), os.Getenv("HOMEBREW_BUNDLE_CASK_SKIP"), os.Getenv("HOMEBREW_BUNDLE_NO_UPGRADE")
		if upgrade && (brews != "someone/tap/hello" || casks != "zen" || noUpgrade != "") {
			t.Errorf("upgrading: brew skip %q, cask skip %q, no upgrade %q", brews, casks, noUpgrade)
		}
		if !upgrade && (brews != "" || casks != "" || noUpgrade != "1") {
			t.Errorf("not upgrading: brew skip %q, cask skip %q, no upgrade %q", brews, casks, noUpgrade)
		}
	}
}

func TestRunsTakesOnlyAProcessRunningFromTheBundle(t *testing.T) {
	p := "/Zen Browser.app/Contents/MacOS/"
	for command, want := range map[string]bool{
		"/Applications/Zen Browser.app/Contents/MacOS/zen":                true,
		"/Applications/Zen Browser.app/Contents/MacOS/zen --type=gpu":     true,
		"tail -f /Applications/Zen Browser.app/Contents/MacOS/log":        false,
		"/usr/bin/lldb /Applications/Zen Browser.app/Contents/MacOS/zen":  false,
		"/usr/bin/lldb -- /Applications/Zen Browser.app/Contents/MacOS/z": false,
		"/Applications/Other.app/Contents/MacOS/other":                    false,
	} {
		if got := runs(command, p); got != want {
			t.Errorf("%q: got %v, want %v", command, got, want)
		}
	}
}

func TestAnItemsNounIsItsEntrys(t *testing.T) {
	for key, want := range map[string]component.Noun{
		"brew:formula:jq": component.Package, "brew:cask:firefox": component.Package, "brew:tap:me/tap": component.Tap,
		"brew:service:jq": "", "brew:vscode-extension:me.x": component.Extension, "brew:app:X": component.App, "brew:npm-package:x": "",
	} {
		if got := entryNoun(component.Item{Key: key}); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
}

func TestWouldUpgradeNamesOnlyTheRowsUnderAnUpgradeHeading(t *testing.T) {
	out := strings.Join([]string{
		"==> Would install 1 dependency:",
		"zlib 1.3",
		"==> Would upgrade 1 dependency:",
		"acme/tap/widget 1.0 -> 1.1",
		"==> Would upgrade 1 requested outdated package",
		"hello           2.12 -> 2.13 (1MB)",
		"==> Would upgrade 2 dependents",
		"libgit2         1.9.7_2 -> 1.9.7_3 (2MB)",
		"wget            1.24 -> 1.25",
	}, "\n")
	got := wouldUpgrade(out)
	for _, name := range []string{"acme/tap/widget", "hello", "libgit2", "wget"} {
		if !got[name] {
			t.Errorf("wouldUpgrade does not name %s: %v", name, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("wouldUpgrade = %v, want the 4 rows under upgrade headings", got)
	}
}

// The dry run names a tap's formula by its full name and homebrew/core's by
// its short one, so a held tap formula is not taken for a core one of the
// same short name, and one a Brewfile names short matches its full name.
// The dry run is asked for uncolored headings.
func TestUpgradedAnywayMatchesTheNamesTheDryRunGives(t *testing.T) {
	componenttest.Stub(t, "brew", `[ "$HOMEBREW_NO_COLOR" = 1 ] || exit 1
printf '==> Would upgrade 3 dependencies:\njq 1.7 -> 1.8\nhello 2.12 -> 2.13\nacme/tap/widget 1.0 -> 1.1\n==> Would upgrade 1 requested outdated package\nwget 1.24 -> 1.25\n'`)
	held := []component.Item{{Summary: "Formula acme/tap/jq"}, {Summary: "Formula homebrew/core/hello"}, {Summary: "Formula widget"}, {Summary: "Cask zen"}}
	got, err := (&Component{}).UpgradedAnyway([]component.Item{{Summary: "Formula wget"}}, held)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Summary != "Formula homebrew/core/hello" || got[1].Summary != "Formula widget" {
		t.Errorf("UpgradedAnyway = %v, want homebrew/core/hello and widget", got)
	}
}
