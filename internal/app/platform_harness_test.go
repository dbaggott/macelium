//go:build harness

package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// stateURL is the state repo setup is given, which git takes from the
// sandbox's bare repo.
const stateURL = "https://git.example.org/me/state.git"

// flowRun is a session in the flow of goos, whatever the test runs on, on a
// terminal, with a state repo of files, no components but the platform's, and,
// on Linux, the drift check installed for zsh, with no systemd user session.
func flowRun(t *testing.T, goos, command string, files map[string]string) (*Session, *bytes.Buffer) {
	t.Helper()
	wasInteractive := interactive
	t.Cleanup(func() {
		platform.Use("darwin")
		interactive = wasInteractive
	})
	platform.Use(goos)
	interactive = func() bool { return true }
	r, out := harnessSession(t)
	state := os.Getenv("STUB_SOURCE_PATH")
	gitConfig := filepath.Join(t.TempDir(), "gitconfig")
	componenttest.Write(t, gitConfig, "[url \"file://"+state+".git\"]\n\tinsteadOf = "+stateURL+"\n")
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfig)
	for name, text := range files {
		componenttest.Write(t, filepath.Join(state, name), text)
	}
	for _, args := range [][]string{
		{"remote", "set-url", "origin", stateURL},
		{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.hooksPath=/dev/null", "commit", "-q", "--allow-empty", "-m", "files"}, {"-c", "core.hooksPath=/dev/null", "push", "-q"},
	} {
		if output, err := exec.Command("git", append([]string{"-C", state}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	t.Setenv("SHELL", "/bin/zsh")
	s := r.Session
	s.Sub = command
	s.components = slices.DeleteFunc(s.components, func(c component.Component) bool { return c.Name() == "harness" })
	for _, c := range s.components {
		if c.Name() == "driftcheck" {
			if err := c.(component.Restorer).Restore(&componenttest.Executor{}, s.env(), nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	componenttest.Write(t, os.Getenv("STUB_LOG"), "")
	return s, out
}

func calls(t *testing.T) string {
	t.Helper()
	log, err := os.ReadFile(os.Getenv("STUB_LOG"))
	if err != nil {
		t.Fatal(err)
	}
	return string(log)
}

// commands runs each of the commands that run the phases.
var commands = map[string]func(s *Session) int{
	"setup":           func(s *Session) int { return s.Setup([]string{stateURL, os.Getenv("STUB_SOURCE_PATH")}) },
	"diff":            (*Session).Diff,
	"resolve":         (*Session).Resolve,
	"scheduled-check": func(s *Session) int { return s.ScheduledCheck(true) },
}

func check(t *testing.T, name, text string, wants, lacks []string) {
	t.Helper()
	// What follows setup's banner, which shows the cursor again at its end.
	text = text[strings.LastIndex(text, "\x1b[?25h")+1:]
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s lacks %q:\n%s", name, want, text)
		}
	}
	for _, lack := range lacks {
		if strings.Contains(text, lack) {
			t.Errorf("%s holds %q:\n%s", name, lack, text)
		}
	}
}

// The Brewfile and macos.sh can't be read, and the app lists nothing it
// should, so that a run that reads one of them fails or warns.
func TestTheLinuxFlowLeavesTheMacsPartsAlone(t *testing.T) {
	files := map[string]string{
		"Brewfile": "brew \"jq\n", "macos.sh": "echo hi\n",
		"apps/demo/adopt": "#!/bin/sh\nexit 1\n", "apps/demo/watches": "nonsense\n", "apps/demo/manual-steps": "Open Demo.\n",
	}
	for command, run := range commands {
		t.Run(command, func(t *testing.T) {
			s, out := flowRun(t, "linux", command, files)
			if status := run(s); status != 0 {
				t.Errorf("status %d", status)
			}
			wants := map[string][]string{
				"setup":           {"Connecting this machine to ", "exec $SHELL -l", "Setup complete."},
				"diff":            {"No changes. This machine matches the state repo."},
				"resolve":         {"No changes. This machine matches the state repo."},
				"scheduled-check": {" chezmoi=clean", " guard=clean drift_check=clean", " notified=no\n"},
			}[command]
			check(t, "the output", out.String(), wants, []string{"this Mac", "This Mac", "macOS", "Homebrew", "brew", "Demo", "arning", "background"})
			check(t, "the call log", calls(t), []string{"chezmoi "}, []string{"brew", "defaults", "osascript", "fdesetup", "open ", " install", "macelium-notifier"})
			if _, err := os.Stat(filepath.Join(s.home, "Library")); err == nil {
				t.Error("wrote to ~/Library")
			}
		})
	}
}

func TestTheMacOSFlowRunsOnEitherSystem(t *testing.T) {
	for command, run := range commands {
		t.Run(command, func(t *testing.T) {
			s, out := flowRun(t, "darwin", command, map[string]string{"Brewfile": "brew \"dbaggott/tap/macelium\", restart_service: :always\n"})
			if status := run(s); status != 0 {
				t.Errorf("status %d", status)
			}
			wants := map[string][]string{
				"setup":           {"Connecting this Mac to ", "exec zsh -l", "check for drift in the background", "Setup complete."},
				"diff":            {"No changes. This Mac matches the state repo."},
				"resolve":         {"No changes. This Mac matches the state repo."},
				"scheduled-check": {" brew=clean", " macos=", " notified=no\n"},
			}[command]
			check(t, "the output", out.String(), wants, []string{"this machine", "This machine"})
			check(t, "the call log", calls(t), []string{"chezmoi ", "brew bundle"}, nil)
		})
	}
}

func TestSetupLogsInThePlatformsFolder(t *testing.T) {
	for goos, folder := range map[string]string{"darwin": "Library/Logs/macelium", "linux": ".local/state/macelium/logs"} {
		s, _ := flowRun(t, goos, "setup", nil)
		commands["setup"](s)
		if log := read(t, filepath.Join(s.home, folder, "setup.log")); !strings.Contains(log, "Setup complete.") {
			t.Errorf("%s: setup.log: %q", goos, log)
		}
	}
}

func TestDriftIsAnnouncedAsThePlatformDoes(t *testing.T) {
	for goos, want := range map[string]string{"darwin": " notified=yes", "linux": " notified=shell"} {
		s, out := flowRun(t, goos, "scheduled-check", nil)
		t.Setenv("STUB_CHEZMOI_STATUS", " M .zshrc\n")
		if status := s.ScheduledCheck(true); status != 2 {
			t.Errorf("%s: status %d", goos, status)
		}
		check(t, goos+"'s log line", out.String(), []string{" chezmoi=drift", want}, nil)
		if posted := strings.Contains(calls(t), "osascript "); posted != (goos == "darwin") {
			t.Errorf("%s: ran osascript: %v", goos, posted)
		}
	}
}

// What a Mac could not read stops no commit made on Linux.
func TestALinuxCommitDoesNotReadTheMacsParts(t *testing.T) {
	t.Cleanup(func() { platform.Use("darwin") })
	root := t.TempDir()
	componenttest.Write(t, filepath.Join(root, "macelium.conf"), "contract 1\n")
	componenttest.Write(t, filepath.Join(root, "Brewfile"), "brew \"jq\n")
	componenttest.Write(t, filepath.Join(root, "macos.sh"), "echo hi\n")
	for goos, reads := range map[string]bool{"darwin": true, "linux": false} {
		platform.Use(goos)
		for _, p := range []string{"Brewfile", "macos.sh"} {
			if err := validateStateFiles(root, []string{p}); (err != nil) != reads {
				t.Errorf("%s: %s: %v", goos, p, err)
			}
		}
	}
}

// The state repo's apps/ holds a hook that a Mac would run, a list git can't
// take, and a dotfile it would leave to the app.
func TestALinuxRunTreatsAnAppsDotfileAsAnyOtherAndRunsNoHook(t *testing.T) {
	s, out := flowRun(t, "linux", "resolve", map[string]string{
		"apps/demo/adopt": "#!/bin/sh\n", "apps/demo/targets": "~/.demo\n",
		"apps/demo/watches": "/etc/demo.conf\n", "apps/demo/after-apply": "echo hook >>\"$STUB_LOG\"\n",
		"dot_demo": "shared\n",
	})
	componenttest.Write(t, filepath.Join(s.home, ".demo"), "mine\n")
	t.Setenv("STUB_CHEZMOI_STATUS", " M .demo\n")
	t.Setenv("STUB_CHEZMOI_MANAGED", ".demo\n")
	t.Setenv("STUB_CHEZMOI_SOURCES", ".demo\tdot_demo")
	r := s.newRun()
	approveCommit(t, r, out)
	r.resolvePreFlight()
	r.connect(existingConnection)
	r.tend()
	r.inspect()
	r.compare()
	if r.differences == nil || len(r.differences.items) != 1 {
		t.Fatalf("differences %+v\n%s", r.differences, out)
	}
	d := component.Decision{Item: r.differences.items[0], Outcome: reconcile.Share}
	r.decisions = &[]component.Decision{d}
	r.apply()
	if status := r.finishResolve(); status != 0 {
		t.Errorf("status %d", status)
	}
	check(t, "the output", out.String(), []string{"Changes applied"}, []string{"Apps hooks", "after-apply", "Failed"})
	check(t, "the call log", calls(t), nil, []string{"hook"})
	if got := read(t, filepath.Join(s.repo, "dot_demo")); got != "mine\n" {
		t.Errorf("the state repo has %q", got)
	}
}
