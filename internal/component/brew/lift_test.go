package brew

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// liftFrom lifts items out of shared, the state repo's Brewfile, and local,
// Brewfile.local when not "".
func liftFrom(t *testing.T, shared, local string, items ...component.Item) (string, string, []component.Refusal, *component.Env) {
	t.Helper()
	env := ignoringEnv(t, shared, "")
	if local != "" {
		componenttest.Write(t, LocalBrewfile(env.Home), local)
	}
	l, err := readListing(env)
	if err != nil {
		t.Fatal(err)
	}
	s, lo, refused := l.lift(env, items)
	return s, lo, refused, env
}

func missingFormula(name string) component.Item {
	return component.Item{Kind: component.Missing, Key: "brew:formula:" + name, Summary: "Formula " + name + " needs to be installed."}
}

func TestLiftTakesOnlyTheDecidedEntriesAndWhatTheyNeed(t *testing.T) {
	for _, tc := range []struct {
		name, brewfile string
		items          []component.Item
		want           string
	}{
		{"an entry with its options", "brew \"jq\"\nbrew \"wget\", args: [\"with-x\"], restart_service: :changed # mine\nbrew \"tree\"\n",
			[]component.Item{missingFormula("wget")}, "brew \"wget\", args: [\"with-x\"], restart_service: :changed # mine\n"},
		{"a tap's formula with its tap", "tap \"me/tap\", \"https://example.com/tap.git\", trusted: true\ntap \"other/tap\"\nbrew \"me/tap/tool\", trusted: true\nbrew \"jq\"\n",
			[]component.Item{missingFormula("me/tap/tool")}, "tap \"me/tap\", \"https://example.com/tap.git\", trusted: true\nbrew \"me/tap/tool\", trusted: true\n"},
		{"a cask with cask_args", "cask_args appdir: \"~/Applications\"\nbrew \"jq\"\ncask \"zen\"\ncask \"firefox\"\n",
			[]component.Item{{Kind: component.Missing, Key: "brew:cask:zen"}}, "cask_args appdir: \"~/Applications\"\ncask \"zen\"\n"},
		{"a formula without cask_args", "cask_args appdir: \"~/Applications\"\nbrew \"jq\"\n",
			[]component.Item{missingFormula("jq")}, "brew \"jq\"\n"},
		{"an App Store app with mas", "brew \"mas\"\nbrew \"jq\"\nmas \"Xcode\", id: 497799835\n",
			[]component.Item{{Kind: component.Missing, Key: "brew:app:Xcode"}}, "brew \"mas\"\nmas \"Xcode\", id: 497799835\n"},
		{"an upgrade, as brew bundle check names it", "brew \"homebrew/core/jq\"\ncask \"Zen\"\n",
			[]component.Item{{Kind: component.Outdated, Key: "brew:formula:jq"}, {Kind: component.Outdated, Key: "brew:cask:zen"}}, "brew \"homebrew/core/jq\"\ncask \"Zen\"\n"},
		{"a tap's formula's service, by its short name", "brew \"me/tap/tool\", restart_service: :always\nbrew \"jq\"\n",
			[]component.Item{{Kind: component.Missing, Key: "brew:service:tool"}}, "brew \"me/tap/tool\", restart_service: :always\n"},
		{"a core formula over a tap's of the same short name", "brew \"me/tap/foo\"\nbrew \"foo\"\n",
			[]component.Item{missingFormula("foo")}, "brew \"foo\"\n"},
		{"nothing", "brew \"jq\"\n", nil, ""},
	} {
		shared, local, refused, _ := liftFrom(t, tc.brewfile, "", tc.items...)
		if shared != tc.want || local != "" || len(refused) > 0 {
			t.Errorf("%s: shared %q, local %q, refused %+v, want %q", tc.name, shared, local, refused, tc.want)
		}
	}
}

// Brew reads an entry of Brewfile.local in place of the state repo's, so it
// is lifted from there, with a tap the state repo's lists.
func TestLiftTakesAnEntryOfBrewfileLocalFromThere(t *testing.T) {
	shared, local, refused, _ := liftFrom(t, "tap \"me/tap\"\nbrew \"wget\"\nbrew \"jq\"\n",
		"brew \"wget\", args: [\"HEAD\"]\nbrew \"me/tap/tool\"\n", missingFormula("wget"), missingFormula("me/tap/tool"), missingFormula("jq"))
	if shared != "brew \"jq\"\n" || local != "tap \"me/tap\"\nbrew \"wget\", args: [\"HEAD\"]\nbrew \"me/tap/tool\"\n" || len(refused) > 0 {
		t.Errorf("shared %q, local %q, refused %+v", shared, local, refused)
	}
}

// mas, which an App Store app needs, may be listed in the other Brewfile.
func TestLiftTakesMasFromTheOtherBrewfile(t *testing.T) {
	shared, local, refused, _ := liftFrom(t, "brew \"mas\"\nbrew \"jq\"\n", "mas \"Xcode\", id: 497799835\n",
		component.Item{Kind: component.Missing, Key: "brew:app:Xcode"})
	if shared != "" || local != "brew \"mas\"\nmas \"Xcode\", id: 497799835\n" || len(refused) > 0 {
		t.Errorf("shared %q, local %q, refused %+v", shared, local, refused)
	}
}

func TestLiftRefusesWhatItCannotTakeAlone(t *testing.T) {
	for _, tc := range []struct{ name, shared, local, path string }{
		{"spanning lines", "brew \"wget\",\n  args: [\"x\"]\n", "", "Brewfile"},
		{"in a loop", "%w[jq wget].each { |f| brew f }\n", "", "Brewfile"},
		{"in a block", "if OS.mac?\n  brew \"wget\"\nend\n", "", "Brewfile"},
		{"brought in by Ruby", "instance_eval File.read(\"extra.rb\")\n", "", "Brewfile"},
		{"with a variable", "OPTS = [\"x\"]\nbrew \"wget\", args: OPTS\n", "", "Brewfile"},
		{"in Brewfile.local, spanning lines", "brew \"wget\"\n", "brew \"wget\",\n  args: [\"x\"]\n", "local"},
		{"its tap spanning lines", "tap \"me/tap\",\n  \"https://example.com\"\nbrew \"me/tap/wget\"\n", "", "Brewfile"},
	} {
		name := "wget"
		if tc.name == "its tap spanning lines" {
			name = "me/tap/wget"
		}
		shared, local, refused, env := liftFrom(t, tc.shared, tc.local, missingFormula(name))
		path := tc.path
		if path == "local" {
			path = LocalBrewfile(env.Home)
		}
		if shared != "" || local != "" || len(refused) != 1 || refused[0].Path != path {
			t.Errorf("%s: shared %q, local %q, refused %+v, want %s", tc.name, shared, local, refused, path)
		}
	}
	if _, _, refused, _ := liftFrom(t, "cask_args appdir: APPS\ncask \"zen\"\n", "", component.Item{Kind: component.Missing, Key: "brew:cask:zen"}); len(refused) != 1 {
		t.Errorf("a cask_args with a variable: refused %+v", refused)
	}
	if _, _, refused, _ := liftFrom(t, "brew \"jq\"\n", "", component.Item{Kind: component.Missing, Key: "brew:other"}); len(refused) != 1 || refused[0].Path != "" {
		t.Errorf("an item with no entry: refused %+v", refused)
	}
}

// What CannotRestore refuses before the go-ahead is what install would
// fail: an item brew bundle can't install or upgrade alone.
func TestCannotRestoreRefusesOnlyWhatInstallCannotLift(t *testing.T) {
	env := ignoringEnv(t, "brew \"jq\"\n%w[wget].each { |f| brew f }\nbrew \"tree\"\n", "")
	decided := func(item component.Item) component.Decision { return component.Decision{Item: item, Run: true} }
	c := New().(*Component)
	c.keptOut = map[string]keptOut{}
	refused := c.CannotRestore(env, []component.Decision{decided(missingFormula("jq")), decided(missingFormula("wget")), decided(component.Item{Kind: component.Outdated, Key: "brew:formula:tree"})})
	if len(refused) != 1 || refused[0].Item.Key != "brew:formula:wget" || refused[0].Path != "Brewfile" {
		t.Errorf("refused %+v", refused)
	}
}

// TakeOver installs a cask from its own Brewfile line, so the check before
// the go-ahead refuses one it can't lift out, and the restore after TakeOver
// lifts none.
func TestCannotRestoreRefusesACaskTakeOverCannotLiftAndRestoreLiftsNone(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	componenttest.Stub(t, "brew", `echo "brew $*" >>"`+ran+`"`)
	env := ignoringEnv(t, "%w[zen].each { |c| cask c }\ncask \"arc\"\nbrew \"extra\"\n", "")
	c := New().(*Component)
	c.keptOut = map[string]keptOut{}
	c.takeOvers = map[string]takeOver{
		"brew:cask:zen": {"zen", []string{"/Applications/Zen.app"}},
		"brew:cask:arc": {"arc", []string{"/Applications/Arc.app"}},
	}
	decisions := []component.Decision{
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:cask:zen", Kind: component.Missing}, nil, &component.Entry{}),
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:cask:arc", Kind: component.Missing}, nil, &component.Entry{}),
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:formula:extra", Kind: component.Unlisted, Summary: "formula extra"}, &component.Entry{}, nil),
	}
	if refused := c.CannotRestore(env, decisions); len(refused) != 1 || refused[0].Item.Key != "brew:cask:zen" || refused[0].Path != "Brewfile" {
		t.Errorf("refused %+v", refused)
	}
	x := &componenttest.Executor{}
	if err := c.Restore(x, env, decisions); err != nil {
		t.Fatal(err)
	}
	if len(x.Failures()) != 0 || len(x.Unrun) != 0 {
		t.Errorf("failed %q, not run %q", x.Failures(), x.Unrun)
	}
	if data, _ := os.ReadFile(ran); strings.Contains(string(data), "bundle") || !strings.Contains(string(data), "brew uninstall extra") {
		t.Errorf("ran %q", data)
	}
}

// An app installed by hand has no Brewfile line before Apply writes it, so
// the check before the go-ahead lifts the line Apply will write, in the
// Brewfile it goes to.
func TestCannotRestoreLiftsTheLineApplyWritesForAnAppTakenOver(t *testing.T) {
	const blocked = "if true\n  cask_args require_sha: true\nend\n"
	for _, tt := range []struct {
		name, shared, local string
		outcome             component.Outcome
		refused             string
	}{
		{"to state, cask_args on its own", "cask_args require_sha: true\n", "", reconcile.Share, ""},
		{"to state, cask_args in a block", blocked, "", reconcile.Share, "Brewfile"},
		{"to this Mac, cask_args in a block in state", blocked, "", reconcile.Local, ""},
		{"to this Mac, cask_args in a block here", "", blocked, reconcile.Local, "Brewfile.local"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := ignoringEnv(t, "brew \"hello\"\n"+tt.shared, "")
			componenttest.Write(t, LocalBrewfile(env.Home), tt.local)
			c := New().(*Component)
			c.keptOut = map[string]keptOut{}
			c.takeOvers = map[string]takeOver{"brew:cask:arc": {"arc", []string{"/Applications/Arc.app"}}}
			d := componenttest.Decided(tt.outcome, component.Item{Key: "brew:cask:arc", Kind: component.Unlisted}, &component.Entry{ByHand: true}, nil)
			if !d.TakesOver() {
				t.Fatal("does not take over")
			}
			refused := c.CannotRestore(env, []component.Decision{d})
			if tt.refused == "" && len(refused) != 0 || tt.refused != "" && (len(refused) != 1 || filepath.Base(refused[0].Path) != tt.refused) {
				t.Errorf("refused %+v", refused)
			}
		})
	}
}

func TestSelfContainedTakesOnlyLiteralsAndOptions(t *testing.T) {
	for line, want := range map[string]bool{
		`brew "wget"`: true,
		`brew "wget", args: ["with-x"], link: false, restart_service: :changed, version_file: "v"`: true,
		`mas "Xcode", id: 497_799_835`:                       true,
		`brew "wget", :link => false # OPTS`:                 true,
		`tap "me/tap", "https://example.com", trusted: true`: true,
		`brew "wget", args: OPTS`:                            false,
		`brew "wget", args: ENV["X"].split`:                  false,
		`brew "wget", link: work?`:                           false,
	} {
		if got := selfContained(line); got != want {
			t.Errorf("%s: got %v", line, got)
		}
	}
}
