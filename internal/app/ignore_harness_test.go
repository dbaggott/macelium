//go:build harness

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// ignorableComponent is a test component, in the Homebrew section, which
// finds items each time it checks, less what this Mac ignores.
type ignorableComponent struct {
	bothComponent
	found []foundItem
}

// foundItem is an item as each side has it.
type foundItem struct {
	mac, repo *component.Entry
	item      component.Item
}

func (*ignorableComponent) Name() string { return "brew" }

func (c *ignorableComponent) Check(env *component.Env, _ bool) {
	c.check = component.Check{Name: "brew"}
	recorded, _ := ignored.Keys(env.Home)
	var mac, repo component.Inventory
	var shown []component.Shown
	for _, f := range c.found {
		if f.mac != nil {
			m := *f.mac
			if slices.Contains(recorded, m.Ignore.Key) {
				m.Exception = &component.Exception{As: component.AsIgnored}
			}
			mac = append(mac, m)
		}
		if f.repo != nil {
			repo = append(repo, *f.repo)
		}
		shown = append(shown, component.Shown{ID: f.item.Key, Item: f.item})
	}
	c.check.Compare(mac, repo, nil, shown)
}

func (*ignorableComponent) Record(x component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	_, err := ignored.Settle(x.History(), env.Home, decisions)
	return nil, nil, err
}

// newApp is an app installed by hand that nothing lists.
func newApp(name string) foundItem {
	key := "brew:app:" + name
	return foundItem{
		mac:  &component.Entry{ID: key, ByHand: true, Stays: true, CanShare: true, CanKeep: true, Ignore: component.Ignored{Key: "app:com.example." + name, Name: name}},
		item: component.Item{Component: "brew", Kind: component.Unlisted, Key: key, Summary: "app " + name, Noun: component.App},
	}
}

// missingPackage is a package the state repo lists and this Mac lacks.
func missingPackage(name string) foundItem {
	key := "brew:formula:" + name
	return foundItem{
		repo: &component.Entry{ID: key, CanRemove: true, Ignore: ignored.Entry("brew", name)},
		item: component.Item{Component: "brew", Kind: component.Missing, Key: key, Summary: "Formula " + name, Noun: component.Package},
	}
}

// ignoreSession is harnessSession with its checks run over found alone.
func ignoreSession(t *testing.T, found ...foundItem) (*Run, *bytes.Buffer) {
	t.Helper()
	s, out := harnessSession(t)
	s.components = []component.Component{&ignorableComponent{found: found}}
	s.findCheckout()
	s.runChecks(true, component.Machine)
	return s, out
}

// choicesByKey decides the session's sections with answers, and returns the
// decisions, and the letter of the choice made for each item.
func choicesByKey(t *testing.T, s *Run, out *bytes.Buffer, answers ...string) ([]component.Decision, map[string]string) {
	t.Helper()
	menuAnswers(s, out, answers...)
	decisions, ok := s.decide(sections(s.triageItems()))
	if !ok {
		t.Fatalf("no decisions\n%s", out)
	}
	byKey := map[string]string{}
	for _, d := range decisions {
		byKey[d.Key] = string(reconcile.Key(d))
	}
	return decisions, byKey
}

func recordText(t *testing.T, s *Run) string {
	t.Helper()
	text, err := component.ReadText(ignored.File(s.home))
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestIgnoringAnItemRecordsItAndLeavesItOut(t *testing.T) {
	s, out := ignoreSession(t, newApp("One"))
	decisions, _ := choicesByKey(t, s, out, "i")
	want := "  m) Add to state, and let Homebrew manage it\n  l) Let Homebrew manage it, on this machine only\n  i) Ignore on this machine\n  s) Skip for now\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if text := recordText(t, s); text != "" {
		t.Errorf("recorded before the decisions were carried out: %q", text)
	}
	out.Reset()
	s.printReady(decisions)
	if !strings.Contains(out.String(), "  Ignore on this machine\n    brew: app One\n") {
		t.Errorf("summary:\n%s", out)
	}
	if !s.carryOut(decisions) {
		t.Fatalf("stopped\n%s", out)
	}
	if text := recordText(t, s); text != "app:com.example.One\tOne\n" {
		t.Errorf("record %q", text)
	}
	if info, err := os.Stat(ignored.File(s.home)); err != nil || info.Mode().Perm() != component.LocalFileMode {
		t.Errorf("record's mode: %v, %v", info, err)
	}

	out.Reset()
	if status := s.Diff(); status != 0 || strings.Contains(out.String(), "app One") {
		t.Errorf("diff: status %d\n%s", status, out)
	}
	out.Reset()
	if status := s.ScheduledCheck(false); status != 0 || !regexp.MustCompile(` brew=clean tended=\S+ notified=no`).MatchString(out.String()) {
		t.Errorf("scheduled-check: status %d\n%s", status, out)
	}
	// What resolve goes through.
	s.unattended = false
	s.runChecks(true, component.Machine)
	if items := s.triageItems(); len(items) != 0 {
		t.Errorf("triage has %+v", items)
	}
}

// Skipping every item passes on decisions with none decided, and declining
// the go-ahead stops the run: neither records anything.
func TestSkippingOrDecliningTheGoAheadRecordsNothing(t *testing.T) {
	for _, answers := range [][]string{{"s"}, {"i", "n"}} {
		s, out := ignoreSession(t, newApp("One"))
		menuAnswers(s, out, answers...)
		decisions, status, ok := reconciled(s)
		skipped := answers[0] == "s"
		if ok != skipped || status != 0 || slices.ContainsFunc(decisions, decided) {
			t.Errorf("%v: status %d, ok %v, decisions %+v\n%s", answers, status, ok, decisions, out)
		}
		if !skipped && !strings.Contains(out.String(), "No changes made.") {
			t.Errorf("%v:\n%s", answers, out)
		}
		if _, err := os.Stat(ignored.File(s.home)); err == nil {
			t.Errorf("%v: recorded %q", answers, recordText(t, s))
		}
	}
}

// Ignoring one group leaves the other to its own question, and an item to ask
// about alone to its own.
func TestIgnoringAGroupDecidesNothingElse(t *testing.T) {
	alone := newApp("Alone")
	alone.item.Alone = true
	s, out := ignoreSession(t, newApp("One"), missingPackage("wget"), alone, newApp("Two"))
	_, byKey := choicesByKey(t, s, out, "i", "r", "s")
	for _, want := range []string{"\nApps you installed yourself (2)\n", "  i) Ignore both on this machine\n", "\nIn state, not on this machine (1)\n", "\n  1.   app Alone (asked on its own)\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("triage lacks %q:\n%s", want, out)
		}
	}
	if byKey["brew:app:One"] != "i" || byKey["brew:app:Two"] != "i" || byKey["brew:formula:wget"] != "r" || byKey["brew:app:Alone"] != "s" {
		t.Errorf("choices %v", byKey)
	}
}

// The Homebrew and macOS checks fail on a record that can't be read, whether
// or not the state repo has anything for them.
func TestAnUnreadableRecordFailsTheChecks(t *testing.T) {
	s, _ := harnessSession(t)
	if err := os.MkdirAll(filepath.Join(ignored.File(s.home), "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.components = []component.Component{brew.New(), macos.New()}
	s.runChecks(true, component.Machine)
	if s.diffStatus() != 1 {
		t.Errorf("status %d", s.diffStatus())
	}
	for _, check := range s.checkTable() {
		if check.Result != component.Error || !strings.HasPrefix(check.Detail, "couldn't read what this machine ignores: ") {
			t.Errorf("check %+v", check)
		}
	}
}
