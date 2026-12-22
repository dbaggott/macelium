package reconcile

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
)

// The wording of https://github.com/dbaggott/macelium/issues/201, with an
// answer for some of a group's items naming them and the rest, or counting
// them where their names don't fit.
func TestAGroupsAnswersSayWhatTheyDecide(t *testing.T) {
	for _, tt := range []struct {
		g      Group
		key    byte
		supply string
		// The words, with %s for what they decide.
		words string
	}{
		{OnlyMac, 'm', UpdatesMac, "Add %s to macelium-state"},
		{OnlyMac, 'l', UpdatesMac, "Keep %s on this machine only"},
		{ByHand, 'm', Installs, "Add %s to macelium-state, and let Homebrew manage them"},
		{ByHand, 'l', Installs, "Let Homebrew manage %s, on this machine only"},
		{ByHand, 'i', Installs, "Ignore %s on this machine"},
		{OnlyRepo, 'r', Installs, "Install %s"},
		{OnlyRepo, 'r', AddsToMac, "Add %s to this machine"},
		{OnlyRepo, 'r', UpdatesMac, "Update %s from macelium-state"},
		{OnlyRepo, 'i', Installs, "Ignore %s on this machine"},
		{Different, 'r', AddsToMac, "Update %s from macelium-state"},
		{Different, 'm', UpdatesMac, "Update %s in macelium-state from this machine"},
		{Jobs, 'r', UpdatesMac, "Run %s"},
	} {
		split := func(covered, rest []string) Split {
			return Split{Covered: covered, Rest: rest, One: "file", Many: "files"}
		}
		five := []string{"~/.a", "~/.b", "~/.c", "~/.d", "~/.e"}
		for _, of := range []struct {
			s     Split
			width int
			want  string
		}{
			{split(five[:2], nil), 200, fmt.Sprintf(tt.words, "both")},
			{split(five, nil), 200, fmt.Sprintf(tt.words, "all 5")},
			{split(five[:3], five[3:]), 200, fmt.Sprintf(tt.words, "~/.a, ~/.b and ~/.c") + ", then decide ~/.d and ~/.e"},
			{split(five[:3], five[3:]), 40, fmt.Sprintf(tt.words, "3 files") + ", then decide the rest"},
			{split(five[:1], five[1:2]), 80, strings.Replace(fmt.Sprintf(tt.words, "~/.a"), "manage them", "manage it", 1) + ", then decide ~/.b"},
		} {
			if got := tt.g.GroupLabel(tt.key, "macelium-state", of.s, tt.supply, of.width); got != of.want {
				t.Errorf("%q, want %q", got, of.want)
			}
		}
	}
}

func TestTheListsAnswers(t *testing.T) {
	for _, tt := range []struct {
		g      Group
		supply string
		want   string
	}{
		{OnlyMac, UpdatesMac, "m add to state, l this machine only, u uninstall, s skip for now"},
		{OnlyRepo, Installs, "r install, i ignore, m remove from state, s skip for now"},
		{OnlyRepo, UpdatesMac, "r update this machine, i ignore, m remove from state, s skip for now"},
		{Different, UpdatesMac, "r update this machine, m update state, l this machine only, s skip for now"},
	} {
		var got []string
		for _, a := range tt.g.RowAnswers("state", tt.supply) {
			got = append(got, string(a.Key)+" "+a.Label)
		}
		if got := strings.Join(got, ", "); got != tt.want {
			t.Errorf("%q, want %q", got, tt.want)
		}
	}
}

func TestHowThisMacGetsWhatItLacks(t *testing.T) {
	listed := &component.Entry{Value: "1"}
	pkg := compared(component.Item{Noun: component.Package}, nil, listed)
	tool := compared(component.Item{Noun: component.Tool}, nil, listed)
	file := compared(component.Item{Noun: component.File, Target: "/home/.zshrc"}, nil, listed)
	setting := compared(component.Item{Noun: component.Setting}, nil, listed)
	for _, tt := range []struct {
		items []component.Item
		want  string
	}{
		{[]component.Item{pkg, tool}, Installs}, {[]component.Item{file, file}, AddsToMac},
		{[]component.Item{setting, setting}, UpdatesMac}, {[]component.Item{file, setting}, UpdatesMac},
		{[]component.Item{{Kind: component.Pending}}, UpdatesMac},
	} {
		if got := Supply(tt.items); got != tt.want {
			t.Errorf("%v: %q, want %q", tt.items, got, tt.want)
		}
	}
}

func TestEachItemIsInOneGroupWithTheAnswersItAllows(t *testing.T) {
	ignore := component.Ignored{Key: "x"}
	here := component.Entry{Value: "installed", CanShare: true, CanKeep: true, Ignore: ignore}
	with := func(change func(*component.Entry)) *component.Entry { e := here; change(&e); return &e }
	listed := &component.Entry{Value: "installed", CanRemove: true, Ignore: ignore}
	unlisted := component.Item{Kind: component.Unlisted, Noun: component.Package}
	pkg, setting := component.Item{Kind: component.Missing, Noun: component.Package}, component.Item{Kind: component.Modified, Noun: component.Setting}
	self, selfMissing, removes, alone := unlisted, pkg, unlisted, unlisted
	selfPin := component.Item{Kind: component.Modified, Key: "brew:formula-pin:" + Self}
	self.Key, selfMissing.Key, removes.AdoptAlone, alone.Alone = "brew:formula:"+Self, "brew:formula:macelium", true, true
	differs := &component.Entry{Value: "2"}
	for _, tt := range []struct {
		name    string
		item    component.Item
		group   Group
		allowed string
		start   byte
		all     string
	}{
		{"a package", compared(unlisted, &here, nil), OnlyMac, "smlu", 'm', "ml"},
		{"a formula something needs", compared(unlisted, with(func(e *component.Entry) { e.NeededBy = []string{"y"} }), nil), OnlyMac, "sml", 'm', "ml"},
		{"an App Store app", compared(unlisted, with(func(e *component.Entry) { e.Stays = true }), nil), OnlyMac, "sml", 'm', "ml"},
		{"one that can't be shared", compared(unlisted, with(func(e *component.Entry) { e.CanShare = false }), nil), OnlyMac, "slu", 's', "l"},
		{"one whose sharing removes something", compared(removes, &here, nil), OnlyMac, "smlu", 's', "l"},
		{"macelium", compared(self, &here, nil), OnlyMac, "m", 'm', "m"},
		{"macelium, missing", compared(selfMissing, nil, listed), OnlyRepo, "r", 'r', "r"},
		{"macelium's pin", compared(selfPin, &here, differs), Different, "r", 'r', "rm"},
		{"an app installed by hand", compared(unlisted, with(func(e *component.Entry) { e.ByHand, e.Stays = true, true }), nil), ByHand, "smli", 'm', "mli"},
		{"a missing package", compared(pkg, nil, listed), OnlyRepo, "srim", 'r', "ri"},
		{"a listed app installed by hand", compared(pkg, &component.Entry{ByHand: true, Stays: true, Drifted: true, Ignore: ignore}, listed), OnlyRepo, "srim", 'r', "ri"},
		{"a setting", compared(setting, &here, differs), Different, "srml", 's', "rm"},
		{"a file", compared(component.Item{Kind: component.Modified, Target: "/home/.zshrc", LocalFile: "~/.zshrc.local"}, &here, &component.Entry{Value: "2", Ignore: ignore}), Different, "srml", 's', "rm"},
		{"a service not started", compared(pkg, &component.Entry{Drifted: true, Stays: true}, listed), Different, "sr", 's', "r"},
		{"one saved for this machine only", compared(setting, with(func(e *component.Entry) { e.Exception = &component.Exception{As: component.AsLocal, Value: "3"} }), differs), Alone, "", 0, ""},
		{"one to ask about alone", compared(alone, &here, nil), Alone, "", 0, ""},
		{"a stale config", component.Item{Kind: component.Modified, Prompts: true}, Alone, "", 0, ""},
		{"a job", component.Item{Kind: component.Pending}, Jobs, "sr", 'r', "r"},
	} {
		if g := GroupOf(tt.item); g != tt.group {
			t.Errorf("%s: group %d, want %d", tt.name, g, tt.group)
			continue
		}
		if tt.group == Alone {
			continue
		}
		if allowed, start := tt.group.Row(tt.item); allowed != tt.allowed || start != tt.start {
			t.Errorf("%s: allows %q from %c, want %q from %c", tt.name, allowed, start, tt.allowed, tt.start)
		}
		if all := tt.group.GroupAnswers([]component.Item{tt.item}); !slices.Equal(all, []byte(tt.all)) {
			t.Errorf("%s: the group answers %q, want %q", tt.name, all, tt.all)
		}
	}
}

func TestKeepingTheChangedVersionOfEachFile(t *testing.T) {
	file := func(changed component.Changed, canShare bool) component.Item {
		return compared(component.Item{Kind: component.Modified, Target: "/home/.f"},
			&component.Entry{Value: "1", Changed: changed, CanShare: canShare}, &component.Entry{Value: "2", Ignore: component.Ignored{Key: "x"}})
	}
	here, there, both := file(component.ChangedHere, true), file(component.ChangedInRepo, false), file(component.ChangedBoth, true)
	unknown, unsure := file(component.ChangedUnknown, false), file(component.ChangedHereAtLeast, true)
	// One edited here that can't be saved in the state repo.
	stuck := file(component.ChangedHere, false)
	for _, tt := range []struct {
		name  string
		items []component.Item
		keys  string
	}{
		{"one each way", []component.Item{here, there}, "k"},
		{"one each way, and others", []component.Item{here, there, both, unknown}, "k"},
		{"all edited here", []component.Item{here, here}, "rm"},
		{"all changed in the state repo", []component.Item{there, there}, "r"},
		{"none changed there alone", []component.Item{here, both}, "rm"},
		{"all edited on both sides", []component.Item{both, both}, ""},
		{"one each way, the one here stuck", []component.Item{stuck, there}, "k"},
		{"all edited here, one stuck", []component.Item{stuck, here}, "rm"},
		{"all edited here and stuck", []component.Item{stuck, stuck}, "r"},
	} {
		if got := Different.GroupAnswers(tt.items); string(got) != tt.keys {
			t.Errorf("%s: the group answers %q, want %q", tt.name, got, tt.keys)
		}
	}
	for _, tt := range []struct {
		item component.Item
		key  byte
	}{{here, 'm'}, {there, 'r'}, {both, 0}, {unknown, 0}, {unsure, 0}, {stuck, 0}} {
		d, ok := Covers(tt.item, Changed)
		if ok != (tt.key != 0) || ok && Key(d) != tt.key {
			t.Errorf("%+v: decides %+v, %v, want %q", tt.item.Compared.Mac, d.Outcome, ok, tt.key)
		}
	}
	if d, ok := Covers(both, skip); !ok || !d.Undecided() {
		t.Error("skipping the group asks about a file edited on both sides")
	}
	split := func(covered, rest []string) Split {
		return Split{Covered: covered, Rest: rest, One: "file", Many: "files"}
	}
	for _, tt := range []struct {
		inRepo, onMac int
		s             Split
		want          string
	}{
		{2, 1, split([]string{"~/.a", "~/.b", "~/.c"}, nil), "Update each from the side that changed: 2 in state, 1 on this machine"},
		{0, 1, split([]string{"~/.ssh/config"}, []string{"~/.zshrc"}), "Update ~/.ssh/config from state, then decide ~/.zshrc"},
		{1, 0, split([]string{"~/.a"}, []string{"~/.b"}), "Update ~/.a in state from this machine, then decide ~/.b"},
		{2, 1, split([]string{"~/.a", "~/.b", "~/.c"}, []string{"~/.d"}), "Update each from the side that changed: 2 in state, 1 on this machine, then decide ~/.d"},
	} {
		if got := ChangedLabel("state", tt.inRepo, tt.onMac, tt.s, 200); got != tt.want {
			t.Errorf("%q, want %q", got, tt.want)
		}
	}
}
