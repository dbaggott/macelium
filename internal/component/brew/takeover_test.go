package brew

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		order int
		ok    bool
	}{
		{"5.2.0", "5.3.0", -1, true},
		{"5.10", "5.9", 1, true},
		{"5.3", "5.3.0", 0, true},
		{"5.03", "5.3", 0, true},
		{"3.22.3", "3.22.3+105", -1, true},
		{"1.2b3", "1.2b3", 0, true},
		{"1.2b3", "1.2b4", 0, false},
		{"2.0", "1.2b4", 1, true},
	} {
		order, ok := compareVersions(c.a, c.b)
		if ok != c.ok || order < 0 != (c.order < 0) || order > 0 != (c.order > 0) {
			t.Errorf("%s and %s: %d, %v", c.a, c.b, order, ok)
		}
	}
}

func TestAppsElsewhere(t *testing.T) {
	for line, want := range map[string]bool{
		`cask "x"`:                                            false,
		`cask_args appdir: "/Applications"`:                   false,
		`cask_args appdir: File.expand_path("~/Apps")`:        true,
		`# appdir: "~/Applications"`:                          false,
		`cask_args appdir: "~/Applications"`:                  true,
		`cask "x", args: { appdir: '/Users/me/Apps' }`:        true,
		`cask "x", args: { :appdir => "/Applications/Work" }`: true,
	} {
		if got := appsElsewhere(line); got != want {
			t.Errorf("%s: %v", line, got)
		}
	}
}

// resolve checks App Management only for the apps Homebrew would take over.
func TestChangesAppsLeavesOutAppsHomebrewDoesNotTakeOver(t *testing.T) {
	was := Applications
	t.Cleanup(func() { Applications = was })
	Applications = t.TempDir()
	for _, app := range []string{"One.app", "Two.app", "Store.app"} {
		componenttest.Write(t, filepath.Join(Applications, app, "Contents/Info.plist"), `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>id.`+app+`</string></dict></plist>`)
	}
	componenttest.Write(t, filepath.Join(Applications, "Store.app/Contents/_MASReceipt/receipt"), "")
	componenttest.Stub(t, "mdls", "printf '(null)'")
	componenttest.Stub(t, "brew", `case "$*" in
*--installed) echo '{"casks": [{"token": "two@beta", "installed": "1", "artifacts": [{"app": ["Two.app"]}]}]}' ;;
*) echo '{"casks": [{"token": "one", "artifacts": [{"app": ["One.app"]}]}, {"token": "two", "artifacts": [{"app": ["Two.app"]}]}, {"token": "store", "artifacts": [{"app": ["Store.app"]}]}]}' ;;
esac`)
	cs := takeCensus(&component.Env{Home: t.TempDir()}, "cask \"one\"\ncask \"two\"\ncask \"store\"\n")
	c := &Component{takeOvers: map[string]takeOver{}, keptOut: map[string]keptOut{}, changesApps: map[string][]string{}}
	var apps []string
	for _, name := range []string{"one", "two", "store"} {
		item := component.Item{Key: "brew:cask:" + name, Current: "not installed"}
		c.settleMissing(declarations{shared: parseBrewfile(""), local: parseBrewfile("")}, cs, &item)
		apps = append(apps, c.ChangesApps(item)...)
	}
	if !slices.Equal(apps, []string{filepath.Join(Applications, "One.app")}) {
		t.Errorf("%v", apps)
	}
}

func TestCaskInfosGoesOnPastACaskBrewCannotLoad(t *testing.T) {
	componenttest.Stub(t, "brew", `case "$*" in
*bad*) echo "Error: Cask bad exists in multiple taps" >&2; exit 1 ;;
*) echo '{"casks": [{"token": "one", "version": "1"}]}' ;;
esac`)
	infos := caskInfos([]string{"bad", "one"})
	if len(infos) != 1 || infos["one"].Version != "1" {
		t.Errorf("%+v", infos)
	}
}

func TestCaskInfosLeavesOutNamesBrewDoesNotKnow(t *testing.T) {
	componenttest.Stub(t, "brew", `case "$*" in
*gone*) echo "Error: Cask 'gone' is unavailable: No Cask with this name exists." >&2; exit 1 ;;
*me/tap/*) echo "Error: no" >&2; exit 1 ;;
*) echo '{"casks": [{"token": "one", "version": "1"}]}' ;;
esac`)
	infos := caskInfos([]string{"gone", "me/tap/x", "one"})
	if len(infos) != 1 || infos["one"].Version != "1" {
		t.Errorf("%+v", infos)
	}
}
