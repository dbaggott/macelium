package brew

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
)

func TestEditOptionsKeepsTheRestOfTheLine(t *testing.T) {
	for _, c := range []struct {
		line string
		edit optionEdit
		want string
	}{
		{`brew "node", pin: true # lts`, unpinEdit, `brew "node" # lts`},
		{`  brew 'node', args: ["a, b"], pin: true,  link: false   # x`, unpinEdit, `  brew 'node', args: ["a, b"], link: false   # x`},
		{`brew "node" # pin: true`, unpinEdit, `brew "node" # pin: true`},
		{`brew "node", link: false`, optionEdit{set: [2]string{"link", "true"}}, `brew "node", link: true`},
		{`brew "node"`, optionEdit{set: [2]string{"link", "false"}}, `brew "node", link: false`},
		{`brew "pg", :restart_service => :changed, start_service: true`, optionEdit{remove: []string{"start_service", "restart_service"}}, `brew "pg"`},
		{`cask "x", pin:true`, unpinEdit, `cask "x"`},
	} {
		got, why := editOptions(c.line, c.edit)
		if why != "" || got != c.want {
			t.Errorf("%s: got %q, why %q, want %q", c.line, got, why, c.want)
		}
	}
}

func TestEditOptionsRefusesWhatItCannotReadAsOptions(t *testing.T) {
	for _, line := range []string{`brew "node", **opts`, `brew "node",`, `brew "node" do`} {
		if _, why := editOptions(line, unpinEdit); why == "" {
			t.Errorf("%s: edited", line)
		}
	}
}

func TestSharedBrewfileLeavesOutWhatBrewfileLocalOverrides(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"jq\"\nbrew \"node\" # shared\nif OS.mac?\n  cask \"x\"\nend\nbrew \"wget\",\n  args: []\n")
	componenttest.Write(t, LocalBrewfile(home), "brew \"node\", pin: true\ncask \"x\"\nbrew \"wget\"\nif OS.mac?\n  brew \"jq\"\nend\n")
	l, err := readListing(env)
	if err != nil {
		t.Fatal(err)
	}
	got, overridden := l.shared, l.overridden
	if want := "brew \"jq\"\nif OS.mac?\nend\nbrew \"wget\",\n  args: []\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(overridden) != 2 || overridden[entryRef{"brew", "node"}] != `brew "node" # shared` || overridden[entryRef{"cask", "x"}] != `  cask "x"` {
		t.Errorf("overridden %v", overridden)
	}
}

func TestCheckFindsPinsAndOverrides(t *testing.T) {
	componenttest.Stub(t, "brew", readsBrewfile+`
case "$1 $2" in
"bundle check") echo '→ Formula node needs to be unlinked.'; echo '→ Service pg needs to be started.'; echo '→ Formula gone needs to be installed.'; exit 1 ;;
"list --pinned") case "$3" in --formula) echo pinned ;; esac ;;
esac`)
	home := t.TempDir()
	env := &component.Env{Home: home, Repo: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"node\"\nbrew \"pg\", restart_service: true\nbrew \"shared\", pin: true\nbrew \"pinned\", pin: true\nbrew \"gone\", pin: true\n")
	componenttest.Write(t, LocalBrewfile(home), "brew \"node\", link: false, pin: true\nbrew \"pg\", restart_service: :changed\ncask \"mine\", pin: true\n")
	c := New().(*Component)
	c.Check(env, false)
	all, local, restore, shared := component.AdoptAll, component.AdoptLocal, component.Restore, component.RestoreShared
	want := map[string]struct {
		current     string
		resolutions []component.Resolution
		override    string
	}{
		// Keeping the link for every Mac would drop the local pin with
		// the override.
		"brew:formula:node":       {"linked", []component.Resolution{local, restore, shared}, `brew "node"`},
		"brew:service:pg":         {"not started", []component.Resolution{all, local, restore, shared}, `brew "pg", restart_service: true`},
		"brew:formula:gone":       {"not installed", []component.Resolution{all, local, restore}, ""},
		"brew:formula-pin:node":   {"not pinned", []component.Resolution{local, restore, shared}, `brew "node"`},
		"brew:formula-pin:shared": {"not pinned", []component.Resolution{all, local, restore}, ""},
		"brew:cask-pin:mine":      {"not pinned", []component.Resolution{local, restore}, ""},
	}
	items := componenttest.Items(c)
	if len(items) != len(want) {
		t.Fatalf("items %+v", items)
	}
	for _, item := range items {
		w, ok := want[item.Key]
		if !ok {
			t.Errorf("unexpected %+v", item)
			continue
		}
		if item.Current != w.current || !slices.Equal(item.Resolutions, w.resolutions) {
			t.Errorf("%s: current %q, resolutions %v", item.Key, item.Current, item.Resolutions)
		}
		switch {
		case w.override == "" && item.Override != nil:
			t.Errorf("%s: override %+v", item.Key, item.Override)
		case w.override != "" && (item.Override == nil || item.Override.Shared != w.override || item.Override.Source != env.Brewfile || !item.Local):
			t.Errorf("%s: override %+v, local %v", item.Key, item.Override, item.Local)
		}
	}
}

func TestDropOverridesDeletesTheLocalEntry(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home}
	componenttest.Write(t, LocalBrewfile(home), "# mine\nbrew \"node\", pin: true\nif OS.mac?\n  brew \"pg\"\nend\n")
	written, refused, err := New().(*Component).DropOverrides(nil, env, []component.Item{
		{Key: "brew:formula-pin:node"}, {Key: "brew:service:pg"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || len(refused) != 1 || refused[0].Item.Key != "brew:service:pg" {
		t.Errorf("written %v, refused %+v", written, refused)
	}
	data, _ := os.ReadFile(LocalBrewfile(home))
	if string(data) != "# mine\nif OS.mac?\n  brew \"pg\"\nend\n" {
		t.Errorf("Brewfile.local %q", data)
	}
	if info, _ := os.Stat(LocalBrewfile(home)); info.Mode().Perm() != component.OverlayMode {
		t.Errorf("mode %v", info.Mode())
	}
}

func TestAdoptingAnOverriddenEntryNotInstalledForThisMacIgnoresTheSharedOne(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"node\"\n")
	componenttest.Write(t, LocalBrewfile(home), "brew \"node\", link: false\n")
	_, refused, err := New().(*Component).AdoptLocal(nil, env, []component.Item{{
		Kind: component.Missing, Key: "brew:formula:node", Local: true, Override: &component.Override{Shared: `brew "node"`},
	}})
	if err != nil || len(refused) != 0 {
		t.Fatal(err, refused)
	}
	if data, _ := os.ReadFile(LocalBrewfile(home)); string(data) != "" {
		t.Errorf("Brewfile.local %q", data)
	}
	if data, _ := os.ReadFile(ignored.File(home)); string(data) != "brew:node\tformula node\n" {
		t.Errorf("ignored %q", data)
	}
}

func TestAdoptingForThisMacRefusesBesideALocalEntryItCannotEdit(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"node\", pin: true\n")
	componenttest.Write(t, LocalBrewfile(home), "if OS.mac?\n  brew \"node\"\nend\n")
	c := New().(*Component)
	c.edits = map[string]optionEdit{"brew:formula-pin:node": unpinEdit}
	_, refused, err := c.AdoptLocal(nil, env, []component.Item{{Kind: component.Modified, Key: "brew:formula-pin:node"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(refused) != 1 || refused[0].Why != LocalBrewfile(home)+": its line 2 is inside a Ruby block" {
		t.Errorf("refused %+v", refused)
	}
	if data, _ := os.ReadFile(LocalBrewfile(home)); string(data) != "if OS.mac?\n  brew \"node\"\nend\n" {
		t.Errorf("Brewfile.local %q", data)
	}
}
