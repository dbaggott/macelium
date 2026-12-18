package term

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/dbaggott/macelium/internal/ui"
)

// Choice is one of the answers a menu offers: its label, the letter that
// takes it, or 0 for none, the SGR sequence its label is drawn in, or ""
// for the terminal's own, and the parts of its label drawn apart from the
// rest.
type Choice struct {
	Label string
	Key   byte
	Color string
	Marks []Mark
}

// Mark is a part of a choice's label, its first occurrence there, drawn in
// bold when Bold is true, and in Color, when not "", in place of the
// choice's.
type Mark struct {
	Text  string
	Bold  bool
	Color string
}

// NoDefault is a menu's Default when it has none.
const NoDefault = -1

// Menu is a question with a fixed set of answers. Question, when not "",
// is written once above the choices, after a blank line. Default is
// the index of the choice highlighted when it opens, or NoDefault. Esc
// answers Back on a menu with GoesBack, and quits any other.
type Menu struct {
	Question string
	Choices  []Choice
	Default  int
	GoesBack bool
}

// Back is the answer of Esc on a menu that goes back.
const Back = -2

// A menu's hints, and their forms for a menu whose choices have no
// letters.
const (
	hint                = "↑↓ move · enter or letter to choose · esc quit"
	hintNoLetters       = "↑↓ move · enter to choose · esc quit"
	hintBack            = "↑↓ move · enter or letter to choose · esc back"
	hintBackNoLetters   = "↑↓ move · enter to choose · esc back"
	hintChooseOne       = "choose one first: ↑↓ or a letter"
	hintChooseOneArrows = "choose one first: ↑↓"
)

// Select asks a menu's question on /dev/tty, reading its keys there in raw
// mode, and returns the index of the choice made. Up and Down move the
// highlight, wrapping around, Enter takes the highlighted choice, and a
// choice's letter takes it at once. Once answered, the choices give way to one
// line naming the one made. It returns false when Esc or Ctrl-D is
// pressed, at end-of-file, and when /dev/tty cannot be opened. Ctrl-C ends
// macelium as an interrupt does, and Ctrl-Z suspends it.
//
// It reads a byte at a time and stops at the key that answers it, so keys
// typed ahead for a later question stay unread for it. After a letter
// answers it, it waits as long as soon does, a third of a second at most,
// for one more key: an Enter, typed out of habit, is dropped, so that it
// cannot answer the next question, a Ctrl-C or Ctrl-Z does what it does
// in the menu, and any other key is put back at the head of the terminal's
// input, where whatever reads next gets it as typed.
func Select(m Menu) (int, bool) {
	var chosen int
	var answered bool
	if !inRaw(func(t rawTerm) []byte {
		var next []byte
		chosen, answered, next = run(t.w, t.in, t.soon, t.raise, m, t.cols, t.color)
		return next
	}) {
		return 0, false
	}
	return chosen, answered
}

// rawTerm is /dev/tty in raw mode, as a widget reads and draws on it: w to
// draw on, in to read keys from, soon giving the next byte only when one
// follows at once, raise doing what Ctrl-C and Ctrl-Z do, and the height,
// the width and whether to draw in color.
type rawTerm struct {
	w     io.Writer
	in    io.Reader
	soon  func() (byte, bool)
	raise func(unix.Signal)
	rows  int
	cols  int
	color bool
}

// inRaw runs widget on /dev/tty in raw mode, restoring the terminal's mode
// after, and puts back in its input the keys widget returns. It returns
// false, without running widget, when /dev/tty cannot be opened or put in
// raw mode.
func inRaw(widget func(t rawTerm) (next []byte)) bool {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer tty.Close()
	// Fd puts the descriptor in blocking mode, so that the reads below are
	// the terminal's own, VMIN and VTIME included.
	fd := int(tty.Fd())
	saved, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return false
	}
	raw := *saved
	raw.Iflag &^= unix.ICRNL | unix.IXON
	raw.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
	// TIOCSETA changes the mode at once, keeping the input not yet read.
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, &raw); err != nil {
		return false
	}
	restore := func() {
		_ = unix.IoctlSetTermios(fd, unix.TIOCSETA, saved)
		fmt.Fprint(tty, "\033[?25h")
	}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-interrupted:
			restore()
			os.Exit(128 + int(sig.(syscall.Signal)))
		case <-done:
		}
	}()
	defer func() {
		signal.Stop(interrupted)
		close(done)
		restore()
	}()

	rows, cols := Size()
	in := ttyReader(fd)
	// The rest of an arrow key's sequence follows its Esc at once, so a
	// third of a second without it, enough for a slow link, is a lone Esc.
	soon := func() (byte, bool) {
		quick := raw
		quick.Cc[unix.VMIN], quick.Cc[unix.VTIME] = 0, 3
		if unix.IoctlSetTermios(fd, unix.TIOCSETA, &quick) != nil {
			return 0, false
		}
		defer func() { _ = unix.IoctlSetTermios(fd, unix.TIOCSETA, &raw) }()
		b := make([]byte, 1)
		n, _ := in.Read(b)
		return b[0], n == 1
	}
	// Ctrl-C and Ctrl-Z do what they do at a line prompt, with the
	// terminal as it was: Ctrl-C ends macelium as an interrupt does, and
	// Ctrl-Z suspends it, the widget drawn again when it resumes.
	raise := func(sig unix.Signal) {
		restore()
		if sig == unix.SIGINT {
			fmt.Fprintln(tty)
			os.Exit(128 + int(sig))
		}
		_ = unix.Kill(0, sig)
		_ = unix.IoctlSetTermios(fd, unix.TIOCSETA, &raw)
	}
	t := rawTerm{w: tty, in: in, soon: soon, raise: raise, rows: rows, cols: cols, color: ui.Colors()}
	if next := widget(t); next != nil {
		putBack(fd, raw, next)
	}
	return true
}

// putBack puts keys read in raw mode back in a terminal's input, ahead of
// any typed since, which it reads and puts back after them: TIOCSTI adds
// to the end. In raw mode the terminal neither echoes them nor acts on
// them yet; once its mode is restored it does both, as for keys typed. A
// key TIOCSTI refuses is lost.
func putBack(fd int, raw unix.Termios, keys []byte) {
	now := raw
	now.Cc[unix.VMIN], now.Cc[unix.VTIME] = 0, 0
	if unix.IoctlSetTermios(fd, unix.TIOCSETA, &now) == nil {
		rest := make([]byte, 256)
		for {
			n, _ := unix.Read(fd, rest)
			if n <= 0 {
				break
			}
			keys = append(keys, rest[:n]...)
		}
		_ = unix.IoctlSetTermios(fd, unix.TIOCSETA, &raw)
	}
	for _, b := range keys {
		// TIOCSTI reads a char from the pointer, the int's first byte on
		// a little-endian Mac.
		_ = unix.IoctlSetPointerInt(fd, unix.TIOCSTI, int(b))
	}
}

// ttyReader reads a terminal's descriptor with read(2) itself, so that a
// read with VMIN 0 returns when VTIME runs out.
type ttyReader int

func (r ttyReader) Read(b []byte) (int, error) {
	n, err := unix.Read(int(r), b)
	if n <= 0 && err == nil {
		return 0, io.EOF
	}
	return max(n, 0), err
}

// run draws a menu on w, cols wide, and answers it from the keys read
// from in, soon giving the next byte only when one follows at once, and
// raise the signal of Ctrl-C, which does not return but in a test, or of
// Ctrl-Z, which returns once the process resumes. It returns the byte that
// soon read after an answering letter, to be put back, unless it was an
// Enter, which it drops, or a Ctrl-C or Ctrl-Z, which it acts on.
func run(w io.Writer, in io.Reader, soon func() (byte, bool), raise func(unix.Signal), m Menu, cols int, color bool) (int, bool, []byte) {
	st := newMenuState(m)
	open(w, m.Question)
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
		if k.kind == keyInterrupt {
			top()
			raise(unix.SIGINT)
			return 0, false, nil
		}
		if k.kind == keySuspend {
			raise(unix.SIGTSTP)
			// What the shell printed meanwhile is below the menu, so it is
			// drawn again under it.
			fmt.Fprint(w, "\n\033[?25l"+drawn(lines))
			continue
		}
		chosen, finished := st.press(k)
		if finished {
			top()
			if chosen == Back {
				return Back, true, nil
			}
			if chosen < 0 {
				return 0, false, nil
			}
			label := m.Choices[chosen].labelLines(cols-5, false, color)
			fmt.Fprintln(w, "  "+ui.DoneMark(color)+" "+strings.Join(label, "\n    "))
			var next []byte
			if k.kind == keyLetter {
				b, ok := soon()
				switch {
				case !ok || b == '\r' || b == '\n':
				case b == 0x03:
					raise(unix.SIGINT)
					return 0, false, nil
				case b == 0x1a:
					raise(unix.SIGTSTP)
				default:
					next = []byte{b}
				}
			}
			return chosen, true, next
		}
		top()
		lines = st.lines(cols, color)
		fmt.Fprint(w, drawn(lines))
	}
}

// open starts a menu or a checklist on w: it writes a blank line, which
// sets it apart from what is above, hides the cursor, then writes its
// question, when it has one.
func open(w io.Writer, question string) {
	fmt.Fprint(w, "\n\033[?25l")
	if question != "" {
		fmt.Fprintln(w, ui.Question(question))
	}
}

// drawn joins a menu's lines for drawing, leaving the cursor at the end of
// the last, so that a redraw moves up over all of them.
func drawn(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("\r" + l + "\033[K")
	}
	return b.String()
}

// key is a key a menu reads: an arrow, Enter, a quit, a letter, or none it
// knows.
type key struct {
	kind   keyKind
	letter byte
}

type keyKind int

const (
	keyNone keyKind = iota
	keyUp
	keyDown
	keyEnter
	keySpace
	keyQuit
	// keyEscape is a lone Esc, which quits a menu that doesn't go back.
	keyEscape
	keyInterrupt
	keySuspend
	keyLetter
)

// readKey reads one key from in. An Esc on its own is keyEscape; one that soon
// says is followed at once by [ or O starts an arrow key's sequence, read
// through its final byte and no further.
func readKey(in io.Reader, soon func() (byte, bool)) key {
	b, ok := readByte(in)
	if !ok {
		return key{kind: keyQuit}
	}
	switch {
	case b == 0x03:
		return key{kind: keyInterrupt}
	case b == 0x04:
		return key{kind: keyQuit}
	case b == 0x1a:
		return key{kind: keySuspend}
	case b == '\r' || b == '\n':
		return key{kind: keyEnter}
	case b == ' ':
		return key{kind: keySpace}
	case b == 0x1b:
		next, ok := soon()
		if !ok {
			return key{kind: keyEscape}
		}
		if next != '[' && next != 'O' {
			return key{}
		}
		for {
			final, ok := readByte(in)
			if !ok {
				return key{kind: keyQuit}
			}
			if final < 0x40 || final > 0x7e {
				continue
			}
			switch final {
			case 'A':
				return key{kind: keyUp}
			case 'B':
				return key{kind: keyDown}
			}
			return key{}
		}
	case b >= 'A' && b <= 'Z':
		return key{kind: keyLetter, letter: b - 'A' + 'a'}
	case b > ' ' && b < 0x7f:
		return key{kind: keyLetter, letter: b}
	}
	return key{}
}

func readByte(in io.Reader) (byte, bool) {
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		if n == 1 {
			return b[0], true
		}
		if err != nil {
			return 0, false
		}
	}
}

// menuState is where a menu's highlight is, -1 for nowhere, and whether
// Enter was pressed with nothing highlighted.
type menuState struct {
	m       Menu
	cur     int
	enterOn bool
}

func newMenuState(m Menu) *menuState {
	cur := m.Default
	if cur < 0 || cur >= len(m.Choices) {
		cur = -1
	}
	return &menuState{m: m, cur: cur}
}

// press takes a key, and reports whether it ends the menu, with the
// index of the choice made, Back, or -1 for a quit.
func (st *menuState) press(k key) (chosen int, finished bool) {
	n := len(st.m.Choices)
	switch k.kind {
	case keyEscape:
		if st.m.GoesBack {
			return Back, true
		}
		return -1, true
	case keyQuit:
		return -1, true
	case keyEnter:
		if st.cur >= 0 {
			return st.cur, true
		}
		st.enterOn = true
	case keyDown:
		st.cur = (st.cur + 1) % n
	case keyUp:
		if st.cur < 0 {
			st.cur = n - 1
		} else {
			st.cur = (st.cur + n - 1) % n
		}
	case keyLetter:
		for i, c := range st.m.Choices {
			if c.Key != 0 && c.Key == k.letter {
				return i, true
			}
		}
	}
	return 0, false
}

// lines are the menu's choices, each wrapped to fit in cols, then its
// hint. A choice's letter follows its label's last line.
func (st *menuState) lines(cols int, color bool) []string {
	out := make([]string, 0, len(st.m.Choices)+1)
	for i, c := range st.m.Choices {
		suffix, room := "", cols-5
		if c.Key != 0 {
			suffix = "  " + ui.Paint(string(c.Key), ui.Dim, true)
			room -= 3
		}
		prefix := "    "
		if i == st.cur {
			prefix = "  " + ui.Bold + "❯ " + ui.Reset
		}
		parts := c.labelLines(room, i == st.cur, color)
		for j, part := range parts {
			line := prefix + part
			if j == len(parts)-1 {
				line += suffix
			}
			out = append(out, line)
			prefix = "    "
		}
	}
	letters := slices.ContainsFunc(st.m.Choices, func(c Choice) bool { return c.Key != 0 })
	h := hintNoLetters
	switch {
	case st.enterOn && st.cur < 0 && letters:
		h = hintChooseOne
	case st.enterOn && st.cur < 0:
		h = hintChooseOneArrows
	case letters && st.m.GoesBack:
		h = hintBack
	case letters:
		h = hint
	case st.m.GoesBack:
		h = hintBackNoLetters
	}
	return append(out, "  "+ui.Paint(Cut(h, cols-3), ui.Dim, true))
}

// style is how a rune of a label is drawn.
type style struct {
	bold  bool
	color string
}

func (s style) sgr() string {
	if s.bold {
		return ui.Bold + s.color
	}
	return s.color
}

// labelLines are a choice's label wrapped to n characters, all of it in
// bold when strong is true, its color and its marks' colors only when
// color is true, and its marks' bold always.
func (c Choice) labelLines(n int, strong, color bool) []string {
	// wrap keeps the label's words, a space apart, so with its spaces made
	// single each part starts at the label's next word.
	text := strings.Join(strings.Fields(c.Label), " ")
	label := []rune(text)
	base := style{bold: strong}
	if color {
		base.color = c.Color
	}
	styles := make([]style, len(label))
	for i := range styles {
		styles[i] = base
	}
	for _, m := range c.Marks {
		mark := strings.Join(strings.Fields(m.Text), " ")
		at := strings.Index(text, mark)
		if mark == "" || at < 0 {
			continue
		}
		start := utf8.RuneCountInString(text[:at])
		for i := start; i < start+utf8.RuneCountInString(mark); i++ {
			styles[i].bold = styles[i].bold || m.Bold
			if color && m.Color != "" {
				styles[i].color = m.Color
			}
		}
	}
	parts := wrap(text, n)
	out := make([]string, len(parts))
	at := 0
	for j, part := range parts {
		for at < len(label) && label[at] == ' ' {
			at++
		}
		var b strings.Builder
		runes := []rune(part)
		for k := 0; k < len(runes); {
			st := style{}
			if at+k < len(styles) {
				st = styles[at+k]
			}
			end := k + 1
			for end < len(runes) && at+end < len(styles) && styles[at+end] == st {
				end++
			}
			b.WriteString(ui.Paint(string(runes[k:end]), st.sgr(), true))
			k = end
		}
		out[j] = b.String()
		at += len(runes)
	}
	return out
}

// wrap breaks s into lines of at most n characters, between words where it
// can, and always into at least one.
func wrap(s string, n int) []string {
	n = max(n, 1)
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		for utf8.RuneCountInString(word) > n {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			r := []rune(word)
			lines = append(lines, string(r[:n]))
			word = string(r[n:])
		}
		switch {
		case line == "":
			line = word
		case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) <= n:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	return append(lines, line)
}
