package brew

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
)

// switching runs Restore where the Brewfile lists casks new, which conflicts
// with old, and other, neither installed, and old and unrelated are to be
// uninstalled. info is more of what brew info says of new, and staying, which
// new also conflicts with when info says so, is installed and kept. The brew
// call failing starts with fails. It returns the calls that change this Mac or
// download, in order.
func switching(t *testing.T, failing, info string) ([]string, *componenttest.Executor) {
	t.Helper()
	dir := t.TempDir()
	env := &component.Env{Home: t.TempDir(), Brewfile: filepath.Join(dir, "Brewfile")}
	componenttest.Write(t, env.Brewfile, "cask \"new\"\ncask \"other\"\n")
	log := filepath.Join(dir, "log")
	componenttest.Stub(t, "brew", `case "$1" in
info) echo '{"casks": [{"token": "new", `+info+`}, {"token": "other"}, {"token": "old", "installed": "1"}, {"token": "staying", "installed": "1"}]}'; exit ;;
list) exit ;;
bundle) echo "bundle $(grep -o '"[a-z]*"' | tr -d '"' | tr '\n' ' ')" | sed 's/ $//' >>`+log+` ;;
*) echo "$*" >>`+log+` ;;
esac
case "$*" in "`+failing+`"*) exit 1 ;; esac`)
	var decisions []component.Decision
	for _, name := range []string{"new", "other"} {
		decisions = append(decisions, component.Decision{Item: component.Item{Component: "brew", Kind: component.Missing, Key: "brew:cask:" + name, Summary: "cask " + name}})
	}
	for _, name := range []string{"unrelated", "old"} {
		item := component.Item{Component: "brew", Kind: component.Unlisted, Key: "brew:cask:" + name, Summary: "cask " + name}
		item.Compared = &component.Compared{Mac: &component.Entry{}}
		decisions = append(decisions, component.Decision{Item: item, Outcome: component.Outcome{Repo: component.RepoAsIs, Mac: component.MacFollow}})
	}
	x := &componenttest.Executor{}
	if err := (&Component{}).Restore(x, env, decisions); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n"), x
}

func TestRestoreReplacesAConflictingCask(t *testing.T) {
	for _, c := range []struct {
		failing      string
		calls, unrun []string
	}{
		{"nothing", []string{"fetch --cask new", "uninstall --cask old", "bundle new other", "uninstall --cask unrelated"}, nil},
		{"fetch", []string{"fetch --cask new", "bundle other"},
			[]string{"install cask new", "uninstall cask unrelated", "uninstall cask old"}},
		{"uninstall --cask old", []string{"fetch --cask new", "uninstall --cask old", "bundle other"},
			[]string{"install cask new", "uninstall cask unrelated"}},
	} {
		calls, x := switching(t, c.failing, `"conflicts_with": {"cask": ["old"]}`)
		if !slices.Equal(calls, c.calls) || !slices.Equal(x.Unrun, c.unrun) {
			t.Errorf("%s fails: calls %q, not run %q", c.failing, calls, x.Unrun)
		}
	}
}

func TestRestoreKeepsTheOldCaskWhenTheNewOneCannotBeInstalled(t *testing.T) {
	for info, why := range map[string]string{
		`"conflicts_with": {"cask": ["old"]}, "disabled": true`:                           "disabled",
		`"conflicts_with": {"cask": ["old"]}, "depends_on": {"arch": [{"type": "none"}]}`: "doesn't run on this Mac",
		`"conflicts_with": {"cask": ["old", "staying"]}`:                                  "conflicts with cask staying",
	} {
		calls, x := switching(t, "nothing", info)
		if !slices.Equal(calls, []string{"bundle other"}) || len(x.Failure) != 1 || !strings.Contains(x.Failure[0], why) {
			t.Errorf("%s: calls %q, failures %q", info, calls, x.Failure)
		}
	}
}

// Casks that take the place of another, which provides the same app and may
// declare no conflict, uninstall it though no decision does, and no longer
// ignore its app.
func TestRestoreSwitchesCasksOfTheSameApp(t *testing.T) {
	for _, c := range []struct {
		name, failing, listed string
		news, calls, unrun    []string
		recorded              bool
	}{
		{"one", "nothing", "", []string{"new"}, []string{"fetch --cask new", "uninstall --cask old", "bundle new, skipping"}, nil, false},
		{"two from the same cask", "nothing", "", []string{"new", "other"},
			[]string{"fetch --cask new", "uninstall --cask old", "bundle new other, skipping"}, nil, false},
		{"beside a formula of its name", "nothing", "brew \"old\"\n", []string{"new"},
			[]string{"fetch --cask new", "uninstall --cask old", "bundle new, skipping"}, nil, false},
		{"a failed download", "fetch", "", []string{"new"}, []string{"fetch --cask new"},
			[]string{"install cask new", "uninstall cask old"}, true},
		{"a failed uninstall", "uninstall", "", []string{"new", "other"}, []string{"fetch --cask new", "uninstall --cask old"},
			[]string{"install cask new", "install cask other"}, false},
		{"an old cask listed since", "nothing", "cask \"old\"\n", []string{"new"}, nil, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			env := &component.Env{Home: t.TempDir(), Brewfile: filepath.Join(dir, "Brewfile")}
			t.Setenv("HOME", env.Home)
			t.Setenv(caskSkip, strings.Join(c.news, " "))
			componenttest.Write(t, env.Brewfile, "cask \"new\"\ncask \"other\"\n"+c.listed)
			componenttest.Write(t, ignored.File(env.Home), "app:com.example.app\tExample App\n")
			log := filepath.Join(dir, "log")
			componenttest.Write(t, log, "")
			componenttest.Stub(t, "brew", `case "$1" in
info) echo '{"casks": [{"token": "new"}, {"token": "other"}]}'; exit ;;
list) exit ;;
bundle) echo "bundle $(grep -o '"[a-z]*"' | tr -d '"' | tr '\n' ' ')" | sed "s/ $/, skipping$HOMEBREW_BUNDLE_CASK_SKIP/" >>`+log+` ;;
*) echo "$*" >>`+log+` ;;
esac
case "$*" in "`+c.failing+`"*) exit 1 ;; esac`)
			comp := &Component{keptOut: map[string]keptOut{}, appRecords: map[string][]string{"brew:cask:old": {"app:com.example.app"}}}
			var decisions []component.Decision
			for _, name := range c.news {
				item := component.Item{Component: "brew", Kind: component.Missing, Key: "brew:cask:" + name, Summary: "cask " + name, SwitchFrom: "old"}
				comp.keptOut[item.Key] = keepOutCask(name)
				decisions = append(decisions, component.Decision{Item: item})
			}
			x := &componenttest.Executor{}
			if err := comp.Restore(x, env, decisions); err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(log)
			if calls := strings.TrimSpace(string(data)); calls != strings.Join(c.calls, "\n") || !slices.Equal(x.Unrun, c.unrun) {
				t.Errorf("calls %q, not run %q", calls, x.Unrun)
			}
			if recorded, _ := ignored.Read(env.Home); (len(recorded) > 0) != c.recorded {
				t.Errorf("still ignored: %v", recorded)
			}
		})
	}
}

func TestConflictsWithIgnoresTheTap(t *testing.T) {
	var c cask
	c.Conflicts.Cask = []string{"a/tap/old"}
	if !c.conflictsWith("old") || !c.conflictsWith("a/tap/old") || c.conflictsWith("old@beta") {
		t.Error("conflicts are not told by the cask's name")
	}
}
