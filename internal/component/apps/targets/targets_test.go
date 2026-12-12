package targets

import (
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestReadReadsEachAppsList(t *testing.T) {
	home, apps := t.TempDir(), t.TempDir()
	componenttest.Write(t, filepath.Join(apps, "one", "targets"), "# a comment\n~/.config/a\n\n  .b  \n/abs/c\n")
	componenttest.Write(t, filepath.Join(apps, "two", "targets"), "~/.config/a\n~/d\n")
	// An app with no adopt adopts for no target.
	componenttest.Write(t, filepath.Join(apps, "three", "targets"), "~/e\n")
	for _, app := range []string{"one", "two"} {
		componenttest.Write(t, filepath.Join(apps, app, "adopt"), "true\n")
	}
	got := Read(&component.Env{Home: home, Apps: apps})
	want := map[string]Target{
		filepath.Join(home, ".config/a"): {App: "one", Listed: "~/.config/a"},
		filepath.Join(home, ".b"):        {App: "one", Listed: ".b"},
		"/abs/c":                         {App: "one", Listed: "/abs/c"},
		filepath.Join(home, "d"):         {App: "two", Listed: "~/d"},
	}
	if len(got) != len(want) {
		t.Fatalf("targets %+v, want %+v", got, want)
	}
	for path, w := range want {
		w.Path = path
		if got[path] != w {
			t.Errorf("%s: %+v, want %+v", path, got[path], w)
		}
	}
}
