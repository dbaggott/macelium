package brew

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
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

func excludeEnv(t *testing.T, brewfile, exclude string) *component.Env {
	t.Helper()
	home := t.TempDir()
	env := &component.Env{Home: home, Repo: home, Brewfile: filepath.Join(home, "Brewfile")}
	componenttest.Write(t, env.Brewfile, brewfile)
	if exclude != "" {
		componenttest.Write(t, ExcludeFile(home), exclude)
	}
	return env
}

func TestSharedBrewfileLeavesOutEachExcludedLine(t *testing.T) {
	env := excludeEnv(t, "tap \"me/tap\"\nbrew \"hello\"\nif OS.mac?\n  cask \"firefox\"\nend\nbrew \"hello\"\n",
		"# not here\n\ncask \"firefox\"\nbrew 'hello' # twice\n")
	got, err := SharedBrewfile(env)
	if err != nil {
		t.Fatal(err)
	}
	if want := "tap \"me/tap\"\nif OS.mac?\nend\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSharedBrewfileIsTheBrewfileWithNoExclusions(t *testing.T) {
	env := excludeEnv(t, "brew \"hello\"", "")
	if got, err := SharedBrewfile(env); err != nil || got != "brew \"hello\"" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestSharedBrewfileNamesEachExclusionItCannotApply(t *testing.T) {
	env := excludeEnv(t, "brew \"wget\",\n  args: []\n", "brew \"wget\"\nbrew \"hello\"\n")
	_, err := SharedBrewfile(env)
	exclude := ExcludeFile(env.Home)
	want := "these exclusions match no simple single-line entry of " + env.Brewfile + ":\n" +
		exclude + ":1: brew \"wget\"\n" + exclude + ":2: brew \"hello\""
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want:\n%s", err, want)
	}
	env = excludeEnv(t, "brew \"hello\"\n", "brew hello\nnpm \"x\"\nbrew \"hello\" # fine\n")
	_, err = SharedBrewfile(env)
	exclude = ExcludeFile(env.Home)
	want = "these lines of the exclusion file are not a brew, cask, tap, mas or vscode line naming one entry:\n" +
		exclude + ":1: brew hello\n" + exclude + ":2: npm \"x\""
	if err == nil || err.Error() != want {
		t.Errorf("got %v, want:\n%s", err, want)
	}
}

// A brew whose bundle check finds each formula it reads missing.
const readsStub = `
case "$2" in
check) sed -n 's/^brew "\(.*\)"$/→ Formula \1 needs to be installed./p'; exit 1 ;;
esac`

func TestAnExcludedEntryIsNotReportedMissing(t *testing.T) {
	componenttest.Stub(t, "brew", readsStub)
	env := excludeEnv(t, "brew \"hello\"\nbrew \"wget\"\n", "brew \"wget\"\n")
	c := New()
	c.Check(env, false)
	if got := strings.Join(component.Summaries(c.Checks()[1].Items), "\n"); got != "Formula hello needs to be installed." {
		t.Errorf("missing %q", got)
	}
}

func TestAnExclusionThatCannotApplyFailsTheChecks(t *testing.T) {
	componenttest.Stub(t, "brew", readsStub)
	env := excludeEnv(t, "brew \"hello\"\n", "brew \"wget\"\n")
	c := New()
	c.Check(env, true)
	for _, check := range c.Checks() {
		if check.Result != component.Error || !strings.Contains(check.Detail, "match no simple single-line entry") {
			t.Errorf("check %+v", check)
		}
	}
}

func TestInstallSendsTheSharedBrewfileLessItsExclusions(t *testing.T) {
	read := filepath.Join(t.TempDir(), "read")
	componenttest.Stub(t, "brew", `echo "brew $*" >>"`+read+`"; cat >>"`+read+`"`)
	env := excludeEnv(t, "brew \"hello\"\nbrew \"wget\"\n", "brew \"wget\"\n")
	componenttest.Write(t, LocalBrewfile(env.Home), "brew \"wget\"\n")
	if failed := install(&componenttest.Executor{}, env, true, nil, nil); len(failed) > 0 {
		t.Fatalf("failed %q", failed)
	}
	data, err := os.ReadFile(read)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if want := "brew bundle --file=-\nbrew \"hello\"\nbrew bundle --file=-\nbrew \"wget\"\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheUnlistedCheckCountsAnExcludedEntryListed(t *testing.T) {
	read := filepath.Join(t.TempDir(), "read")
	componenttest.Stub(t, "brew", `case "$2" in cleanup) cat >"`+read+`" ;; *) cat >/dev/null ;; esac`)
	env := excludeEnv(t, "brew \"hello\"\nbrew \"wget\"\n", "brew \"wget\"\n")
	New().Check(env, false)
	data, err := os.ReadFile(read)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `brew "wget"`) {
		t.Errorf("cleanup read %q, without the excluded entry", data)
	}
}

func TestInstallFailsTheSharedStepWhenAnExclusionCannotApply(t *testing.T) {
	componenttest.Stub(t, "brew", "exit 0")
	env := excludeEnv(t, "brew \"hello\"\n", "brew \"wget\"\n")
	x := &componenttest.Executor{}
	if failed := install(x, env, true, nil, nil); !slices.Equal(failed, []string{"brew bundle, the state repo's Brewfile"}) {
		t.Errorf("failed %q", failed)
	}
	if !strings.Contains(x.Output.String(), "Failed: these exclusions match no simple single-line entry") {
		t.Errorf("output %q", x.Output.String())
	}
}

func TestGoingOnPastAFailedBundleStillPinsAndUninstallsNothing(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	componenttest.Stub(t, "brew", `echo "brew $*" >>"`+ran+`"; [ "$1" != bundle ]`)
	for _, goOn := range []bool{false, true} {
		componenttest.Write(t, ran, "")
		env := excludeEnv(t, "brew \"hello\", pin: true\n", "")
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
