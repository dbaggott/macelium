package app

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/dbaggott/macelium/internal/runlock"
)

// lockBusy is the exit status of a command that found another macelium
// running with no terminal to wait on: EX_TEMPFAIL, which a script can wait
// and retry on.
const lockBusy = 75

// LockRun takes the lock every command that fetches or writes holds from its
// start to its end, before anything else it does. With another run holding
// it, a command someone can stop waits for it, saying for what; one started
// by that run stops at once, since waiting would wait on its own parent; and
// any other exits lockBusy, naming it, which leaves the scheduled
// check due. It reports whether the command stops, with its exit status.
func (s *Session) LockRun() (int, bool) {
	status := 0
	err := runlock.Take(s.home, s.Sub, func(h runlock.Holder, known bool) bool {
		holder := "another macelium"
		if known {
			holder = fmt.Sprintf("macelium %s (process %d, started %s)", h.Command, h.PID, clock(h.Started, time.Now()))
		}
		switch {
		case startedByHolder(h, known):
			s.printError(holder + " started this command, and is already running macelium")
			status = 1
			return false
		case interactive():
			fmt.Fprintf(s.Err, "Waiting for %s to finish. Press Ctrl-C to stop waiting.\n", holder)
			return true
		}
		s.printError(holder + " is running: run this again once it has finished")
		status = lockBusy
		return false
	})
	switch {
	case errors.Is(err, runlock.ErrHeld):
		return status, true
	case err != nil:
		s.printError("could not take macelium's lock, " + s.tilde(runlock.File(s.home)) + ": " + err.Error())
		return 1, true
	}
	return 0, false
}

// startedByHolder reports whether this process was started by the run
// holding the lock, h, which runlock.HolderVar names when it is. A holder
// writes what it says of itself before it starts anything, so a process it
// started always finds h known.
func startedByHolder(h runlock.Holder, known bool) bool {
	pid, err := strconv.Atoi(os.Getenv(runlock.HolderVar))
	return err == nil && known && pid == h.PID
}

// clock returns when t was, as of now: its time of day, with its date when
// that is not today's.
func clock(t, now time.Time) string {
	t = t.In(now.Location())
	if y, m, d := t.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}
