package term

import (
	"fmt"
	"io"
	"strconv"

	"golang.org/x/sys/unix"
)

// Checklist is a question answered by checking some of its items, each a
// line of its own. Question, when not "", is written once above them.
// Every item is checked when it opens, and an item Locked names stays
// checked whatever is pressed.
type Checklist struct {
	Question string
	Items    []string
	Locked   []bool
}

// The checklist's hint.
const checklistHint = "↑↓ move · space check · a all · n none · enter confirm · esc quit"

// SelectMany asks a checklist's question on /dev/tty, reading its keys
// there in raw mode, and returns whether each item is checked. Up and Down
// move the cursor, wrapping around, Space checks or unchecks the item under
// it, a checks them all, n none but the locked ones, and Enter confirms. Once confirmed, the
// items give way to one line saying how many are checked. It returns false
// when Esc or Ctrl-D is pressed, at end-of-file, and when /dev/tty cannot be
// opened. Ctrl-C ends macelium as an interrupt does, and Ctrl-Z suspends
// it.
func SelectMany(c Checklist) ([]bool, bool) {
	var checked []bool
	var answered bool
	if !inRaw(func(t rawTerm) []byte {
		checked, answered = runChecklist(t.w, t.in, t.soon, t.raise, c, t.cols, t.color)
		return nil
	}) {
		return nil, false
	}
	return checked, answered
}

// runChecklist draws a checklist on w, cols wide, and answers it from the
// keys read from in, as run does a menu's.
func runChecklist(w io.Writer, in io.Reader, soon func() (byte, bool), raise func(unix.Signal), c Checklist, cols int, color bool) ([]bool, bool) {
	st := newChecklistState(c)
	fmt.Fprint(w, "\033[?25l")
	if c.Question != "" {
		fmt.Fprintln(w, c.Question)
	}
	lines := st.lines(cols, color)
	fmt.Fprint(w, drawn(lines))
	top := func() {
		fmt.Fprint(w, "\r")
		if len(lines) > 1 {
			fmt.Fprintf(w, "\033[%dA", len(lines)-1)
		}
		fmt.Fprint(w, "\033[J")
	}
	for {
		k := readKey(in, soon)
		switch k.kind {
		case keyInterrupt:
			top()
			raise(unix.SIGINT)
			return nil, false
		case keySuspend:
			raise(unix.SIGTSTP)
			fmt.Fprint(w, "\n\033[?25l"+drawn(lines))
			continue
		}
		confirmed, finished := st.press(k)
		if finished {
			top()
			if !confirmed {
				return nil, false
			}
			fmt.Fprintln(w, "  ✔ "+st.count()+" checked")
			return st.checked, true
		}
		top()
		lines = st.lines(cols, color)
		fmt.Fprint(w, drawn(lines))
	}
}

// checklistState is the checklist's cursor and which items are checked.
type checklistState struct {
	c       Checklist
	cur     int
	checked []bool
}

func newChecklistState(c Checklist) *checklistState {
	checked := make([]bool, len(c.Items))
	for i := range checked {
		checked[i] = true
	}
	return &checklistState{c: c, checked: checked}
}

// press takes a key, and reports whether it ends the checklist, and
// whether by confirming it rather than quitting.
func (st *checklistState) press(k key) (confirmed, finished bool) {
	n := len(st.checked)
	switch k.kind {
	case keyQuit:
		return false, true
	case keyEnter:
		return true, true
	}
	if n == 0 {
		return false, false
	}
	switch k.kind {
	case keyDown:
		st.cur = (st.cur + 1) % n
	case keyUp:
		st.cur = (st.cur + n - 1) % n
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

// count says how many of the items are checked.
func (st *checklistState) count() string {
	n := 0
	for _, c := range st.checked {
		if c {
			n++
		}
	}
	return strconv.Itoa(n) + " of " + strconv.Itoa(len(st.checked))
}

// lines are the checklist's items, each cut to fit in cols, then its hint.
func (st *checklistState) lines(cols int, color bool) []string {
	out := make([]string, 0, len(st.c.Items)+1)
	for i, item := range st.c.Items {
		box := "[ ] "
		if st.checked[i] {
			box = "[x] "
		}
		label := Cut(item, cols-9)
		if i == st.cur {
			out = append(out, "  "+bold+"❯ "+reset+paint(box+label, bold, true))
			continue
		}
		out = append(out, "    "+box+label)
	}
	return append(out, "  "+paint(Cut(checklistHint, cols-3), Dim, true))
}
