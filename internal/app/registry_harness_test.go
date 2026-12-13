//go:build harness

package app

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/term"
)

// The registry is the only wiring a component needs: this one line is all
// that puts the test component in diff's sections and its log line.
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

func (c *harnessComponent) Diff(*component.Env) ([]component.Section, []string) {
	return nil, nil
}

// harnessSession is a run in a sandbox: the shell tests' stubs first on
// PATH, and an empty state repo with an upstream that chezmoi names and the
// guard hooks installed.
func harnessSession(t *testing.T) (*Run, *bytes.Buffer) {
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
	s := NewSession("diff", "test")
	s.Out, s.Err = &out, &out
	return s.newRun(), &out
}

// reconciled runs Reconcile on what the checks found, as resolve does once
// Compare finds something, then prints how it ended. It returns the decisions
// given the go-ahead, the exit status a stop gives, and whether the go-ahead
// was given.
func reconciled(r *Run) ([]component.Decision, int, bool) {
	r.differences = &differences{items: r.triageItems(), upgrades: r.upgradeItems()}
	r.reconcile()
	r.printStopLines()
	if r.decisions == nil && r.stop == nil {
		panic("Reconcile left its result absent and recorded no stop")
	}
	if r.decisions == nil {
		return nil, r.stop.status, false
	}
	return *r.decisions, 0, true
}

func TestARegisteredComponentShowsInDiff(t *testing.T) {
	s, out := harnessSession(t)
	if status := s.Diff(); status != 2 {
		t.Errorf("status %d, want 2\n%s", status, out)
	}
	for _, want := range []string{"\n── harness ─", "\nDifferent on this Mac (1)\n  1.   thing: here → there\n", "1 harness item differs."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("diff lacks %q:\n%s", want, out)
		}
	}
}

// Its key goes after the last built-in check's and before the advisory
// ones, then tended= and notified=.
func TestARegisteredComponentShowsInTheLogLine(t *testing.T) {
	s, out := harnessSession(t)
	if status := s.ScheduledCheck(false); status != 2 {
		t.Errorf("status %d, want 2\n%s", status, out)
	}
	line := regexp.MustCompile(`^\S+ (.*)\n$`).FindStringSubmatch(out.String())
	if line == nil {
		t.Fatalf("no log line:\n%s", out)
	}
	if want := regexp.MustCompile(`^chezmoi=\w+ brew=\w+ missing=\w+ behind=\w+ mise=\w+ macos=\w+ hooks=\w+ guard=clean harness=drift outdated=\w+ tended=\S+ notified=`); !want.MatchString(line[1]) {
		t.Errorf("log line %q", line[1])
	}
}

// It is asked about with the choices it offers.
func TestARegisteredComponentShowsInTriage(t *testing.T) {
	s, out := harnessSession(t)
	s.findCheckout()
	s.runChecks(true, component.Checkout, component.Machine)
	menuAnswers(s, out, "r")
	decisions, ok := s.decide(sections(s.triageItems()))
	if !ok {
		t.Fatalf("no decisions\n%s", out)
	}
	if !slices.ContainsFunc(decisions, func(d component.Decision) bool {
		return d.Key == "harness:thing" && d.Outcome == reconcile.Follow
	}) {
		t.Errorf("the harness item does not follow the state repo: %+v", decisions)
	}
	if want := "\n  r) Update this Mac to there, from state\n  s) Skip for now\n"; !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
}

// bothComponent is a test component whose one item this Mac declares
// too: it records this Mac's values it drops and the items it restores, in order.
type bothComponent struct {
	check component.Check
	calls []string
}

func (*bothComponent) Name() string                 { return "both" }
func (*bothComponent) Stage() component.Stage       { return component.Machine }
func (c *bothComponent) Checks() []*component.Check { return []*component.Check{&c.check} }
func (*bothComponent) Warnings() []string           { return nil }
func (*bothComponent) Check(*component.Env, bool)   {}
func (*bothComponent) Diff(*component.Env) ([]component.Section, []string) {
	return nil, nil
}

func (c *bothComponent) Restore(_ component.Executor, _ *component.Env, decisions []component.Decision) error {
	for _, d := range decisions {
		c.calls = append(c.calls, "restore "+d.Key)
	}
	return nil
}

func (c *bothComponent) Record(_ component.Executor, _ *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	for _, d := range decisions {
		c.calls = append(c.calls, "record "+string(d.Outcome.Mac)+" "+d.Key)
	}
	return nil, nil, nil
}

func (*bothComponent) Touches(*component.Env, []component.Decision) []string {
	return []string{"both"}
}

// Adopt writes the shared declaration, a file named both.
func (c *bothComponent) Adopt(_ component.Executor, w component.StateWriter, _ *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	for _, d := range decisions {
		c.calls = append(c.calls, "adopt "+d.Key)
	}
	return nil, w.Edit(func(root string) ([]string, error) {
		return []string{"both"}, os.WriteFile(filepath.Join(root, "both"), []byte("here\n"), 0o644)
	})
}

// Merge writes the same file, as a merge.
func (c *bothComponent) Merge(w component.StateWriter, _ *component.Env, decisions []component.Decision) ([]component.Decision, []component.Refusal, error) {
	for _, d := range decisions {
		c.calls = append(c.calls, "merge "+d.Key)
	}
	return decisions, nil, w.Edit(func(root string) ([]string, error) {
		return []string{"both"}, os.WriteFile(filepath.Join(root, "both"), []byte("both\n"), 0o644)
	})
}

func (c *bothComponent) FinishAdopting(_ component.Executor, _ *component.Env, decisions []component.Decision) {
	for _, d := range decisions {
		c.calls = append(c.calls, "finish "+d.Key)
	}
}

// newBothComponent returns the component with its one item found.
func newBothComponent() *bothComponent {
	c := &bothComponent{}
	c.check = component.Check{Name: "both"}
	c.check.Compare(component.Inventory{{
		ID: "thing", Value: "here", CanShare: true, CanKeep: true, CanMerge: true,
		Exception: &component.Exception{As: component.AsLocal, Value: "local"},
	}}, component.Inventory{{ID: "thing", Value: "shared"}}, nil, []component.Shown{{ID: "thing", Item: component.Item{
		Component: "both", Kind: component.Modified, Key: "both:thing",
		Current: "here", Declared: "local", Source: "/local/file", Local: true,
		InsteadOf: &component.SharedValue{Shared: "shared", Source: "/shared/other"},
		Summary:   "thing: here → local",
	}}})
	return c
}

// menuAnswers has s answer its menus with the choices whose keys are
// answers, in turn, writing each menu to out.
func menuAnswers(s *Run, out *bytes.Buffer, answers ...string) {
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

// An item saved for this Mac only, with another value in the state repo, shows
// the three values, and following the repo deletes the saved one before the
// restore.
func TestAnItemSavedInBothShowsTheThreeValues(t *testing.T) {
	s, out := harnessSession(t)
	c := newBothComponent()
	s.components = []component.Component{c}
	// It is in no group, so its own screen is the first question.
	menuAnswers(s, out, "r")
	decisions, ok := s.decide(sections(s.triageItems()))
	if !ok || len(decisions) != 1 || decisions[0].Outcome != reconcile.Follow {
		t.Fatalf("decisions %+v\n%s", decisions, out)
	}
	want := "  thing: here → local\n" +
		"  Current value             here\n  Saved for this Mac only   local    (file)\n  Saved in state            shared   (other)\n\n" +
		"  b) Merge both, and save the result in state\n  o) Update this Mac to local, saved for this Mac only\n  r) Update this Mac to shared, from state\n" +
		"  l) Keep on this Mac only\n  m) Update state to here\n  s) Skip for now\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if !s.carryOut(decisions) {
		t.Fatalf("stopped\n%s", out)
	}
	if got := strings.Join(c.calls, ", "); got != "record follow the repo both:thing, restore both:thing" {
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
		c := newBothComponent()
		s.components = []component.Component{c}
		if !s.carryOut([]component.Decision{{Item: c.check.Items[0], Outcome: tt.outcome}}) {
			t.Fatalf("stopped\n%s", out)
		}
		if got := strings.Join(c.calls, ", "); got != tt.wrote+" both:thing, record follow the repo both:thing, finish both:thing" {
			t.Errorf("calls: %s", got)
		}
		if !regexp.MustCompile(`(?s)Commit this and push it.*Removing this Mac's own values: both`).MatchString(out.String()) {
			t.Errorf("the saved value was not deleted after the push:\n%s", out)
		}
	}
}

// approveCommit has s find its state repo, and approve the commit's review,
// failing the test at any other question.
func approveCommit(t *testing.T, s *Run, out *bytes.Buffer) {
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
