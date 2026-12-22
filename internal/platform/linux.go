package platform

import (
	"fmt"
	"os"
	"strings"
	"syscall"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/repo"
	"github.com/dbaggott/macelium/internal/run"
)

const linuxGuardPath = "~/.local/bin"

// linux manages dotfiles, the state repo and its guard hooks, and leaves the
// state repo's other parts alone.
var linux = &Platform{
	OS:            dotfiles.Linux,
	Machine:       "machine",
	SignInPerRepo: true,
	Components: []func() component.Component{
		dotfiles.New,
		repo.New,
		guardHooks(linuxGuardPath),
	},

	Unmet:           func() string { return "" },
	Chezmoi:         "chezmoi",
	GetChezmoi:      "see https://www.chezmoi.io/install/",
	ConnectNote:     func() ([]string, string) { return nil, "" },
	StartDriftCheck: func(component.Executor, *component.Env) (bool, error) { return false, nil },
	Drift:           silent{},
	ManualSteps: func(*component.Env) []string {
		// The shell that ran setup started before chezmoi wrote its config.
		return []string{"Run `exec $SHELL -l`, so this shell reads its new config."}
	},

	Logs:         ".local/state/macelium/logs",
	GuardPath:    linuxGuardPath,
	AccountShell: func(username string) (string, error) { return passwdShell("/etc/passwd", username) },
	ComputerName: func() string {
		name, _ := os.Hostname()
		return name
	},
	OpenBrowser: openWithXDG,
}

// silent announces nothing.
type silent struct{}

func (silent) Announce(string, string) (notified, failure string) { return "off", "" }
func (silent) Clear() (failure string)                            { return "" }
func (silent) OffNote() string                                    { return "" }
func (silent) Ask() (note, warning string)                        { return "", "" }

// passwdShell returns the user's shell as the passwd database has it: getent's
// answer, which covers users from a directory such as LDAP, or else the line of
// file, /etc/passwd, since not every system has getent.
func passwdShell(file, username string) (string, error) {
	out, status := run.Output("getent", "passwd", username)
	if status == 0 {
		if shell := shellIn(out, username); shell != "" {
			return shell, nil
		}
	}
	data, _ := os.ReadFile(file)
	if shell := shellIn(string(data), username); shell != "" {
		return shell, nil
	}
	return "", fmt.Errorf("the passwd database has no shell for %s", username)
}

// shellIn returns the last field of the user's line in passwd lines, or "".
func shellIn(passwd, username string) string {
	for _, line := range strings.Split(passwd, "\n") {
		if fields := strings.Split(line, ":"); len(fields) == 7 && fields[0] == username {
			return fields[6]
		}
	}
	return ""
}

// openWithXDG doesn't wait for xdg-open, which can run the browser itself and
// end only when the browser does, and gives it a process group of its own, so that
// a Ctrl-C in setup leaves the browser open.
func openWithXDG(url string) bool {
	const opener = "xdg-open"
	if !run.Lookable(opener) {
		return false
	}
	cmd := run.Command(opener, url)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return false
	}
	go func() { _ = cmd.Wait() }()
	return true
}
