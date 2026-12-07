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
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/term"
)

// The registry is the only wiring a component needs: this one line is all
// that puts the test component in plan's sections and its log line.
func init() { registry = append(registry, newHarnessComponent) }

// harnessComponent finds one item, which a restore resolves.
type harnessComponent struct{ check component.Check }

func (*harnessComponent) Restore(component.Executor, *component.Env, []component.Decision) error {
	return nil
}

func newHarnessComponent() component.Component { return &harnessComponent{} }

func (*harnessComponent) Name() string                 { return "harness" }
func (*harnessComponent) Stage() component.Stage       { return component.Machine }
func (c *harnessComponent) Checks() []*component.Check { return []*component.Check{&c.check} }
func (*harnessComponent) Warnings() []string           { return nil }

func (c *harnessComponent) Check(*component.Env, bool) {
	c.check = component.Check{Name: "harness"}
	c.check.Compare(component.Inventory{{ID: "thing", Value: "here"}}, component.Inventory{{ID: "thing", Value: "there"}}, nil, []component.Shown{{ID: "thing", Item: component.Item{
		Component: "harness", Kind: component.Modified, Key: "harness:thing",
		Current: "here", Declared: "there", Source: "harness", Summary: "thing: here → there",
	}}})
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
	for _, want := range []string{"\n── harness ─", "\nDifferent on this Mac (1)\n  1.   thing: here → there\n", "Plan: 1 to change, 0 to upgrade, 0 undecided."} {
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
		overrideAnswers(s, out, scope)
		s.each = eachAnswers("r")
		decisions, _, ok := s.decide(sections(s.triageItems()))
		if !ok {
			t.Fatalf("%s: no decisions\n%s", scope, out)
		}
		found := false
		for _, d := range decisions {
			if d.Key == "harness:thing" {
				found = d.Outcome == reconcile.Follow
			}
		}
		if !found {
			t.Errorf("%s: the harness item does not follow the state repo: %+v", scope, decisions)
		}
		if want := "\n  r) Update it on this Mac from state\n  e) Decide each\n  s) Skip for now\n"; !strings.Contains(out.String(), want) {
			t.Errorf("triage lacks %q:\n%s", want, out)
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

func (c *overrideComponent) Restore(_ component.Executor, _ *component.Env, decisions []component.Decision) error {
	for _, d := range decisions {
		c.calls = append(c.calls, "restore "+d.Key)
	}
	return nil
}

func (c *overrideComponent) Record(_ component.Executor, _ *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	for _, d := range decisions {
		c.calls = append(c.calls, "record "+string(d.Outcome.Mac)+" "+d.Key)
	}
	return nil, nil, nil
}

func (*overrideComponent) Touches(*component.Env, []component.Decision) []string {
	return []string{"override"}
}

// Adopt writes the shared declaration, a file named override.
func (c *overrideComponent) Adopt(_ component.Executor, w component.StateWriter, _ *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	for _, d := range decisions {
		c.calls = append(c.calls, "adopt "+d.Key)
	}
	return nil, w.Edit(func(root string) ([]string, error) {
		return []string{"override"}, os.WriteFile(filepath.Join(root, "override"), []byte("here\n"), 0o644)
	})
}

// Merge writes the same file, as a merge.
func (c *overrideComponent) Merge(w component.StateWriter, _ *component.Env, decisions []component.Decision) ([]component.Decision, []component.Refusal, error) {
	for _, d := range decisions {
		c.calls = append(c.calls, "merge "+d.Key)
	}
	return decisions, nil, w.Edit(func(root string) ([]string, error) {
		return []string{"override"}, os.WriteFile(filepath.Join(root, "override"), []byte("both\n"), 0o644)
	})
}

func (c *overrideComponent) FinishAdopting(_ component.Executor, _ *component.Env, decisions []component.Decision) {
	for _, d := range decisions {
		c.calls = append(c.calls, "finish "+d.Key)
	}
}

// newOverrideComponent returns the component with its one item found.
func newOverrideComponent() *overrideComponent {
	c := &overrideComponent{}
	c.check = component.Check{Name: "override"}
	c.check.Compare(component.Inventory{{
		ID: "thing", Value: "here", CanShare: true, CanKeep: true, CanMerge: true,
		Exception: &component.Exception{As: component.AsLocal, Value: "local"},
	}}, component.Inventory{{ID: "thing", Value: "shared"}}, nil, []component.Shown{{ID: "thing", Item: component.Item{
		Component: "override", Kind: component.Modified, Key: "override:thing",
		Current: "here", Declared: "local", Source: "/local/file", Local: true,
		Override: &component.Override{Shared: "shared", Source: "/shared/other"},
		Summary:  "thing: here → local",
	}}})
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

// eachAnswers answers a list's rows with letters, in turn, and gives no answer
// when a row can't have its letter, or there are not as many.
func eachAnswers(letters string) func(term.AnswerList) ([]byte, bool) {
	return func(l term.AnswerList) ([]byte, bool) {
		if len(l.Rows) != len(letters) {
			return nil, false
		}
		for i, r := range l.Rows {
			if !strings.Contains(r.Allowed, letters[i:i+1]) {
				return nil, false
			}
		}
		return []byte(letters), true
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

// An item saved for this Mac only, with another value in the state repo, shows
// the three values, and following the repo deletes the saved one before the
// restore.
func TestAnItemSavedInBothShowsTheThreeValues(t *testing.T) {
	s, out := harnessSession(t)
	c := newOverrideComponent()
	s.components = []component.Component{c}
	// It is in no group, so its own screen is the first question.
	overrideAnswers(s, out, "r")
	decisions, _, ok := s.decide(sections(s.triageItems()))
	if !ok || len(decisions) != 1 || decisions[0].Outcome != reconcile.Follow {
		t.Fatalf("decisions %+v\n%s", decisions, out)
	}
	want := "  thing: here → local\n" +
		"  Current value             here\n  Saved for this Mac only   local    (file)\n  Saved in state            shared   (other)\n\n" +
		"  b) Merge both, and save the result in state\n  o) Use local, saved for this Mac only\n  r) Use shared, saved in state\n" +
		"  l) Use here, and save it for this Mac only\n  m) Use here, and save it in state\n  s) Skip for now\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if !s.execute(decisions) {
		t.Fatalf("stopped\n%s", out)
	}
	if got := strings.Join(c.calls, ", "); got != "record follow the repo override:thing, restore override:thing" {
		t.Errorf("calls: %s", got)
	}
}

// What is written in the state repo is published before this Mac's records
// change, and before this Mac does.
func TestTheStateRepoIsPublishedBeforeThisMacsRecords(t *testing.T) {
	for _, tt := range []struct {
		outcome component.Outcome
		wrote   string
	}{{reconcile.Share, "adopt"}, {reconcile.Merge, "merge"}} {
		s, out := harnessSession(t)
		approveCommit(t, s, out)
		c := newOverrideComponent()
		s.components = []component.Component{c}
		if !s.execute([]component.Decision{{Item: c.check.Items[0], Outcome: tt.outcome}}) {
			t.Fatalf("stopped\n%s", out)
		}
		if got := strings.Join(c.calls, ", "); got != tt.wrote+" override:thing, record follow the repo override:thing, finish override:thing" {
			t.Errorf("calls: %s", got)
		}
		if !regexp.MustCompile(`(?s)Commit this and push it.*Removing this Mac's own values: override`).MatchString(out.String()) {
			t.Errorf("the saved value was not deleted after the push:\n%s", out)
		}
	}
}

// approveCommit has s find its state repo, and approve the commit's review,
// failing the test at any other question.
func approveCommit(t *testing.T, s *Session, out *bytes.Buffer) {
	t.Helper()
	t.Setenv("STUB_CHEZMOI_DATA", `{"name": "Test", "email": "test@example.com"}`)
	s.findCheckout()
	s.pick = func(m term.Menu) (int, bool) {
		writeMenu(out, m)
		if m.Choices[0].Key != 'y' {
			t.Errorf("asked %+v", m)
			return 0, false
		}
		return 0, true
	}
}
