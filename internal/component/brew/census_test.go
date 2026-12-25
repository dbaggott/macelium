package brew

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// A Homebrew with the casks example-app and example-app@beta, both of which
// install Example App 2.0. $S/installed has the casks installed, and $S/mas
// exists when mas is installed, which lists the app when it has a receipt. It
// logs what each brew bundle and brew install was given in $S/ran.
const fakeBrew = `
S=$FAKE_STATE A=$FAKE_APPLICATIONS
has() { grep -qx "$1" "$S/installed"; }
case "$1 $2" in
"bundle dump") [ "$3" = --vscode ] || sed 's/.*/cask "&"/' "$S/installed" ;;
"bundle check")
  unmet=
  while read -r word name; do
    case "$word $name" in
    cask*) c=$(echo "$name" | tr -d '",'); has "$c" || { echo "→ Cask $c needs to be installed."; unmet=1; } ;;
    mas*) [ -e "$S/mas" ] && [ -e "$A/Example App.app/Contents/_MASReceipt" ] || { echo "→ App Example App needs to be installed."; unmet=1; } ;;
    esac
  done
  [ -z "$unmet" ] ;;
"bundle --file=-") cat >>"$S/ran" ;;
"install "*) echo "$*" >>"$S/ran" ;;
"info --cask")
  shift 3
  case "$*" in *unknown*) exit 1 ;; esac
  if [ "$1" = --installed ]; then set -- $(cat "$S/installed"); fi
  sep=
  printf '{"casks": ['
  for c; do
    installed=null; has "$c" && installed='"2.0"'
    printf '%s{"token": "%s", "version": "2.0", "installed": %s, "old_tokens": ["%s-old"], "artifacts": [{"app": ["Example App.app"]}]}' "$sep" "$c" "$installed" "$c"
    sep=,
  done
  printf ']}' ;;
*)` + readsBrewfile + ` ;;
esac`

// oneApp sets up a Mac that lists Example App as listed says, ignores it
// under the key recorded, and has it as here says.
func oneApp(t *testing.T, listed, recorded, here string) (env *component.Env, ran string) {
	t.Helper()
	Applications = t.TempDir()
	t.Cleanup(func() { Applications = "/nonexistent" })
	const caskLine, masLine = "cask \"example-app\"\n", "mas \"Example App\", id: 1234\n"
	brewfile, record := "brew \"hello\"\n", ""
	switch listed {
	case "cask":
		brewfile += caskLine
	case "mas":
		brewfile += masLine
	case "both":
		brewfile += caskLine + masLine
	case "ignored cask":
		brewfile, record = brewfile+caskLine, "cask:example-app\n"
	case "ignored cask, removed":
		record = "cask:example-app\n"
	case "ignored mas":
		brewfile, record = brewfile+masLine, "mas:Example App\n"
	case "ignored mas, removed":
		record = "mas:Example App\n"
	}
	env = ignoringEnv(t, brewfile, "")
	env.StateDir = filepath.Join(env.Home, "state")
	if recorded != "" {
		record += recorded + "\tExample App\n"
	}
	componenttest.Write(t, ignored.File(env.Home), record)
	s := t.TempDir()
	contents := filepath.Join(Applications, "Example App.app/Contents")
	if here != "absent" {
		componenttest.InfoPlist(t, filepath.Dir(contents), "com.example.app", "1.0")
	}
	installed := ""
	switch here {
	case "the cask's":
		installed = "example-app\n"
	case "another cask's":
		installed = "example-app@beta\n"
	case "the App Store's":
		componenttest.Write(t, filepath.Join(s, "mas"), "")
		componenttest.Write(t, filepath.Join(contents, "_MASReceipt/receipt"), "")
	case "the App Store's, without mas":
		componenttest.Write(t, filepath.Join(contents, "_MASReceipt/receipt"), "")
	}
	componenttest.Write(t, filepath.Join(s, "installed"), installed)
	ran = filepath.Join(s, "ran")
	componenttest.Write(t, ran, "")
	t.Setenv("FAKE_STATE", s)
	t.Setenv("FAKE_APPLICATIONS", Applications)
	return env, ran
}

// fakeMac stubs the commands oneApp's Macs run. Once for them all, since
// macOS takes its time over the first run of each new script.
func fakeMac(t *testing.T) {
	componenttest.Stub(t, "brew", fakeBrew)
	componenttest.Stub(t, "mdls", `printf 1234`)
	componenttest.Stub(t, "curl", `printf '[{"token": "example-app", "artifacts": [{"app": ["Example App.app"]}]}, {"token": "example-app@beta", "artifacts": [{"app": ["Example App.app"]}]}]\n200 "1"'`)
}

func checkAll(t *testing.T, env *component.Env) (*Component, []component.Item) {
	t.Helper()
	c := New().(*Component)
	c.Check(env, false)
	for _, check := range c.Checks() {
		if check.Result == component.Error {
			t.Fatalf("check %s failed: %s", check.Name, check.Detail)
		}
	}
	return c, componenttest.Items(c)
}

// What a cask asks while example-app@beta provides its app, when a Brewfile
// lists that one and when none does.
const (
	keptByOther = "example-app can't be installed: example-app@beta already provides Example App."
	canSwitch   = "example-app@beta already provides Example App, and Homebrew can't install example-app beside it."
)

func TestSwitchesOnlyFromACaskNoBrewfileLists(t *testing.T) {
	fakeMac(t)
	for _, tt := range []struct{ name, shared, local, want string }{
		{"unlisted", "", "", "example-app@beta"},
		{"shared", "cask \"example-app@beta\"\n", "", ""},
		{"shared, by its tapped name", "cask \"me/tap/example-app@beta\"\n", "", ""},
		{"shared, by its tapped name in a Ruby list", "%w[me/tap/example-app@beta].each { |c| cask c }\n", "", ""},
		{"local", "", "cask \"example-app@beta\"\n", ""},
		{"local, by its tapped name", "", "cask \"me/tap/example-app@beta\"\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env, _ := oneApp(t, "cask", "", "another cask's")
			componenttest.Write(t, env.Brewfile, "cask \"example-app\"\n"+tt.shared)
			componenttest.Write(t, LocalBrewfile(env.Home), tt.local)
			_, items := checkAll(t, env)
			i := slices.IndexFunc(items, func(item component.Item) bool { return item.Key == "brew:cask:example-app" })
			if i < 0 {
				t.Fatalf("example-app is not asked about: %v", items)
			}
			want := keptByOther
			if tt.want != "" {
				want = canSwitch
			}
			if items[i].Question != want || items[i].SwitchFrom != tt.want {
				t.Errorf("got %q, switching from %q\nwant %q, from %q", items[i].Question, items[i].SwitchFrom, want, tt.want)
			}
		})
	}
}

func TestOffersNoSwitchFromACaskListedByItsOldName(t *testing.T) {
	fakeMac(t)
	env, _ := oneApp(t, "cask", "", "another cask's")
	componenttest.Write(t, env.Brewfile, "cask \"example-app\"\ncask \"example-app@beta-old\"\n")
	_, items := checkAll(t, env)
	for _, item := range items {
		if item.SwitchFrom != "" {
			t.Errorf("%s switches from %s", item.Key, item.SwitchFrom)
		}
	}
}

func TestSaysHowToSwitchOnlyWhenEachOfACasksAppsCanGo(t *testing.T) {
	for _, tt := range []struct {
		name   string
		second macApp
		want   bool
	}{
		{"same cask's", macApp{cask: "one@beta"}, true},
		{"by hand", macApp{}, true},
		{"another unlisted cask's", macApp{cask: "two@beta"}, true},
		{"a listed cask's", macApp{cask: "two"}, false},
		{"the App Store's", macApp{receipt: true}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			Applications = t.TempDir()
			first := macApp{path: filepath.Join(Applications, "One.app"), cask: "one@beta"}
			tt.second.path = filepath.Join(Applications, "Two.app")
			for _, a := range []macApp{first, tt.second} {
				if err := os.Mkdir(a.path, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			suite := cask{Token: "suite", Artifacts: []map[string]json.RawMessage{
				{"app": json.RawMessage(`["One.app"]`)}, {"app": json.RawMessage(`["Two.app"]`)},
			}}
			cs := &census{macApps: macApps{apps: []macApp{first, tt.second}}, casks: []string{"suite", "two"}, infos: map[string]cask{"suite": suite}}
			asks := cs.caskCopies("suite").cannot
			if !strings.HasPrefix(asks, "suite can't be installed: one@beta already provides One.") {
				t.Fatalf("asks %q", asks)
			}
			if got := strings.Contains(asks, "To switch, uninstall one@beta"); got != tt.want {
				t.Errorf("asks %q", asks)
			}
		})
	}
}

// R30 to R32 of https://github.com/dbaggott/macelium/issues/141, but that an
// ignored app stays ignored when a Brewfile lists it.
func TestOneAppHoweverListedIgnoredAndInstalled(t *testing.T) {
	const (
		missingCask = "brew:cask:example-app missing"
		missingMas  = "brew:app:Example App missing"
		replace     = ": Homebrew can't take over your copy of Example App: you have 1.0, Homebrew has 2.0."
	)
	fakeMac(t)
	for _, listed := range []string{"no", "cask", "mas", "both", "ignored cask", "ignored cask, removed", "ignored mas", "ignored mas, removed"} {
		for _, recorded := range []string{"", "app:com.example.app", "mas:1234"} {
			for _, here := range []string{"absent", "the cask's", "another cask's", "the App Store's", "the App Store's, without mas", "by hand"} {
				t.Run(strings.Join([]string{"listed " + listed, "ignored " + recorded, here}, "/"), func(t *testing.T) {
					// An App Store entry goes by its name, not its ID.
					ignores := recorded == "app:com.example.app"
					// An ignored app's entries, while no installed cask provides it.
					covered := ignores && here != "the cask's" && here != "another cask's"
					var want []string
					switch {
					case here == "the cask's" && !strings.Contains(listed, "cask") && listed != "both":
						want = append(want, "brew:cask:example-app unlisted")
						if listed != "no" {
							want[0] += " alone"
						}
					case here == "another cask's":
						want = append(want, "brew:cask:example-app@beta unlisted")
						if listed != "no" {
							want[0] += " alone"
						}
					case here == "by hand" && listed == "no" && !ignores:
						want = append(want, "brew:cask:example-app unlisted ignorable")
					case strings.HasPrefix(here, "the App Store's") && listed == "no" && !ignores:
						want = append(want, "brew:app:Example App unlisted")
					}
					// The entries no brew bundle or take-over may install.
					var never []string
					if covered {
						never = []string{"example-app", "mas "}
					}
					if (listed == "cask" || listed == "both") && !covered {
						switch here {
						case "absent":
							want = append(want, missingCask)
						case "the cask's":
						case "by hand":
							want = append(want, missingCask+replace)
						case "another cask's":
							want = append(want, missingCask+": "+canSwitch)
							never = append(never, "example-app")
						default:
							want = append(want, missingCask+": example-app can't be installed: the App Store already provides Example App.")
							never = append(never, "example-app")
						}
					}
					if (listed == "mas" || listed == "both") && !covered {
						switch here {
						case "the App Store's":
						case "absent", "the App Store's, without mas":
							want = append(want, missingMas)
						case "by hand":
							want = append(want, missingMas+": Example App can't be installed from the App Store: this Mac already has a copy.")
							never = append(never, "mas ")
						default:
							by := "example-app"
							if here == "another cask's" {
								by = "example-app@beta"
							}
							want = append(want, missingMas+": Example App can't be installed from the App Store: "+by+" already provides it.")
							never = append(never, "mas ")
						}
					}

					env, ran := oneApp(t, listed, recorded, here)
					c, items := checkAll(t, env)
					var got []string
					var restore []component.Item
					var restoring []component.Decision
					for _, item := range items {
						line := item.Key + " " + string(item.Kind)
						if item.AdoptAlone {
							line += " alone"
						}
						if ignorable(item) {
							line += " ignorable"
							if key := item.Compared.Mac.Ignore.Key; key != "app:com.example.app" {
								t.Errorf("ignored as %s", key)
							}
						}
						if item.Question != "" {
							line += ": " + item.Question
						}
						got = append(got, line)
						if d, ok := reconcile.Update(item); ok && item.Kind == component.Missing {
							restore, restoring = append(restore, item), append(restoring, d)
						}
					}
					slices.Sort(got)
					slices.Sort(want)
					if !slices.Equal(got, want) {
						t.Fatalf("got %q\nwant %q", got, want)
					}
					x := &componenttest.Executor{Answer: true}
					c.TakeOver(x, env, restore)
					if err := c.Restore(x, env, restoring); err != nil {
						t.Fatal(err)
					}
					data, _ := os.ReadFile(ran)
					for _, n := range never {
						if strings.Contains(string(data), n) {
							t.Errorf("installed %s: %s", n, data)
						}
					}

					for _, item := range items {
						if here == "absent" || item.Kind == component.Unlisted && !ignorable(item) {
							continue
						}
						for _, d := range reconcile.Offers(item) {
							if d.Undecided() || d.Restores() || item.Kind == component.Unlisted && d.Outcome != reconcile.Ignore {
								continue
							}
							env, _ := oneApp(t, listed, recorded, here)
							c, _ := checkAll(t, env)
							settle(t, c, env, d)
							_, after := checkAll(t, env)
							for _, a := range after {
								if a.Key == item.Key || ignorable(a) || a.Key == "brew:app:Example App" && a.Kind == component.Unlisted {
									t.Errorf("after %v of %s, still asks about %s", d.Outcome, item.Key, a.Key)
								}
							}
						}
					}
				})
			}
		}
	}
}

// ignorable reports whether an item is something new that offers Ignore.
func ignorable(item component.Item) bool {
	return item.Kind == component.Unlisted && strings.Contains(componenttest.Offers(item), "i")
}

// settle carries out d, which installs nothing, as resolve does.
func settle(t *testing.T, c *Component, env *component.Env, d component.Decision) {
	t.Helper()
	decisions := []component.Decision{d}
	if d.WritesRepo() {
		if _, err := c.Adopt(nil, &writer{root: env.Repo}, env, decisions); err != nil {
			t.Fatal(err)
		}
	}
	x := &componenttest.Executor{}
	if _, refused, err := c.Record(x, env, decisions); err != nil || len(refused)+len(x.Warnings) > 0 {
		t.Fatal(refused, x.Warnings, err)
	}
}

// With the app gone, its record covers what its name or bundle ID matches.
func TestAnAppsRecordOnceTheAppIsGone(t *testing.T) {
	fakeMac(t)
	for _, tt := range []struct {
		name, brewfile, record, installed string
		missing                           []string
	}{
		{"by its name", "cask \"example-app\"\nmas \"Example App\", id: 1234\n", "app:com.example.app\texample app\n", "", nil},
		{"one it can't match", "cask \"example-app\"\n", "app:com.example.app\tOther\n", "", []string{"brew:cask:example-app"}},
		{"a cask brew info doesn't know", "cask \"me/tap/unknown-app\"\n", "app:com.example.x\tUnknown App\n", "", []string{"brew:cask:me/tap/unknown-app"}},
		{"an installed cask of it", "cask \"example-app\"\n", "app:com.example.app\tExample App\n", "example-app@beta\n", []string{"brew:cask:example-app", "brew:cask:example-app@beta"}},
		{"another cask's entry", "cask \"example-app\"\n", "cask:example-app@beta\n", "", []string{"brew:cask:example-app"}},
		{"an entry beside another cask", "cask \"example-app\"\ncask \"example-app@beta\"\n", "cask:example-app\n", "example-app@beta\n", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env, _ := oneApp(t, "", "", "absent")
			componenttest.Write(t, env.Brewfile, tt.brewfile)
			componenttest.Write(t, ignored.File(env.Home), tt.record)
			componenttest.Write(t, filepath.Join(os.Getenv("FAKE_STATE"), "installed"), tt.installed)
			_, items := checkAll(t, env)
			var keys []string
			for _, item := range items {
				keys = append(keys, item.Key)
			}
			slices.Sort(keys)
			if !slices.Equal(keys, tt.missing) {
				t.Errorf("got %q, want %q", keys, tt.missing)
			}
		})
	}
}

func TestACaskIsOfAnAppItAloneQuits(t *testing.T) {
	for quit, want := range map[string]bool{
		`"com.example.App"`:                             true,
		`["com.example.app", "com.example.app.helper"]`: true,
		`["com.example.app", "com.example.autoupdate"]`: false,
		`"com.example.app.beta"`:                        false,
		`"com.example.application"`:                     false,
	} {
		c := cask{Artifacts: []map[string]json.RawMessage{{"uninstall": json.RawMessage(`[{"quit": ` + quit + `}]`)}}}
		if got := c.isOf(ignored.App("com.example.app", "Example")); got != want {
			t.Errorf("%s: %v", quit, got)
		}
	}
}

// A loop's cask reaches brew bundle whatever its name, so it can't be left
// out of what the checks read.
func TestAnIgnoredCaskInALoopFailsTheCheck(t *testing.T) {
	for record, brewfile := range map[string]string{
		"app:com.example.app": "%w[example-app].each { |c| cask c }\n",
		"cask:example-app":    "%w[app].each { |c| cask \"example-#{c}\" }\n",
	} {
		testIgnoredInALoop(t, record, brewfile)
	}
}

func testIgnoredInALoop(t *testing.T, record, brewfile string) {
	t.Helper()
	fakeMac(t)
	env, _ := oneApp(t, "", record, "by hand")
	componenttest.Write(t, env.Brewfile, brewfile)
	componenttest.Stub(t, "brew", `[ "$1 $2" = "bundle check" ] && { echo "→ Cask example-app needs to be installed."; exit 1; }
`+fakeBrew)
	c := New().(*Component)
	c.Check(env, false)
	if c.missing.Result != component.Error || c.missing.Detail != `macelium can't leave out cask "example-app", which this Mac ignores: it isn't on a line of its own in Brewfile` {
		t.Errorf("missing %+v", c.missing)
	}
}

func TestPreparingARestoreSkipsWhatThisMacIgnores(t *testing.T) {
	fakeMac(t)
	lists := map[string]string{formulaSkip: "wget", caskSkip: "example-app other", tapSkip: "me/tap", masSkip: "1234"}
	for list := range lists {
		t.Setenv(list, "")
	}
	env, _ := oneApp(t, "both", "brew:wget\ntap:Me/homebrew-tap\ncask:me/tap/Other\nvscode:me.ext\napp:com.example.app", "by hand")
	c, _ := checkAll(t, env)
	c.PrepareRestore(nil)
	for list, want := range lists {
		got := strings.Fields(os.Getenv(list))
		slices.Sort(got)
		if strings.Join(got, " ") != want {
			t.Errorf("%s=%q, want %q", list, got, want)
		}
	}
}

// Adding an installed cask, or a package of an ignored tap, deletes what
// would keep this Mac from it.
func TestUnignoringWhatWasAdded(t *testing.T) {
	fakeMac(t)
	env, _ := oneApp(t, "no", "brew:wget\ntap:me/tap\nbrew:me/tap/tool\nbrew:mas\napp:com.example.other\tOther\napp:com.example.app", "the cask's")
	c, items := checkAll(t, env)
	if len(items) != 1 || items[0].Key != "brew:cask:example-app" {
		t.Fatalf("%+v", items)
	}
	added := append(componenttest.Decide(reconcile.Share, items...),
		componenttest.Decided(reconcile.Share, component.Item{Kind: component.Unlisted, Key: "brew:formula:me/tap/tool"}, nil, nil),
		componenttest.Decided(reconcile.Share, component.Item{Kind: component.Missing, Key: "brew:formula:wget"}, nil, nil))
	// PrepareRestore skips it so as not to upgrade it.
	t.Setenv(caskSkip, "example-app")
	if written, err := c.unignore(history.New(t.TempDir(), t.TempDir()), env, added); err != nil || len(written) != 1 || os.Getenv(caskSkip) != "example-app" {
		t.Fatal(written, err)
	}
	if keys, _ := ignored.Keys(env.Home); !slices.Equal(keys, []string{"brew:wget", "brew:mas", "app:com.example.other"}) {
		t.Errorf("left %q", keys)
	}
	if written, err := c.unignore(history.New(t.TempDir(), t.TempDir()), env, added); err != nil || len(written) != 0 {
		t.Errorf("again: wrote %q, %v", written, err)
	}
}

// 177-D1 of https://github.com/dbaggott/macelium/issues/177.
func TestACaskBrewInfoCannotDescribeIsHeldBackBesideAnIgnoredCopy(t *testing.T) {
	const name, key = "me/tap/unknown", "brew:cask:me/tap/unknown"
	fakeMac(t)
	for _, tt := range []struct {
		name, brewfile, recorded, here string
		held                           bool
	}{
		{"a copy", "cask \"me/tap/unknown\"\n", "app:com.example.app", "by hand", true},
		{"the App Store's copy", "cask \"me/tap/unknown\"\n", "app:com.example.app", "the App Store's", true},
		{"a copy not ignored", "cask \"me/tap/unknown\"\ncask \"example-app\"\n", "", "by hand", false},
		{"no copy", "cask \"me/tap/unknown\"\n", "app:com.example.app", "absent", false},
		{"an installed cask's", "cask \"me/tap/unknown\"\ncask \"example-app\"\n", "app:com.example.app", "the cask's", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(caskSkip, "")
			env, ran := oneApp(t, "", tt.recorded, tt.here)
			componenttest.Write(t, env.Brewfile, tt.brewfile+"brew \"hello\"\n")
			c, items := checkAll(t, env)
			i := slices.IndexFunc(items, func(item component.Item) bool { return item.Key == key })
			if i < 0 {
				t.Fatalf("not reported: %+v", items)
			}
			item := items[i]
			if held := strings.Contains(item.Question, "such as Example App"); held != tt.held || strings.Contains(componenttest.Offers(item), "r") == tt.held {
				t.Errorf("asks %q, offers %q", item.Question, componenttest.Offers(item))
			}
			if offers := componenttest.Offers(item); !strings.Contains(offers, "m") || !strings.Contains(offers, "i") {
				t.Errorf("offers %q", offers)
			}
			c.PrepareRestore(nil)
			if skipped := slices.Contains(strings.Fields(os.Getenv(caskSkip)), "unknown"); skipped != tt.held {
				t.Errorf("%s=%q", caskSkip, os.Getenv(caskSkip))
			}
			x := &componenttest.Executor{}
			c.TakeOver(x, env, []component.Item{item})
			if err := c.Restore(x, env, componenttest.Decide(reconcile.Follow, item)); err != nil || len(x.Warnings) > 0 {
				t.Fatal(err, x.Warnings)
			}
			data, _ := os.ReadFile(ran)
			if strings.Contains(string(data), name) == tt.held || strings.Contains(string(data), "hello") {
				t.Errorf("ran %q", data)
			}
		})
	}
}
