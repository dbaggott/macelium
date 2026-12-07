package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const export = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>on</key><true/>
<key>count</key><integer>-3</integer>
<key>ratio</key><real>1.5</real>
<key>name</key><string>hello</string>
<key>colors</key><array><string>red</string><string>green</string></array>
<key>none</key><array/>
<key>mixed</key><array><string>a</string><integer>1</integer></array>
<key>nested</key><dict><key>k</key><integer>1</integer><key>s</key><string>a/b</string></dict>
<key>when</key><date>2020-01-01T00:00:00Z</date>
<key>a.b</key><string>dotted</string>
<key>AppleSymbolicHotKeys</key><dict>
  <key>64</key><dict><key>enabled</key><false/></dict>
  <key>65</key><dict><key>enabled</key><true/></dict>
</dict>
</dict></plist>`

func domain(t *testing.T) Domain {
	t.Helper()
	d, err := ParseDomain([]byte(export))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCompareGivesTheCurrentValueAsThePlanShowsIt(t *testing.T) {
	d := domain(t)
	for _, c := range []struct {
		setting Setting
		current string
		same    bool
	}{
		{Setting{Key: "on", Type: "bool", Values: []string{"true"}}, "true", true},
		{Setting{Key: "on", Type: "bool", Values: []string{"false"}}, "true", false},
		{Setting{Key: "count", Type: "int", Values: []string{"-3"}}, "-3", true},
		{Setting{Key: "ratio", Type: "float", Values: []string{"1.50"}}, "1.500000", true},
		{Setting{Key: "ratio", Type: "float", Values: []string{"1.25"}}, "1.500000", false},
		{Setting{Key: "name", Type: "string", Values: []string{"hello"}}, "hello", true},
		{Setting{Key: "a.b", Type: "string", Values: []string{"dotted"}}, "dotted", true},
		{Setting{Key: "colors", Type: "array", Values: []string{"red", "green"}}, `["red","green"]`, true},
		{Setting{Key: "colors", Type: "array", Values: []string{"green", "red"}}, `["red","green"]`, false},
		{Setting{Key: "colors", Type: "unordered-array", Values: []string{"green", "red"}}, `["red","green"]`, true},
		{Setting{Key: "none", Type: "array"}, `[]`, true},
		{Setting{Key: "mixed", Type: "array", Values: []string{"a", "1"}}, `["a",1]`, false},
		{Setting{Key: "missing", Type: "string", Values: []string{"x"}}, "(not set)", false},
		{Setting{Key: "count", Type: "string", Values: []string{"-3"}}, "-3 (integer)", false},
		{Setting{Key: "nested", Type: "string", Values: []string{"x"}}, `{"k":1,"s":"a\/b"} (dictionary)`, false},
		{Setting{Key: "when", Type: "string", Values: []string{"x"}}, "2020-01-01T00:00:00Z (date)", false},
		{Setting{Key: "AppleSymbolicHotKeys", Type: "hotkey", Values: []string{"64", "0", "49", "1048576"}}, "false", true},
		{Setting{Key: "AppleSymbolicHotKeys", Type: "hotkey", Values: []string{"65", "0", "49", "1048576"}}, "true", false},
		{Setting{Key: "AppleSymbolicHotKeys", Type: "hotkey", Values: []string{"66", "0", "49", "1048576"}}, "(not set)", false},
	} {
		current, same := c.setting.Compare(d)
		if current != c.current || same != c.same {
			t.Errorf("%s %s %v: got %q %v, want %q %v", c.setting.Key, c.setting.Type, c.setting.Values, current, same, c.current, c.same)
		}
	}
}

func TestNameAndDeclaredAreAsThePlanShowsThem(t *testing.T) {
	hotkey := Setting{Domain: "com.apple.symbolichotkeys", Key: "AppleSymbolicHotKeys", Type: "hotkey", Values: []string{"64", "0", "49", "1048576"}}
	if got := hotkey.Name(); got != "com.apple.symbolichotkeys AppleSymbolicHotKeys.64.enabled" {
		t.Errorf("name %q", got)
	}
	array := Setting{CurrentHost: true, Domain: "d", Key: "k", Type: "array", Values: []string{`a"b`, `c\d`}}
	if got := array.Name(); got != "d k (current host)" {
		t.Errorf("name %q", got)
	}
	if got := array.Declared(); got != `["a\"b","c\\d"]` {
		t.Errorf("declared %q", got)
	}
}

func TestWriteArgsAreDefaultsWrites(t *testing.T) {
	for _, c := range []struct {
		setting Setting
		want    []string
	}{
		{Setting{Domain: "d", Key: "k", Type: "bool", Values: []string{"true"}}, []string{"write", "d", "k", "-bool", "true"}},
		{Setting{CurrentHost: true, Domain: "d", Key: "k", Type: "float", Values: []string{"0.5"}}, []string{"-currentHost", "write", "d", "k", "-float", "0.5"}},
		{Setting{Domain: "d", Key: "k", Type: "unordered-array", Values: []string{"<a&b>", `"`}}, []string{"write", "d", "k", "-array", "<string>&lt;a&amp;b&gt;</string>", `<string>"</string>`}},
	} {
		if got := c.setting.WriteArgs(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	hotkey := Setting{Domain: "com.apple.symbolichotkeys", Key: "AppleSymbolicHotKeys", Type: "hotkey", Values: []string{"64", "0", "49", "1048576"}}.WriteArgs()
	if hotkey[3] != "-dict-add" || hotkey[4] != "64" || !strings.Contains(hotkey[5], "<integer>1048576</integer>") || !strings.Contains(hotkey[5], "<key>enabled</key><false/>") {
		t.Errorf("hotkey args %q", hotkey)
	}
}

func load(t *testing.T, content string) (*List, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "macos.sh")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	l, why := Load(path, "")
	return l, why, path
}

func TestLoadReadsEachDeclaration(t *testing.T) {
	l, why, _ := load(t, `setting -g AppleShowAllExtensions bool true
setting --current-host com.apple.x k unordered-array a b
disabled_hotkey 64 65535 49 1048576
restart_on_change com.apple.dock Dock
sandboxed_app com.apple.Safari Safari
touch_id_sudo
`)
	if l == nil {
		t.Fatal(why)
	}
	if l.Settings[0].Domain != "NSGlobalDomain" || !l.Settings[1].CurrentHost || l.Settings[2].Type != "hotkey" || l.TouchID == nil {
		t.Errorf("list %+v", l)
	}
	if got := l.RestartsFor("com.apple.dock"); !reflect.DeepEqual(got, []string{"Dock"}) {
		t.Errorf("restarts %q", got)
	}
	if got := l.RestartsFor("other"); !reflect.DeepEqual(got, FallbackRestarts) {
		t.Errorf("fallback %q", got)
	}
	if l.SandboxOf("com.apple.Safari") != 0 || l.SandboxOf("x") != -1 {
		t.Error("sandbox lookup")
	}
}

func TestLoadDropsAnArraysTrailingEmptyElements(t *testing.T) {
	l, why, _ := load(t, `setting com.apple.dock persistent-apps array ''
setting d k unordered-array a '' b '' ''
`)
	if l == nil {
		t.Fatal(why)
	}
	if got := l.Settings[0].Values; len(got) != 0 {
		t.Errorf("lone empty element: %q", got)
	}
	if got := l.Settings[0].WriteArgs(); !reflect.DeepEqual(got, []string{"write", "com.apple.dock", "persistent-apps", "-array"}) {
		t.Errorf("empty array args %q", got)
	}
	if got := l.Settings[1].Values; !reflect.DeepEqual(got, []string{"a", "", "b"}) {
		t.Errorf("trailing empty elements: %q", got)
	}
}

func TestLoadNamesEachDeclarationItGetsWrong(t *testing.T) {
	_, why, path := load(t, `setting d k int x
setting d k colour red
setting d k
disabled_hotkey 64 a 49 1
touch_id_sudo yes
`)
	want := "the settings list declares something wrongly:\n" +
		path + ":1: setting k: not one int value: x\n" +
		path + ":2: setting k: unknown type 'colour'\n" +
		path + ":3: setting takes a domain, a key, a type and a value\n" +
		path + ":4: disabled_hotkey 64: 'a' is not a number\n" +
		path + ":5: touch_id_sudo takes no arguments"
	if why != want {
		t.Errorf("got:\n%s\nwant:\n%s", why, want)
	}
}

func TestLoadNamesAListItCannotRead(t *testing.T) {
	if _, why := Load(filepath.Join(t.TempDir(), "missing.sh"), ""); !strings.HasPrefix(why, "cannot read the settings list ") {
		t.Errorf("got %q", why)
	}
	if _, why := Load("-h", ""); why != "cannot read the settings list ./-h" {
		t.Errorf("got %q", why)
	}
}

// loadBoth writes the state repo's list and this Mac's own, and loads them.
func loadBoth(t *testing.T, shared, local string) (*List, string, string, string) {
	t.Helper()
	dir := t.TempDir()
	sharedPath, localPath := filepath.Join(dir, "macos.sh"), filepath.Join(dir, "macos.local.sh")
	for path, content := range map[string]string{sharedPath: shared, localPath: local} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l, why := Load(sharedPath, localPath)
	return l, why, sharedPath, localPath
}

func TestLoadTakesTheLastDeclarationOfEachSetting(t *testing.T) {
	l, why, shared, local := loadBoth(t, `setting -g KeyRepeat int 2
setting --current-host -g KeyRepeat int 5
setting d k string first
setting d k string second
disabled_hotkey 64 65535 49 1048576
disabled_hotkey 65 65535 49 1572864
`, `setting NSGlobalDomain KeyRepeat int 1
disabled_hotkey 64 32 49 262144
`)
	if l == nil {
		t.Fatal(why)
	}
	type got struct {
		name, value, source string
		local               bool
	}
	want := []got{
		{"NSGlobalDomain KeyRepeat", "1", local, true},
		{"NSGlobalDomain KeyRepeat (current host)", "5", shared, false},
		{"d k", "second", shared, false},
		{"com.apple.symbolichotkeys AppleSymbolicHotKeys.64.enabled", "32", local, true},
		{"com.apple.symbolichotkeys AppleSymbolicHotKeys.65.enabled", "65535", shared, false},
	}
	if len(l.Settings) != len(want) {
		t.Fatalf("settings %+v", l.Settings)
	}
	for i, w := range want {
		s := l.Settings[i]
		// A hotkey's value here is its character, which tells the
		// declarations apart.
		value := s.Values[0]
		if s.Type == "hotkey" {
			value = s.Values[1]
		}
		if g := (got{s.Name(), value, s.Source, s.Local}); g != w {
			t.Errorf("setting %d: %+v, want %+v", i, g, w)
		}
	}
}

func TestLoadLeavesOutWhatTheLocalListLeavesUnmanaged(t *testing.T) {
	l, why, _, _ := loadBoth(t, `setting -g KeyRepeat int 2
setting --current-host -g KeyRepeat int 5
setting d k string kept
disabled_hotkey 64 65535 49 1048576
disabled_hotkey 65 65535 49 1048576
`, `unmanaged -g KeyRepeat
unmanaged_hotkey 64
setting d gone string x
unmanaged d gone
`)
	if l == nil {
		t.Fatal(why)
	}
	var names []string
	for _, s := range l.Settings {
		names = append(names, s.Name())
	}
	want := []string{"NSGlobalDomain KeyRepeat (current host)", "d k", "com.apple.symbolichotkeys AppleSymbolicHotKeys.65.enabled"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("settings %q, want %q", names, want)
	}
}

func TestLoadCombinesRestartsSandboxesAndTouchID(t *testing.T) {
	l, why, _, _ := loadBoth(t, "restart_on_change d A\nsandboxed_app s.one One\nsandboxed_app s.two Two\n",
		"restart_on_change d B\nsandboxed_app s.three Three\nsandboxed_app s.one Renamed\ntouch_id_sudo\n")
	if l == nil {
		t.Fatal(why)
	}
	if got := l.RestartsFor("d"); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Errorf("restarts %q", got)
	}
	want := []Sandbox{{Domain: "s.one", App: "Renamed"}, {Domain: "s.two", App: "Two"}, {Domain: "s.three", App: "Three"}}
	if !reflect.DeepEqual(l.Sandboxes, want) || l.TouchID == nil || !l.TouchID.Local {
		t.Errorf("list %+v", l)
	}
	if l, _, _, _ := loadBoth(t, "touch_id_sudo\n", "setting d k int 1\n"); l == nil || l.TouchID == nil || l.TouchID.Local {
		t.Error("touch_id_sudo in the state repo's list alone")
	}
	if l, _, shared, _ := loadBoth(t, "touch_id_sudo\n", "touch_id_sudo\n"); l == nil || l.TouchID == nil || *l.TouchID != (Origin{Source: shared, Both: true}) {
		t.Error("touch_id_sudo in both lists is the state repo's, and both's")
	}
	if l, _, _, local := loadBoth(t, "", "touch_id_sudo\ntouch_id_sudo\n"); l == nil || l.TouchID == nil || *l.TouchID != (Origin{Source: local, Local: true}) {
		t.Error("touch_id_sudo twice in the local list alone")
	}
}

func TestLoadLeavesOutTouchIDTheLocalListLeavesUnmanaged(t *testing.T) {
	for _, lists := range [][2]string{
		{"touch_id_sudo\n", "unmanaged touch_id_sudo\n"},
		{"touch_id_sudo\n", "unmanaged touch_id_sudo\ntouch_id_sudo\n"},
		{"", "touch_id_sudo\nunmanaged touch_id_sudo\n"},
	} {
		l, why, _, _ := loadBoth(t, lists[0], lists[1])
		if l == nil {
			t.Fatal(why)
		}
		if l.TouchID != nil {
			t.Errorf("%q: Touch ID %+v", lists, l.TouchID)
		}
	}
	_, why, _, local := loadBoth(t, "setting d k int 1\n", "unmanaged touch_id_sudo\n")
	if want := "the settings list leaves unmanaged what no list declares:\n" + local + ":1: unmanaged touch_id_sudo"; why != want {
		t.Errorf("got:\n%s\nwant:\n%s", why, want)
	}
}

func TestLoadTakesUnmanagedOnlyFromTheLocalList(t *testing.T) {
	_, why, shared, _ := loadBoth(t, "setting d k int 1\nunmanaged d k\nunmanaged_hotkey 64\ntouch_id_sudo\nunmanaged touch_id_sudo\n", "")
	want := "the settings list declares something wrongly:\n" +
		shared + ":2: unmanaged is valid only in this Mac's own list, ~/.config/macelium/macos.local.sh\n" +
		shared + ":3: unmanaged_hotkey is valid only in this Mac's own list, ~/.config/macelium/macos.local.sh\n" +
		shared + ":5: unmanaged is valid only in this Mac's own list, ~/.config/macelium/macos.local.sh"
	if why != want {
		t.Errorf("got:\n%s\nwant:\n%s", why, want)
	}
	_, why, _, local := loadBoth(t, "touch_id_sudo\n", "unmanaged d\nunmanaged_hotkey x\nunmanaged --current-host touch_id_sudo\n")
	want = "the settings list declares something wrongly:\n" +
		local + ":1: unmanaged takes a domain and a key, or touch_id_sudo\n" +
		local + ":2: unmanaged_hotkey takes a hotkey id\n" +
		local + ":3: unmanaged takes a domain and a key, or touch_id_sudo"
	if why != want {
		t.Errorf("got:\n%s\nwant:\n%s", why, want)
	}
}

func TestLoadNamesAnUnmanagedThatNamesNoDeclaredSetting(t *testing.T) {
	_, why, _, local := loadBoth(t, "setting d k int 1\ndisabled_hotkey 64 65535 49 1048576\n",
		"unmanaged d k\nunmanaged --current-host d k\nunmanaged d kk\nunmanaged_hotkey 64\nunmanaged_hotkey 065\n")
	want := "the settings list leaves unmanaged what no list declares:\n" +
		local + ":2: unmanaged --current-host d k\n" +
		local + ":3: unmanaged d kk\n" +
		local + ":5: unmanaged_hotkey 065"
	if why != want {
		t.Errorf("got:\n%s\nwant:\n%s", why, want)
	}
}

func TestLoadNamesALocalListItCannotRead(t *testing.T) {
	dir := t.TempDir()
	shared, local := filepath.Join(dir, "macos.sh"), filepath.Join(dir, "macos.local.sh")
	if err := os.WriteFile(shared, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(local, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, why := Load(shared, local); why != "cannot read the settings list "+local {
		t.Errorf("got %q", why)
	}
}

func TestASettingsSourceIsItsListAsGiven(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("list.sh", []byte("setting d k int 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, why := Load("list.sh", "")
	if l == nil {
		t.Fatal(why)
	}
	if l.Settings[0].Source != "list.sh" {
		t.Errorf("source %q", l.Settings[0].Source)
	}
}

func TestNamesTakesADomainsOtherNames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const sandboxed = "sandboxed_app com.example.d Example\n"
	const path, container = "~/Library/Preferences/com.example.d", "~/Library/Containers/com.example.d/Data/Library/Preferences/com.example.d"
	for _, tc := range []struct {
		list  string
		names Setting
		want  bool
	}{
		{"setting -g k int 1\n", Setting{Domain: "NSGlobalDomain"}, true},
		{"setting NSGlobalDomain k int 1\n", Setting{Domain: "NSGlobalDomain"}, true},
		{"setting -globalDomain k int 1\n", Setting{Domain: "NSGlobalDomain"}, true},
		{"setting 'Apple Global Domain' k int 1\n", Setting{Domain: "NSGlobalDomain"}, true},
		{"setting .GlobalPreferences k int 1\n", Setting{Domain: "NSGlobalDomain"}, true},
		{"setting ~/Library/Preferences/.GlobalPreferences.plist k int 1\n", Setting{Domain: "NSGlobalDomain"}, true},
		{"setting " + path + " k int 1\n", Setting{Domain: "com.example.d"}, true},
		{"setting " + path + ".plist k int 1\n", Setting{Domain: "com.example.d"}, true},
		{"setting " + path + ".plist k int 1\n", Setting{Domain: "com.example.other"}, false},
		{"setting " + path + ".plist k int 1\n" + sandboxed, Setting{Domain: "com.example.d"}, false},
		{"setting " + container + ".plist k int 1\n" + sandboxed, Setting{Domain: "com.example.d"}, true},
		{"setting " + container + ".plist k int 1\n", Setting{Domain: "com.example.d"}, false},
		{"setting --current-host com.example.d k int 1\n", Setting{CurrentHost: true, Domain: "com.example.d"}, true},
		{"setting --current-host " + path + ".plist k int 1\n", Setting{CurrentHost: true, Domain: "com.example.d"}, false},
		{"setting --current-host " + path + ".plist k int 1\n", Setting{Domain: "com.example.d"}, false},
	} {
		l, why, _ := load(t, tc.list)
		if l == nil {
			t.Fatal(why)
		}
		tc.names.Key = "k"
		if got := l.Names(tc.names); got != tc.want {
			t.Errorf("%q names %s: got %v, want %v", tc.list, tc.names.Name(), got, tc.want)
		}
	}
}

func TestRestartsAndSandboxesMatchADomainsOtherNames(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const sandboxed = "sandboxed_app com.example.d Example\n"
	const path, container = "~/Library/Preferences/com.example.d.plist", "~/Library/Containers/com.example.d/Data/Library/Preferences/com.example.d.plist"
	for _, tc := range []struct {
		setting, restart, rest string
		restarts               bool
		sandbox                int
	}{
		{path, "com.example.d", "", true, -1},
		{"com.example.d", path, "", true, -1},
		{"-g", "-g", "", true, -1},
		{"NSGlobalDomain", "-g", "", true, -1},
		{container, "com.example.d", "", false, -1},
		{"com.example.d", "com.example.d", sandboxed, true, 0},
		{container, "com.example.d", sandboxed, true, 0},
		{path, "com.example.d", sandboxed, false, -1},
	} {
		l, why, _ := load(t, "setting "+tc.setting+" k int 1\nrestart_on_change "+tc.restart+" App\n"+tc.rest)
		if l == nil {
			t.Fatal(why)
		}
		domain, want := l.Settings[0].Domain, FallbackRestarts
		if tc.restarts {
			want = []string{"App"}
		}
		if got := l.RestartsFor(domain); !reflect.DeepEqual(got, want) {
			t.Errorf("%+v: restarts %q, want %q", tc, got, want)
		}
		if got := l.SandboxOf(domain); got != tc.sandbox {
			t.Errorf("%+v: sandbox %d", tc, got)
		}
	}
}
