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
	"github.com/dbaggott/macelium/internal/ignored"
)

// A Homebrew with the casks example-app and example-app@beta, both of which
// install Example App 2.0. $S/installed has the casks installed, and $S/mas
// exists when mas is installed, which lists the app when it has a receipt. It
// logs what each brew bundle and brew install was given in $S/ran.
const fakeBrew = `
S=$FAKE_STATE A=$FAKE_APPLICATIONS
has() { grep -qx "$1" "$S/installed"; }
case "$1 $2" in
"bundle cleanup")
  listed=$(cat)
  found=
  for c in $(cat "$S/installed"); do
    case "$listed" in *"cask \"$c\""*) ;; *) [ -n "$found" ] || echo "Would uninstall casks:"; echo "$c"; found=1 ;; esac
  done
  [ -z "$found" ] ;;
"bundle check")
  unmet=
  while read -r word name; do
    case "$word $name" in
    cask*) c=$(echo "$name" | tr -d '"'); has "$c" || { echo "→ Cask $c needs to be installed."; unmet=1; } ;;
    mas*) [ -e "$S/mas" ] && [ -e "$A/Example App.app/Contents/_MASReceipt" ] || { echo "→ App Example App needs to be installed."; unmet=1; } ;;
    esac
  done
  [ -z "$unmet" ] ;;
"bundle --file=-") cat >>"$S/ran" ;;
"install "*) echo "$*" >>"$S/ran" ;;
"info --cask")
  shift 3
  if [ "$1" = --installed ]; then set -- $(cat "$S/installed"); fi
  sep=
  printf '{"casks": ['
  for c; do
    installed=null; has "$c" && installed='"2.0"'
    printf '%s{"token": "%s", "version": "2.0", "installed": %s, "artifacts": [{"app": ["Example App.app"]}]}' "$sep" "$c" "$installed"
    sep=,
  done
  printf ']}' ;;
esac`

// oneApp sets up a Mac that lists Example App as listed says, ignores it
// under the key recorded, and has it as here says.
func oneApp(t *testing.T, listed, recorded, here string) (env *component.Env, ran string) {
	t.Helper()
	Applications = t.TempDir()
	t.Cleanup(func() { Applications = "/nonexistent" })
	const caskLine, masLine = "cask \"example-app\"\n", "mas \"Example App\", id: 1234\n"
	brewfile, exclude := "brew \"hello\"\n", ""
	switch listed {
	case "cask":
		brewfile += caskLine
	case "mas":
		brewfile += masLine
	case "both":
		brewfile += caskLine + masLine
	case "excluded cask":
		brewfile, exclude = brewfile+caskLine, caskLine
	case "excluded mas":
		brewfile, exclude = brewfile+masLine, "mas \"Example App\"\n"
	}
	env = excludeEnv(t, brewfile, exclude)
	env.StateDir = filepath.Join(env.Home, "state")
	if recorded != "" {
		componenttest.Write(t, ignored.File(env.Home), recorded+"\tExample App\n")
	}
	s := t.TempDir()
	contents := filepath.Join(Applications, "Example App.app/Contents")
	if here != "absent" {
		componenttest.Write(t, filepath.Join(contents, "Info.plist"), `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.app</string><key>CFBundleShortVersionString</key><string>1.0</string></dict></plist>`)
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

const toSwitch = " To switch, uninstall example-app@beta and skip this, then run `macelium apply` again."

func TestSaysHowToSwitchFromACaskNoBrewfileLists(t *testing.T) {
	fakeMac(t)
	for _, tt := range []struct{ name, shared, local, want string }{
		{"unlisted", "", "", toSwitch},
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
			want := "example-app can't be installed: example-app@beta already provides Example App." + tt.want
			if items[i].Question != want {
				t.Errorf("got %q\nwant %q", items[i].Question, want)
			}
		})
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
			var item component.Item
			c := &Component{keptOut: map[string]keptOut{}}
			c.settleCask(cs, "suite", &item)
			if !strings.HasPrefix(item.Question, "suite can't be installed: one@beta already provides One.") {
				t.Fatalf("asks %q", item.Question)
			}
			if got := strings.Contains(item.Question, "To switch, uninstall one@beta"); got != tt.want {
				t.Errorf("asks %q", item.Question)
			}
		})
	}
}

// R30 to R32 of https://github.com/dbaggott/macelium/issues/141.
func TestOneAppHoweverListedIgnoredAndInstalled(t *testing.T) {
	const (
		missingCask = "brew:cask:example-app missing"
		missingMas  = "brew:app:Example App missing"
		replace     = ": Homebrew can't take over your copy of Example App: you have 1.0, Homebrew has 2.0."
	)
	fakeMac(t)
	for _, listed := range []string{"no", "cask", "mas", "both", "excluded cask", "excluded mas"} {
		for _, recorded := range []string{"", "app:com.example.app", "mas:1234"} {
			for _, here := range []string{"absent", "the cask's", "another cask's", "the App Store's", "the App Store's, without mas", "by hand"} {
				t.Run(strings.Join([]string{"listed " + listed, "ignored " + recorded, here}, "/"), func(t *testing.T) {
					// An App Store ID no longer counts.
					ignores := recorded == "app:com.example.app"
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
					if listed == "cask" || listed == "both" {
						switch here {
						case "absent":
							want = append(want, missingCask)
						case "the cask's":
						case "by hand":
							want = append(want, missingCask+replace)
						case "another cask's":
							want = append(want, missingCask+": example-app can't be installed: example-app@beta already provides Example App."+toSwitch)
							never = append(never, "example-app")
						default:
							want = append(want, missingCask+": example-app can't be installed: the App Store already provides Example App.")
							never = append(never, "example-app")
						}
					}
					if listed == "mas" || listed == "both" {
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
					for _, item := range items {
						line := item.Key + " " + string(item.Kind)
						if item.AdoptAlone {
							line += " alone"
						}
						if item.Offers(component.Ignore) {
							line += " ignorable"
							if item.Ignored.Key != "app:com.example.app" {
								t.Errorf("ignored as %s", item.Ignored.Key)
							}
						}
						if item.Question != "" {
							line += ": " + item.Question
						}
						got = append(got, line)
						if item.Kind == component.Missing && item.Offers(component.Restore) {
							restore = append(restore, item)
						}
					}
					slices.Sort(got)
					slices.Sort(want)
					if !slices.Equal(got, want) {
						t.Fatalf("got %q\nwant %q", got, want)
					}
					x := &componenttest.Executor{Answer: true}
					c.TakeOver(x, restore)
					if err := c.Restore(x, env, restore); err != nil {
						t.Fatal(err)
					}
					data, _ := os.ReadFile(ran)
					for _, n := range never {
						if strings.Contains(string(data), n) {
							t.Errorf("installed %s: %s", n, data)
						}
					}

					for _, item := range items {
						if here == "absent" || item.Kind == component.Unlisted && !item.Offers(component.Ignore) {
							continue
						}
						for _, r := range []component.Resolution{component.Ignore, component.AdoptLocal, component.AdoptAll} {
							if !item.Offers(r) || item.Kind == component.Unlisted && r != component.Ignore {
								continue
							}
							env, _ := oneApp(t, listed, recorded, here)
							c, _ := checkAll(t, env)
							settle(t, c, env, item, r)
							_, after := checkAll(t, env)
							for _, a := range after {
								if a.Key == item.Key || a.Offers(component.Ignore) || a.Key == "brew:app:Example App" && a.Kind == component.Unlisted {
									t.Errorf("after %s of %s, still asks about %s", r, item.Key, a.Key)
								}
							}
						}
					}
				})
			}
		}
	}
}

// settle makes r for item as apply does.
func settle(t *testing.T, c *Component, env *component.Env, item component.Item, r component.Resolution) {
	t.Helper()
	items := []component.Item{item}
	var err error
	switch r {
	case component.Ignore:
		_, err = ignored.Add(env.Home, []component.Ignored{item.Ignored})
	case component.AdoptLocal:
		_, _, err = c.AdoptLocal(nil, env, items)
	case component.AdoptAll:
		_, err = c.Adopt(nil, &writer{root: env.Repo}, env, items)
	}
	if err != nil {
		t.Fatal(err)
	}
	left, err := c.Leftovers(env, items)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ignored.Add(env.Home, left); err != nil {
		t.Fatal(err)
	}
}
