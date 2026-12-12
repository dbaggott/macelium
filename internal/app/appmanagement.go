package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
)

// terminalApp returns the name of the app running this process, from the
// bundle identifier macOS puts in its environment.
func terminalApp() string {
	if id := os.Getenv("__CFBundleIdentifier"); id != "" {
		out, _ := run.Output("mdfind", "kMDItemCFBundleIdentifier == '"+id+"'")
		if path := strings.SplitN(out, "\n", 2)[0]; path != "" {
			return strings.TrimSuffix(filepath.Base(path), ".app")
		}
	}
	return "your terminal app"
}

// mayChangeApp fails when macOS's App Management protection refuses this
// process a change inside the app's bundle. A refusal by ownership is left
// to the sudo that brew runs.
func (r *Run) mayChangeApp(app string) bool {
	probe := filepath.Join(app, "Contents", ".macelium-setup-probe")
	if err := os.Mkdir(probe, 0o755); err != nil {
		return !errors.Is(err, syscall.EPERM)
	}
	if os.Remove(probe) != nil {
		r.warn("could not remove " + probe + ", made to check App Management: remove it by hand")
	}
	return true
}

// changedApps returns the apps on this Mac that carrying out d has Homebrew
// take over or replace.
func (s *Session) changedApps(d component.Decision) []string {
	c, ok := s.componentOf(d.Item).(component.AppChanger)
	if !ok || !d.TakesOver() && (!d.Restores() || d.Removes()) {
		return nil
	}
	return c.ChangesApps(d.Item)
}

// checkAppManagement checks that macOS lets this process change the apps
// decisions have Homebrew take over. While it doesn't, it asks whether to
// check again or leave those apps undecided, and returns the decisions with
// that. ok is false with no answer.
func (r *Run) checkAppManagement(decisions []component.Decision) (_ []component.Decision, ok bool) {
	for {
		var names []string
		checked := make([]component.Decision, len(decisions))
		for i, d := range decisions {
			checked[i] = d
			for _, app := range r.changedApps(d) {
				if !r.mayChangeApp(app) {
					names = append(names, strings.TrimSuffix(filepath.Base(app), ".app"))
					checked[i] = component.Decision{Item: d.Item}
				}
			}
		}
		if len(names) == 0 {
			return decisions, true
		}
		terminal := terminalApp()
		r.println("\nmacOS won't let " + terminal + " change these apps, so Homebrew can't take them over:")
		r.println("  " + strings.Join(names, ", "))
		r.println("Allow " + terminal + " in " + appManagementSettings + ".")
		choices := []term.Choice{{Label: "Check again", Key: 'c'}, {Label: "Skip these apps for now", Key: 's'}}
		i, ok := r.pickOrStop(term.Menu{Choices: choices, Default: term.NoDefault})
		if !ok {
			return nil, false
		}
		r.record("App Management: " + choices[i].Label)
		if i == 1 {
			return checked, true
		}
	}
}
