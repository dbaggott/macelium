package component

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func one(t *testing.T, mac, repo *Entry) Compared {
	t.Helper()
	var m, r Inventory
	if mac != nil {
		m = Inventory{*mac}
	}
	if repo != nil {
		r = Inventory{*repo}
	}
	got := Compare(m, r)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	return got[0]
}

// R7 and R8 of https://github.com/dbaggott/macelium/issues/176.
func TestCompareReconcilesByOneTable(t *testing.T) {
	local, ignored := &Exception{As: AsLocal, Value: "2"}, &Exception{As: AsIgnored}
	for _, tt := range []struct {
		name       string
		mac, repo  *Entry
		difference Difference
		treatment  Treatment
		reconciled bool
	}{
		{"none, match", &Entry{Value: "1"}, &Entry{Value: "1"}, Same, AsShared, true},
		{"none, both empty values", &Entry{}, &Entry{}, Same, AsShared, true},
		{"none, differ", &Entry{Value: "2"}, &Entry{Value: "1"}, Differs, AsShared, false},
		{"none, differ in what the values don't show", &Entry{Value: "1", Drifted: true}, &Entry{Value: "1"}, Differs, AsShared, false},
		{"none, only here", &Entry{Value: "1"}, nil, OnlyMac, "", false},
		{"none, only in the repo", nil, &Entry{Value: "1"}, OnlyRepo, AsShared, false},
		{"none, the repo deletes it", &Entry{Value: "1"}, &Entry{Deletes: true}, Differs, AsShared, false},
		{"none, the repo deletes what is gone", nil, &Entry{Deletes: true}, Same, AsShared, true},
		{"local, as recorded", &Entry{Value: "2", Exception: local}, &Entry{Value: "1"}, Differs, AsLocal, true},
		{"local, as recorded, only here", &Entry{Value: "2", Exception: local}, nil, OnlyMac, AsLocal, true},
		{"local, drifted", &Entry{Value: "3", Exception: local}, &Entry{Value: "1"}, Differs, AsLocal, false},
		{"local, drifted to the repo's", &Entry{Value: "1", Exception: local}, &Entry{Value: "1"}, Same, AsLocal, false},
		{"local, gone", &Entry{Absent: true, Exception: local}, nil, Same, AsLocal, false},
		{"ignored, match", &Entry{Value: "1", Exception: ignored}, &Entry{Value: "1"}, Same, AsIgnored, true},
		{"ignored, differ", &Entry{Value: "2", Exception: ignored}, &Entry{Value: "1"}, Differs, AsIgnored, true},
		{"ignored, only here", &Entry{Value: "1", Exception: ignored}, nil, OnlyMac, AsIgnored, true},
		{"ignored, only in the repo", &Entry{Absent: true, Exception: ignored}, &Entry{Value: "1"}, OnlyRepo, AsIgnored, true},
		{"a dependency, listed", &Entry{Value: "1", Dependency: true}, &Entry{Value: "1"}, Same, AsShared, true},
		{"a dependency, unlisted", &Entry{Value: "1", Dependency: true}, nil, OnlyMac, "", true},
	} {
		c := one(t, tt.mac, tt.repo)
		if c.Difference != tt.difference || c.Treatment() != tt.treatment || c.Reconciled != tt.reconciled {
			t.Errorf("%s: %s, %q, reconciled %v", tt.name, c.Difference, c.Treatment(), c.Reconciled)
		}
	}
}

func TestCompareAllowsOnlyWhatCanBeDoneAndSaysItsCost(t *testing.T) {
	record := Ignored{Key: "app:x"}
	local := &Exception{As: AsLocal, Value: "2"}
	const (
		follow, keep, recorded, ignore = "as is/follow the repo", "as is/local, with what it has now", "as is/its recorded local version", "as is/ignore"
		share, shareIgnore             = "this {machine}'s version/follow the repo", "this {machine}'s version/ignore"
		remove, removeIgnore           = "remove/follow the repo", "remove/ignore"
		removes, takeOver              = " [removes it from this {machine}]", " [Homebrew takes over a copy installed by hand]"
	)
	for _, tt := range []struct {
		name      string
		mac, repo *Entry
		want      []string
	}{
		{"a new package", &Entry{Value: "1", CanShare: true, CanKeep: true, Ignore: record}, nil,
			[]string{follow + removes, keep, ignore, share, shareIgnore}},
		{"a package another needs", &Entry{Value: "1", CanShare: true, NeededBy: []string{"x"}}, nil, []string{share}},
		{"a listed dependency another needs", &Entry{Value: "1", Dependency: true, NeededBy: []string{"x"}}, &Entry{Value: "1", CanRemove: true}, []string{follow, remove}},
		{"a listed dependency nothing needs", &Entry{Value: "1", Dependency: true}, &Entry{Value: "1", CanRemove: true}, []string{follow, remove}},
		{"an app installed by hand", &Entry{Value: "1", CanShare: true, CanKeep: true, Ignore: record, ByHand: true, Stays: true}, nil,
			[]string{keep + takeOver, ignore, share + takeOver, shareIgnore}},
		{"a missing package", nil, &Entry{Value: "1", CanRemove: true, Ignore: record}, []string{follow, ignore, remove, removeIgnore}},
		{"one whose ignore can't be recorded", nil, &Entry{Value: "1", CanRemove: true}, []string{follow, remove}},
		{"one that can't be installed", &Entry{Absent: true, CannotFollow: "held back"}, &Entry{Value: "1", CanRemove: true, Ignore: record},
			[]string{ignore, remove, removeIgnore}},
		{"a listed app with a copy installed by hand", &Entry{Value: "0", ByHand: true, Stays: true, Drifted: true}, &Entry{Value: "1", CanRemove: true, Ignore: record},
			[]string{follow + takeOver, ignore, removeIgnore}},
		{"the same, whose entry can't be left out", &Entry{Value: "0", ByHand: true, Stays: true, Drifted: true, Ignore: record}, &Entry{Value: "1", CanRemove: true},
			[]string{follow + takeOver, removeIgnore}},
		{"a file edited on both sides", &Entry{Value: "2", Changed: ChangedBoth, CanShare: true, CanMerge: true}, &Entry{Value: "1"},
			[]string{follow + " [loses edits on this {machine}]", share + " [loses edits in the state repo]", "merged/follow the repo"}},
		{"a file deleted here and changed in the repo", &Entry{Absent: true, Changed: ChangedBoth}, &Entry{Value: "1", CanRemove: true}, []string{follow, remove}},
		{"a file the repo deletes", &Entry{Value: "2", Changed: ChangedHereAtLeast, Stays: true}, &Entry{Deletes: true},
			[]string{follow + " [removes it from this {machine} loses edits on this {machine}]"}},
		{"a drifted local value", &Entry{Value: "3", CanShare: true, CanKeep: true, Stays: true, Exception: local}, &Entry{Value: "1"},
			[]string{follow, keep, recorded, share}},
		{"a drifted local value whose record can't be deleted", &Entry{Value: "3", CanShare: true, CanKeep: true, Exception: &Exception{As: AsLocal, Value: "2", Stuck: true}}, &Entry{Value: "1"},
			[]string{keep, recorded}},
		{"a local value at the repo's", &Entry{Value: "1", CanShare: true, Exception: local}, &Entry{Value: "1"}, []string{follow, recorded}},
		{"the same, with no way to write this Mac's", &Entry{Value: "1", Exception: local, CannotFollow: "no hook"}, &Entry{Value: "1"}, []string{follow}},
		{"an ignored package", &Entry{Absent: true, Ignore: record, Exception: &Exception{As: AsIgnored}}, &Entry{Value: "1", Ignore: record}, []string{follow, ignore}},
	} {
		var got []string
		for _, a := range one(t, tt.mac, tt.repo).Allowed {
			line := string(a.Repo) + "/" + string(a.Mac)
			if len(a.Costs) > 0 {
				line += " " + fmt.Sprint(a.Costs)
			}
			got = append(got, line)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s:\ngot\n%s\nwant\n%s", tt.name, strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
		}
	}
}
