package brew

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestUnlistedEntriesTakesOnlyWhatCleanupWouldRemove(t *testing.T) {
	out := "Would uninstall formulae:\nhello\nme/tap/tool\nWould uninstall casks:\nfirefox\nWould untap:\nme/tap\nWould uninstall vscode extensions:\nx.y\nWould `brew cleanup`:\n/cache/file\nRun `brew bundle cleanup --force` to make these changes."
	want := "formula hello\nformula me/tap/tool\ncask firefox\ntap me/tap\nvscode extensions x.y"
	var got []string
	for _, e := range unlistedEntries(out) {
		got = append(got, e.String())
	}
	if got := strings.Join(got, "\n"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// A brew whose bundle cleanup lists a formula and a cask, whose bundle
// check finds jq missing, and, without --no-upgrade, wget outdated too.
const brewStub = `
case "$2" in
cleanup) printf 'Would uninstall formulae:\nhello\nWould uninstall casks:\nfirefox\n'; exit 1 ;;
check)
  echo '→ Formula jq needs to be installed.'
  echo '→ VSCode Extension ms-python.python needs to be installed.'
  case " $* " in *" --no-upgrade "*) ;; *) echo '→ Formula wget needs to be installed or updated.' ;; esac
  exit 1 ;;
esac`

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
	all, local, restore := component.AdoptAll, component.AdoptLocal, component.Restore
	want := []struct {
		kind        component.Kind
		key         string
		resolutions []component.Resolution
		destructive bool
		source      string
		local       bool
	}{
		{component.Unlisted, "brew:formula:hello", []component.Resolution{all, local, restore}, true, env.Brewfile, false},
		{component.Unlisted, "brew:cask:firefox", []component.Resolution{all, local, restore}, true, env.Brewfile, false},
		{component.Missing, "brew:formula:jq", []component.Resolution{local, restore}, false, LocalBrewfile(home), true},
		{component.Missing, "brew:vscode-extension:ms-python.python", []component.Resolution{local, restore}, false, LocalBrewfile(home), true},
		{component.Outdated, "brew:formula:wget", nil, false, env.Brewfile, false},
	}
	items := componenttest.Items(c)
	if len(items) != len(want) {
		t.Fatalf("items %+v", items)
	}
	for i, w := range want {
		item := items[i]
		componenttest.AssertItem(t, item, "brew", w.kind)
		if item.Key != w.key || !slices.Equal(item.Resolutions, w.resolutions) || item.Destructive != w.destructive || item.Source != w.source || item.Local != w.local {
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
		c := &Component{}
		c.outdated.Found([]component.Item{{Summary: "Formula jq"}})
		c.HoldBack([]component.Item{
			{Summary: "Formula someone/tap/hello"}, {Summary: "Cask zen"}, {Summary: "npm Package left-pad"},
		})
		c.PrepareRestore(upgrade)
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
