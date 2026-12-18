package component

import (
	"slices"
	"testing"
)

func TestMarkInMarksTheInnermostLinkedFolder(t *testing.T) {
	folder := func(target string) Item { return Item{Key: target, Target: target, LinkedFolder: true} }
	file := func(target string) Item { return Item{Key: target, Target: target} }
	items := MarkIn([]Item{
		file("/h/.zshrc"), file("/h/.config/nvim/lua/a"), folder("/h/.config/nvim"), {Key: "brew:x"},
		folder("/h/.config/nvim/lua"), file("/h/.config/nvim/init.lua"), file("/h/.config/nvimrc"),
	})
	var in []string
	for _, item := range items {
		in = append(in, item.In)
	}
	if want := []string{"", "/h/.config/nvim/lua", "", "", "/h/.config/nvim", "/h/.config/nvim", ""}; !slices.Equal(in, want) {
		t.Errorf("In %q, want %q", in, want)
	}
	var under []string
	for _, item := range Under(items, items[2]) {
		under = append(under, item.Key)
	}
	if want := []string{"/h/.config/nvim/lua/a", "/h/.config/nvim/lua", "/h/.config/nvim/init.lua"}; !slices.Equal(under, want) {
		t.Errorf("Under %q, want %q", under, want)
	}
}
