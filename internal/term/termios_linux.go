package term

import "golang.org/x/sys/unix"

// The ioctls that read a terminal's mode and change it at once.
const (
	getTermios = unix.TCGETS
	setTermios = unix.TCSETS
)

// statusKey reports whether a key asks the terminal for a status line, which
// Linux has none of.
func statusKey(unix.Termios) bool { return false }
