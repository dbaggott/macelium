package mise

import (
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestItemsCarryEveryField(t *testing.T) {
	componenttest.Stub(t, "mise", `printf 'node    22.1.0 (missing)  ~/.config/mise/config.local.toml  22\npython  3.12.1            ~/.config/mise/config.toml  3.12\ngo      1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n'`)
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
		{"mise:node@22.1.0", "22.1.0", "~/.config/mise/config.local.toml", true},
		{"mise:go@1.23.0", "1.23.0", "~/.config/mise/config.toml", false},
	} {
		componenttest.AssertItem(t, items[i], "mise", component.Missing)
		if items[i].Key != want.key || items[i].Declared != want.declared || items[i].Source != want.source || items[i].Local != want.local || !items[i].Offers(component.Restore) {
			t.Errorf("item %+v, want %+v", items[i], want)
		}
	}
}
