package mise

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// The shell tests cover what resolve does with the real mise.

// lists is a version as mise ls --json has it, in HOME's file source.
func lists(version, request, source, installed string) string {
	return `{"version":"` + version + `","requested_version":"` + request + `","installed":` + installed + `,"source":{"type":"mise.toml","path":"HOME/` + source + `"}}`
}

const (
	sharedFile = ".config/mise/config.toml"
	ownFile    = ".config/mise/config.local.toml"
)

// check returns a component that checked a home where mise ls --current prints
// tools, and shared without this Mac's own files, both naming the home HOME,
// and disable_tools is disabled. chezmoi manages config.toml.
func check(t *testing.T, tools, shared, disabled string) (*Component, *component.Env) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	named := func(s string) string { return strings.ReplaceAll(s, "HOME", home) }
	componenttest.Write(t, filepath.Join(home, sharedFile), "[tools]\n")
	componenttest.Write(t, filepath.Join(home, ownFile), "")
	out := t.TempDir()
	componenttest.Write(t, filepath.Join(out, "disabled"), disabled)
	componenttest.Write(t, filepath.Join(out, "tools"), named(tools))
	componenttest.Write(t, filepath.Join(out, "shared"), named(shared))
	componenttest.Write(t, filepath.Join(out, "files"), named(`[{"path":"HOME/`+ownFile+`","tools":["node"]},{"path":"HOME/`+sharedFile+`","tools":["node"]}]`))
	componenttest.Stub(t, "chezmoi", "echo "+sharedFile)
	componenttest.Stub(t, "mise", `case "$*" in
*"ls --current --json") if [ -n "$MISE_IGNORED_CONFIG_PATHS" ]; then echo "$MISE_IGNORED_CONFIG_PATHS" >"`+out+`/ignored"; cat "`+out+`/shared"; else cat "`+out+`/tools"; fi ;;
*"config ls --json") cat "`+out+`/files" ;;
*"config get"*disable_tools) cat "`+out+`/disabled" ;;
*"ls --installed ruby") printf 'ruby  3.3.0\nruby  3.4.1\n' ;;
esac`)
	t.Setenv("MISE_IGNORED_CONFIG_PATHS", "")
	c, env := &Component{}, &component.Env{Home: home}
	c.Check(env, false)
	if c.mise.Result == component.Error {
		t.Fatal(c.mise.Detail)
	}
	if ignored, err := os.ReadFile(filepath.Join(out, "ignored")); err == nil && strings.TrimSpace(string(ignored)) != filepath.Join(home, ownFile) {
		t.Errorf("read the state repo's versions without %s", ignored)
	}
	return c, env
}

func TestItemsCarryEveryField(t *testing.T) {
	c, env := check(t, `{"node":[`+lists("22.1.0", "22", ownFile, "false")+`],"go":[`+lists("1.23.0", "1.23", sharedFile, "false")+`],"zig":[`+lists("1.0", "1", sharedFile, "true")+`]}`,
		`{"node":[`+lists("20.1.0", "20", sharedFile, "false")+`]}`, "")
	items := componenttest.Items(c)
	if len(items) != 2 {
		t.Fatalf("items %+v", items)
	}
	for i, want := range []struct {
		key, declared, source, offers string
		local                         bool
	}{
		{"mise:go", "1.23", sharedFile, "rmi", false},
		{"mise:node", "22", ownFile, "ormi", true},
	} {
		componenttest.AssertItem(t, items[i], "mise", component.Missing)
		if it := items[i]; it.Key != want.key || it.Declared != want.declared || it.Source != filepath.Join(env.Home, want.source) || it.Local != want.local || componenttest.Offers(it) != want.offers {
			t.Errorf("item %+v, offers %q, want %+v", it, componenttest.Offers(it), want)
		}
	}
	if s := items[1].InsteadOf; s == nil || s.Shared != "20" || s.Source != filepath.Join(env.Home, sharedFile) || s.Installed {
		t.Errorf("instead of %+v", s)
	}
}

func TestAScopedPackagesToolAndVersionAreToldApart(t *testing.T) {
	it := component.Item{Key: "mise:npm:@a/b"}
	if tool(it) != "npm:@a/b" || spec(it) != "npm:@a/b" {
		t.Errorf("tool %q, spec %q", tool(it), spec(it))
	}
	it = component.Item{Key: "mise:npm:@a/b@1.2.0", Version: "1.2.0", Declared: "1"}
	if tool(it) != "npm:@a/b" || spec(it) != "npm:@a/b@1" {
		t.Errorf("version: tool %q, spec %q", tool(it), spec(it))
	}
}

func TestAHandEditThatRemovedTheRequestCounts(t *testing.T) {
	for _, still := range []bool{true, false} {
		c, env := check(t, `{"node":[`+lists("20.1.0", "20", ownFile, "false")+`,`+lists("22.1.0", "22", ownFile, "false")+`]}`, `{}`, "")
		version := componenttest.Items(c)[0].Several.Items[0]
		if !still {
			componenttest.Stub(t, "mise", `case "$*" in *"config ls --json") echo '[{"path":"`+version.Source+`","tools":["node"]}]' ;; esac`)
		}
		// The stub's unuse changes nothing, as mise's does when it finds none.
		written, refused, err := c.Record(&componenttest.Executor{}, env, componenttest.Decide(reconcile.Follow, version))
		if err != nil || len(written) != 0 || (len(refused) == 1) != still {
			t.Errorf("still requested %v: written %v, refused %+v, err %v", still, written, refused, err)
		}
		if still && (refused[0].Path != version.Source || !strings.HasSuffix(refused[0].Why, ": mise unuse found no request node@20")) {
			t.Errorf("refused %+v", refused[0])
		}
	}
}

func TestToolsCompareByTheTable(t *testing.T) {
	c, _ := check(t, `{"go":[`+lists("1.23.0", "1.23", sharedFile, "true")+`],"node":[`+lists("22.1.0", "22", ownFile, "true")+`],"zig":[`+lists("1.0", "1", sharedFile, "false")+`]}`,
		`{"ruby":[`+lists("3.4.1", "3.4", sharedFile, "true")+`]}`, `["ruby", "perl"]`)
	want := map[string]struct {
		as         component.Treatment
		reconciled bool
	}{
		"mise:go":   {component.AsShared, true},
		"mise:zig":  {component.AsShared, false},
		"mise:node": {component.AsLocal, true},
		"mise:ruby": {component.AsIgnored, true},
		"mise:perl": {component.AsIgnored, true},
	}
	if len(c.mise.Compared) != len(want) {
		t.Fatalf("%+v", c.mise.Compared)
	}
	for _, item := range c.mise.Compared {
		if w := want[item.ID]; item.Treatment() != w.as || item.Reconciled != w.reconciled {
			t.Errorf("%s: %q, reconciled %v", item.ID, item.Treatment(), item.Reconciled)
		}
		if item.ID == "mise:ruby" && (!item.OnMac() || item.Mac.Value != "3.3.0, 3.4.1" || item.Repo == nil || item.Repo.Value != "3.4") || item.ID == "mise:perl" && item.OnMac() {
			t.Errorf("%s: %+v, %+v", item.ID, item.Mac, item.Repo)
		}
	}
}

// Restore installs what was decided, and what a config written since the
// Check newly requests, but never a version the Check found missing and
// that was not decided.
func TestRestoreInstallsWhatWasDecidedAndWhatTheConfigNowRequests(t *testing.T) {
	for _, tc := range []struct {
		name   string
		decide bool
		now    string
		want   string
	}{
		{"nothing decided, nothing written", false, "", ""},
		{"go decided", true, "", "install go@1.23.0"},
		{"a config written", false, `,"zig":[` + lists("1.0", "1", sharedFile, "false") + `]`, "install zig@1.0"},
		{"go decided and a config written", true, `,"zig":[` + lists("1.0", "1", sharedFile, "false") + `]`, "install go@1.23.0 zig@1.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tools := `"node":[` + lists("22.1.0", "22", ownFile, "false") + `],"go":[` + lists("1.23.0", "1.23", sharedFile, "false") + `]`
			c, env := check(t, `{`+tools+`}`, `{}`, "")
			ran := filepath.Join(t.TempDir(), "ran")
			componenttest.Stub(t, "mise", `case "$*" in
*"ls --current --json") echo '{`+strings.ReplaceAll(tools+tc.now, "HOME", env.Home)+`}' ;;
*install*) echo "$*" >>"`+ran+`" ;;
esac`)
			var decisions []component.Decision
			if tc.decide {
				for _, item := range c.mise.Items {
					if item.Title == "go" {
						decisions = append(decisions, componenttest.Decide(reconcile.Follow, item)...)
					}
				}
				if len(decisions) == 0 {
					t.Fatalf("no go item: %+v", c.mise.Items)
				}
			}
			if err := c.Restore(&componenttest.Executor{}, env, decisions); err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(ran)
			got := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(data)), "-C "+env.Home+" "))
			if got != tc.want {
				t.Errorf("ran %q, want %q", got, tc.want)
			}
		})
	}
}
