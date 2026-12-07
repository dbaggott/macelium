package reconcile

import (
	"slices"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
)

// The wording of https://github.com/dbaggott/macelium/issues/182.
func TestAGroupsAnswersSayWhatTheyDecide(t *testing.T) {
	for _, tt := range []struct {
		g        Group
		key      byte
		n, total int
		settings bool
		want     string
	}{
		{OnlyMac, 'm', 12, 12, false, "Add all 12 to macelium-state"},
		{OnlyMac, 'm', 10, 12, false, "Add 10 to macelium-state, and go through the other 2"},
		{OnlyMac, 'l', 12, 12, false, "Keep all 12 on this Mac only"},
		{ByHand, 'm', 4, 4, false, "Add all 4 to macelium-state, and let Homebrew manage them"},
		{ByHand, 'm', 1, 1, false, "Add it to macelium-state, and let Homebrew manage it"},
		{ByHand, 'l', 4, 4, false, "Let Homebrew manage all 4, on this Mac only"},
		{ByHand, 'i', 4, 4, false, "Ignore all 4 on this Mac"},
		{OnlyRepo, 'r', 5, 5, false, "Install all 5"},
		{OnlyRepo, 'r', 5, 5, true, "Update all 5 on this Mac from macelium-state"},
		{OnlyRepo, 'i', 5, 5, false, "Ignore all 5 on this Mac"},
		{Different, 'r', 2, 2, false, "Update both on this Mac from macelium-state"},
		{Different, 'm', 2, 2, false, "Update both in macelium-state from this Mac"},
		{Jobs, 'r', 3, 3, false, "Run all 3"},
	} {
		if got := tt.g.GroupLabel(tt.key, "macelium-state", tt.n, tt.total, tt.settings); got != tt.want {
			t.Errorf("%q, want %q", got, tt.want)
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
		{"a service not started", compared(pkg, &component.Entry{Drifted: true, Stays: true}, listed), Different, "sr", 's', "r"},
		{"one saved for this Mac only", compared(setting, with(func(e *component.Entry) { e.Exception = &component.Exception{As: component.AsLocal, Value: "3"} }), differs), Alone, "", 0, ""},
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
