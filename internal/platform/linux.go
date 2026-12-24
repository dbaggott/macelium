package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/driftcheck"
	"github.com/dbaggott/macelium/internal/component/repo"
	"github.com/dbaggott/macelium/internal/release"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/shellenv"
)

// Where macelium, a link to the current one of its versions, those versions, and
// its logs are, from the home folder. install.sh has the first two too.
const (
	linuxCommand  = ".local/bin/macelium"
	linuxVersions = ".local/lib/macelium"
	linuxLogs     = ".local/state/macelium/logs"
)

var linuxGuardPath = "~/" + filepath.Dir(linuxCommand)

// linux manages dotfiles, the state repo and its guard hooks, and the drift
// check, and leaves the state repo's other parts alone.
var linux = &Platform{
	OS:            dotfiles.Linux,
	Machine:       "machine",
	SignInPerRepo: true,
	SSHIsPlainGit: true,
	Components: []func() component.Component{
		dotfiles.New,
		repo.New,
		guardHooks(linuxGuardPath),
		func() component.Component {
			return driftcheck.New(driftcheck.Places{Command: linuxCommand, Logs: linuxLogs},
				func() (string, error) { return shellenv.LoginShell(linuxAccountShell) })
		},
	},

	Unmet:      func() string { return "" },
	Chezmoi:    bundledChezmoi,
	GetChezmoi: "see https://www.chezmoi.io/install/",
	SelfUpgrader: func(home, version string) component.SelfUpgrader {
		return release.NewUpgrader(release.Places{
			Versions: filepath.Join(home, linuxVersions),
			Link:     filepath.Join(home, linuxCommand),
		}, version)
	},
	Upgrade: "curl -fsSL " + release.URL + "/latest/download/install.sh | bash",
	HelpNote: `On Linux, macelium manages dotfiles only. What this help says of Homebrew, mise,
packages, macOS settings and apps' hooks is for Macs, and in place of a
notification, new shells print a line when this machine has drifted.
`,
	ConnectNote: func() ([]string, string) { return nil, "" },
	// Its component installs it, on the go-ahead.
	StartDriftCheck: func(component.Executor, *component.Env) (bool, error) { return false, nil },
	Drift:           shellMessage{},
	ManualSteps: func(*component.Env) []string {
		// The shell that ran setup started before chezmoi wrote its config.
		return []string{"Run `exec $SHELL -l`, so this shell reads its new config."}
	},

	Logs:         linuxLogs,
	GuardPath:    linuxGuardPath,
	AccountShell: linuxAccountShell,
	ComputerName: func() string {
		name, _ := os.Hostname()
		return name
	},
	OpenBrowser:         openWithXDG,
	OwnFiles:            driftcheck.OwnFiles(),
	CreatesStartupFiles: true,
}

// bundledChezmoi returns the chezmoi released with the macelium running.
func bundledChezmoi() string {
	exe, err := os.Executable()
	if err != nil {
		return chezmoi.Name
	}
	return chezmoiBeside(exe)
}

// chezmoiBeside returns the chezmoi that is beside the binary at exe, its links
// followed, as in a release, or, with none, the one on PATH.
func chezmoiBeside(exe string) string {
	exe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return chezmoi.Name
	}
	if beside := filepath.Join(filepath.Dir(exe), chezmoi.Name); run.Lookable(beside) {
		return beside
	}
	return chezmoi.Name
}

// shellMessage announces drift as a line that new shells print, which can't be
// turned off.
type shellMessage struct{}

func (shellMessage) Announce(f Finding) (notified, failure string) {
	if failure = writeMessage(f); failure != "" {
		return "failed", failure
	}
	if f.Line == "" {
		return "no", ""
	}
	return "shell", ""
}

func (shellMessage) Update(_ bool, found func() (Finding, bool)) (warning string) {
	f, known := found()
	if !known {
		return ""
	}
	if failure := writeMessage(f); failure != "" {
		return "Couldn't update what new shells say of drift: " + failure
	}
	return ""
}

func writeMessage(f Finding) (failure string) {
	m := driftcheck.Message{Line: f.Line, Overdue: f.Overdue}
	if f.Unsettled {
		last, _ := driftcheck.ReadMessage(f.StateDir)
		m.Line = last.Line
	}
	if err := m.Write(f.StateDir); err != nil {
		return run.OneLine(err.Error())
	}
	return ""
}

func (shellMessage) OffNote() string             { return "" }
func (shellMessage) Ask() (note, warning string) { return "", "" }

func linuxAccountShell(username string) (string, error) { return passwdShell("/etc/passwd", username) }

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
