package macos

import (
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/catalog"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/settings"
)

// Each row of R7's table in https://github.com/dbaggott/macelium/issues/176.
func TestSettingsCompareByTheTable(t *testing.T) {
	componenttest.Stub(t, "defaults", `printf '<plist version="1.0"><dict><key>a</key><integer>1</integer><key>b</key><integer>1</integer><key>c</key><integer>1</integer><key>d</key><integer>1</integer><key>e</key><integer>1</integer><key>f</key><integer>1</integer></dict></plist>'`)
	home := t.TempDir()
	env := &component.Env{Home: home, Repo: home, Settings: filepath.Join(home, "macos.sh")}
	componenttest.Write(t, env.Settings, "setting x a int 1\nsetting x b int 2\nsetting x c int 2\nsetting x d int 1\nsetting x e int 2\n")
	componenttest.Write(t, settings.LocalList(home), "setting x c int 1\nsetting x d int 3\n")
	componenttest.Write(t, ignored.File(home), "macos:x:e\nmacos:x:f\nmacos:x:gone\n")
	c := &Component{Catalog: []catalog.Entry{}}
	c.Check(env, false)
	want := map[string]struct {
		as         component.Treatment
		difference component.Difference
		reconciled bool
	}{
		"macos:x:a":    {component.AsShared, component.Same, true},
		"macos:x:b":    {component.AsShared, component.Differs, false},
		"macos:x:c":    {component.AsLocal, component.Differs, true},
		"macos:x:d":    {component.AsLocal, component.Same, false},
		"macos:x:e":    {component.AsIgnored, component.Differs, true},
		"macos:x:f":    {component.AsIgnored, component.OnlyMac, true},
		"macos:x:gone": {component.AsIgnored, component.Same, true},
	}
	if len(c.macos.Compared) != len(want) {
		t.Fatalf("%+v", c.macos)
	}
	for _, item := range c.macos.Compared {
		w := want[item.ID]
		if item.Treatment() != w.as || item.Difference != w.difference || item.Reconciled != w.reconciled || !item.Allows(component.RepoAsIs, component.MacIgnore) {
			t.Errorf("%s: %q, %s, reconciled %v, allows %v", item.ID, item.Treatment(), item.Difference, item.Reconciled, item.Allowed)
		}
	}
}
