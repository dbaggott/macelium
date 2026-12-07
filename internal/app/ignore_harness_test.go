//go:build harness

package app

import (
	"bytes"
	"os"
	"path/filepath"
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
	overrideComponent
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

func (*ignorableComponent) Record(_ component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	_, err := ignored.Settle(env.Home, decisions)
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
func ignoreSession(t *testing.T, found ...foundItem) (*Session, *bytes.Buffer) {
	t.Helper()
	s, out := harnessSession(t)
	s.components = []component.Component{&ignorableComponent{found: found}}
	s.findCheckout()
	s.runChecks(true, component.Machine)
	return s, out
}

// choicesByKey decides the session's sections with answers, and returns the
// decisions, and the letter of the choice made for each item.
func choicesByKey(t *testing.T, s *Session, out *bytes.Buffer, answers ...string) ([]component.Decision, map[string]string) {
	t.Helper()
	overrideAnswers(s, out, answers...)
	decisions, _, ok := s.decide(sections(s.triageItems()))
	if !ok {
		t.Fatalf("no decisions\n%s", out)
	}
	byKey := map[string]string{}
	for _, d := range decisions {
		byKey[d.Key] = string(reconcile.Key(d))
	}
	return decisions, byKey
}

func recordText(t *testing.T, s *Session) string {
	t.Helper()
	text, err := component.ReadText(ignored.File(s.home))
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestIgnoringAnItemRecordsItAndLeavesItOut(t *testing.T) {
	s, out := ignoreSession(t, newApp("One"))
	decisions, _ := choicesByKey(t, s, out, "e", "i")
	want := "  m) Add this app to state, and let Homebrew manage it\n  l) Let Homebrew manage this app, on this Mac only\n  i) Ignore this app on this Mac\n  s) Skip for now\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if strings.Contains(out.String(), "Ignore this Homebrew item") {
		t.Errorf("a bulk Ignore of one item:\n%s", out)
	}
	if text := recordText(t, s); text != "" {
		t.Errorf("recorded before the decisions were carried out: %q", text)
	}
	out.Reset()
	s.printReady(decisions)
	if !strings.Contains(out.String(), "  Ignore on this Mac\n    brew: app One\n") {
		t.Errorf("summary:\n%s", out)
	}
	if !s.execute(decisions) {
		t.Fatalf("stopped\n%s", out)
	}
	if text := recordText(t, s); text != "app:com.example.One\tOne\n" {
		t.Errorf("record %q", text)
	}
	if info, err := os.Stat(ignored.File(s.home)); err != nil || info.Mode().Perm() != component.OverlayMode {
		t.Errorf("record's mode: %v, %v", info, err)
	}

	out.Reset()
	if status := s.Plan(false); status != 0 || strings.Contains(out.String(), "app One") {
		t.Errorf("plan: status %d\n%s", status, out)
	}
	out.Reset()
	if status := s.Plan(true); status != 0 || !strings.Contains(out.String(), " brew=clean notified=no") {
		t.Errorf("plan --notify: status %d\n%s", status, out)
	}
	// What apply goes through.
	s.unattended = false
	s.runChecks(true, component.Machine)
	if items := s.triageItems(); len(items) != 0 {
		t.Errorf("triage has %+v", items)
	}
}

func TestSkippingOrDecliningTheGoAheadRecordsNothing(t *testing.T) {
	for _, answers := range [][]string{{"e", "s"}, {"e", "i", "n"}} {
		s, out := ignoreSession(t, newApp("One"))
		overrideAnswers(s, out, answers...)
		if _, status, ok := s.triage(); ok || status != 0 {
			t.Errorf("%v: status %d, ok %v\n%s", answers, status, ok, out)
		}
		if !strings.Contains(out.String(), "No changes made.") {
			t.Errorf("%v:\n%s", answers, out)
		}
		if _, err := os.Stat(ignored.File(s.home)); err == nil {
			t.Errorf("%v: recorded %q", answers, recordText(t, s))
		}
	}
}

func TestTheBulkIgnoreDecidesOnlyTheNewItems(t *testing.T) {
	s, out := ignoreSession(t, newApp("One"), newApp("Two"))
	_, byKey := choicesByKey(t, s, out, "i")
	want := "  m) Add all 2 Homebrew items to state\n  i) Ignore all 2 Homebrew items on this Mac\n  e) Decide each separately\n"
	if !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if byKey["brew:app:One"] != "i" || byKey["brew:app:Two"] != "i" {
		t.Errorf("choices %v", byKey)
	}

	s, out = ignoreSession(t, newApp("One"), missingPackage("wget"), newApp("Two"))
	_, byKey = choicesByKey(t, s, out, "i", "s")
	if want := "  i) Ignore 2 Homebrew items on this Mac, and go through the other 1\n"; !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if byKey["brew:app:One"] != "i" || byKey["brew:app:Two"] != "i" || byKey["brew:formula:wget"] != "s" {
		t.Errorf("choices %v", byKey)
	}
}

// An item that is only ignorable, and one to ask about alone.
func TestTheBulkIgnoreLeavesOutAnItemAskedAboutAlone(t *testing.T) {
	one, two, alone := newApp("One"), newApp("Two"), newApp("Alone")
	one.mac.CanShare, two.mac.CanShare, alone.item.Alone = false, false, true
	s, out := ignoreSession(t, one, two, alone)
	_, byKey := choicesByKey(t, s, out, "i", "s")
	if strings.Count(out.String(), "(asked on its own)") != 1 || !strings.Contains(out.String(), "app Alone (asked on its own)") {
		t.Errorf("list:\n%s", out)
	}
	if byKey["brew:app:Alone"] != "s" || byKey["brew:app:One"] != "i" {
		t.Errorf("choices %v", byKey)
	}
}

// A bulk adoption of new items and others keeps "Update".
func TestABulkAdoptionOfMoreThanNewItemsUpdates(t *testing.T) {
	changed := missingPackage("pinned")
	changed.item.Kind = component.Modified
	changed.mac = &component.Entry{ID: changed.item.Key, Drifted: true, CanShare: true}
	s, out := ignoreSession(t, newApp("One"), changed)
	choicesByKey(t, s, out, "m")
	if want := "  m) Update all 2 Homebrew items in state from this Mac\n"; !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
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
	if s.planStatus() != 1 {
		t.Errorf("status %d", s.planStatus())
	}
	for _, check := range s.checkTable() {
		if check.Result != component.Error || !strings.HasPrefix(check.Detail, "couldn't read what this Mac ignores: ") {
			t.Errorf("check %+v", check)
		}
	}
}
