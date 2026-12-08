package term

import (
	"io"
	"strconv"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/ui"
)

// Checklist is a question answered by checking some of its items, each a
// line of its own. Question, when not "", is written once above them.
// Every item is checked when it opens but those Unchecked names, and an
// item Locked names is checked whatever Unchecked says or is pressed.
type Checklist struct {
	Question  string
	Items     []string
	Locked    []bool
	Unchecked []bool
}

const checklistHint = "↑↓ move · space check · a all · n none · enter confirm · esc quit"

// SelectMany asks a checklist's question on /dev/tty, reading its keys there
// in raw mode, and returns whether each item is checked. Up and Down move
// the cursor, wrapping around, Space checks or unchecks the item under it, a
// checks them all, n none but the locked ones, and Enter confirms. Once
// confirmed, the items give way to one line saying how many are checked. It
// returns false when Esc or Ctrl-D is pressed, at end-of-file, and when
// /dev/tty cannot be opened. Ctrl-C ends macelium as an interrupt does, and
// Ctrl-Z suspends it.
func SelectMany(c Checklist) ([]bool, bool) {
	var checked []bool
	var answered bool
	if !inRaw(func(t rawTerm) []byte {
		checked, answered = runChecklist(t.w, t.in, t.soon, t.raise, c, t.rows, t.cols, t.color)
		return nil
	}) {
		return nil, false
	}
	return checked, answered
}

// runChecklist draws a checklist on w, rows high and cols wide, and answers
// it from the keys read from in, as run does a menu's.
func runChecklist(w io.Writer, in io.Reader, soon func() (byte, bool), raise func(unix.Signal), c Checklist, rows, cols int, color bool) ([]bool, bool) {
	st := newChecklistState(c)
	// The line the cursor is on is not one a redraw can move up to.
	st.height = rows - 1
	if c.Question != "" {
		st.height--
	}
	if !runRows(w, in, soon, raise, c.Question, st, cols, color) {
		return nil, false
	}
	return st.checked, true
}

// checklistState is the checklist's cursor, and which items are checked.
type checklistState struct {
	rowCursor
	c       Checklist
	checked []bool
}

func newChecklistState(c Checklist) *checklistState {
	st := &checklistState{rowCursor: rowCursor{n: len(c.Items)}, c: c, checked: make([]bool, len(c.Items))}
	for i := range st.checked {
		st.checked[i] = i >= len(c.Unchecked) || !c.Unchecked[i] || st.locked(i)
	}
	return st
}

// press takes a key, and reports whether it ends the checklist, and
// whether by confirming it rather than quitting.
func (st *checklistState) press(k key) (confirmed, finished bool) {
	if confirmed, finished, moved := st.move(k); finished || moved || st.n == 0 {
		return confirmed, finished
	}
	switch k.kind {
	case keySpace:
		st.checked[st.cur] = !st.checked[st.cur] || st.locked(st.cur)
	case keyLetter:
		switch k.letter {
		case 'a', 'n':
			for i := range st.checked {
				st.checked[i] = k.letter == 'a' || st.locked(i)
			}
		}
	}
	return false, false
}

// locked reports whether item i stays checked.
func (st *checklistState) locked(i int) bool {
	return i < len(st.c.Locked) && st.c.Locked[i]
}

// done says how many of the items are checked.
func (st *checklistState) done() string {
	n := 0
	for _, c := range st.checked {
		if c {
			n++
		}
	}
	return strconv.Itoa(n) + " of " + strconv.Itoa(len(st.checked)) + " checked"
}

// lines are the checklist's items, each cut to fit in cols, then its hint.
// When the items take more lines than its height, less the hint's, they are
// a window of them that keeps the cursor in it, and the hint says which.
func (st *checklistState) lines(cols int, color bool) []string {
	first, shown, where := st.window(1)
	out := make([]string, 0, shown+1)
	for i := first; i < first+shown; i++ {
		item := st.c.Items[i]
		box := "[ ] "
		if st.checked[i] {
			box = "[x] "
		}
		label := Cut(item, cols-9)
		if i == st.cur {
			out = append(out, "  "+ui.Bold+"❯ "+ui.Reset+ui.Paint(box+label, ui.Bold, true))
			continue
		}
		out = append(out, "    "+box+label)
	}
	return append(out, "  "+ui.Paint(Cut(where+checklistHint, cols-3), ui.Dim, true))
}
