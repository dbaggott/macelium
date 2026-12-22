package reconcile

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/wording"
)

// The tests expect a Mac's wording, whatever they run on.
func init() { wording.SetMachine("Mac") }

// compared returns the item as comparing the two entries finds it.
func compared(item component.Item, mac, repo *component.Entry) component.Item {
	var m, r component.Inventory
	if mac != nil {
		m = component.Inventory{*mac}
	}
	if repo != nil {
		r = component.Inventory{*repo}
	}
	item.Compared = &component.Compare(m, r)[0]
	return item
}

// Every mix of what Compare can say of an item.
func TestOnlyWhatCompareAllowsIsOffered(t *testing.T) {
	bits := func(n, bit int) bool { return n&(1<<bit) != 0 }
	ignore := component.Ignored{Key: "brew:x"}
	offered := 0
	for n := range 1 << 12 {
		mac := &component.Entry{Value: "1", Absent: bits(n, 0), CanShare: bits(n, 1), CanKeep: bits(n, 2), CanMerge: bits(n, 3), ByHand: bits(n, 4), Stays: bits(n, 5)}
		if bits(n, 6) {
			mac.Exception = &component.Exception{As: component.AsLocal, Value: "3", Stuck: bits(n, 7)}
		}
		if bits(n, 8) {
			mac.Ignore = ignore
		}
		if bits(n, 9) {
			mac.CannotFollow = "it can't be"
		}
		var repo *component.Entry
		if bits(n, 10) {
			repo = &component.Entry{Value: "2", CanRemove: bits(n, 11), Ignore: mac.Ignore}
		}
		for _, item := range []component.Item{
			{Kind: component.Missing, Noun: component.Package}, {Kind: component.Modified, Noun: component.Setting, Current: "1"},
			{Kind: component.Unlisted, Noun: component.App, Replace: "Replace it", AddedQuestion: "Replace?"}, {Kind: component.Missing, Question: "Replace?", Replace: "Replace it"},
		} {
			item = compared(item, mac, repo)
			choices := Offers(item)
			keys := map[byte]bool{}
			for i, d := range choices {
				if d.Undecided() != (i == len(choices)-1) {
					t.Fatalf("%+v: undecided is choice %d of %d", item, i, len(choices))
				}
				if key := Key(d); keys[key] {
					t.Fatalf("%+v %+v: two choices under %c", item, item.Compared, key)
				} else {
					keys[key] = true
				}
				_, more, _ := OnceAdded(d)
				for _, d := range append(more, d) {
					if !d.Undecided() && !item.Compared.Allows(d.Outcome.Repo, d.Outcome.Mac) {
						t.Fatalf("%+v offers %+v", item.Compared, d.Outcome)
					}
					if !d.Undecided() {
						offered++
					}
				}
			}
		}
	}
	if offered == 0 {
		t.Error("nothing was offered")
	}
}

// The wording of https://github.com/dbaggott/macelium/issues/201: each
// choice's letter and words, and the summary's headings for it.
func TestEachOutcomesWordsAndHeadings(t *testing.T) {
	ignore := component.Ignored{Key: "x"}
	here := component.Entry{Value: "installed", CanShare: true, CanKeep: true, Ignore: ignore}
	byHand := component.Entry{Value: "installed", CanShare: true, CanKeep: true, Ignore: ignore, ByHand: true, Stays: true}
	listed := &component.Entry{Value: "installed", CanRemove: true, Ignore: ignore}
	local := &component.Entry{Absent: true, Exception: &component.Exception{As: component.AsLocal, Value: "installed"}}
	pkg := component.Item{Noun: component.Package, Source: "/home/Brewfile.local"}
	unlisted, app := pkg, component.Item{Kind: component.Unlisted, Noun: component.App}
	unlisted.Kind = component.Unlisted
	replacing := component.Item{Noun: component.App, Question: "Replace it?", Replace: "Replace it with Homebrew's 2.0"}
	setting := component.Item{Noun: component.Setting, Current: "64", Declared: "48", Source: "/home/macos.local.sh", InsteadOf: &component.SharedValue{Shared: "36", Source: "/state/macos.sh"}}
	speed := &component.Entry{Value: "64", CanShare: true, CanKeep: true, Stays: true, Exception: &component.Exception{As: component.AsLocal, Value: "48"}}
	long := setting
	long.Current, long.Declared, long.InsteadOf = strings.Repeat("6", 60), strings.Repeat("4", 60), &component.SharedValue{Shared: strings.Repeat("3", 60)}
	both := pkg
	both.InsteadOf = &component.SharedValue{Shared: "listed"}
	pin := component.Item{Kind: component.Modified, Noun: component.Package, Current: "not pinned", Declared: "pin: true"}
	tool := component.Item{Noun: component.Tool, Current: "not installed", Declared: "20", InsteadOf: &component.SharedValue{Shared: "22"}}
	file := component.Item{Target: "/home/.zshrc"}
	edited := &component.Entry{Value: "mine", CanShare: true, CanKeep: true, CanMerge: true}
	newFile := component.Item{Kind: component.Unlisted, Target: "/home/.zshrc", Noun: component.File, LocalFile: "~/.zshrc.local"}
	zshrc, withSecrets, fixed := newFile, newFile, newFile
	zshrc.Kind = component.Modified
	withSecrets.Secrets, withSecrets.SecretsMove = []string{"A=…", "B=…"}, true
	fixed.Secrets = []string{"A=…"}
	unlistedFile := &component.Entry{Value: "mine", CanShare: true, Stays: true, Ignore: ignore}
	for _, tt := range []struct {
		name string
		item component.Item
		want []string
	}{
		{"a listed package", compared(pkg, nil, listed), []string{
			"r Install: Install", "m Remove from state: Remove from {repo}", "i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a package no one lists", compared(unlisted, &here, nil), []string{
			"m Add to state: Add to {repo}", "l Keep on this Mac only: Keep on this {machine} only", "u Uninstall: Uninstall",
		}},
		{"a package saved for this Mac only", compared(pkg, local, nil), []string{
			"o Install: Install", "l Remove from Brewfile.local: Remove what's saved for this {machine} only",
		}},
		{"a missing package in both Brewfiles", compared(both, local, listed), []string{
			"o Install, as saved for this Mac only: Install", "r Install, as saved in state: Install",
			"m Remove from state: Remove from {repo}", "i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a package's pin", compared(pin, &component.Entry{Value: "not pinned", CanShare: true, CanKeep: true, Stays: true}, &component.Entry{Value: "pinned"}), []string{
			"r Update this Mac from state: Update this {machine} from {repo}", "l Keep on this Mac only: Keep on this {machine} only",
			"m Update state from this Mac: Update {repo} from this {machine}",
		}},
		{"an app installed by hand", compared(app, &byHand, nil), []string{
			"m Add to state, and let Homebrew manage it: Add to {repo}", "l Let Homebrew manage it, on this Mac only: Keep on this {machine} only",
			"i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a listed app Homebrew can't take over", compared(replacing, &component.Entry{ByHand: true, Stays: true, Drifted: true, Ignore: ignore}, listed), []string{
			"r Replace it with Homebrew's 2.0: Replace with Homebrew's version", "i Keep your copy, and ignore on this Mac: Ignore on this {machine}",
			"m Remove from state: Remove from {repo}, Ignore on this {machine}",
		}},
		{"a setting", compared(setting, speed, &component.Entry{Value: "36"}), []string{
			"o Update this Mac to 48, saved for this Mac only: Update this {machine} to what's saved for this {machine} only",
			"r Update this Mac to 36, from state: Update this {machine} from {repo}",
			"l Keep on this Mac only: Keep on this {machine} only", "m Update state to 64: Update {repo} from this {machine}",
		}},
		{"a setting with long values", compared(long, speed, &component.Entry{Value: "36"}), []string{
			"o Update this Mac to the value saved for this Mac only: Update this {machine} to what's saved for this {machine} only",
			"r Update this Mac from state: Update this {machine} from {repo}",
			"l Keep on this Mac only: Keep on this {machine} only", "m Update state from this Mac: Update {repo} from this {machine}",
		}},
		{"an on/off setting no one lists", compared(component.Item{Kind: component.Unlisted, Noun: component.Setting, Current: "on"}, &component.Entry{Value: "on", CanShare: true, CanKeep: true, Stays: true}, nil), []string{
			"l Keep on this Mac only: Keep on this {machine} only", "m Add to state: Add to {repo}",
		}},
		{"a missing setting", compared(component.Item{Noun: component.Setting, Current: "not set", Declared: "36"}, nil, listed), []string{
			"r Update this Mac to 36, from state: Update this {machine} from {repo}", "m Remove from state: Remove from {repo}", "i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a missing tool", compared(component.Item{Noun: component.Tool, Current: "not installed", Declared: "22"}, nil, listed), []string{
			"r Install 22: Install", "m Remove from state: Remove from {repo}", "i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a missing tool in both configs", compared(tool, local, &component.Entry{Value: "22"}), []string{
			"o Install 20, saved for this Mac only: Install", "r Install 22, from state: Install",
		}},
		{"a file", compared(file, edited, &component.Entry{Value: "theirs"}), []string{
			"b Merge…: Merge", "r Update this Mac from state: Update this {machine} from {repo}",
			"m Update state from this Mac: Update {repo} from this {machine}", "l Keep on this Mac only: Keep on this {machine} only",
		}},
		{"a file this Mac lacks", compared(file, nil, &component.Entry{Value: "theirs"}), []string{"r Add to this Mac: Add to this {machine}"}},
		{"a file deleted from the repo", compared(file, &component.Entry{Value: "mine"}, &component.Entry{Deletes: true}), []string{
			"r Remove from this Mac: Remove from this {machine}",
		}},
		{"a zshrc", compared(zshrc, &component.Entry{Value: "mine", CanKeep: true, Ignore: ignore}, &component.Entry{Value: "theirs", Ignore: ignore}), []string{
			"r Update this Mac from state: Update this {machine} from {repo}", "l Move this Mac's added lines to ~/.zshrc.local: Keep on this {machine} only",
			"i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a new file", compared(newFile, unlistedFile, nil), []string{
			"m Add to state: Add to {repo}", "i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a new file with secrets", compared(withSecrets, unlistedFile, nil), []string{
			"m Add to state, with those lines moved to ~/.zshrc.local, which is never committed: Add to {repo}",
			"a Add to state, including those lines: Add to {repo}", "i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a new file with a secret that can't be moved", compared(fixed, unlistedFile, nil), []string{
			"a Add to state, including that line: Add to {repo}", "i Ignore on this Mac: Ignore on this {machine}",
		}},
		{"a job", component.Item{Kind: component.Pending}, []string{"r Run it: Run on this {machine}"}},
		{"chezmoi's stale config", component.Item{Kind: component.Modified}, []string{"r Update this Mac from state: Update this {machine} from {repo}"}},
	} {
		var got []string
		for _, d := range Offers(tt.item) {
			got = append(got, string(Key(d))+" "+Label(d, "state", 72)+": "+strings.Join(Headings(d), ", "))
		}
		if want := append(tt.want, "s Skip for now: Skip for now"); !slices.Equal(got, want) {
			t.Errorf("%s:\ngot  %q\nwant %q", tt.name, got, want)
		}
	}
}

// Every heading is in the order the summary prints them by.
func TestNothingIsUnderAHeadingTheSummaryLeavesOut(t *testing.T) {
	replaced := compared(component.Item{Kind: component.Unlisted, Noun: component.App, Replace: "Replace it", AddedQuestion: "Replace?"},
		&component.Entry{ByHand: true, Stays: true, CanShare: true, CanKeep: true, Ignore: component.Ignored{Key: "x"}}, nil)
	for outcome, want := range map[component.Outcome]string{
		Share: "Add to {repo}, Replace with Homebrew's version", ShareIgnored: "Add to {repo}, Ignore on this {machine}",
		Local: "Keep on this {machine} only, Replace with Homebrew's version",
	} {
		got := Headings(component.Decision{Item: replaced, Outcome: outcome})
		if strings.Join(got, ", ") != want {
			t.Errorf("%v: %q, want %q", outcome, got, want)
		}
		for _, h := range got {
			if !slices.Contains(HeadingOrder, h) {
				t.Errorf("%q is in no order", h)
			}
		}
	}
}

func TestALinkedFolderIsAdoptedIgnoredOrSkipped(t *testing.T) {
	record := component.Ignored{Key: "folder:.config/nvim"}
	item := compared(component.Item{Key: "dotfile:~/.config/nvim", Target: "/h/.config/nvim", Alone: true, LinkedFolder: true},
		&component.Entry{Value: "a symlink", Drifted: true, Ignore: record}, &component.Entry{Value: "a folder", Ignore: record})
	var labels []string
	for _, d := range Offers(item) {
		labels = append(labels, Label(d, "state", 80)+" "+string(Key(d)))
	}
	if want := []string{"Adopt it r", "Ignore on this Mac i", "Skip for now s"}; !slices.Equal(labels, want) {
		t.Errorf("got %q, want %q", labels, want)
	}
	if d := Offers(item)[0]; !AdoptsFolder(d) || !slices.Equal(Headings(d), []string{AdoptsFolders}) {
		t.Errorf("adopting: %v, %q", AdoptsFolder(d), Headings(d))
	}
	if GroupOf(item) != Alone {
		t.Errorf("group %v", GroupOf(item))
	}
}

// A value that holds the placeholder is the user's, and stays as it is.
func TestAValueWithThePlaceholderIsNotFilled(t *testing.T) {
	item := compared(component.Item{Noun: component.Setting, Current: "x", Declared: "on this {machine}"},
		&component.Entry{Value: "x"}, &component.Entry{Value: "on this {machine}"})
	want := "Update this Mac to on this {machine}, from state"
	if got := Label(component.Decision{Item: item, Outcome: Follow}, "state", 72); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// A value is left out where either word leaves it no room.
func TestLabelsFitWithEitherWord(t *testing.T) {
	t.Cleanup(func() { wording.SetMachine("Mac") })
	for _, word := range []string{"Mac", "machine"} {
		wording.SetMachine(word)
		for n := 1; n <= 80; n++ {
			value := strings.Repeat("v", n)
			item := compared(component.Item{Noun: component.Setting, Current: value, Declared: value},
				&component.Entry{Value: value, CanShare: true, CanKeep: true, Exception: &component.Exception{As: component.AsLocal, Value: value}},
				&component.Entry{Value: "s" + value})
			for _, o := range []component.Outcome{Follow, Recorded, Local, Share, Ignore} {
				if got := Label(component.Decision{Item: item, Outcome: o}, "macelium-state", 72); utf8.RuneCountInString(got) > 72 {
					t.Errorf("%s: %q is longer than 72", word, got)
				}
			}
		}
	}
}
