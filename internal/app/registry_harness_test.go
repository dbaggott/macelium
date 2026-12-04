//go:build harness

package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
)

// The registry is the only wiring a component needs: this one line is all
// that puts the test component in plan's sections and its log line.
func init() { registry = append(registry, newHarnessComponent) }

// harnessComponent finds one item, which a restore resolves.
type harnessComponent struct{ check component.Check }

func (*harnessComponent) Restore(component.Executor, *component.Env, []component.Item) error {
	return nil
}

func newHarnessComponent() component.Component { return &harnessComponent{} }

func (*harnessComponent) Name() string                 { return "harness" }
func (*harnessComponent) Stage() component.Stage       { return component.Machine }
func (c *harnessComponent) Checks() []*component.Check { return []*component.Check{&c.check} }
func (*harnessComponent) Warnings() []string           { return nil }

func (c *harnessComponent) Check(*component.Env, bool) {
	c.check = component.Check{Name: "harness"}
	c.check.Found([]component.Item{{
		Component: "harness", Kind: component.Modified, Key: "harness:thing",
		Current: "here", Declared: "there", Source: "harness", Summary: "thing: here → there",
		Resolutions: []component.Resolution{component.Restore},
	}})
}

func (c *harnessComponent) Plan(*component.Env) ([]component.Section, []string) {
	return []component.Section{{Text: component.List("Harness things", component.Summaries(c.check.Items))}}, nil
}

// harnessSession is a session in a sandbox: the shell tests' stubs first on
// PATH, and an empty state repo with an upstream that chezmoi names and the
// guard hooks installed.
func harnessSession(t *testing.T) (*Session, *bytes.Buffer) {
	t.Helper()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	stubs, err := filepath.Abs("../../tests/stubs")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", stubs+":"+os.Getenv("PATH"))
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("STUB_LOG", filepath.Join(dir, "calls.log"))
	state := filepath.Join(dir, "state")
	t.Setenv("STUB_SOURCE_PATH", state)
	for _, args := range [][]string{
		{"init", "-q", "--bare", filepath.Join(dir, "state.git")},
		{"init", "-q", state},
		{"-C", state, "remote", "add", "origin", filepath.Join(dir, "state.git")},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(state, "macelium.conf"), []byte("contract 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "macelium.conf"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "state"},
		{"push", "-q", "-u", "origin", "HEAD"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", state}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := HarnessInstallGuard(state); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	s := NewSession("plan", "test")
	s.Out, s.Err = &out, &out
	return s, &out
}

func TestARegisteredComponentShowsInPlan(t *testing.T) {
	s, out := harnessSession(t)
	if status := s.Plan(false); status != 2 {
		t.Errorf("status %d, want 2\n%s", status, out)
	}
	for _, want := range []string{"\nHarness things\n  thing: here → there\n", "Plan: 1 to change, 0 to upgrade, 0 undecided."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plan lacks %q:\n%s", want, out)
		}
	}
}

// Its key goes after the last built-in check's and before notified=.
func TestARegisteredComponentShowsInTheLogLine(t *testing.T) {
	s, out := harnessSession(t)
	if status := s.Plan(true); status != 2 {
		t.Errorf("status %d, want 2\n%s", status, out)
	}
	line := regexp.MustCompile(`^\S+ (.*)\n$`).FindStringSubmatch(out.String())
	if line == nil {
		t.Fatalf("no log line:\n%s", out)
	}
	if want := regexp.MustCompile(`^chezmoi=\w+ brew=\w+ missing=\w+ behind=\w+ mise=\w+ macos=\w+ hooks=\w+ guard=clean harness=drift notified=`); !want.MatchString(line[1]) {
		t.Errorf("log line %q", line[1])
	}
}

// It is asked about with the choices it offers, and restoring all chooses
// it.
func TestARegisteredComponentShowsInTriage(t *testing.T) {
	s, out := harnessSession(t)
	s.findCheckout()
	s.runChecks(true, component.Checkout, component.Machine)
	for _, scope := range []string{"e", "y"} {
		out.Reset()
		answers := []string{scope, "1"}
		s.prompt = func(q string) (string, bool) {
			out.WriteString(q)
			if len(answers) == 0 {
				return "", false
			}
			a := answers[0]
			answers = answers[1:]
			return a, true
		}
		decisions, _, _, _, ok := s.decide(s.triageEntries(), 0)
		if !ok {
			t.Fatalf("%s: no decisions\n%s", scope, out)
		}
		found := false
		for _, d := range decisions {
			if d.item.Key == "harness:thing" {
				found = d.choice == component.Restore
			}
		}
		if !found {
			t.Errorf("%s: the harness item was not chosen Restore: %+v", scope, decisions)
		}
		if scope == "e" {
			for _, want := range []string{"harness: thing: here → there\n  here → there (harness)\n  1) Restore this Mac\n  2) Skip\n"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("triage lacks %q:\n%s", want, out)
				}
			}
		}
	}
}
