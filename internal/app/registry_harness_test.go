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
	"github.com/dbaggott/macelium/internal/term"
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
	return nil, nil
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
	for _, want := range []string{"\n── harness (1) ─", "\n  1.   thing: here → there\n", "Plan: 1 to change, 0 to upgrade, 0 undecided."} {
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
	for _, scope := range []string{"e", "r"} {
		out.Reset()
		overrideAnswers(s, out, scope, "r")
		decisions, _, ok := s.decide(sections(s.triageEntries()))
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
			for _, want := range []string{"1 of 1 · harness ─", "  thing: here → there\n  here → there (harness)\n\n  r) Update this Mac from state\n  s) Skip for now\n"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("triage lacks %q:\n%s", want, out)
				}
			}
		}
	}
}

// overrideComponent is a test component whose one item its local overlay
// overrides: it records the overrides it drops and the items it restores,
// in order.
type overrideComponent struct {
	check component.Check
	calls []string
}

func (*overrideComponent) Name() string                 { return "override" }
func (*overrideComponent) Stage() component.Stage       { return component.Machine }
func (c *overrideComponent) Checks() []*component.Check { return []*component.Check{&c.check} }
func (*overrideComponent) Warnings() []string           { return nil }
func (*overrideComponent) Check(*component.Env, bool)   {}
func (*overrideComponent) Plan(*component.Env) ([]component.Section, []string) {
	return nil, nil
}

func (c *overrideComponent) Restore(_ component.Executor, _ *component.Env, items []component.Item) error {
	for _, item := range items {
		c.calls = append(c.calls, "restore "+item.Key)
	}
	return nil
}

func (c *overrideComponent) AdoptLocal(_ component.Executor, _ *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	for _, item := range items {
		c.calls = append(c.calls, "adopt-local "+item.Key)
	}
	return nil, nil, nil
}

func (*overrideComponent) Touches(*component.Env, []component.Item) []string {
	return []string{"override"}
}

// Adopt writes the shared declaration, a file named override.
func (c *overrideComponent) Adopt(_ component.Executor, w component.StateWriter, _ *component.Env, items []component.Item) ([]component.Refusal, error) {
	for _, item := range items {
		c.calls = append(c.calls, "adopt "+item.Key)
	}
	return nil, w.Edit(func(root string) ([]string, error) {
		return []string{"override"}, os.WriteFile(filepath.Join(root, "override"), []byte("here\n"), 0o644)
	})
}

func (c *overrideComponent) DropOverrides(_ component.Executor, _ *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	for _, item := range items {
		c.calls = append(c.calls, "drop "+item.Key)
	}
	return nil, nil, nil
}

// newOverrideComponent returns the component with its one item found.
func newOverrideComponent() *overrideComponent {
	c := &overrideComponent{}
	c.check = component.Check{Name: "override"}
	c.check.Found([]component.Item{{
		Component: "override", Kind: component.Modified, Key: "override:thing",
		Current: "here", Declared: "local", Source: "/local/file", Local: true,
		Override:    &component.Override{Shared: "shared", Source: "shared/file"},
		Summary:     "thing: here → local",
		Resolutions: []component.Resolution{component.AdoptAll, component.AdoptLocal, component.Restore, component.RestoreShared},
	}})
	return c
}

// overrideAnswers has s answer its menus with the choices whose keys are
// answers, in turn, writing each menu to out.
func overrideAnswers(s *Session, out *bytes.Buffer, answers ...string) {
	s.pick = func(m term.Menu) (int, bool) {
		writeMenu(out, m)
		if len(answers) == 0 {
			return 0, false
		}
		a := answers[0]
		answers = answers[1:]
		for i, c := range m.Choices {
			if string(c.Key) == a {
				return i, true
			}
		}
		return 0, false
	}
}

// writeMenu writes a menu's question, then each choice with its key.
func writeMenu(out *bytes.Buffer, m term.Menu) {
	out.WriteString("\n")
	if m.Question != "" {
		out.WriteString(m.Question + "\n")
	}
	for _, c := range m.Choices {
		out.WriteString("  " + string(c.Key) + ") " + c.Label + "\n")
	}
}

// D12's prompt and choices come from the engine: an item with an
// Override, of a component that drops overrides, shows this Mac's, the
// local and the shared values, offers the five choices, and has its
// override dropped before its restore when the shared value is restored.
func TestAnOverriddenItemGetsTheThreeValuesAndRestoreShared(t *testing.T) {
	s, out := harnessSession(t)
	c := newOverrideComponent()
	s.components = []component.Component{c}
	// An overridden item has no section choice to update this Mac from
	// the state repo, so its own screen is the first question.
	overrideAnswers(s, out, "r")
	decisions, _, ok := s.decide(sections(s.triageEntries()))
	if !ok || len(decisions) != 1 || decisions[0].choice != component.RestoreShared {
		t.Fatalf("decisions %+v\n%s", decisions, out)
	}
	want := "  thing: here → local\n" +
		"  This Mac: here\n  Local:    local (/local/file)\n  Shared:   shared (shared/file)\n\n" +
		"  o) Update this Mac from its override\n  r) Update this Mac from state (removes this Mac's override)\n" +
		"  m) Update state from this Mac (removes this Mac's override)\n" +
		"  l) Keep this Mac's value on this Mac only (replaces its override)\n  s) Skip for now\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if status := s.execute(decisions, false); status != 0 {
		t.Fatalf("status %d\n%s", status, out)
	}
	if got := strings.Join(c.calls, ", "); got != "drop override:thing, restore override:thing" {
		t.Errorf("calls: %s", got)
	}
}

// Kept for all Macs, the item's override is dropped only once the
// adoption is published.
func TestAnOverriddenItemAdoptedForAllMacsDropsItsOverrideAfterThePublish(t *testing.T) {
	s, out := harnessSession(t)
	t.Setenv("STUB_CHEZMOI_DATA", `{"name": "Test", "email": "test@example.com"}`)
	s.findCheckout()
	c := newOverrideComponent()
	s.components = []component.Component{c}
	overrideAnswers(s, out, "m")
	answerKeys := s.pick
	s.pick = func(m term.Menu) (int, bool) {
		if m.Choices[0].Key == 'y' {
			writeMenu(out, m)
			return 0, true
		}
		return answerKeys(m)
	}
	decisions, _, ok := s.decide(sections(s.triageEntries()))
	if !ok || len(decisions) != 1 || decisions[0].choice != component.AdoptAll {
		t.Fatalf("decisions %+v\n%s", decisions, out)
	}
	if status := s.execute(decisions, false); status != 0 {
		t.Fatalf("status %d\n%s", status, out)
	}
	if got := strings.Join(c.calls, ", "); got != "adopt override:thing, drop override:thing" {
		t.Errorf("calls: %s", got)
	}
	if !regexp.MustCompile(`(?s)Commit this and push it.*Removing this Mac's overrides: override`).MatchString(out.String()) {
		t.Errorf("the override was not dropped after the push:\n%s", out)
	}
}
