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

func TestNeedsSudoTakesAPkgOrAnInstallerRunAsRoot(t *testing.T) {
	for artifacts, want := range map[string]bool{
		`[{"app": ["X.app"]}]`: false,
		`[{"uninstall": [{"pkgutil": "x"}]}, {"pkg": ["x.pkg"]}]`:               true,
		`[{"installer": [{"script": {"executable": "x", "sudo": true}}]}]`:      true,
		`[{"installer": [{"script": {"executable": "x", "args": ["--yes"]}}]}]`: false,
		`[{"installer": [{"manual": "X.app"}]}]`:                                false,
	} {
		var c cask
		if err := json.Unmarshal([]byte(`{"artifacts": `+artifacts+`}`), &c); err != nil {
			t.Fatal(err)
		}
		if got := c.needsSudo(); got != want {
			t.Errorf("%s: %v", artifacts, got)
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
