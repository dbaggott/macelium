package term

import (
	"fmt"
	"io"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/ui"
)

// rowList is a question with a row for each of its items, all answered at
// once: a checklist, or an AnswerList.
type rowList interface {
	// press takes a key, and reports whether it ends the list, and whether by
	// confirming it rather than quitting.
	press(k key) (confirmed, finished bool)
	lines(cols int, color bool) []string
	// done is the line the rows give way to once confirmed.
	done() string
}

// runRows draws a list on w, cols wide, and gives it the keys read from in, as
// run does a menu, until it ends. It reports whether it was confirmed.
func runRows(w io.Writer, in io.Reader, soon func() (byte, bool), raise func(unix.Signal), question string, st rowList, cols int, color bool) bool {
	open(w, question)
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
			return false
		case keySuspend:
			raise(unix.SIGTSTP)
			fmt.Fprint(w, "\n\033[?25l"+drawn(lines))
			continue
		}
		confirmed, finished := st.press(k)
		top()
		if finished {
			if confirmed {
				fmt.Fprintln(w, "  "+ui.DoneMark(color)+" "+st.done())
			}
			return confirmed
		}
		lines = st.lines(cols, color)
		fmt.Fprint(w, drawn(lines))
	}
}

// rowCursor is which of n rows the cursor is on, and, when they are more than
// the height, less the hint's lines, the first one drawn. Only height lines
// are drawn, since a redraw cannot move up past the top of the screen.
type rowCursor struct {
	n, cur, height, first int
}

// move takes a key that ends the list or moves the cursor. j and k move as
// Down and Up do, as in vi.
func (r *rowCursor) move(k key) (confirmed, finished, moved bool) {
	switch {
	case k.kind == keyQuit || k.kind == keyEscape:
		return false, true, false
	case k.kind == keyEnter:
		return true, true, false
	case r.n == 0:
		return false, false, false
	case k.kind == keyDown, k == key{keyLetter, 'j'}:
		r.cur = (r.cur + 1) % r.n
	case k.kind == keyUp, k == key{keyLetter, 'k'}:
		r.cur = (r.cur + r.n - 1) % r.n
	default:
		return false, false, false
	}
	return false, false, true
}

// window returns the rows to draw above a hint of so many lines: all of them,
// or those around the cursor that fit, with where they are, to start the hint.
func (r *rowCursor) window(hint int) (first, shown int, where string) {
	shown = max(r.height-hint, 1)
	if r.height <= 0 || r.n <= shown {
		r.first = 0
		return 0, r.n, ""
	}
	r.first = min(max(r.first, r.cur-shown+1), r.cur)
	return r.first, shown, fmt.Sprintf("%d–%d of %d · ", r.first+1, r.first+shown, r.n)
}
