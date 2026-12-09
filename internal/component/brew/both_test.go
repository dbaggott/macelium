package brew

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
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

func TestSharedBrewfileLeavesOutWhatBrewfileLocalReplaces(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"jq\"\nbrew \"node\" # shared\nif OS.mac?\n  cask \"x\"\nend\nbrew \"wget\",\n  args: []\n")
	componenttest.Write(t, LocalBrewfile(home), "brew \"node\", pin: true\ncask \"x\"\nbrew \"wget\"\nif OS.mac?\n  brew \"jq\"\nend\n")
	l, err := readListing(env)
	if err != nil {
		t.Fatal(err)
	}
	got, replaced := l.shared, l.replaced
	if want := "brew \"jq\"\nif OS.mac?\nend\nbrew \"wget\",\n  args: []\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if len(replaced) != 2 || replaced[entryRef{"brew", "node"}] != `brew "node" # shared` || replaced[entryRef{"cask", "x"}] != `  cask "x"` {
		t.Errorf("replaced %v", replaced)
	}
}

func TestCheckFindsPinsAndReplacedEntries(t *testing.T) {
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
	want := map[string]struct {
		current, offers, shared string
	}{
		// Keeping the link for every Mac would drop the local pin with
		// the entry in both.
		"brew:formula:node":       {"linked", "orl", `brew "node"`},
		"brew:service:pg":         {"not started", "orlm", `brew "pg", restart_service: true`},
		"brew:formula:gone":       {"not installed", "rmi", ""},
		"brew:formula-pin:node":   {"not pinned", "orl", `brew "node"`},
		"brew:formula-pin:shared": {"not pinned", "rlm", ""},
		"brew:cask-pin:mine":      {"not pinned", "ol", ""},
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
		if item.Current != w.current || componenttest.Offers(item) != w.offers {
			t.Errorf("%s: current %q, offers %q", item.Key, item.Current, componenttest.Offers(item))
		}
		switch {
		case w.shared == "" && item.InsteadOf != nil:
			t.Errorf("%s: instead of %+v", item.Key, item.InsteadOf)
		case w.shared != "" && (item.InsteadOf == nil || item.InsteadOf.Shared != w.shared || item.InsteadOf.Source != env.Brewfile || !item.Local):
			t.Errorf("%s: instead of %+v, local %v", item.Key, item.InsteadOf, item.Local)
		}
	}
}

func TestFollowingTheStateRepoDeletesTheLocalEntry(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home}
	componenttest.Write(t, LocalBrewfile(home), "# mine\nbrew \"node\", pin: true\nif OS.mac?\n  brew \"pg\"\nend\n")
	written, refused, err := New().(*Component).Record(&componenttest.Executor{}, env, []component.Decision{
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:formula-pin:node"}, componenttest.LocalEntry(), &component.Entry{}),
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:service:pg"}, componenttest.LocalEntry(), &component.Entry{}),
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
	if info, _ := os.Stat(LocalBrewfile(home)); info.Mode().Perm() != component.LocalFileMode {
		t.Errorf("mode %v", info.Mode())
	}
}

func TestIgnoringAReplacedEntryNotInstalledIgnoresTheSharedOne(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"node\"\n")
	componenttest.Write(t, LocalBrewfile(home), "brew \"node\", link: false\n")
	_, refused, err := New().(*Component).Record(&componenttest.Executor{}, env, []component.Decision{componenttest.Decided(reconcile.Ignore, component.Item{Kind: component.Missing, Key: "brew:formula:node"},
		componenttest.LocalEntry(), &component.Entry{Ignore: ignored.Entry("brew", "node")})})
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

func TestIgnoringAnEntryInARubyBlockDropsTheLocalOneAndRecordsIt(t *testing.T) {
	for shared, refuses := range map[string]bool{"if OS.mac?\n  brew \"node\"\nend\n": false, "brew \"node\",\n  link: true\n": true} {
		home := t.TempDir()
		env := &component.Env{Home: home, Brewfile: filepath.Join(home, "Brewfile")}
		componenttest.Write(t, env.Brewfile, shared)
		componenttest.Write(t, LocalBrewfile(home), "brew \"node\", link: false\n")
		_, refused, err := New().(*Component).Record(&componenttest.Executor{}, env, []component.Decision{componenttest.Decided(reconcile.Ignore, component.Item{Kind: component.Missing, Key: "brew:formula:node"},
			componenttest.LocalEntry(), &component.Entry{Ignore: ignored.Entry("brew", "node")})})
		local, _ := os.ReadFile(LocalBrewfile(home))
		keys, _ := ignored.Keys(home)
		// Refused, neither file changes.
		if err != nil || (len(refused) > 0) != refuses || (len(local) > 0) != refuses || (len(keys) == 0) != refuses {
			t.Errorf("%q: refused %+v, Brewfile.local %q, ignored %q, %v", shared, refused, local, keys, err)
		}
	}
}

func TestAdoptingForThisMacRefusesBesideALocalEntryItCannotEdit(t *testing.T) {
	home := t.TempDir()
	env := &component.Env{Home: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "brew \"node\", pin: true\n")
	componenttest.Write(t, LocalBrewfile(home), "if OS.mac?\n  brew \"node\"\nend\n")
	c := New().(*Component)
	c.edits = map[string]optionEdit{"brew:formula-pin:node": unpinEdit}
	_, refused, err := c.Record(&componenttest.Executor{}, env, []component.Decision{componenttest.Decided(reconcile.Local, component.Item{Kind: component.Modified, Key: "brew:formula-pin:node"}, &component.Entry{}, &component.Entry{})})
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
