package dotfiles

import (
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
)

func TestItemsCarryEveryField(t *testing.T) {
	componenttest.Stub(t, "chezmoi", `[ "$1" = status ] && printf 'MM .zshrc\n A .config/new\n R .chezmoiscripts/run.sh\nwarning: config file template has changed, run chezmoi init to regenerate config file\n'`)
	repo := t.TempDir()
	componenttest.Write(t, repo+"/.chezmoiroot", "home\n")
	source := repo + "/home"
	c := New()
	c.Check(&component.Env{Repo: repo}, false)
	want := []struct {
		kind    component.Kind
		key     string
		restore bool
	}{
		{component.Modified, "dotfile:~/.zshrc", true},
		{component.Missing, "dotfile:~/.config/new", true},
		{component.Pending, "dotfile:~/.chezmoiscripts/run.sh", true},
		{component.Modified, "dotfile:chezmoi-config", true},
	}
	items := componenttest.Items(c)
	if len(items) != len(want) {
		t.Fatalf("items %+v", items)
	}
	for i, w := range want {
		componenttest.AssertItem(t, items[i], "dotfiles", w.kind)
		if items[i].Key != w.key || items[i].Offers(component.Restore) != w.restore || items[i].Source != source {
			t.Errorf("item %+v, want %+v", items[i], w)
		}
	}
	if !items[3].Prompts || items[3].Decided() {
		t.Errorf("the stale config's restore is left to be asked about on its own: %+v", items[3])
	}
	if items[0].Current != "edited since chezmoi last wrote it" || items[0].Declared != "to be changed" {
		t.Errorf("item %+v", items[0])
	}
}
