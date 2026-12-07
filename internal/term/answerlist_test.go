package term

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/ui"
)

func answerList() AnswerList {
	return AnswerList{
		Answers: []Answer{{Key: 'm', Hint: "add", Label: "add to state"}, {Key: 'u', Hint: "uninstall", Label: "uninstall"}, {Key: 's', Hint: "skip", Label: "skip for now"}},
		Rows:    []AnswerRow{{"formula jq", "mus", 'm'}, {"app Pages", "ms", 's'}, {"macelium", "m", 'm'}},
	}
}

// answerEach runs a list on the keys typed, returning each row's letter,
// whether it was confirmed, and what it drew.
func answerEach(t *testing.T, typed string) (string, bool, string) {
	t.Helper()
	var w bytes.Buffer
	k := newKeys(typed)
	answers, ok := runAnswerList(&w, k.r, k.soon, func(unix.Signal) { t.Fatal("raised a signal") }, answerList(), 24, 80, false)
	return string(answers), ok, w.String()
}

func TestALetterAnswersTheRowUnderTheCursorWhenItCan(t *testing.T) {
	for typed, want := range map[string]string{
		"\r": "msm", "u\r": "usm", "U\033[Bm\r": "umm", "uju\r": "usm", "\033[Au\r": "msm", "ks\r": "msm", "xus\r": "ssm",
	} {
		if got, ok, _ := answerEach(t, typed); !ok || got != want {
			t.Errorf("%q: %q, ok %v, want %q", typed, got, ok, want)
		}
	}
	if _, _, drawn := answerEach(t, "u\r"); !strings.Contains(drawn, "✔ 1 add · 1 uninstall · 1 skip") {
		t.Errorf("drew %q", drawn)
	}
	for _, typed := range []string{"\033", "\x04", "u"} {
		if got, ok, _ := answerEach(t, typed); ok || got != "" {
			t.Errorf("%q: %q, ok %v", typed, got, ok)
		}
	}
}

func TestAnswerListLinesFitTheTerminal(t *testing.T) {
	st := newAnswerState(answerList())
	want := []string{
		"  " + ui.Bold + "❯ " + ui.Reset + ui.Bold + "formula jq   " + ui.Reset + ui.Bold + "add to state" + ui.Reset,
		"    app Pages    skip for now",
		"    macelium     add to state",
		"  " + ui.Dim + "↑↓ move · m add · u uninstall · s skip · enter confirm · esc quit" + ui.Reset,
	}
	if got := st.lines(80, false); !slices.Equal(got, want) {
		t.Errorf("lines\n%q\nwant\n%q", got, want)
	}
	// A narrow one cuts the items, and puts the hint on more lines.
	got := st.lines(26, false)
	if got[1] != "    app Pa   skip for now" || len(got) != 3+4 {
		t.Errorf("lines %q", got)
	}
}

func TestARowWithALineBreakTakesOneLine(t *testing.T) {
	l := answerList()
	l.Rows[1].Item = "note: a\nb\tc"
	if got := newAnswerState(l).lines(80, false); got[1] != "    note: a b c   skip for now" {
		t.Errorf("lines %q", got)
	}
}

// Every redraw keeps to the height, the hint's lines included, with the cursor
// in the window.
func TestAnAnswerListTallerThanTheScreenScrolls(t *testing.T) {
	l := answerList()
	l.Rows = nil
	for i := range 120 {
		l.Rows = append(l.Rows, AnswerRow{fmt.Sprintf("formula %d", i), "mus", 'm'})
	}
	st := newAnswerState(l)
	st.height = 9
	for i := range 120 {
		got := strings.Join(st.lines(60, false), "\n")
		if n := strings.Count(got, "\n") + 1; n > 9 || !strings.Contains(got, fmt.Sprintf("formula %d ", i)) || !strings.Contains(got, " of 120 · ") || !strings.Contains(got, "esc quit") {
			t.Fatalf("at %d, %d lines:\n%s", i, n, got)
		}
		st.press(key{kind: keyDown})
	}
	if st.cur != 0 {
		t.Errorf("at %d after the last", st.cur)
	}
}
