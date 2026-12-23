package driftcheck

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

// unitDir is the folder of the user's systemd units, from the home directory.
const unitDir = ".config/systemd/user"

const (
	serviceUnit = "macelium.service"
	timerUnit   = "macelium.timer"
)

// units are the text of each unit, for Places.fill. The check's exit status is
// diff's, or 75 when another macelium holds the lock, and none of those is a
// failure of the service's.
var units = map[string]string{
	serviceUnit: `# Written by macelium, which rewrites it when it changes.
[Unit]
Description=Check whether this machine has drifted from its macelium state repo

[Service]
Type=oneshot
ExecStart=%h/@command@ scheduled-check
SuccessExitStatus=1 2 75
StandardOutput=append:%h/@logs@/drift.log
StandardError=inherit
`,
	timerUnit: `# Written by macelium, which rewrites it when it changes.
[Unit]
Description=Start macelium's drift check, which runs when its schedule has one due

[Timer]
OnCalendar=hourly
Persistent=true

[Install]
WantedBy=timers.target
`,
}

// systemctl runs systemctl for the user's own units.
func systemctl(args ...string) error {
	args = append([]string{"--user"}, args...)
	if out, status := run.Capture(nil, "systemctl", args...); status != 0 {
		return errors.New(run.Failure("systemctl "+strings.Join(args, " "), out, status))
	}
	return nil
}

// timerCondition returns the condition of the timer, and whether there is a
// systemd user session for it to run in.
func (c *Component) timerCondition(home string) (how condition, applies bool, err error) {
	if !run.Lookable("systemctl") {
		return missing, false, nil
	}
	state, status := run.Output("systemctl", "--user", "show", timerUnit, "-p", "ActiveState", "-p", "UnitFileState")
	if status != 0 {
		return missing, false, nil
	}
	if lines := strings.Split(state, "\n"); !slices.Contains(lines, "ActiveState=active") || !slices.Contains(lines, "UnitFileState=enabled") {
		return missing, true, nil
	}
	for unit, text := range units {
		one, err := textCondition(filepath.Join(home, unitDir, unit), c.places.fill(text))
		if err != nil {
			return missing, true, err
		}
		how = worse(how, one)
	}
	return how, true, nil
}

// installTimer writes the units and starts the timer, then has the user's units
// run while they are logged out, or notes how to when that is refused.
func (c *Component) installTimer(x component.Executor, env *component.Env) error {
	for unit, text := range units {
		if err := writeOwn(x.History(), filepath.Join(env.Home, unitDir, unit), c.places.fill(text)); err != nil {
			return err
		}
	}
	// systemd makes the log, but not its folder.
	if err := os.MkdirAll(filepath.Join(env.Home, c.places.Logs), 0o755); err != nil {
		return err
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	// Not enable --now, which leaves a timer already running as it was.
	if err := systemctl("enable", timerUnit); err != nil {
		return err
	}
	if err := systemctl("restart", timerUnit); err != nil {
		return err
	}
	u, err := user.Current()
	if err != nil {
		return err
	}
	if _, status := run.Capture(nil, "loginctl", "--no-ask-password", "enable-linger", u.Username); status != 0 {
		x.UI().Note("The drift check runs only while you're logged in. To run it always: `sudo loginctl enable-linger " + u.Username + "`.")
	}
	return nil
}
