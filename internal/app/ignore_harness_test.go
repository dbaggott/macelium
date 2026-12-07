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
)

// ignorableComponent is a test component, in the Homebrew section, which
// finds items each time it checks, adopting none of them.
type ignorableComponent struct {
	overrideComponent
	items []component.Item
}

func (*ignorableComponent) Name() string { return "brew" }

func (c *ignorableComponent) Check(*component.Env, bool) {
	c.check = component.Check{Name: "brew"}
	c.check.Found(slices.Clone(c.items))
}

// newApp is an app this Mac has and nothing lists.
func newApp(name string) component.Item {
	return component.Item{
		Component: "brew", Kind: component.Unlisted, Key: "brew:app:" + name, Summary: "app " + name, Noun: component.App,
		Ignored:     component.Ignored{Key: "app:com.example." + name, Name: name},
		Resolutions: []component.Resolution{component.AdoptAll, component.AdoptLocal},
	}
}

// newSetting is a changed macOS setting no list declares, which offers no
// Ignore.
func newSetting() component.Item {
	return component.Item{
		Component: "brew", Kind: component.Unlisted, Key: "macos:com.example:k", Summary: "Example setting", Noun: component.Setting,
		Resolutions: []component.Resolution{component.AdoptAll, component.AdoptLocal},
	}
}

// missingPackage is a package the state repo lists and this Mac lacks.
func missingPackage(name string) component.Item {
	return component.Item{
		Component: "brew", Kind: component.Missing, Key: "brew:formula:" + name, Summary: "Formula " + name, Noun: component.Package,
		Resolutions: []component.Resolution{component.AdoptAll, component.AdoptLocal, component.Restore},
	}
}

// ignoreSession is harnessSession with its checks run over items alone.
func ignoreSession(t *testing.T, items ...component.Item) (*Session, *bytes.Buffer) {
	t.Helper()
	s, out := harnessSession(t)
	s.components = []component.Component{&ignorableComponent{items: items}}
	s.findCheckout()
	s.runChecks(true, component.Machine)
	return s, out
}

// choicesByKey decides the session's sections with answers, and returns the
// choice made for each item.
func choicesByKey(t *testing.T, s *Session, out *bytes.Buffer, answers ...string) ([]decision, map[string]component.Resolution) {
	t.Helper()
	overrideAnswers(s, out, answers...)
	decisions, _, ok := s.decide(sections(s.triageEntries()))
	if !ok {
		t.Fatalf("no decisions\n%s", out)
	}
	byKey := map[string]component.Resolution{}
	for _, d := range decisions {
		byKey[d.item.Key] = d.choice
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
	want := "  m) Add this app to state\n  l) Add this app to Brewfile.local (this Mac only)\n  i) Ignore this app on this Mac\n  s) Skip for now\n"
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
	s.printReady(decisions, nil, nil)
	if !strings.Contains(out.String(), "  Ignore on this Mac\n    brew: app One\n") {
		t.Errorf("summary:\n%s", out)
	}
	if status := s.execute(decisions, false); status != 0 {
		t.Fatalf("status %d\n%s", status, out)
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
	if entries := s.triageEntries(); len(entries) != 0 {
		t.Errorf("triage has %+v", entries)
	}
}

func TestSkippingOrDecliningTheGoAheadRecordsNothing(t *testing.T) {
	for _, answers := range [][]string{{"e", "s"}, {"e", "i", "n"}} {
		s, out := ignoreSession(t, newApp("One"))
		overrideAnswers(s, out, answers...)
		if _, status, ok := s.triage(s.triageEntries(), nil); ok || status != 0 {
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
	if byKey["brew:app:One"] != component.Ignore || byKey["brew:app:Two"] != component.Ignore {
		t.Errorf("choices %v", byKey)
	}

	s, out = ignoreSession(t, newApp("One"), missingPackage("wget"), newApp("Two"))
	_, byKey = choicesByKey(t, s, out, "i", "s")
	if want := "  i) Ignore 2 Homebrew items on this Mac, and go through the other 1\n"; !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
	if byKey["brew:app:One"] != component.Ignore || byKey["brew:app:Two"] != component.Ignore || byKey["brew:formula:wget"] != component.Skip {
		t.Errorf("choices %v", byKey)
	}
}

// An item that is only ignorable, and one to ask about alone.
func TestTheBulkIgnoreLeavesOutAnItemAskedAboutAlone(t *testing.T) {
	one, two, alone := newApp("One"), newApp("Two"), newApp("Alone")
	one.Resolutions, two.Resolutions, alone.Alone = nil, nil, true
	s, out := ignoreSession(t, one, two, alone)
	_, byKey := choicesByKey(t, s, out, "i", "s")
	if strings.Count(out.String(), "(asked on its own)") != 1 || !strings.Contains(out.String(), "app Alone (asked on its own)") {
		t.Errorf("list:\n%s", out)
	}
	if byKey["brew:app:Alone"] != component.Skip || byKey["brew:app:One"] != component.Ignore {
		t.Errorf("choices %v", byKey)
	}
}

// A bulk adoption of new items and others keeps "Update".
func TestABulkAdoptionOfMoreThanNewItemsUpdates(t *testing.T) {
	changed := missingPackage("pinned")
	changed.Kind = component.Modified
	s, out := ignoreSession(t, newApp("One"), changed)
	choicesByKey(t, s, out, "m")
	if want := "  m) Update all 2 Homebrew items in state from this Mac\n"; !strings.Contains(out.String(), want) {
		t.Errorf("triage lacks %q:\n%s", want, out)
	}
}

func TestASettingIsAddedToMacosLocalSh(t *testing.T) {
	item := newApp("One")
	item.Noun = component.Setting
	if got := itemChoiceLabel(entry{&ignorableComponent{}, item}, component.AdoptLocal, "state"); got != "Add this setting to macos.local.sh (this Mac only)" {
		t.Error(got)
	}
}

func TestInstallEverythingSkipsANewItemWithoutAsking(t *testing.T) {
	s, out := ignoreSession(t, newApp("One"), newSetting(), missingPackage("wget"))
	overrideAnswers(s, out)
	decisions, _, ok := s.installEverything(sections(s.triageEntries()))
	if !ok || len(decisions) != 3 || decisions[0].choice != component.Skip || decisions[1].choice != component.Skip || decisions[2].choice != component.Restore {
		t.Errorf("ok %v, decisions %+v\n%s", ok, decisions, out)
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
