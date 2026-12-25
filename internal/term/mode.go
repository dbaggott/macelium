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

// Asking reports whether a program has changed the terminal, since m was
// read, to take an answer from the user.
func (m Mode) Asking() bool {
	now := ReadMode()
	return m.termios != nil && now.termios != nil && asks(*m.termios, *now.termios)
}

// asks reports whether a terminal that went from before to now is taking a
// typed line for a program that asked: its echo went off, for a secret, or its
// status key did, which macOS's readpassphrase turns off for an answer it
// echoes too, such as ssh's about a host key. A terminal that takes no lines
// is in raw mode, as sudo keeps it while a command runs on a terminal of its
// own.
func asks(before, now unix.Termios) bool {
	if now.Lflag&unix.ICANON == 0 {
		return false
	}
	return before.Lflag&unix.ECHO != 0 && now.Lflag&unix.ECHO == 0 ||
		statusKey(before) && !statusKey(now)
}
