package brew

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/wording"
)

// The tests expect a Mac's wording, whatever they run on.
func init() { wording.SetMachine("Mac") }

// readsBrewfile starts a brew stub that has nothing installed, and whose brew
// bundle list prints the names of the entries that start a line.
const readsBrewfile = `
case "$1 $2" in
"bundle list")
  word=${3#--}
  [ "$word" = formula ] && word=brew
  sed -n "s/^ *$word \"\([^\"]*\)\".*/\1/p" | if [ "$word" = cask ]; then sed 's|.*/||'; else cat; fi
  exit ;;
"info --formula") echo '{"formulae": []}'; exit ;;
"bundle dump") exit 0 ;;
esac
`

// installedStub is a brew with formulae installed: ripgrep, with the alias rg,
// mise, once rtx, a tap's tool with options, which needs lib, a dependency,
// and dep, installed on request too, and orphan, a dependency of nothing. Its
// brew bundle check finds $MISSING missing.
const installedStub = `
case "$1 $2" in
"info --formula") cat <<'EOF'
{"formulae": [
{"name": "ripgrep", "full_name": "ripgrep", "tap": "homebrew/core", "aliases": ["rg"], "installed": [{"installed_on_request": true}]},
{"name": "mise", "full_name": "mise", "tap": "homebrew/core", "oldnames": ["rtx"], "installed": [{"installed_on_request": true}]},
{"name": "tool", "full_name": "me/tap/tool", "tap": "me/tap", "installed": [{"installed_on_request": true, "runtime_dependencies": [{"full_name": "lib"}, {"full_name": "dep"}]}]},
{"name": "dep", "full_name": "dep", "tap": "homebrew/core", "installed": [{"installed_on_request": true}]},
{"name": "lib", "full_name": "lib", "tap": "homebrew/core", "installed": [{"installed_on_request": false}]},
{"name": "orphan", "full_name": "orphan", "tap": "homebrew/core", "installed": [{"installed_on_request": false}]}
]}
EOF
  exit ;;
"bundle dump") [ "$3" = --vscode ] || cat <<'EOF'
tap "me/tap", trusted: { formulae: ["tool", "other"] }
# A tool
brew "me/tap/tool", args: ["with-x"], restart_service: :changed, link: false
brew "me/tap/other", trusted: true
brew "ripgrep"
brew "mise"
brew "dep"
EOF
  exit 0 ;;
"bundle check")
  [ -n "$MISSING" ] || exit 0
  echo "→ $MISSING needs to be installed."
  exit 1 ;;
esac
` + readsBrewfile

const allInstalled = "brew \"ripgrep\"\nbrew \"mise\"\nbrew \"me/tap/tool\"\nbrew \"dep\"\n"

func keysOf(items []component.Item) []string {
	var keys []string
	for _, item := range items {
		keys = append(keys, item.Key)
	}
	return keys
}

func TestAFormulaMatchesHoweverTheBrewfileNamesIt(t *testing.T) {
	componenttest.Stub(t, "brew", installedStub)
	for _, tt := range []struct {
		listed, as string
		want       []string
	}{
		{"ripgrep", "ripgrep", nil},
		{"ripgrep", "rg", nil},
		{"ripgrep", "RipGrep", nil},
		{"ripgrep", "homebrew/core/ripgrep", nil},
		{"mise", "rtx", nil},
		{"me/tap/tool", "tool", nil},
		{"me/tap/tool", "Me/homebrew-tap/tool", nil},
		{"ripgrep", "other/tap/ripgrep", []string{"brew:formula:ripgrep"}},
	} {
		env := ignoringEnv(t, strings.Replace(allInstalled, `"`+tt.listed+`"`, `"`+tt.as+`"`, 1), "")
		if _, items := checkAll(t, env); !slices.Equal(keysOf(items), tt.want) {
			t.Errorf("%s: %q", tt.as, keysOf(items))
		}
	}
}

func TestADependencyIsNeverReportedAndWhatIsNeededIsNotUninstalled(t *testing.T) {
	componenttest.Stub(t, "brew", installedStub)
	for _, orphan := range []string{"", "brew \"orphan\"\n"} {
		env := ignoringEnv(t, "brew \"ripgrep\"\nbrew \"mise\"\nbrew \"me/tap/tool\"\n"+orphan, "")
		_, items := checkAll(t, env)
		if !slices.Equal(keysOf(items), []string{"brew:formula:dep"}) {
			t.Fatalf("%q", keysOf(items))
		}
		if offers := componenttest.Offers(items[0]); offers != "ml" {
			t.Errorf("offers %q", offers)
		}
	}
}

func TestAFormulaFromATapThisMacLacksIsMissingAndTheRestIsCompared(t *testing.T) {
	componenttest.Stub(t, "brew", installedStub)
	t.Setenv("MISSING", "Formula gone/tap/x")
	env := ignoringEnv(t, strings.Replace(allInstalled, "brew \"mise\"\n", "brew \"gone/tap/x\"\n", 1), "")
	if _, items := checkAll(t, env); !slices.Equal(keysOf(items), []string{"brew:formula:mise", "brew:formula:gone/tap/x"}) {
		t.Errorf("%q", keysOf(items))
	}
}

func TestComparedHasSharedLocalAndIgnoredItems(t *testing.T) {
	componenttest.Stub(t, "brew", installedStub)
	env := ignoringEnv(t, "brew \"rg\", link: true\nbrew \"mise\"\nbrew \"away\"\n", "brew:rtx\nbrew:away\n")
	componenttest.Write(t, LocalBrewfile(env.Home), "brew \"me/tap/tool\", link: false\nbrew \"dep\"\n")
	c, items := checkAll(t, env)
	if len(items) > 0 {
		t.Fatalf("%q", keysOf(items))
	}
	got := map[string]component.Compared{}
	for _, item := range c.missing.Compared {
		got[item.ID] = item
	}
	for id, want := range map[string]struct {
		as         component.Treatment
		difference component.Difference
	}{
		"brew:ripgrep":     {component.AsShared, component.Same},
		"brew:me/tap/tool": {component.AsLocal, component.OnlyMac},
		"brew:mise":        {component.AsIgnored, component.Same},
		"brew:away":        {component.AsIgnored, component.OnlyRepo},
	} {
		if item := got[id]; !item.Reconciled || item.Treatment() != want.as || item.Difference != want.difference || len(item.Allowed) == 0 {
			t.Errorf("%s: %+v", id, item)
		}
	}
	tool := got["brew:me/tap/tool"]
	if got["brew:ripgrep"].Repo.Options != "link: true" || tool.Exception().Options != "link: false" || !strings.HasPrefix(tool.Mac.Options, `args: ["with-x"]`) {
		t.Errorf("options: %+v, %+v", got["brew:ripgrep"].Repo, tool.Mac)
	}
	if got["brew:dep"].Allows(component.RepoAsIs, component.MacFollow) {
		t.Error("allows uninstalling what another formula needs")
	}
	// Listed under another name than the record's, it is left out all the same.
	if !slices.Contains(c.covered, entryRef{"brew", "mise"}) {
		t.Errorf("leaves out %v", c.covered)
	}
}

// Homebrew describes wget, once oldget, and the cask new, once old. A name it
// does not know fails the call for them all.
func TestWhatIsNotInstalledHasOneIdentityUnderEachOfItsNames(t *testing.T) {
	componenttest.Stub(t, "brew", `
[ "$*" = "info --formula --json=v2 --installed" ] || case "$1 $2" in
"info --formula")
  case "$*" in *gone/tap*) echo "looked up a tap this Mac lacks" >&2; exit 1 ;; *nosuch*) echo 'Error: No available formula with the name "nosuch".' >&2; exit 1 ;; esac
  echo '{"formulae": [{"name": "wget", "full_name": "wget", "tap": "homebrew/core", "oldnames": ["oldget"]}]}'
  exit ;;
"info --cask") echo '{"casks": [{"token": "new"}]}'; exit ;;
esac
`+readsBrewfile+`exit 0`)
	env := ignoringEnv(t, "brew \"wget\"\nbrew \"nosuch\"\nbrew \"gone/tap/x\"\ncask \"new\"\n", "brew:oldget\ncask:old\n")
	c, items := checkAll(t, env)
	if len(items) > 0 {
		t.Errorf("%q", keysOf(items))
	}
	got := map[string]component.Treatment{}
	for _, item := range c.missing.Compared {
		got[item.ID] = item.Treatment()
	}
	want := map[string]component.Treatment{
		"brew:wget": component.AsIgnored, "cask:new": component.AsIgnored, "brew:nosuch": component.AsShared, "brew:gone/tap/x": component.AsShared,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for _, e := range []entryRef{{"brew", "wget"}, {"cask", "new"}} {
		if !slices.Contains(c.covered, e) {
			t.Errorf("%v is not left out: %v", e, c.covered)
		}
	}
}

func TestANewLineKeepsItsOptionsAndASharedTapTrustsNothingLocal(t *testing.T) {
	componenttest.Stub(t, "brew", installedStub)
	const tool = "brew \"me/tap/tool\", args: [\"with-x\"], restart_service: :changed, link: false, trusted: true\n"
	listed := "brew \"ripgrep\"\nbrew \"mise\"\nbrew \"dep\"\n"
	env := ignoringEnv(t, listed, "")
	c, items := checkAll(t, env)
	if !slices.Equal(keysOf(items), []string{"brew:formula:me/tap/tool", "brew:tap:me/tap"}) {
		t.Fatalf("%q", keysOf(items))
	}
	if _, _, err := c.Record(&componenttest.Executor{}, env, componenttest.Decide(reconcile.Local, items[0])); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(LocalBrewfile(env.Home)); string(data) != "tap \"me/tap\", trusted: { formulae: [\"tool\", \"other\"] }\n"+tool {
		t.Errorf("Brewfile.local %q", data)
	}
	componenttest.Write(t, LocalBrewfile(env.Home), "brew \"me/tap/other\"\n")
	if _, err := c.Adopt(nil, &writer{root: env.Repo}, env, componenttest.Decide(reconcile.Share, items...)); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(env.Brewfile); string(data) != listed+tool+"tap \"me/tap\", trusted: { formulae: [\"tool\"] }\n" {
		t.Errorf("Brewfile %q", data)
	}
}

func TestAnEntryBothBrewfilesListWithNoSimpleLocalLineOffersEitherOne(t *testing.T) {
	componenttest.Stub(t, "brew", installedStub)
	t.Setenv("MISSING", "Formula wget")
	env := ignoringEnv(t, allInstalled+"brew \"wget\",\n  link: true\n", "")
	componenttest.Write(t, LocalBrewfile(env.Home), "brew \"wget\"\n")
	_, items := checkAll(t, env)
	if len(items) != 1 || componenttest.Offers(items[0]) != "orm" {
		t.Errorf("%+v", items)
	}
}

func TestAListedAppInstalledByHandCanBeRemovedWhateverItsLine(t *testing.T) {
	fakeMac(t)
	env, _ := oneApp(t, "", "", "by hand")
	componenttest.Write(t, env.Brewfile, "cask \"example-app\",\n  greedy: true\n")
	_, items := checkAll(t, env)
	if len(items) != 1 || componenttest.Offers(items[0]) != "rm" {
		t.Errorf("%+v", items)
	}
}

func TestBrewfileLocalListsWhatItAddsToTheStateRepos(t *testing.T) {
	// Ruby that only the joined text can evaluate.
	componenttest.Stub(t, "brew", `text=$(cat); case "$text" in *"if work"*) case "$text" in "work = true"*) ;; *) exit 1 ;; esac ;; esac
printf '%s\n' "$text" | sed -n 's/^brew "\([^"]*\)".*/\1/p'`)
	shared, local, err := listBoth("work = true\nbrew \"a\"\n", "brew \"a\"\nbrew \"b\" if work\n")
	if err != nil || !slices.Equal(shared, []entryRef{{"brew", "a"}}) || !slices.Equal(local, []entryRef{{"brew", "a"}, {"brew", "b"}}) {
		t.Errorf("%v, %v, %v", shared, local, err)
	}
}

func TestAFormulaWhoseReceiptDoesNotSayIsOnRequestWhenDumped(t *testing.T) {
	m := &onMac{dumped: []dumpBlock{{entryRef{"brew", "old"}, []string{`brew "old"`}}}}
	if !m.onRequest(formula{Name: "old", FullName: "old"}) || m.onRequest(formula{Name: "dep", FullName: "dep"}) {
		t.Error("goes by brew info alone")
	}
}

// allowed returns the outcomes the item with an ID allows, with their costs.
func allowed(t *testing.T, c *Component, id string) []string {
	t.Helper()
	for _, item := range slices.Concat(c.unlisted.Compared, c.missing.Compared) {
		if item.ID == id {
			var out []string
			for _, a := range item.Allowed {
				line := string(a.Repo) + "/" + string(a.Mac)
				for _, cost := range a.Costs {
					line += " [" + string(cost) + "]"
				}
				out = append(out, line)
			}
			return out
		}
	}
	t.Fatalf("no %s", id)
	return nil
}

const (
	follow, keep, ignore = "as is/follow the repo", "as is/local, with what it has now", "as is/ignore"
	share, shareIgnore   = "this {machine}'s version/follow the repo", "this {machine}'s version/ignore"
	remove, removeIgnore = "remove/follow the repo", "remove/ignore"
	removes, takesOver   = " [removes it from this {machine}]", " [Homebrew takes over a copy installed by hand]"
)

func TestWhatAnIgnoredPackageAllows(t *testing.T) {
	componenttest.Stub(t, "brew", installedStub)
	env := ignoringEnv(t, "brew \"mise\"\nbrew \"me/tap/tool\"\n", "brew:dep\nbrew:lib\nbrew:ripgrep\ntap:me/tap\n")
	c, _ := checkAll(t, env)
	for id, want := range map[string][]string{
		"brew:dep":     {keep, ignore, share, shareIgnore},
		"brew:lib":     {follow, keep, ignore, share, shareIgnore},
		"brew:ripgrep": {follow + removes, keep, ignore, share, shareIgnore},
		"tap:me/tap":   {keep, ignore, share, shareIgnore},
	} {
		if got := allowed(t, c, id); !slices.Equal(got, want) {
			t.Errorf("%s: got %q\nwant %q", id, got, want)
		}
	}
}

func TestWhatAnIgnoredAppAllows(t *testing.T) {
	const app = "app:com.example.app"
	fakeMac(t)
	for _, tt := range []struct {
		listed, recorded, here, id string
		want                       []string
	}{
		{"ignored mas, removed", "", "the App Store's", "mas:Example App", []string{keep, ignore, share, shareIgnore}},
		{"ignored mas", "", "by hand", "mas-id:1234", []string{ignore, remove, removeIgnore}},
		{"cask", app, "by hand", "cask:example-app", []string{follow + takesOver, ignore, removeIgnore}},
		{"cask", app, "the App Store's", "cask:example-app", []string{ignore, removeIgnore}},
		{"cask", app, "absent", "cask:example-app", []string{follow, ignore, remove, removeIgnore}},
		{"ignored cask", "", "by hand", "cask:example-app", []string{follow + takesOver, ignore, removeIgnore}},
		{"ignored cask", "", "another cask's", "cask:example-app", []string{ignore, remove, removeIgnore}},
		{"ignored cask, removed", "", "by hand", "cask:example-app", []string{keep + takesOver, ignore, share + takesOver, shareIgnore}},
		{"ignored cask, removed", "", "the cask's", "cask:example-app", []string{follow + removes, keep, ignore, share, shareIgnore}},
	} {
		t.Run(tt.listed+"/"+tt.recorded+"/"+tt.here, func(t *testing.T) {
			env, _ := oneApp(t, tt.listed, tt.recorded, tt.here)
			c, _ := checkAll(t, env)
			if got := allowed(t, c, tt.id); !slices.Equal(got, tt.want) {
				t.Errorf("got %q\nwant %q", got, tt.want)
			}
		})
	}
}

// With no app in Applications, as here, only the formulae need the casks.
func TestAFormulaOnlyACaskNeedsIsNotUninstalled(t *testing.T) {
	componenttest.Stub(t, "brew", `
case "$*" in
"info --formula"*) echo '{"formulae": [{"name": "dep", "full_name": "dep", "tap": "homebrew/core", "installed": [{"installed_on_request": true}]}]}'; exit ;;
"info --cask --json=v2 --installed") echo '{"casks": [{"token": "app", "installed": "1", "depends_on": {"formula": ["dep"]}}]}'; exit ;;
"bundle dump --vscode"*) exit ;;
"bundle dump"*) printf 'brew "dep"\ncask "app"\n'; exit ;;
esac
`+readsBrewfile)
	for brewfile, want := range map[string][]string{
		"cask \"app\"\n":               {keep, ignore, share, shareIgnore},
		"cask \"app\"\nbrew \"dep\"\n": {follow, keep, ignore, "remove/local, with what it has now", removeIgnore},
	} {
		c, _ := checkAll(t, ignoringEnv(t, brewfile, ""))
		if got := allowed(t, c, "brew:dep"); !slices.Equal(got, want) {
			t.Errorf("%q: got %q\nwant %q", brewfile, got, want)
		}
	}
}

func TestACaskHeldBackForAnIgnoredAppCannotBeInstalled(t *testing.T) {
	fakeMac(t)
	env, _ := oneApp(t, "", "app:com.example.app", "by hand")
	componenttest.Write(t, env.Brewfile, "cask \"me/tap/unknown\"\n")
	c, _ := checkAll(t, env)
	find := func(id string) component.Compared {
		i := slices.IndexFunc(c.missing.Compared, func(item component.Compared) bool { return item.ID == id })
		if i < 0 {
			t.Fatalf("no %s: %+v", id, c.missing.Compared)
		}
		return c.missing.Compared[i]
	}
	if held := find("cask:unknown"); held.Reconciled || held.Allows(component.RepoAsIs, component.MacFollow) || !held.Allows(component.RepoAsIs, component.MacIgnore) {
		t.Errorf("%+v", held)
	}
	if app := find("app:com.example.app"); app.Treatment() != component.AsIgnored || !app.OnMac() {
		t.Errorf("%+v", app)
	}
}
