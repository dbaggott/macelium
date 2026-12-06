package term

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/ui"
)

func checklist() Checklist {
	return Checklist{Items: []string{"hello 1.0 → 1.1", "zen 2 → 3", "google-chrome 130 → 131 (running)"}}
}

// answer runs a checklist on the keys typed, returning which items it
// leaves checked, whether it was confirmed, and what it drew.
func answer(t *testing.T, typed string) ([]bool, bool, string) {
	t.Helper()
	var w bytes.Buffer
	k := newKeys(typed)
	raise := func(unix.Signal) { t.Fatal("raised a signal") }
	checked, ok := runChecklist(&w, k.r, k.soon, raise, checklist(), 24, 80, false)
	return checked, ok, w.String()
}

func TestEveryItemStartsCheckedAndEnterConfirmsThem(t *testing.T) {
	checked, ok, drawn := answer(t, "\r")
	if !ok || !slices.Equal(checked, []bool{true, true, true}) {
		t.Fatalf("checked %v, ok %v", checked, ok)
	}
	if !strings.Contains(drawn, "✔ 3 of 3 checked") {
		t.Errorf("drew %q", drawn)
	}
}

func TestSpaceTogglesTheItemUnderTheCursor(t *testing.T) {
	for _, tc := range []struct {
		typed string
		want  []bool
	}{
		{" \r", []bool{false, true, true}},
		{"  \r", []bool{true, true, true}},
		{"\033[B \r", []bool{true, false, true}},
		{"\033[A \r", []bool{true, true, false}},
		{"\033[B\033[B\033[B \r", []bool{false, true, true}},
		{"j \r", []bool{true, false, true}},
		{"k \r", []bool{true, true, false}},
		{"jjk \r", []bool{true, false, true}},
	} {
		if checked, ok, _ := answer(t, tc.typed); !ok || !slices.Equal(checked, tc.want) {
			t.Errorf("%q: checked %v, ok %v, want %v", tc.typed, checked, ok, tc.want)
		}
	}
}

func TestAChecksAllAndNNone(t *testing.T) {
	if checked, _, drawn := answer(t, "n\r"); !slices.Equal(checked, []bool{false, false, false}) || !strings.Contains(drawn, "0 of 3 checked") {
		t.Errorf("n: checked %v, drew %q", checked, drawn)
	}
	if checked, _, _ := answer(t, "N\033[B \r"); !slices.Equal(checked, []bool{false, true, false}) {
		t.Errorf("N then the second: checked %v", checked)
	}
	if checked, _, _ := answer(t, "n a\r"); !slices.Equal(checked, []bool{true, true, true}) {
		t.Errorf("a: checked %v", checked)
	}
}

func TestEscAndCtrlDLeaveTheChecklistUnanswered(t *testing.T) {
	for _, typed := range []string{"\033", "\x04", " "} {
		if checked, ok, _ := answer(t, typed); ok || checked != nil {
			t.Errorf("%q: checked %v, ok %v", typed, checked, ok)
		}
	}
}

func TestChecklistLinesShowTheCursorTheBoxesAndTheHint(t *testing.T) {
	st := newChecklistState(checklist())
	st.press(key{kind: keyDown})
	st.press(key{kind: keySpace})
	lines := st.lines(80, false)
	want := []string{
		"    [x] hello 1.0 → 1.1",
		"  " + ui.Bold + "❯ " + ui.Reset + ui.Bold + "[ ] zen 2 → 3" + ui.Reset,
		"    [x] google-chrome 130 → 131 (running)",
		"  " + ui.Dim + checklistHint + ui.Reset,
	}
	if !slices.Equal(lines, want) {
		t.Errorf("lines\n%q\nwant\n%q", lines, want)
	}
}

func TestChecklistLinesAreCutToTheTerminalsWidth(t *testing.T) {
	lines := newChecklistState(checklist()).lines(20, false)
	if got := lines[2]; got != "    [x] google-chro" {
		t.Errorf("got %q", got)
	}
}

func TestALockedItemStaysChecked(t *testing.T) {
	c := checklist()
	c.Locked = []bool{false, true, false}
	for _, typed := range []string{"\033[B \r", "n\r", "\033[B  \r"} {
		var w bytes.Buffer
		k := newKeys(typed)
		checked, ok := runChecklist(&w, k.r, k.soon, func(unix.Signal) { t.Fatal("raised a signal") }, c, 24, 80, false)
		if !ok || !checked[1] {
			t.Errorf("%q: checked %v, ok %v", typed, checked, ok)
		}
	}
	st := newChecklistState(c)
	st.press(key{kind: keyLetter, letter: 'n'})
	if !slices.Equal(st.checked, []bool{false, true, false}) {
		t.Errorf("n: checked %v", st.checked)
	}
}

// More items than the screen holds are drawn as a window of them that
// follows the cursor, so a redraw never moves up past the top.
func TestAChecklistTallerThanTheScreenShowsAWindowAroundTheCursor(t *testing.T) {
	st := newChecklistState(Checklist{Items: []string{"a", "b", "c", "d", "e"}})
	st.height = 3
	if got := st.lines(80, false); len(got) != 3 || got[1] != "    [x] b" || !strings.HasPrefix(got[2], "  "+ui.Dim+"1–2 of 5 · ") {
		t.Fatalf("at the top: %q", got)
	}
	for range 3 {
		st.press(key{kind: keyDown})
	}
	if got := st.lines(80, false); len(got) != 3 || !strings.Contains(got[0], "[x] c") || !strings.Contains(got[1], "❯") || !strings.Contains(got[1], "[x] d") {
		t.Fatalf("at d: %q", got)
	}
	st.press(key{kind: keyUp})
	st.press(key{kind: keyUp})
	if got := st.lines(80, false); !strings.Contains(got[0], "❯") || !strings.Contains(got[0], "[x] b") {
		t.Fatalf("back up at b: %q", got)
	}
	st.press(key{kind: keyUp})
	st.press(key{kind: keyUp})
	if got := st.lines(80, false); !strings.Contains(got[1], "[x] e") || !strings.HasPrefix(got[2], "  "+ui.Dim+"4–5 of 5 · ") {
		t.Fatalf("wrapped to e: %q", got)
	}
}

func TestUncheckedItemsStartUncheckedUnlessLocked(t *testing.T) {
	c := checklist()
	c.Unchecked, c.Locked = []bool{true, true}, []bool{false, true}
	if st := newChecklistState(c); !slices.Equal(st.checked, []bool{false, true, true}) {
		t.Errorf("checked %v", st.checked)
	}
}
