package term

import "golang.org/x/sys/unix"

// The ioctls that read a terminal's mode and change it at once.
const (
	getTermios = unix.TIOCGETA
	setTermios = unix.TIOCSETA
)

// statusKey reports whether a key asks the terminal for a status line.
func statusKey(t unix.Termios) bool {
	const disabled = 0xff // _POSIX_VDISABLE
	return t.Cc[unix.VSTATUS] != disabled
}
