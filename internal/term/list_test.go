package term

import (
	"bytes"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func chooseFrom(t *testing.T, l List, rows int, typed string) (int, bool, string) {
	t.Helper()
	var w bytes.Buffer
	k := newKeys(typed)
	i, ok := runList(&w, k.r, k.soon, func(unix.Signal) { t.Fatal("raised a signal") }, l, rows, 80, false)
	return i, ok, w.String()
}

func TestEnterChoosesTheItemUnderTheCursor(t *testing.T) {
	items := []string{"one", "two", "three"}
	for _, tc := range []struct {
		start int
		typed string
		want  int
	}{{0, "\r", 0}, {0, "\033[B\r", 1}, {0, "k\r", 2}, {2, "\r", 2}, {-1, "\r", 0}, {9, "\r", 0}} {
		if i, ok, _ := chooseFrom(t, List{Items: items, Start: tc.start}, 24, tc.typed); !ok || i != tc.want {
			t.Errorf("from %d, %q: chose %d, ok %v, want %d", tc.start, tc.typed, i, ok, tc.want)
		}
	}
	if _, ok, _ := chooseFrom(t, List{Items: items}, 24, "\033"); ok {
		t.Error("Esc chose an item")
	}
}

func TestAListTallerThanTheScreenOpensAroundItsStart(t *testing.T) {
	items := strings.Split("a0 a1 a2 a3 a4 a5 a6 a7 a8 a9", " ")
	i, ok, drawn := chooseFrom(t, List{Question: "Which?", Items: items, Start: 7}, 6, "\r")
	if !ok || i != 7 || !strings.Contains(drawn, "❯ ") || strings.Contains(drawn, "a0") || !strings.Contains(drawn, "of 10") {
		t.Errorf("chose %d, ok %v, drew %q", i, ok, drawn)
	}
}
