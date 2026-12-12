// Package runlock is the one lock on a Mac that a macelium run which fetches
// or writes holds from its start to its end, and what the run holding it says
// of itself.
package runlock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// HolderVar is the variable through which the run holding the lock passes its
// process ID to the processes it starts.
const HolderVar = "MACELIUM_LOCK_HOLDER"

// Holder is the run holding the lock, as it describes itself.
type Holder struct {
	Command string
	PID     int
	Started time.Time
}

// File returns the lock's file under the home folder home.
func File(home string) string { return filepath.Join(home, ".local/state/macelium/lock") }

// held is the lock's file while this process holds it. The lock is an flock
// on it, which the OS releases when the descriptor closes: at the process's
// end, or at an exec, since os.OpenFile opens it close-on-exec. Kept here so
// that the file's finalizer never closes it.
var held *os.File

// Take takes the lock for the run of command, which then holds it until the
// process ends or execs, and passes its process ID to the processes it starts
// in HolderVar. When another run holds it, Take calls wait with what that run
// says of itself, known false when it says nothing readable, and blocks until
// the lock is free if wait returns true. Otherwise it returns ErrHeld.
func Take(home, command string, wait func(h Holder, known bool) bool) error {
	path := File(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	err = flock(f, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		h, known := Read(home)
		if !wait(h, known) {
			f.Close()
			return ErrHeld
		}
		err = flock(f, syscall.LOCK_EX)
	}
	if err != nil {
		f.Close()
		return err
	}
	held = f
	me := Holder{Command: command, PID: os.Getpid(), Started: time.Now()}
	// What it says of itself is for display only, so a failure to write it
	// leaves the lock held.
	if f.Truncate(0) == nil {
		_, _ = f.WriteAt([]byte(fmt.Sprintf("%s\n%d\n%s\n", me.Command, me.PID, me.Started.Format(time.RFC3339))), 0)
	}
	return os.Setenv(HolderVar, strconv.Itoa(me.PID))
}

// ErrHeld is Take's error when another run holds the lock and it did not
// wait.
var ErrHeld = errors.New("another macelium run holds the lock")

// flock is syscall.Flock, tried again when a signal interrupts it.
func flock(f *os.File, how int) error {
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// Read returns what the run holding the lock says of itself, known false
// when the file says nothing readable or names a process that has ended, as
// a run that has just taken the lock and not yet written to it leaves the
// last holder's words there.
func Read(home string) (h Holder, known bool) {
	data, err := os.ReadFile(File(home))
	if err != nil {
		return Holder{}, false
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 3 || lines[0] == "" {
		return Holder{}, false
	}
	pid, err := strconv.Atoi(lines[1])
	if err != nil || !Alive(pid) {
		return Holder{}, false
	}
	started, err := time.Parse(time.RFC3339, lines[2])
	if err != nil {
		return Holder{}, false
	}
	return Holder{Command: lines[0], PID: pid, Started: started}, true
}

// Alive reports whether the process pid is running.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
