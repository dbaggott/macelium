package macos

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/catalog"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/settings"
)

// catalogComponent is a component with a catalog of its own, on a Mac whose
// defaults exports the user's domains as user has them, and the current
// host's as host does, and can't read com.example.unreadable. shared is the
// state repo's list.
func catalogComponent(t *testing.T, user, host, shared string) (*Component, *component.Env) {
	t.Helper()
	componenttest.Stub(t, "defaults", `case "$*" in *com.example.unreadable*) echo no >&2; exit 1 ;; esac
[ "$1" = -currentHost ] && entries='`+host+`' || entries='`+user+`'
printf '<plist version="1.0"><dict>%s</dict></plist>' "$entries"`)
	home := t.TempDir()
	t.Setenv("HOME", home)
	env := &component.Env{Home: home, Repo: home, Settings: filepath.Join(home, "macos.sh")}
	componenttest.Write(t, env.Settings, shared)
	c := NewComponent()
	c.Catalog = []catalog.Entry{
		{Domain: "com.example.unreadable", Key: "bar", Type: "bool", Default: "false", Description: "Never read"},
		{Domain: "com.example.d", Key: "bar", Type: "bool", Default: "false", Description: "Show the bar"},
		{CurrentHost: true, Domain: "com.example.d", Key: "bar", Type: "bool", Default: "false", Description: "Show the bar here"},
	}
	return c, env
}

const barOn = "<key>bar</key><true/>"

func TestACatalogSettingIsAnItemOnlyWhenChangedAndNamedByNoList(t *testing.T) {
	for _, tc := range []struct {
		name, user, shared, local, ignored string
		want                               bool
	}{
		{"changed", barOn, "", "", "", true},
		{"unset", "", "", "", "", false},
		{"at the default", "<key>bar</key><false/>", "", "", "", false},
		{"declared by the state repo", barOn, "setting com.example.d bar bool true\n", "", "", false},
		{"declared by its file", barOn, "setting ~/Library/Preferences/com.example.d.plist bar bool true\n", "", "", false},
		{"declared by this machine", barOn, "", "setting com.example.d bar bool true\n", "", false},
		{"ignored", barOn, "setting com.example.d bar bool false\n", "", "macos:com.example.d:bar", false},
		{"ignored, and declared by no list", barOn, "", "", "macos:com.example.d:bar", false},
		{"declared for the current host", barOn, "setting --current-host com.example.d bar bool true\nsetting com.example.d x int 1\n", "", "macos:currentHost:com.example.d:bar\nmacos:com.example.d:x", true},
		{"a value no declaration says", "<key>bar</key><dict/>", "", "", "", false},
	} {
		c, env := catalogComponent(t, tc.user, "", tc.shared)
		if tc.local != "" {
			componenttest.Write(t, settings.LocalList(env.Home), tc.local)
		}
		componenttest.Write(t, ignored.File(env.Home), tc.ignored)
		c.Check(env, false)
		if !tc.want {
			if c.macos.Result != component.Clean {
				t.Errorf("%s: check %+v", tc.name, c.macos)
			}
			continue
		}
		if len(c.macos.Items) != 1 {
			t.Errorf("%s: check %+v", tc.name, c.macos)
			continue
		}
		item := c.macos.Items[0]
		if item.Kind != component.Unlisted || item.Noun != component.Setting || item.Summary != "Show the bar: on (macOS default: off)" ||
			item.Title != "Show the bar" || item.Current != "on" || componenttest.Offers(item) != "lm" {
			t.Errorf("%s: item %+v", tc.name, item)
		}
	}
}

func TestACatalogSettingWithNoDefaultIsAnItemWheneverSetAndNamedByNoList(t *testing.T) {
	const size = "<key>size</key><integer>36</integer>"
	for _, tc := range []struct {
		name, user, shared, ignored string
		want                        bool
	}{
		{"set", size, "", "", true},
		{"unset", "", "", "", false},
		{"declared by the state repo", size, "setting com.example.d size int 36\n", "", false},
		{"ignored", size, "", "macos:com.example.d:size", false},
	} {
		c, env := catalogComponent(t, tc.user, "", tc.shared)
		c.Catalog = []catalog.Entry{{Domain: "com.example.d", Key: "size", Type: "int", NoDefault: true, Description: "Dock size"}}
		componenttest.Write(t, ignored.File(env.Home), tc.ignored)
		c.Check(env, false)
		if !tc.want {
			if c.macos.Result != component.Clean {
				t.Errorf("%s: check %+v", tc.name, c.macos)
			}
			continue
		}
		if len(c.macos.Items) != 1 {
			t.Errorf("%s: check %+v", tc.name, c.macos)
			continue
		}
		if item := c.macos.Items[0]; item.Kind != component.Unlisted || item.Summary != "Dock size: 36" || item.Current != "36" ||
			componenttest.Offers(item) != "lm" {
			t.Errorf("%s: item %+v", tc.name, item)
		}
	}
}

func TestAPerHostCatalogSettingIsReadAndWrittenAsPerHost(t *testing.T) {
	c, env := catalogComponent(t, "", barOn, "")
	c.Check(env, false)
	if len(c.macos.Items) != 1 {
		t.Fatalf("check %+v", c.macos)
	}
	if _, refused, err := c.Record(&componenttest.Executor{}, env, componenttest.Decide(reconcile.Local, c.macos.Items...)); err != nil || len(refused) != 0 {
		t.Fatalf("refused %+v, %v", refused, err)
	}
	if got, _ := os.ReadFile(settings.LocalList(env.Home)); string(got) != "setting --current-host com.example.d bar bool true # Show the bar here\n" {
		t.Errorf("macos.local.sh %q", got)
	}
	c.Check(env, false)
	if c.macos.Result != component.Clean {
		t.Errorf("check once declared %+v", c.macos)
	}
}

// A restore of every declared setting found is one of every setting that
// differs, whatever catalog settings were found beside them.
func TestACatalogSettingIsNoPartOfARestore(t *testing.T) {
	c, env := catalogComponent(t, barOn, "", "setting com.example.d other int 1\n")
	componenttest.Stub(t, "killall", "exit 1")
	c.Check(env, false)
	if len(c.macos.Items) != 2 {
		t.Fatalf("check %+v", c.macos)
	}
	x := &componenttest.Executor{}
	if err := c.Restore(x, env, componenttest.Decide(reconcile.Follow, c.macos.Items[0])); err != nil {
		t.Fatal(err)
	}
	if !c.written || len(c.differing) != 1 {
		t.Errorf("written %t, differing %v", c.written, c.differing)
	}
}
