package app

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

// notify posts a macOS notification through Macelium.app, or through
// osascript when the app is missing, fails, or has yet to be allowed or
// denied. It returns the log line's notified= value, and what failed, on one
// line, or "".
func notify(title, message string) (notified, failure string) {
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
			failure = detailLine(err.Error())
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
	return "failed", failure + detailLine(run.Failure("osascript", out, status))
}

// clearNotifications removes the notifications Macelium.app posted, which a
// check that finds nothing has made stale. It returns what failed, on one
// line, or "". Those osascript posted are Script Editor's to remove.
func clearNotifications() (failure string) {
	app := notifierApp()
	if app == "" {
		return ""
	}
	if _, err := runNotifier(app, "clear"); err != nil {
		return detailLine(err.Error())
	}
	return ""
}

func (s *Session) clearNotifications() {
	if failure := clearNotifications(); failure != "" {
		s.ui().Warn("Couldn't clear notifications: " + failure)
	}
}

// noteNotificationsOff says so when notifications are denied, which
// dismissing macOS's prompt can do unnoticed. It returns the app and its
// permission, each "" when unknown: why is in the drift check's log.
func (s *Session) noteNotificationsOff() (app string, p permission) {
	if app = notifierApp(); app == "" {
		return "", ""
	}
	if p, _ = notifierPermission(app); p == denied {
		s.ui().Note("Notifications from Macelium are off. Turn them on in System Settings > Notifications.")
	}
	return app, p
}

// askToNotify has macOS ask whether to allow notifications, when it never
// has, without waiting for the answer, and says when they are off.
func (s *Session) askToNotify() {
	app, p := s.noteNotificationsOff()
	if p != undetermined {
		return
	}
	if out, status := run.Capture(nil, "open", app, "--args", "request"); status != 0 {
		s.ui().Warn("Couldn't ask macOS to allow notifications: " + detailLine(run.Failure("open", out, status)))
		return
	}
	s.ui().Note("macOS is asking whether to allow notifications from Macelium. Click Allow to hear about drift.")
}
