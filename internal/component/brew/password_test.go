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

func caskOf(t *testing.T, artifacts string) cask {
	t.Helper()
	var c cask
	if err := json.Unmarshal([]byte(`{"artifacts": `+artifacts+`}`), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestInstallsWithSudo(t *testing.T) {
	for artifacts, want := range map[string]bool{
		`[{"app": ["X.app"]}]`: false,
		`[{"uninstall": [{"pkgutil": "x"}]}, {"pkg": ["x.pkg"]}]`:                                 true,
		`[{"uninstall": [{"pkgutil": "x"}]}]`:                                                     false,
		`[{"keyboard_layout": ["x.bundle"]}]`:                                                     true,
		`[{"installer": [{"script": {"executable": "x", "sudo": true}}]}]`:                        true,
		`[{"installer": [{"script": {"executable": "x", "args": ["--yes"]}}]}]`:                   false,
		`[{"installer": [{"manual": "X.app"}]}]`:                                                  false,
		`[{"postflight_steps": [{"steps": [{"type": "touch"}, {"type": "run", "sudo": true}]}]}]`: true,
		`[{"postflight_steps": [{"steps": [{"type": "symlink", "sudo": "if_needed"}]}]}]`:         false,
		`[{"preflight_steps": [{"steps": [{"type": "delete_keychain_certificate"}]}]}]`:           true,
	} {
		if got := caskOf(t, artifacts).installsWithSudo(); got != want {
			t.Errorf("%s: %v", artifacts, got)
		}
	}
}

func TestRemovedWithSudoGoesByWhatThisMacHas(t *testing.T) {
	was := launchFolders
	t.Cleanup(func() { launchFolders = was })
	dir := t.TempDir()
	launchFolders = []string{dir}
	t.Setenv("HOME", dir)
	componenttest.Write(t, filepath.Join(dir, "com.x.helper.plist"), "")
	for uninstall, want := range map[string]bool{
		`{"quit": "x"}`:                                       false,
		`{"pkgutil": "x"}`:                                    true,
		`{"kext": "x"}`:                                       true,
		`{"launchctl": "com.x.helper"}`:                       true,
		`{"launchctl": ["com.y", "com.x.*"]}`:                 true,
		`{"launchctl": "com.y"}`:                              false,
		`{"delete": "` + dir + `/com.x.helper.plist"}`:        true,
		`{"delete": ["~/gone", "~/com.x*"]}`:                  true,
		`{"delete": "` + dir + `/gone"}`:                      false,
		`{"script": {"executable": "x", "sudo": true}}`:       true,
		`{"script": {"executable": "x"}}`:                     false,
		`{"script": "x"}`:                                     false,
		`{"early_script": {"executable": "x", "sudo": true}}`: true,
	} {
		if got := caskOf(t, `[{"uninstall": [`+uninstall+`]}]`).removedWithSudo(); got != want {
			t.Errorf("%s: %v", uninstall, got)
		}
	}
	for steps, want := range map[string]bool{
		`{"uninstall_preflight_steps": [{"steps": [{"type": "run", "sudo": true}]}]}`:            true,
		`{"uninstall_postflight_steps": [{"steps": [{"type": "delete_keychain_certificate"}]}]}`: true,
		`{"uninstall_postflight_steps": [{"steps": [{"type": "remove", "sudo": "if_needed"}]}]}`: false,
	} {
		if got := caskOf(t, `[`+steps+`]`).removedWithSudo(); got != want {
			t.Errorf("%s: %v", steps, got)
		}
	}
}

func TestNeedsPasswordFollowsWhatACaskNeedsAndWhatAnUpgradeRemoves(t *testing.T) {
	componenttest.Stub(t, "brew", `echo '{"casks": ['
shift 3
for name; do
  case $name in
  parent) echo '{"token": "parent", "depends_on": {"cask": ["middle"]}}' ;;
  middle) echo '{"token": "middle", "depends_on": {"cask": ["parent", "sdk"]}}' ;;
  sdk) echo '{"token": "sdk", "artifacts": [{"pkg": ["x.pkg"]}]}' ;;
  has) echo '{"token": "has", "depends_on": {"cask": ["here"]}}' ;;
  here) echo '{"token": "here", "installed": "1", "artifacts": [{"pkg": ["x.pkg"]}]}' ;;
  kext) echo '{"token": "kext", "artifacts": [{"uninstall": [{"kext": "x"}]}]}' ;;
  esac
done
echo ']}'`)
	for _, c := range []struct {
		cask string
		kind component.Kind
		want bool
	}{
		{"parent", component.Missing, true},
		{"has", component.Missing, false},
		{"kext", component.Missing, false},
		{"kext", component.Outdated, true},
	} {
		item := component.Item{Component: name, Kind: c.kind, Key: "brew:cask:" + c.cask}
		if got := len((&Component{}).needsPassword([]component.Item{item})) == 1; got != c.want {
			t.Errorf("%s, %v: %v", c.cask, c.kind, got)
		}
	}
}

// installing runs install over a state repo's Brewfile whose casks pkg and
// app, and formula mas, are missing with an App Store app, with a brew bundle
// that runs body. It returns the Brewfile text each brew bundle got.
func installing(t *testing.T, body string) (runs []string, x *componenttest.Executor, ok bool) {
	dir := t.TempDir()
	env := &component.Env{Home: t.TempDir(), Brewfile: filepath.Join(dir, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"mas\"\ncask \"app\"\ncask \"pkg\"\nmas \"Store\", id: 1\n")
	componenttest.Stub(t, "brew", `case "$1" in
info) echo '{"casks": [{"token": "app", "artifacts": [{"app": ["App.app"]}]}, {"token": "pkg", "artifacts": [{"pkg": ["x.pkg"]}]}]}' ;;
bundle) { echo RUN; cat; } >>`+dir+`/runs; `+body+` ;;
esac`)
	var items []component.Item
	for _, key := range []string{"brew:formula:mas", "brew:cask:app", "brew:cask:pkg", "brew:app:Store"} {
		items = append(items, component.Item{Component: name, Kind: component.Missing, Key: key, Summary: key})
	}
	x = &componenttest.Executor{}
	_, ok = (&Component{}).install(x, env, items)
	data, err := os.ReadFile(filepath.Join(dir, "runs"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(data), "RUN\n")[1:], x, ok
}

func TestInstallRunsWhatAsksForAPasswordFirst(t *testing.T) {
	runs, _, ok := installing(t, "true")
	if !ok || len(runs) != 2 {
		t.Fatalf("ok %v, runs %q", ok, runs)
	}
	for _, line := range []string{`cask "pkg"`, `mas "Store"`} {
		if !strings.Contains(runs[0], line) || strings.Contains(runs[1], line) {
			t.Errorf("%s is not in the first run alone: %q", line, runs)
		}
	}
	if strings.Contains(runs[0], `cask "app"`) || !strings.Contains(runs[1], `cask "app"`) {
		t.Errorf("cask app is not in the second run alone: %q", runs)
	}
}

func TestInstallGoesOnPastAFailedPasswordRunWithoutRepeatingIt(t *testing.T) {
	runs, x, ok := installing(t, `if [ ! -e "$0.ran" ]; then touch "$0.ran"; echo "Installing mas has failed!"; exit 1; fi`)
	if ok || len(runs) != 2 {
		t.Fatalf("ok %v, runs %q", ok, runs)
	}
	if strings.Contains(runs[1], `"mas"`) || !strings.Contains(runs[1], `cask "app"`) {
		t.Errorf("the second run is %q", runs[1])
	}
	if len(x.Failure) != 1 {
		t.Errorf("failures: %q", x.Failure)
	}
}
