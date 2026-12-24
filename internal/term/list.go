package term

import (
	"io"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/ui"
)

// List is a question answered by choosing one of its items, each a line of
// its own, of which there can be more than the screen holds. Question, when
// not "", is written once above them. Start is the item the cursor opens on.
type List struct {
	Question string
	Items    []string
	Start    int
}

const listHint = "↑↓ move · enter choose · esc quit"

// SelectOne asks a list's question as SelectMany does a checklist's, and
// returns the index of the item chosen.
func SelectOne(l List) (int, bool) {
	var chosen int
	var answered bool
	if !inRaw(func(t rawTerm) []byte {
		chosen, answered = runList(t.w, t.in, t.soon, t.raise, l, t.rows, t.cols, t.color)
		return nil
	}) {
		return 0, false
	}
	return chosen, answered
}

func runList(w io.Writer, in io.Reader, soon func() (byte, bool), raise func(unix.Signal), l List, rows, cols int, color bool) (int, bool) {
	st := newListState(l)
	// The line the cursor is on is not one a redraw can move up to.
	st.height = rows - 1
	if l.Question != "" {
		st.height--
	}
	if !runRows(w, in, soon, raise, l.Question, st, cols, color) || st.n == 0 {
		return 0, false
	}
	return st.cur, true
}

// listState is the list's cursor.
type listState struct {
	rowCursor
	items []string
}

func newListState(l List) *listState {
	st := &listState{rowCursor: rowCursor{n: len(l.Items)}}
	if l.Start > 0 && l.Start < st.n {
		st.cur = l.Start
	}
	for _, item := range l.Items {
		st.items = append(st.items, OneLine(item))
	}
	return st
}

// OneLine returns s with each control character a space, so that a row takes
// one line whatever a path or a value in it holds.
func OneLine(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, s)
}

func (st *listState) press(k key) (confirmed, finished bool) {
	confirmed, finished, _ = st.move(k)
	return confirmed, finished
}

// done is the item chosen.
func (st *listState) done() string {
	if st.n == 0 {
		return ""
	}
	return strings.TrimSpace(st.items[st.cur])
}

// lines are the items, each cut to fit in cols, then the hint, as a
// checklist's are.
func (st *listState) lines(cols int, _ bool) []string {
	first, shown, where := st.window(1)
	out := make([]string, 0, shown+1)
	for i := first; i < first+shown; i++ {
		label := Cut(st.items[i], cols-5)
		if i == st.cur {
			out = append(out, "  "+ui.Bold+"❯ "+ui.Reset+ui.Paint(label, ui.Bold, true))
			continue
		}
		out = append(out, "    "+label)
	}
	return append(out, "  "+ui.Paint(Cut(where+listHint, cols-3), ui.Dim, true))
}
