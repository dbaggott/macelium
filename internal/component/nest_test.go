package component

import (
	"slices"
	"testing"
)

func TestNestMovesEachItemIntoItsInnermostFolder(t *testing.T) {
	folder := func(target string) Item { return Item{Key: target, Target: target, Folder: &Folder{}} }
	file := func(target string) Item { return Item{Key: target, Target: target} }
	items := []Item{
		file("/h/.zshrc"), file("/h/.config/nvim/lua/a"), folder("/h/.config/nvim"), Item{Key: "brew:x"},
		folder("/h/.config/nvim/lua"), file("/h/.config/nvim/init.lua"), file("/h/.config/nvimrc"),
	}
	nested := Nest(items)
	keys := func(items []Item) []string {
		var out []string
		for _, item := range items {
			out = append(out, item.Key)
		}
		return out
	}
	if got, want := keys(nested), []string{"/h/.zshrc", "/h/.config/nvim", "brew:x", "/h/.config/nvimrc"}; !slices.Equal(got, want) {
		t.Fatalf("top %q, want %q", got, want)
	}
	nvim := nested[1].Folder.Items
	if got, want := keys(nvim), []string{"/h/.config/nvim/lua", "/h/.config/nvim/init.lua"}; !slices.Equal(got, want) {
		t.Fatalf("in nvim %q, want %q", got, want)
	}
	if got, want := keys(nvim[0].Folder.Items), []string{"/h/.config/nvim/lua/a"}; !slices.Equal(got, want) {
		t.Errorf("in lua %q, want %q", got, want)
	}
	if got := keys(Flat(nested)); len(got) != len(items) {
		t.Errorf("Flat %q", got)
	}
}
