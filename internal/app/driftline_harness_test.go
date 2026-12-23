//go:build harness

package app

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/component/driftcheck"
	"github.com/dbaggott/macelium/internal/machine"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// checkOf returns the check of the component named name.
func checkOf(t *testing.T, s *Session, name string) *component.Check {
	t.Helper()
	for _, c := range s.components {
		if c.Name() == name {
			return c.Checks()[0]
		}
	}
	t.Fatalf("no component %s", name)
	return nil
}

// Every case of notification has a line of its own in a new shell.
func TestWhatANewShellPrintsOfEachFinding(t *testing.T) {
	compared := func(r *Run) { r.differences = &differences{} }
	since := time.Date(2006, 1, 2, 15, 4, 0, 0, time.Local)
	for want, set := range map[string]func(t *testing.T, r *Run){
		"": func(_ *testing.T, r *Run) { compared(r) },
		"macelium: this machine has drifted from state. 2 files differ. Run `macelium resolve`.": func(t *testing.T, r *Run) {
			var items []component.Item
			for _, key := range []string{"a", "b"} {
				items = append(items, component.Item{Component: "dotfiles", Kind: component.Modified, Key: key, Compared: &component.Compared{}})
			}
			checkOf(t, r.Session, "dotfiles").Found(items)
			r.differences = &differences{items: items}
		},
		"macelium: couldn't fetch the state repo since 15:04 on Jan 2. Run `macelium diff` to see why.": func(t *testing.T, r *Run) {
			compared(r)
			c := checkOf(t, r.Session, "repo")
			c.Fail("git fetch failed")
			c.FetchFailed = true
			r.fetchFailingSince, r.fetchFailingFor = since, 25*time.Hour
		},
		"macelium: this machine's macelium files need a newer macelium. Run `macelium resolve` to upgrade.": func(_ *testing.T, r *Run) {
			r.machineRefusal = machine.NewerContractError{}
		},
		"macelium: the state repo needs a newer macelium. Run `macelium resolve` to upgrade.": func(_ *testing.T, r *Run) { r.newerContract = true },
		"macelium: ~/.config/macelium/contract has an error. Run `macelium diff` to see it.": func(_ *testing.T, r *Run) {
			r.machineRefusal = errors.New("bad")
		},
		"macelium: the state repo's macelium.conf has an error. Run `macelium diff` to see it.": func(_ *testing.T, r *Run) { r.manifestFailed = true },
		"macelium: this machine's chezmoi source has no macelium.conf. Run `macelium setup`.":   func(_ *testing.T, r *Run) { r.missingManifest = true },
		"macelium: no state repo on this machine. Run `macelium setup`.":                        func(_ *testing.T, r *Run) { r.repo, r.lookupCause = "", checkoutGone },
		"macelium: can't find the state repo. It may have been moved or deleted. Run `macelium setup` to see how to fix it.": func(t *testing.T, r *Run) {
			componenttest.Write(t, filepath.Join(r.home, ".config/chezmoi/chezmoi.toml"), "")
			r.repo, r.lookupCause = "", checkoutGone
		},
		"macelium: couldn't look up the state repo. Run `macelium diff` to see why.": func(_ *testing.T, r *Run) { r.repo, r.lookupCause = "", lookupFailed },
		"macelium: couldn't check Dotfiles. Run `macelium diff`, or see ~/.local/state/macelium/logs/drift.log.": func(t *testing.T, r *Run) {
			compared(r)
			checkOf(t, r.Session, "dotfiles").Fail("chezmoi failed")
		},
	} {
		t.Setenv("XDG_CONFIG_HOME", "")
		s, _ := flowRun(t, "linux", "scheduled-check", nil)
		s.findCheckout()
		r := s.newRun()
		set(t, r)
		if got := r.finding(time.Now()).Line; got != want {
			t.Errorf("prints %q\nwant   %q", got, want)
		}
	}
}

func message(t *testing.T, s *Session) driftcheck.Message {
	t.Helper()
	m, ok := driftcheck.ReadMessage(s.stateDir())
	if !ok {
		t.Fatal("no message to read")
	}
	return m
}

func TestAFetchFailingForLessThanADayLeavesTheLineAsItWas(t *testing.T) {
	s, _ := flowRun(t, "linux", "scheduled-check", nil)
	const before = "macelium: as it was"
	if err := (driftcheck.Message{Line: before, Overdue: time.Now()}).Write(s.stateDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(os.Getenv("STUB_SOURCE_PATH")+".git", filepath.Join(t.TempDir(), "gone")); err != nil {
		t.Fatal(err)
	}
	s.ScheduledCheck(true)
	m := message(t, s)
	if m.Line != before {
		t.Errorf("the line: %q", m.Line)
	}
	if in := time.Until(m.Overdue); in < time.Hour || in > 2*time.Hour {
		t.Errorf("the next check is overdue in %s", in)
	}
}

func TestDiffAndTheScheduledCheckWriteTheLine(t *testing.T) {
	for _, command := range []string{"diff", "scheduled-check"} {
		s, _ := flowRun(t, "linux", command, nil)
		t.Setenv("STUB_CHEZMOI_STATUS", " M .vimrc\n")
		commands[command](s)
		m := message(t, s)
		if want := "macelium: this machine has drifted from state. 1 file differs. Run `macelium resolve`."; m.Line != want {
			t.Errorf("%s wrote %q", command, m.Line)
		}
		if in := time.Until(m.Overdue); in < 2*time.Hour-time.Minute {
			t.Errorf("%s: the next check is overdue in %s", command, in)
		}
		t.Setenv("STUB_CHEZMOI_STATUS", "")
		commands[command](nextSession(s))
		if m := message(t, s); m.Line != "" {
			t.Errorf("%s left %q", command, m.Line)
		}
	}
}

// The schedule changed since the last check said when the next is overdue.
func TestACheckNotDueMovesTheOverdueTimeAndKeepsTheLine(t *testing.T) {
	s, _ := flowRun(t, "linux", "scheduled-check", nil)
	const before = "macelium: as it was"
	if err := (driftcheck.Message{Line: before, Overdue: time.Now().Add(-time.Minute)}).Write(s.stateDir()); err != nil {
		t.Fatal(err)
	}
	s.recordCheck(time.Now())
	if status := s.ScheduledCheck(false); status != 0 {
		t.Errorf("status %d", status)
	}
	if m := message(t, s); m.Line != before || time.Until(m.Overdue) < time.Hour {
		t.Errorf("left %+v", m)
	}
}

// nextSession returns a session as another run of s's command starts with.
func nextSession(s *Session) *Session {
	next := NewSession(s.Sub, "test")
	next.Out, next.Err = io.Discard, io.Discard
	return next
}

// What was skipped still differs, and what was applied doesn't.
func TestResolveWritesWhatItLeft(t *testing.T) {
	s, out := flowRun(t, "linux", "resolve", map[string]string{"dot_one": "shared\n", "dot_two": "shared\n"})
	componenttest.Write(t, filepath.Join(s.home, ".one"), "mine\n")
	componenttest.Write(t, filepath.Join(s.home, ".two"), "mine\n")
	t.Setenv("STUB_CHEZMOI_STATUS", " M .one\n M .two\n")
	t.Setenv("STUB_CHEZMOI_MANAGED", ".one\n.two\n")
	t.Setenv("STUB_CHEZMOI_SOURCES", ".one\tdot_one\n.two\tdot_two")
	t.Setenv("STUB_CHEZMOI_APPLY_COPIES", "1")
	r := s.newRun()
	r.resolvePreFlight()
	r.connect(existingConnection)
	r.tend()
	r.inspect()
	r.compare()
	if r.differences == nil || len(r.differences.items) != 2 {
		t.Fatalf("differences %+v\n%s", r.differences, out)
	}
	first := r.differences.items[0]
	left := map[string]string{"dotfile:~/.one": ".two", "dotfile:~/.two": ".one"}[first.Key]
	r.decisions = &[]component.Decision{{Item: first, Outcome: reconcile.Follow}}
	r.apply()
	t.Setenv("STUB_CHEZMOI_STATUS", " M "+left+"\n")
	r.finishResolve()
	if got, want := message(t, s).Line, "macelium: this machine has drifted from state. 1 file differs. Run `macelium resolve`."; got != want {
		t.Errorf("wrote %q, want %q\n%s", got, want, out)
	}
}
