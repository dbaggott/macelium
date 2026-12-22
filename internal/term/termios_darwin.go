package term

import "golang.org/x/sys/unix"

// The ioctls that read a terminal's mode and change it at once.
const (
	getTermios = unix.TIOCGETA
	setTermios = unix.TIOCSETA
)
