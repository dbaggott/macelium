package term

import (
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/ui"
)

// AnswerList is a question with a row for each of its items, and an answer for
// each row, which a letter gives the row under the cursor.
type AnswerList struct {
	Answers []Answer
	Rows    []AnswerRow
}

// Answer is one that rows can have: its letter, its words in the hint, and its
// words on a row, drawn in Color when that is not "".
type Answer struct {
	Key         byte
	Hint, Label string
	Color       string
}

// AnswerRow is an item, the letters of the answers it can have, and the one it
// starts at.
type AnswerRow struct {
	Item    string
	Allowed string
	Start   byte
}

// SelectEach asks an AnswerList's question as SelectMany does a checklist's,
// and returns the letter of each row's answer. A letter that the row under the
// cursor can't have does nothing.
func SelectEach(l AnswerList) ([]byte, bool) {
	var answers []byte
	var answered bool
	if !inRaw(func(t rawTerm) []byte {
		answers, answered = runAnswerList(t.w, t.in, t.soon, t.raise, l, t.rows, t.cols, t.color)
		return nil
	}) {
		return nil, false
	}
	return answers, answered
}

func runAnswerList(w io.Writer, in io.Reader, soon func() (byte, bool), raise func(unix.Signal), l AnswerList, rows, cols int, color bool) ([]byte, bool) {
	st := newAnswerState(l)
	// The line the cursor is on is not one a redraw can move up to.
	st.height = rows - 1
	if !runRows(w, in, soon, raise, "", st, cols, color) {
		return nil, false
	}
	return st.answers, true
}

// answerState is an AnswerList's cursor, and the letter of each row's answer.
type answerState struct {
	rowCursor
	l       AnswerList
	answers []byte
}

func newAnswerState(l AnswerList) *answerState {
	l.Rows = slices.Clone(l.Rows)
	st := &answerState{rowCursor: rowCursor{n: len(l.Rows)}, l: l}
	for i, r := range l.Rows {
		// A row takes one line, whatever a setting's value in it holds.
		l.Rows[i].Item = strings.Map(func(c rune) rune {
			if unicode.IsControl(c) {
				return ' '
			}
			return c
		}, r.Item)
		st.answers = append(st.answers, r.Start)
	}
	return st
}

func (st *answerState) press(k key) (confirmed, finished bool) {
	if confirmed, finished, moved := st.move(k); finished || moved || st.n == 0 {
		return confirmed, finished
	}
	if k.kind == keyLetter && strings.IndexByte(st.l.Rows[st.cur].Allowed, k.letter) >= 0 {
		st.answers[st.cur] = k.letter
	}
	return false, false
}

// done counts the rows with each answer.
func (st *answerState) done() string {
	var parts []string
	for _, a := range st.l.Answers {
		n := 0
		for _, key := range st.answers {
			if key == a.Key {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, strconv.Itoa(n)+" "+a.Hint)
		}
	}
	return strings.Join(parts, " · ")
}

// lines are the rows, each item cut to leave room for the longest answer, then
// the hint, as many lines as its parts take.
func (st *answerState) lines(cols int, color bool) []string {
	item, answer := 0, 0
	for _, r := range st.l.Rows {
		item = max(item, utf8.RuneCountInString(r.Item))
	}
	for _, a := range st.l.Answers {
		answer = max(answer, utf8.RuneCountInString(a.Label))
	}
	item = max(min(item, cols-8-answer), 1)

	parts := []string{"↑↓ move"}
	for _, a := range st.l.Answers {
		parts = append(parts, string(a.Key)+" "+a.Hint)
	}
	parts = append(parts, "enter confirm", "esc quit")
	// Where the rows are is at its longest for the last ones.
	last := strconv.Itoa(st.n)
	longest := last + "–" + last + " of " + last
	first, shown, where := st.window(len(joinLines(append([]string{longest}, parts...), cols-3)))
	if where != "" {
		parts = slices.Insert(parts, 0, strings.TrimSuffix(where, " · "))
	}

	var out []string
	for i := first; i < first+shown; i++ {
		at := slices.IndexFunc(st.l.Answers, func(a Answer) bool { return a.Key == st.answers[i] })
		label := Cut(st.l.Rows[i].Item, item)
		label += strings.Repeat(" ", item-utf8.RuneCountInString(label)+3)
		words, sgr := "", ""
		if at >= 0 {
			words = Cut(st.l.Answers[at].Label, cols-8-item)
			if color {
				sgr = st.l.Answers[at].Color
			}
		}
		if i == st.cur {
			out = append(out, "  "+ui.Bold+"❯ "+ui.Reset+ui.Paint(label, ui.Bold, true)+ui.Paint(words, ui.Bold+sgr, true))
			continue
		}
		out = append(out, "    "+label+ui.Paint(words, sgr, true))
	}
	for _, line := range joinLines(parts, cols-3) {
		out = append(out, "  "+ui.Paint(line, ui.Dim, true))
	}
	return out
}

// joinLines joins a hint's parts into lines of at most width characters,
// cutting a part that is longer.
func joinLines(parts []string, width int) []string {
	var lines []string
	for _, part := range parts {
		part = Cut(part, width)
		if n := len(lines); n > 0 && utf8.RuneCountInString(lines[n-1]+" · "+part) <= width {
			lines[n-1] += " · " + part
		} else {
			lines = append(lines, part)
		}
	}
	return lines
}
