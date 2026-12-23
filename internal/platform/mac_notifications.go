package platform

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// permission is whether macOS lets Macelium.app post notifications.
type permission string

const (
	allowed      permission = "allowed"
	denied       permission = "denied"
	undetermined permission = "undetermined"
)

// notifierApp returns the path of the Macelium.app that Homebrew installs
// beside the bin directory macelium is in, or "" when there is none.
func notifierApp() string {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return ""
	}
	app := filepath.Join(filepath.Dir(exe), "..", "Macelium.app")
	if !paths.IsDir(app) {
		return ""
	}
	return app
}

// runNotifier runs one of the app's commands (notifier/main.swift) and
// returns what it printed.
func runNotifier(app string, args ...string) (string, error) {
	out, errs, status := run.Split(filepath.Join(app, "Contents/MacOS/Macelium"), args...)
	if status != 0 {
		return "", errors.New(run.Failure("Macelium.app "+args[0], errs, status))
	}
	return out, nil
}

func notifierPermission(app string) (permission, error) {
	out, err := runNotifier(app, "status")
	if err != nil {
		return "", err
	}
	switch p := permission(out); p {
	case allowed, denied, undetermined:
		return p, nil
	}
	return "", errors.New("`Macelium.app status` printed: " + out)
}

// notifications announces drift as macOS notifications.
type notifications struct{}

func (n notifications) Announce(f Finding) (notified, failure string) {
	switch {
	case f.Unsettled:
		return "no", ""
	case f.Title == "":
		return "no", n.clear()
	}
	return n.post(f.Title, f.Message)
}

// Update clears the notifications once nothing is left to say. Until then the
// next check replaces them.
func (n notifications) Update(inLine bool, _ func() (Finding, bool)) (warning string) {
	if !inLine {
		return ""
	}
	if failure := n.clear(); failure != "" {
		return "Couldn't clear notifications: " + failure
	}
	return ""
}

// post posts a macOS notification through Macelium.app, or through
// osascript when the app is missing, fails, or has yet to be allowed or
// denied.
func (notifications) post(title, message string) (notified, failure string) {
	if app := notifierApp(); app != "" {
		p, err := notifierPermission(app)
		if p == denied {
			return "off", ""
		}
		if p == allowed {
			if _, err = runNotifier(app, "post", title, message); err == nil {
				return "yes", ""
			}
		}
		if err != nil {
			failure = run.OneLine(err.Error())
		}
	}
	out, status := run.Capture(nil, "osascript",
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
		"-e", "end run",
		title, message)
	if status == 0 {
		return "yes", failure
	}
	if failure != "" {
		failure += "; "
	}
	return "failed", failure + run.OneLine(run.Failure("osascript", out, status))
}

// clear removes the notifications Macelium.app posted. Those osascript posted
// are Script Editor's to remove.
func (notifications) clear() (failure string) {
	app := notifierApp()
	if app == "" {
		return ""
	}
	if _, err := runNotifier(app, "clear"); err != nil {
		return run.OneLine(err.Error())
	}
	return ""
}

func (notifications) OffNote() string {
	if app := notifierApp(); app != "" {
		if p, _ := notifierPermission(app); p == denied {
			return offNote
		}
	}
	return ""
}

// offNote is for notifications denied, which dismissing macOS's prompt can do
// unnoticed.
const offNote = "Notifications from Macelium are off. Turn them on in System Settings > Notifications."

func (notifications) Ask() (note, warning string) {
	app := notifierApp()
	if app == "" {
		return "", ""
	}
	// Why a permission is unknown is in the drift check's log.
	switch p, _ := notifierPermission(app); p {
	case denied:
		return offNote, ""
	case undetermined:
		if out, status := run.Capture(nil, "open", app, "--args", "request"); status != 0 {
			return "", "Couldn't ask macOS to allow notifications: " + run.OneLine(run.Failure("open", out, status))
		}
		return "macOS is asking whether to allow notifications from Macelium. Click Allow to hear about drift.", ""
	}
	return "", ""
}
