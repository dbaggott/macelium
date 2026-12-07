package mise

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// stubMise stubs mise: ls --current prints missing, and config get prints
// shared for node, failing as mise does for any other key.
func stubMise(t *testing.T, missing, shared string) {
	componenttest.Stub(t, "mise", `case "$*" in
*"ls --current") printf '`+missing+`' ;;
*"ls --installed ruby") printf 'ruby  3.3.0\nruby  3.4.1\n' ;;
*'config get'*'tools."node"') printf '%s\n' '`+shared+`' ;;
*'config get'*) echo 'mise ERROR Key not found: tools' >&2; exit 1 ;;
esac`)
}

func TestItemsCarryEveryField(t *testing.T) {
	stubMise(t, `node    22.1.0 (missing)  ~/.config/mise/config.local.toml  22\npython  3.12.1            ~/.config/mise/config.toml  3.12\ngo      1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n`, "20")
	c := New()
	c.Check(&component.Env{Home: t.TempDir()}, false)
	items := componenttest.Items(c)
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	for i, want := range []struct {
		key, declared, source string
		local                 bool
	}{
		{"mise:node@22.1.0", "22", "~/.config/mise/config.local.toml", true},
		{"mise:go@1.23.0", "1.23", "~/.config/mise/config.toml", false},
	} {
		componenttest.AssertItem(t, items[i], "mise", component.Missing)
		if items[i].Key != want.key || items[i].Declared != want.declared || items[i].Source != want.source || items[i].Local != want.local || !items[i].Offers(component.Restore) {
			t.Errorf("item %+v, want %+v", items[i], want)
		}
	}
}

// localConfigText is config.local.toml in resolutions' home.
var localConfigText = "[tools]\nnode = \"22\"\n"

func resolutions(t *testing.T, missing, shared string, sharedConfigExists bool) component.Item {
	t.Helper()
	stubMise(t, missing, shared)
	home := t.TempDir()
	if sharedConfigExists {
		componenttest.Write(t, filepath.Join(home, ".config/mise/config.toml"), "[tools]\n")
	}
	componenttest.Write(t, filepath.Join(home, ".config/mise/config.local.toml"), localConfigText)
	c := New()
	c.Check(&component.Env{Home: home}, false)
	items := componenttest.Items(c)
	if len(items) != 1 {
		t.Fatalf("items %+v, check %+v", items, c.Checks()[0])
	}
	return items[0]
}

func TestASharedRequestOffersEveryResolutionButRestoringTheSharedOne(t *testing.T) {
	item := resolutions(t, `go  1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n`, "", true)
	want := []component.Resolution{component.AdoptAll, component.AdoptLocal, component.Restore}
	if !slices.Equal(item.Resolutions, want) || item.Override != nil {
		t.Errorf("item %+v, want resolutions %v and no override", item, want)
	}
}

func TestALocalRequestOverridingASharedOneOffersD12sChoices(t *testing.T) {
	item := resolutions(t, `node  22.1.0 (missing)  ~/.config/mise/config.local.toml  22\n`, "20", true)
	want := []component.Resolution{component.AdoptAll, component.AdoptLocal, component.Restore, component.RestoreShared}
	if !slices.Equal(item.Resolutions, want) {
		t.Errorf("resolutions %v, want %v", item.Resolutions, want)
	}
	if item.Override == nil || item.Override.Shared != "20" || item.Declared != "22" || filepath.Base(item.Override.Source) != "config.toml" {
		t.Errorf("item %+v, override %+v", item, item.Override)
	}
}

func TestALocalRequestAloneOffersNeitherTheSharedRequestNorAllMacs(t *testing.T) {
	for _, exists := range []bool{true, false} {
		item := resolutions(t, `node  22.1.0 (missing)  ~/.config/mise/config.local.toml  22\n`, "", exists)
		want := []component.Resolution{component.AdoptLocal, component.Restore}
		if !slices.Equal(item.Resolutions, want) || item.Override == nil || item.Override.Source != "" {
			t.Errorf("config.toml exists %v: item %+v, override %+v", exists, item, item.Override)
		}
	}
}

func TestDropOverridesRefusesARequestMiseReadsAndTheWriterCannot(t *testing.T) {
	stubMise(t, "", "22")
	home := t.TempDir()
	path := filepath.Join(home, ".config/mise/config.local.toml")
	componenttest.Write(t, path, "[tools]\nnodejs = \"22\"\n")
	item := component.Item{Key: "mise:node@22.1.0", Summary: "node", Override: &component.Override{}}
	written, refused, err := New().(component.Overrider).DropOverrides(&componenttest.Executor{}, &component.Env{Home: home}, []component.Item{item})
	if err != nil || len(written) != 0 || len(refused) != 1 || refused[0].Path != path ||
		refused[0].Why != path+": no line in [tools] that macelium can read requests node" {
		t.Errorf("written %v, refused %+v, err %v", written, refused, err)
	}
}

func TestDropOverridesTakesARequestGoneAlreadyAsDropped(t *testing.T) {
	stubMise(t, "", "")
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, ".config/mise/config.local.toml"), "[tools]\n")
	item := component.Item{Key: "mise:node@22.1.0", Summary: "node", Override: &component.Override{}}
	written, refused, err := New().(component.Overrider).DropOverrides(&componenttest.Executor{}, &component.Env{Home: home}, []component.Item{item})
	if err != nil || len(written) != 0 || len(refused) != 0 {
		t.Errorf("written %v, refused %+v, err %v", written, refused, err)
	}
}

func TestALocalRequestUnderAnotherKeyIsNoOverride(t *testing.T) {
	localConfigText = "[tools]\nnodejs = \"22\"\n"
	t.Cleanup(func() { localConfigText = "[tools]\nnode = \"22\"\n" })
	item := resolutions(t, `node  22.1.0 (missing)  ~/.config/mise/config.local.toml  22\n`, "20", true)
	want := []component.Resolution{component.AdoptLocal, component.Restore}
	if !slices.Equal(item.Resolutions, want) || item.Override != nil {
		t.Errorf("item %+v, override %+v", item, item.Override)
	}
}

func TestToolsCompareByTheTable(t *testing.T) {
	stubMise(t, `go  1.23.0  ~/.config/mise/config.toml  1.23\nnode  22.1.0  ~/.config/mise/config.local.toml  22\nzig  1.0 (missing)  ~/.config/mise/config.toml  1\n`, "20")
	home := t.TempDir()
	componenttest.Write(t, filepath.Join(home, ".config/mise/config.toml"), "[tools]\n")
	componenttest.Write(t, filepath.Join(home, ".config/mise/config.local.toml"), "[tools]\nnode = \"22\"\n[settings]\ndisable_tools = [\"ruby\", \"perl\"]\n")
	c := New()
	c.Check(&component.Env{Home: home}, false)
	want := map[string]struct {
		as         component.Treatment
		reconciled bool
	}{
		"mise:go@1.23.0":   {component.AsShared, true},
		"mise:zig@1.0":     {component.AsShared, false},
		"mise:node@22.1.0": {component.AsLocal, true},
		"mise:ruby":        {component.AsIgnored, true},
		"mise:perl":        {component.AsIgnored, true},
	}
	compared := c.Checks()[0].Compared
	if len(compared) != len(want) {
		t.Fatalf("%+v", compared)
	}
	for _, item := range compared {
		if w := want[item.ID]; item.Treatment() != w.as || item.Reconciled != w.reconciled {
			t.Errorf("%s: %q, reconciled %v", item.ID, item.Treatment(), item.Reconciled)
		}
		if item.ID == "mise:ruby" && (!item.OnMac() || item.Mac.Value != "3.3.0, 3.4.1") || item.ID == "mise:perl" && item.OnMac() {
			t.Errorf("%s: %+v", item.ID, item.Mac)
		}
	}
}
