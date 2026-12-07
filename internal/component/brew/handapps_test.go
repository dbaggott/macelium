package brew

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/reconcile"
)

// The app's bundle ID is com.example.app.
func TestChooseCask(t *testing.T) {
	const (
		names    = `[{"uninstall": [{"quit": "com.example.app"}]}]`
		other    = `[{"uninstall": [{"quit": ["com.example.other"]}]}]`
		zapOther = `[{"zap": [{"trash": ["~/Library/Preferences/org.other.thing.plist", "~/Library/Application Support/com.apple.sharedfilelist/x/com.apple.y.sfl*"]}]}]`
		nothing  = `[{"zap": [{"trash": "~/Library/Application Support/Example App"}]}]`
	)
	type casks map[string]string
	for name, c := range map[string]struct {
		casks casks
		want  string
	}{
		"a variant":                      {casks{"x": nothing, "x@beta": names}, "x"},
		"only a variant":                 {casks{"x@beta": nothing}, "x@beta"},
		"several, one naming the ID":     {casks{"x": nothing, "y": names, "z": other}, "y"},
		"several, none naming it":        {casks{"x": nothing, "y": nothing}, ""},
		"several, two naming it":         {casks{"x": names, "y": names}, ""},
		"one naming only another":        {casks{"x": other}, ""},
		"one whose zap names another":    {casks{"x": zapOther}, ""},
		"one naming nothing":             {casks{"x": nothing}, "x"},
		"a variant, the other dropped":   {casks{"x": other, "x@beta": names}, ""},
		"no cask":                        {nil, ""},
		"its helper":                     {casks{"x": `[{"zap": [{"trash": "~/Library/Caches/com.example.app.helper"}]}]`}, "x"},
		"its group container":            {casks{"x": `[{"zap": [{"trash": "~/Library/Group Containers/ABC12.com.example.app"}]}]`}, "x"},
		"a pattern":                      {casks{"x": `[{"zap": [{"trash": "~/Library/Preferences/Com.Example.App*.plist"}]}]`}, "x"},
		"a longer name it starts":        {casks{"x": `[{"uninstall": [{"signal": [["TERM", "com.example.application"]]}]}]`}, ""},
		"another app, and the dev's all": {casks{"x": `[{"zap": [{"trash": ["~/Library/Caches/com.example.*", "~/Library/Caches/org.other.thing"]}]}]`}, ""},
	} {
		var list []cask
		for token, artifacts := range c.casks {
			one := cask{Token: token}
			if err := json.Unmarshal([]byte(artifacts), &one.Artifacts); err != nil {
				t.Fatal(err)
			}
			list = append(list, one)
		}
		got, ok := chooseCask(list, "com.example.app")
		if ok != (c.want != "") || ok && got.Token != c.want {
			t.Errorf("%s: %q, %v", name, got.Token, ok)
		}
	}
}

func TestMeetsMacOS(t *testing.T) {
	for _, c := range []struct {
		comparison string
		versions   []string
		want       bool
	}{
		{">=", []string{"15"}, true},
		{">=", []string{"15.7"}, false},
		{">=", []string{"26"}, false},
		{"<=", []string{"15"}, true},
		{"<=", []string{"14"}, false},
		{"==", []string{"14", "15"}, true},
		{"==", []string{"14", "26"}, false},
		{"~>", []string{"15"}, false},
	} {
		if got := meetsMacOS("15.6.1", map[string][]string{c.comparison: c.versions}); got != c.want {
			t.Errorf("%s %v: %v", c.comparison, c.versions, got)
		}
	}
}

// A cask of two apps is one item, and none once either is ignored.
func TestACaskOfTwoAppsIsOneItem(t *testing.T) {
	Applications = t.TempDir()
	t.Cleanup(func() { Applications = "/nonexistent" })
	for _, app := range []string{"One", "Two"} {
		componenttest.Write(t, filepath.Join(Applications, app+".app/Contents/Info.plist"), `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.`+app+`</string></dict></plist>`)
	}
	const suite = `{"token": "suite", "artifacts": [{"app": ["One.app"]}, {"app": ["Two.app"]}]}`
	componenttest.Stub(t, "curl", `printf '[`+suite+`]\n200 "1"'`)
	componenttest.Stub(t, "brew", readsBrewfile+`case "$*" in *--installed) echo '{"casks": []}' ;; info*) echo '{"casks": [`+suite+`]}' ;; *) cat >/dev/null ;; esac`)
	env := ignoringEnv(t, "brew \"hello\"\n", "")
	env.StateDir = filepath.Join(env.Home, "state")
	c, items := checkAll(t, env)
	if len(items) != 1 || items[0].Key != "brew:cask:suite" || len(c.takeOvers["brew:cask:suite"].apps) != 2 {
		t.Fatalf("%+v", items)
	}
	settle(t, c, env, componenttest.Decide(reconcile.Ignore, items[0])[0])
	if _, items := checkAll(t, env); len(items) > 0 {
		t.Errorf("%+v", items)
	}
}
