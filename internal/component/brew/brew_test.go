package brew

import (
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
		{component.Missing, "brew:vscode-extension:ms-python.python", []component.Resolution{restore}, false, LocalBrewfile(home), true},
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
