package brew

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

// The tests read no apps but their own.
func TestMain(m *testing.M) {
	Applications = "/nonexistent"
	os.Exit(m.Run())
}

func TestStoreNameIsOnlyTextInARubyString(t *testing.T) {
	for name, want := range map[string]string{
		"Trello":             "Trello",
		"C# Notes":           "C# Notes",
		"Übersicht: Pro":     "Übersicht: Pro",
		`a"b\c`:              "abc",
		"x#{`id`}":           "x{`id`}",
		"x##{y} #$z #@w":     "x{y} $z @w",
		"x#\"{y}":            "x{y}",
		"\u200eWhatsApp\x07": "WhatsApp",
	} {
		if got := storeName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestDiscoveryCountsWhatABrewfilesRubyNamesAsListed(t *testing.T) {
	Applications = t.TempDir()
	t.Cleanup(func() { Applications = "/nonexistent" })
	for name, id := range map[string]string{"One": "1111", "Two": "2222", "Three": "33", "Four": "3333", "NoID": ""} {
		componenttest.Write(t, filepath.Join(Applications, name+".app/Contents/_MASReceipt/receipt"), "")
		if id != "" {
			componenttest.Write(t, filepath.Join(Applications, name+".app/Contents/adam-id"), id)
		}
	}
	componenttest.Write(t, filepath.Join(Applications, "ByHand.app/Contents/adam-id"), "4444")
	componenttest.Stub(t, "mdls", `for app; do :; done; cat "$app/Contents/adam-id" 2>/dev/null || printf '(null)'`)
	componenttest.Stub(t, "brew", `[ "$1" = info ] && exit 1; printf '\nvscode "a.one"\nvscode "a.two"\nvscode "a.two-more"\nvscode "a.three"\n'`)
	env := &component.Env{Home: t.TempDir(), Brewfile: "Brewfile"}
	brewfiles := "{ \"Uno\" => 1111 }.each { |n, id| mas n, id: id }\nmas \"Long\", id: 3_333 # not 2222\n" +
		"%w[A.One a.two].each { |e| vscode e } # not a.three\n"
	c := &Component{storeIDs: map[string]string{}}
	inv := &inventory{
		onMac: &onMac{}, storeID: func(string) string { return "" }, shared: []entryRef{{"mas", "Uno"}, {"mas", "Long"}, {"vscode", "A.One"}, {"vscode", "a.two"}},
		mac: map[string]*component.Entry{}, repo: map[string]*component.Entry{}, unlisted: map[string]bool{},
	}
	c.storeApps(env, inv, takeCensus(env, brewfiles))
	if why := extensions(env, inv); why != "" {
		t.Fatal(why)
	}
	var keys []string
	for _, s := range inv.shown {
		item := s.Item
		componenttest.AssertItem(t, item, "brew", component.Unlisted)
		if item.Offers(component.Ignore) {
			t.Errorf("%s offers Ignore", item.Key)
		}
		keys = append(keys, item.Key)
	}
	want := []string{"brew:app:Three", "brew:app:Two", "brew:vscode-extension:a.two-more", "brew:vscode-extension:a.three"}
	if len(keys) != len(want) {
		t.Fatalf("found %q, want %q", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Errorf("found %q, want %q", keys[i], want[i])
		}
	}
}

func TestAnAppStoreAppsLinesListMasUnlessItIsListed(t *testing.T) {
	for have, want := range map[string]int{
		"": 2, "brew \"mas\"\n": 1, "brew \"mas-cli/tap/mas\", trusted: true\n": 1, "if x\n  brew \"mas\"\nend\n": 2, "brew \"xmas\"\n": 2,
	} {
		lines := entryLines(nil, nil, "12", "mas", "X Y", parseBrewfile(have))
		if len(lines) != want || lines[want-1] != [2]string{"mas", `mas "X Y", id: 12`} || want == 2 && lines[0] != [2]string{"brew", `brew "mas"`} {
			t.Errorf("%q: %v", have, lines)
		}
	}
}
