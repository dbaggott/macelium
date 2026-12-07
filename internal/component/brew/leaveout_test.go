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
const readsStub = `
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
	if failed := install(&componenttest.Executor{}, env, true, nil, nil); len(failed) > 0 {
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

func TestTheUnlistedCheckCountsAnIgnoredEntryListed(t *testing.T) {
	read := filepath.Join(t.TempDir(), "read")
	componenttest.Stub(t, "brew", `case "$2" in cleanup) cat >"`+read+`" ;; *) cat >/dev/null ;; esac`)
	env := ignoringEnv(t, "brew \"hello\"\nif ENV[\"WORK\"]\n  brew \"wget\"\nend\n", "brew:wget\n")
	New().Check(env, false)
	data, err := os.ReadFile(read)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\nbrew \"wget\"") {
		t.Errorf("cleanup read %q, without the ignored entry", data)
	}
}

func TestInstallFailsTheSharedStepWhenAnIgnoredEntryCannotBeLeftOut(t *testing.T) {
	componenttest.Stub(t, "brew", "exit 0")
	env := ignoringEnv(t, "brew(\"wget\")\n", "brew:wget\n")
	x := &componenttest.Executor{}
	if failed := install(x, env, true, nil, nil); !slices.Equal(failed, []string{"brew bundle, the state repo's Brewfile"}) {
		t.Errorf("failed %q", failed)
	}
	if !strings.Contains(x.Output.String(), "Failed: macelium can't leave out") {
		t.Errorf("output %q", x.Output.String())
	}
}

func TestGoingOnPastAFailedBundleStillPinsAndUninstallsNothing(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	componenttest.Stub(t, "brew", `echo "brew $*" >>"`+ran+`"; [ "$1" != bundle ]`)
	for _, goOn := range []bool{false, true} {
		componenttest.Write(t, ran, "")
		env := ignoringEnv(t, "brew \"hello\", pin: true\n", "")
		c := &Component{}
		if goOn {
			c.GoOnPastFailures()
		}
		err := c.Restore(&componenttest.Executor{}, env, []component.Item{
			{Key: "brew:formula-pin:hello", Kind: component.Modified},
			{Key: "brew:formula:extra", Kind: component.Unlisted},
		})
		if err == nil || !strings.Contains(err.Error(), "nothing was uninstalled") {
			t.Errorf("goOn %v: err %v", goOn, err)
		}
		data, _ := os.ReadFile(ran)
		if got := strings.Contains(string(data), "brew pin"); got != goOn || strings.Contains(string(data), "uninstall") {
			t.Errorf("goOn %v: ran %q", goOn, data)
		}
	}
}
