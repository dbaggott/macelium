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
	"github.com/dbaggott/macelium/internal/reconcile"
)

func TestSimpleEntryTakesOnlyAWholeStatementOnItsLine(t *testing.T) {
	for line, want := range map[string]string{
		`brew "hello"`:                               "brew hello",
		`  cask 'firefox'  # a browser`:              "cask firefox",
		`tap "me/tap"`:                               "tap me/tap",
		`brew "wget", args: ["with-x"], link: false`: "brew wget",
		`brew "a", args: ["do", "#,"]`:               "brew a",
		`brew "wget",`:                               "",
		`brew "wget", args: [`:                       "",
		`brew "wget", \`:                             "",
		`brew "wget" do`:                             "",
		`brew "wget" if OS.mac?`:                     "",
		`mas "Xcode", id: 497799835`:                 "mas Xcode",
		`npm "x"`:                                    "",
		`brew("hello")`:                              "",
		`# brew "hello"`:                             "",
		`brew "x", restart_service: :always # a service`: "brew x",
	} {
		kind, name, ok := simpleEntry(line)
		got := ""
		if ok {
			got = kind + " " + name
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}

func ignoringEnv(t *testing.T, brewfile, record string) *component.Env {
	t.Helper()
	home := t.TempDir()
	env := &component.Env{Home: home, Repo: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, brewfile)
	if record != "" {
		componenttest.Write(t, ignored.File(home), record)
	}
	return env
}

func TestSharedBrewfileLeavesOutEachIgnoredEntry(t *testing.T) {
	env := ignoringEnv(t, "tap \"me/tap\"\nbrew \"hello\"\nif OS.mac?\n  cask \"firefox\"\nend\nbrew \"hello\"\n",
		"cask:firefox\nbrew:hello\ntap:gone/tap\n")
	got, err := SharedBrewfile(env)
	if err != nil {
		t.Fatal(err)
	}
	if want := "tap \"me/tap\"\nif OS.mac?\nend\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSharedBrewfileIsTheBrewfileWithNothingIgnored(t *testing.T) {
	env := ignoringEnv(t, "brew \"hello\"", "")
	if got, err := SharedBrewfile(env); err != nil || got != "brew \"hello\"" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestAnIgnoredEntryTheBrewfileStillBringsInIsAnError(t *testing.T) {
	const record = "cask:x\n"
	for brewfile, fails := range map[string]bool{
		"if OS.mac?\n  cask \"x\"\nend\n":                   false,
		"%w[a x].each { |n| cask n }\n":                     true,
		"%w[a x].each do |n|\n  cask n\nend\n":              true,
		"cask(\"x\")\n":                                     true,
		"if OS.mac? then cask \"x\" end\n":                  true,
		"instance_eval(File.read(\"other\"))\n":             true,
		"require \"./other\"\n":                             true,
		"cask \"x\",\n  greedy: true\n":                     true,
		"cask \"x\" if OS.mac?\n":                           true,
		"cask \"x\"\ncask \"x\" if OS.mac?\n":               true,
		"cask \"x\"\ninstance_eval(File.read(\"other\"))\n": false,
		"cask \"me/tap/X\"\n":                               false,
		"brew \"x\"\n":                                      false,
		"brew \"x\",\n  link: false\n":                      false,
		"brew(\"x\")\n":                                     false,
		"# cask \"x\",\nbrew \"y\" # x\n":                   false,
		"cask \"y\"\ncask \"x@beta\" if OS.mac?\n":          false,
	} {
		got, err := SharedBrewfile(ignoringEnv(t, brewfile, record))
		const want = `macelium can't leave out cask "x", which this Mac ignores: it isn't on a line of its own in Brewfile`
		if fails && (err == nil || err.Error() != want) || !fails && (err != nil || strings.Contains(withoutComments(got), "cask \"x\"\n")) {
			t.Errorf("%q: got %q, %v", brewfile, got, err)
		}
	}
}

// A brew whose bundle check finds each formula it reads missing.
const readsStub = readsBrewfile + `
case "$2" in
check) sed -n 's/^brew "\(.*\)"$/→ Formula \1 needs to be installed./p'; exit 1 ;;
esac`

func TestAnIgnoredEntryIsNotReportedMissing(t *testing.T) {
	componenttest.Stub(t, "brew", readsStub)
	env := ignoringEnv(t, "brew \"hello\"\nbrew \"wget\"\n", "brew:wget\n")
	c := New()
	c.Check(env, false)
	if got := strings.Join(component.Summaries(c.Checks()[1].Items), "\n"); got != "Formula hello needs to be installed." {
		t.Errorf("missing %q", got)
	}
}

func TestAnIgnoredEntryThatCannotBeLeftOutFailsTheChecks(t *testing.T) {
	componenttest.Stub(t, "brew", readsStub)
	env := ignoringEnv(t, "brew(\"wget\")\n", "brew:wget\n")
	c := New()
	c.Check(env, true)
	for _, check := range c.Checks() {
		if check.Result != component.Error || !strings.Contains(check.Detail, "can't leave out") {
			t.Errorf("check %+v", check)
		}
	}
}

func TestInstallSendsEachBrewfileLessWhatIsIgnored(t *testing.T) {
	read := filepath.Join(t.TempDir(), "read")
	componenttest.Stub(t, "brew", `echo "brew $*" >>"`+read+`"; cat >>"`+read+`"`)
	env := ignoringEnv(t, "brew \"hello\"\nbrew \"wget\"\n", "brew:wget\n")
	componenttest.Write(t, LocalBrewfile(env.Home), "brew \"wget\"\nbrew \"tree\"\n")
	if failed, ok := new(Component).install(&componenttest.Executor{}, env, nil, nil, nil); !ok {
		t.Fatalf("failed %q", failed)
	}
	data, err := os.ReadFile(read)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if want := "brew bundle --file=-\nbrew \"hello\"\nbrew bundle --file=-\nbrew \"tree\"\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestAnIgnoredEntryInABlockCountsAsListed(t *testing.T) {
	componenttest.Stub(t, "brew", `[ "$2" = --formula ] && { echo '{"formulae": [{"name": "wget", "full_name": "wget", "installed": [{"installed_on_request": true}]}]}'; exit; }
[ "$2" = list ] && { echo hello; exit; }
`+readsBrewfile+`cat >/dev/null`)
	env := ignoringEnv(t, "brew \"hello\"\nif ENV[\"WORK\"]\n  brew \"wget\"\nend\n", "brew:wget\n")
	if _, items := checkAll(t, env); len(items) > 0 {
		t.Errorf("%+v", items)
	}
}

func TestInstallFailsTheSharedStepWhenAnIgnoredEntryCannotBeLeftOut(t *testing.T) {
	componenttest.Stub(t, "brew", "exit 0")
	env := ignoringEnv(t, "brew(\"wget\")\n", "brew:wget\n")
	x := &componenttest.Executor{}
	if _, ok := new(Component).install(x, env, nil, nil, nil); ok || !slices.Equal(x.Failures(), []string{"brew bundle, the state repo's Brewfile"}) {
		t.Errorf("failed %q", x.Failures())
	}
	if !strings.Contains(x.Output.String(), "Failed: macelium can't leave out") {
		t.Errorf("output %q", x.Output.String())
	}
}

func TestRestoreGoesOnPastAFailedBundleToThePinsAndUninstallsNothing(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	componenttest.Stub(t, "brew", `echo "brew $*" >>"`+ran+`"; [ "$1" = bundle ] || exit 0; echo "Installing gone has failed!"; exit 1`)
	env := ignoringEnv(t, "brew \"hello\", pin: true\nbrew \"gone\", pin: true\n", "")
	x := &componenttest.Executor{}
	err := new(Component).Restore(x, env, []component.Decision{
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:formula-pin:hello", Kind: component.Modified}, &component.Entry{}, &component.Entry{}),
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:formula-pin:gone", Kind: component.Modified}, &component.Entry{}, &component.Entry{}),
		componenttest.Decided(reconcile.Follow, component.Item{Key: "brew:formula:extra", Kind: component.Unlisted, Summary: "formula extra"}, &component.Entry{}, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(ran)
	if got := string(data); !strings.Contains(got, "brew pin --formula hello") || strings.Contains(got, "pin --formula gone") || strings.Contains(got, "uninstall") {
		t.Errorf("ran %q", got)
	}
	if want := []string{"brew pin --formula gone", "uninstall formula extra"}; !slices.Equal(x.Unrun, want) {
		t.Errorf("not run %q, want %q", x.Unrun, want)
	}
}

// What Homebrew 7.0.20 prints, its errors after its own lines.
func TestRunBundleNamesTheEntryThatFailedAndWhy(t *testing.T) {
	componenttest.Stub(t, "brew", `cat <<'EOF'
Installing hello
Installing no-such-cask
Installing no-such-cask has failed!
`+"`brew bundle`"+` failed! 1 Brewfile dependency failed to install
Warning: Cask 'no-such-cask' is unavailable: No Cask with this name exists.
Error: No casks found for no-such-cask.
EOF
exit 1`)
	x := &componenttest.Executor{}
	new(Component).runBundle(x, "step", "cask \"no-such-cask\"\nbrew \"hello\"\n")
	if want := []string{"cask no-such-cask: Cask 'no-such-cask' is unavailable: No Cask with this name exists."}; !slices.Equal(x.Failure, want) {
		t.Errorf("failed %q, want %q", x.Failure, want)
	}
}

// brew bundle installs nothing when it can't clone a tap no Brewfile lists.
func TestRunBundleRunsAgainWithoutATapItCannotClone(t *testing.T) {
	t.Setenv(formulaSkip, "")
	ran := filepath.Join(t.TempDir(), "ran")
	componenttest.Stub(t, "brew", `echo "$`+formulaSkip+`" >>"`+ran+`"
case "$`+formulaSkip+`" in *me/nope/thing*) exit 0 ;; esac
echo "Error: Failure while executing; '/usr/bin/env git -c core.hooksPath=/dev/null clone --origin=origin https://github.com/me/homebrew-nope /opt/homebrew/Library/Taps/me/homebrew-nope' exited with 128."
exit 1`)
	x := &componenttest.Executor{}
	failed, ok := new(Component).runBundle(x, "step", "brew \"me/nope/thing\"\nbrew \"tree\"\n")
	if want := []string{"formula me/nope/thing: Homebrew couldn't add its tap, me/nope"}; ok || len(failed) != 1 || !slices.Equal(x.Failure, want) {
		t.Errorf("ok %v, failed %q, want %q", ok, x.Failure, want)
	}
	if data, _ := os.ReadFile(ran); strings.Count(string(data), "\n") != 2 {
		t.Errorf("brew bundle ran with the skip lists %q", data)
	}
}

func TestLeaveWithheldLeavesOutOnlyAWholeStatement(t *testing.T) {
	for text, want := range map[string]string{
		"brew \"jq\"\nvscode \"me.ext\" if OS.mac?\n":                         "brew \"jq\"\n",
		"brew \"jq\"\nvscode \"Me.Ext\" unless ENV[\"CI\"] # mine\n":          "brew \"jq\"\n",
		"brew \"jq\"\nvscode \"me.ext\"\n":                                    "brew \"jq\"\n",
		"brew \"jq\"\n":                                                       "brew \"jq\"\n",
		"vscode \"me.ext\" if OS.mac? &&\n  true\n":                           "stuck",
		"vscode \"me.ext\" if OS.mac? and\n  true\n":                          "stuck",
		"vscode \"me.ext\" if [1,\n  2].any?\n":                               "stuck",
		"%w[me.ext].each { |x| vscode x }\n":                                  "stuck",
		"vscode \"me.ext\" if OS.mac?\n%w[me.ext].each { |x| vscode x }\n":    "stuck",
		"vscode \"me.ext\" if OS.mac?\ninstance_eval(File.read(\"other\"))\n": "stuck",
	} {
		got, stuck := leaveWithheld(text, []entryRef{{"vscode", "me.ext"}})
		if stuck != nil {
			got = "stuck"
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
