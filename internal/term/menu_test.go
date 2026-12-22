package term

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// keys reads keys from typed, an Esc followed at once by the next byte, as
// a terminal delivers an arrow key's sequence.
type keys struct{ r *strings.Reader }

func newKeys(typed string) *keys { return &keys{strings.NewReader(typed)} }

func (k *keys) soon() (byte, bool) {
	b, err := k.r.ReadByte()
	return b, err == nil
}

func (k *keys) read() key { return readKey(k.r, k.soon) }

func TestReadKeyTellsArrowsFromALoneEsc(t *testing.T) {
	for _, tc := range []struct {
		typed string
		want  key
	}{
		{"\033[A", key{kind: keyUp}},
		{"\033[B", key{kind: keyDown}},
		{"\033OA", key{kind: keyUp}},
		{"\033OB", key{kind: keyDown}},
		{"\033", key{kind: keyEscape}},
		{"\033[C", key{}},
		{"\033[1;5A", key{kind: keyUp}},
		{"\r", key{kind: keyEnter}},
		{"\n", key{kind: keyEnter}},
		{"\x03", key{kind: keyInterrupt}},
		{"\x04", key{kind: keyQuit}},
		{"\x1a", key{kind: keySuspend}},
		{"", key{kind: keyQuit}},
		{"R", key{kind: keyLetter, letter: 'r'}},
		{"m", key{kind: keyLetter, letter: 'm'}},
	} {
		if got := newKeys(tc.typed).read(); got != tc.want {
			t.Errorf("%q: got %+v, want %+v", tc.typed, got, tc.want)
		}
	}
}

// An arrow key's sequence is read through its last byte and no further.
func TestReadKeyStopsAtAnArrowsLastByte(t *testing.T) {
	k := newKeys("\033[Bx")
	if got := k.read(); got.kind != keyDown {
		t.Fatalf("got %+v", got)
	}
	if rest, _ := io.ReadAll(k.r); string(rest) != "x" {
		t.Errorf("left %q unread, want x", rest)
	}
}

func menu(def int) Menu {
	return Menu{Default: def, Choices: []Choice{{Label: "Use it", Key: 'r'}, {Label: "Keep it", Key: 'm'}, {Label: "Neither"}}}
}

// press takes the keys typed, and returns the menu's state and whether
// they ended it, with the choice made.
func press(m Menu, typed string) (*menuState, int, bool) {
	st := newMenuState(m)
	k := newKeys(typed)
	for k.r.Len() > 0 {
		if chosen, finished := st.press(k.read()); finished {
			return st, chosen, true
		}
	}
	return st, 0, false
}

func TestEnterWithNoDefaultTakesNothingUntilAChoiceIsHighlighted(t *testing.T) {
	st, _, finished := press(menu(NoDefault), "\r")
	if finished || st.cur != -1 || !st.enterOn {
		t.Fatalf("Enter with nothing highlighted: finished %v, cur %d, enterOn %v", finished, st.cur, st.enterOn)
	}
	if lines := st.lines(80, false); !strings.Contains(lines[len(lines)-1], hintChooseOne) {
		t.Errorf("hint %q", lines[len(lines)-1])
	}
	if _, chosen, _ := press(menu(NoDefault), "\r\033[B\r"); chosen != 0 {
		t.Errorf("Down then Enter chose %d", chosen)
	}
}

func TestADefaultIsHighlightedAndEnterTakesIt(t *testing.T) {
	if _, chosen, finished := press(menu(1), "\r"); !finished || chosen != 1 {
		t.Errorf("chose %d, finished %v", chosen, finished)
	}
}

func TestArrowsWrapAround(t *testing.T) {
	for _, tc := range []struct {
		def   int
		typed string
		want  int
	}{
		{NoDefault, "\033[A\r", 2},
		{NoDefault, "\033[B\r", 0},
		{0, "\033[A\r", 2},
		{2, "\033[B\r", 0},
		{0, "\033[B\033[B\r", 2},
	} {
		if _, chosen, _ := press(menu(tc.def), tc.typed); chosen != tc.want {
			t.Errorf("default %d, %q: chose %d, want %d", tc.def, tc.typed, chosen, tc.want)
		}
	}
}

func TestALetterTakesItsChoiceAtOnce(t *testing.T) {
	for _, typed := range []string{"m", "M"} {
		if _, chosen, finished := press(menu(0), typed); !finished || chosen != 1 {
			t.Errorf("%s: chose %d, finished %v", typed, chosen, finished)
		}
	}
	if st, _, finished := press(menu(0), "z"); finished || st.cur != 0 {
		t.Errorf("a letter no choice has: finished %v, highlight %d", finished, st.cur)
	}
}

func TestEscAndCtrlDQuit(t *testing.T) {
	for _, typed := range []string{"\033", "\x04"} {
		if _, chosen, finished := press(menu(0), typed); !finished || chosen != -1 {
			t.Errorf("%q: chose %d, finished %v", typed, chosen, finished)
		}
	}
}

// On a menu that goes back, Esc goes back, and Ctrl-D still quits.
func TestEscGoesBackOnAMenuThatDoes(t *testing.T) {
	m := menu(0)
	m.GoesBack = true
	if _, chosen, finished := press(m, "\033"); !finished || chosen != Back {
		t.Errorf("esc: chose %d, finished %v", chosen, finished)
	}
	if _, chosen, finished := press(m, "\x04"); !finished || chosen != -1 {
		t.Errorf("ctrl-d: chose %d, finished %v", chosen, finished)
	}
	var w strings.Builder
	k := newKeys("\033")
	if chosen, ok, _ := run(&w, k.r, k.soon, func(unix.Signal) {}, m, 80, false); !ok || chosen != Back {
		t.Errorf("run: chose %d, ok %v", chosen, ok)
	}
	if !strings.Contains(w.String(), "esc back") {
		t.Errorf("the hint: %q", w.String())
	}
}

// Keys typed ahead for a later question stay unread: a menu stops at the
// Enter that answers it.
func TestRunReadsNoFurtherThanItsAnswer(t *testing.T) {
	k := newKeys("\033[B\ry\r")
	var w bytes.Buffer
	chosen, ok, _ := run(&w, k.r, k.soon, func(unix.Signal) {}, Menu{Question: "Which?", Default: NoDefault, Choices: []Choice{{Label: "One"}, {Label: "Two"}}}, 80, true)
	if !ok || chosen != 0 {
		t.Fatalf("chose %d, ok %v", chosen, ok)
	}
	if rest, _ := io.ReadAll(k.r); string(rest) != "y\r" {
		t.Errorf("left %q unread, want %q", rest, "y\r")
	}
	if !strings.HasSuffix(w.String(), "  \033[38;5;34m✔\033[0m One\n") {
		t.Errorf("the answer's line is missing:\n%q", w.String())
	}
	if !strings.HasPrefix(w.String(), "\n\033[?25l\033[1mWhich?\033[0m\n") {
		t.Errorf("the question is missing:\n%q", w.String())
	}
}

// After an answering letter, an Enter that soon reads is dropped, and any
// other key it reads is handed back; a key past soon's deadline is left
// unread.
func TestRunDropsAnEnterSoonAfterAnAnsweringLetter(t *testing.T) {
	for _, tc := range []struct {
		after    time.Duration
		key      byte
		wantNext string
		wantLeft bool
	}{
		{20 * time.Millisecond, '\r', "", false},
		{20 * time.Millisecond, '\n', "", false},
		{20 * time.Millisecond, 'y', "y", false},
		{400 * time.Millisecond, '\r', "", true},
	} {
		// The key is typed tc.after the menu starts waiting for it.
		later, waiting := make(chan byte, 1), make(chan struct{})
		go func() {
			<-waiting
			time.Sleep(tc.after)
			later <- tc.key
		}()
		soon := func() (byte, bool) {
			close(waiting)
			select {
			case b := <-later:
				return b, true
			case <-time.After(300 * time.Millisecond):
				return 0, false
			}
		}
		var w bytes.Buffer
		chosen, ok, next := run(&w, strings.NewReader("m"), soon, func(unix.Signal) {}, menu(0), 80, false)
		if !ok || chosen != 1 || string(next) != tc.wantNext {
			t.Errorf("%q after %v: chose %d, ok %v, handed on %q, want %q", tc.key, tc.after, chosen, ok, next, tc.wantNext)
		}
		select {
		case <-later:
			if !tc.wantLeft {
				t.Errorf("%q after %v: read only after the menu", tc.key, tc.after)
			}
		case <-time.After(500 * time.Millisecond):
			if tc.wantLeft {
				t.Errorf("%q after %v: read by the menu, past the deadline", tc.key, tc.after)
			}
		}
	}
	// A Ctrl-C after the letter interrupts, and a Ctrl-Z suspends, keeping
	// the answer.
	for _, tc := range []struct {
		typed string
		sig   unix.Signal
		ok    bool
	}{{"m\x03", unix.SIGINT, false}, {"m\x1a", unix.SIGTSTP, true}} {
		k := newKeys(tc.typed)
		var w bytes.Buffer
		var raised []unix.Signal
		_, ok, next := run(&w, k.r, k.soon, func(sig unix.Signal) { raised = append(raised, sig) }, menu(0), 80, false)
		if ok != tc.ok || next != nil || len(raised) != 1 || raised[0] != tc.sig {
			t.Errorf("%q: ok %v, handed on %q, raised %v", tc.typed, ok, next, raised)
		}
	}
	// Enter, which answers by the highlight, waits for nothing more.
	k := newKeys("\r\r")
	var w bytes.Buffer
	if _, _, next := run(&w, k.r, k.soon, func(unix.Signal) {}, menu(0), 80, false); next != nil {
		t.Errorf("Enter handed on %q", next)
	}
	if rest, _ := io.ReadAll(k.r); string(rest) != "\r" {
		t.Errorf("Enter left %q unread, want %q", rest, "\r")
	}
}

// Ctrl-Z suspends, then the menu is drawn again and goes on.
func TestRunSuspendsOnCtrlZAndGoesOn(t *testing.T) {
	k := newKeys("\x1a\033[B\r")
	var w bytes.Buffer
	suspended := 0
	chosen, ok, _ := run(&w, k.r, k.soon, func(sig unix.Signal) { suspended += map[unix.Signal]int{unix.SIGTSTP: 1}[sig] }, menu(NoDefault), 80, false)
	if !ok || chosen != 0 || suspended != 1 {
		t.Fatalf("chose %d, ok %v, suspended %d times", chosen, ok, suspended)
	}
	if n := strings.Count(w.String(), "Use it"); n != 4 {
		t.Errorf("drew the menu's first choice %d times, want 4 (opened, resumed, moved, answered):\n%q", n, w.String())
	}
}

// Ctrl-C raises an interrupt, having taken the menu off the screen.
func TestRunRaisesAnInterruptOnCtrlC(t *testing.T) {
	k := newKeys("\x03")
	var w bytes.Buffer
	var raised []unix.Signal
	if _, ok, _ := run(&w, k.r, k.soon, func(sig unix.Signal) { raised = append(raised, sig) }, menu(0), 80, false); ok {
		t.Error("Ctrl-C answered the menu")
	}
	if len(raised) != 1 || raised[0] != unix.SIGINT {
		t.Errorf("raised %v, want SIGINT", raised)
	}
	if !strings.HasSuffix(w.String(), "\033[J") {
		t.Errorf("the menu stayed on the screen:\n%q", w.String())
	}
}

func TestRunWithNoAnswerChoosesNothing(t *testing.T) {
	k := newKeys("\033[B")
	var w bytes.Buffer
	if _, ok, _ := run(&w, k.r, k.soon, func(unix.Signal) {}, menu(NoDefault), 80, true); ok {
		t.Error("end-of-file answered the menu")
	}
	if strings.Contains(w.String(), "✔") {
		t.Errorf("no answer drew one:\n%q", w.String())
	}
}

func TestLinesShowTheHighlightTheKeysAndTheHint(t *testing.T) {
	m := menu(NoDefault)
	m.Choices[0].Color = "\033[94m"
	st := newMenuState(m)
	got := st.lines(80, true)
	want := []string{
		"    \033[94mUse it\033[0m  \033[2mr\033[0m",
		"    Keep it  \033[2mm\033[0m",
		"    Neither",
		"  \033[2m" + hint + "\033[0m",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	st.cur = 0
	got = st.lines(80, false)
	if got[0] != "  \033[1m❯ \033[0m\033[1mUse it\033[0m  \033[2mr\033[0m" || !strings.Contains(got[3], hint) {
		t.Errorf("highlighted, without color: %q", got)
	}
}

// A label wider than the terminal continues on the lines below it, between
// words where it can, its letter after its last line, and a redraw moves up
// over every line drawn.
// A menu whose choices have no letters says nothing of letters.
func TestTheHintLeavesOutLettersWhenNoChoiceHasOne(t *testing.T) {
	st := newMenuState(Menu{Default: NoDefault, Choices: []Choice{{Label: "One"}, {Label: "Two"}}})
	for _, want := range []string{"↑↓ move · enter to choose · esc quit", "choose one first: ↑↓"} {
		lines := st.lines(80, false)
		if got := lines[len(lines)-1]; got != "  \033[2m"+want+"\033[0m" {
			t.Errorf("hint %q, want %q", got, want)
		}
		st.press(key{kind: keyEnter})
	}
	st.press(key{kind: keyDown})
	if lines := st.lines(80, false); !strings.Contains(lines[len(lines)-1], hintNoLetters) {
		t.Errorf("hint %q", lines[len(lines)-1])
	}
}

// A mark is drawn apart from the rest of its label, on each line it is
// wrapped onto, its color only in color.
func TestLabelLinesDrawMarks(t *testing.T) {
	c := Choice{Label: "Update this machine from state", Color: "\033[94m", Marks: []Mark{{Text: "this machine", Bold: true}, {Text: "state", Color: "\033[33m"}}}
	got := c.labelLines(12, false, true)
	want := []string{
		"\033[94mUpdate \033[0m\033[1m\033[94mthis\033[0m",
		"\033[1m\033[94mmachine\033[0m\033[94m from\033[0m",
		"\033[33mstate\033[0m",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("in color: got\n%q\nwant\n%q", got, want)
	}
	got = c.labelLines(80, false, false)
	if want := "Update \033[1mthis machine\033[0m from state"; len(got) != 1 || got[0] != want {
		t.Errorf("without color: got %q, want %q", got, want)
	}
}

func TestLinesWrapToTheTerminalsWidth(t *testing.T) {
	m := Menu{Default: 0, Choices: []Choice{
		{Label: "Remove the secret from its file, then run macelium setup again.", Key: 'x'},
		{Label: strings.Repeat("y", 70)},
	}}
	got := newMenuState(m).lines(40, false)
	want := []string{
		"  \033[1m❯ \033[0m\033[1mRemove the secret from its file,\033[0m",
		"    \033[1mthen run macelium setup again.\033[0m  \033[2mx\033[0m",
		"    " + strings.Repeat("y", 35),
		"    " + strings.Repeat("y", 35),
	}
	if strings.Join(got[:4], "\n") != strings.Join(want, "\n") || len(got) != 5 {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	k := newKeys("\033[B\r")
	var w bytes.Buffer
	if _, ok, _ := run(&w, k.r, k.soon, func(unix.Signal) {}, m, 40, false); !ok {
		t.Fatal("no answer")
	}
	if n := strings.Count(w.String(), "\033[4A"); n != 2 {
		t.Errorf("moved up over the 5 lines %d times, want 2:\n%q", n, w.String())
	}
}

// A label's runs of spaces are drawn as one, its marks still on their
// words.
func TestLabelLinesKeepMarksOnTheirWordsPastExtraSpaces(t *testing.T) {
	c := Choice{Label: "Reinstall  the hook for this machine", Marks: []Mark{{Text: "this machine", Bold: true}}}
	if got, want := c.labelLines(80, false, false), "Reinstall the hook for \033[1mthis machine\033[0m"; len(got) != 1 || got[0] != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
