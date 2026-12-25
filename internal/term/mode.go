package term

import (
	"os"

	"golang.org/x/sys/unix"
)

// Mode is how the terminal took input when it was read, or the zero Mode when
// there was no terminal to read.
type Mode struct {
	termios *unix.Termios
}

// ReadMode reads /dev/tty's mode.
func ReadMode() Mode {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return Mode{}
	}
	defer tty.Close()
	t, err := unix.IoctlGetTermios(int(tty.Fd()), getTermios)
	if err != nil {
		return Mode{}
	}
	return Mode{t}
}

// Asking returns what a program has changed the terminal to take from the
// user since m was read: "a secret", "an answer", or "" for nothing.
func (m Mode) Asking() string {
	now := ReadMode()
	if m.termios == nil || now.termios == nil {
		return ""
	}
	return asks(*m.termios, *now.termios)
}

// asks is Asking for a terminal that went from before to now. A program turns
// the echo off for a secret, and macOS's readpassphrase turns the status key
// off even for an answer it echoes, such as ssh's about a host key. A terminal
// that takes no lines is in raw mode, as sudo keeps it while a command runs on
// a terminal of its own.
func asks(before, now unix.Termios) string {
	switch {
	case now.Lflag&unix.ICANON == 0:
		return ""
	case before.Lflag&unix.ECHO != 0 && now.Lflag&unix.ECHO == 0:
		return "a secret"
	case statusKey(before) && !statusKey(now):
		return "an answer"
	}
	return ""
}
