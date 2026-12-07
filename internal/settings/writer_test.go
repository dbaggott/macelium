package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCurrentDeclaresTheValueOnThisMac(t *testing.T) {
	s := Setting{Domain: "d", Key: "k", Type: "int", Values: []string{"1"}}
	cases := []struct {
		v      any
		typ    string
		values []string
	}{
		{true, "bool", []string{"true"}},
		{int64(-3), "int", []string{"-3"}},
		{uint64(7), "int", []string{"7"}},
		{float64(1.5), "float", []string{"1.5"}},
		{float32(0.25), "float", []string{"0.25"}},
		{float64(2), "float", []string{"2"}},
		{"it's ~{a,b}", "string", []string{"it's ~{a,b}"}},
		{[]any{"a", ""}, "", nil},
		{[]any{"a", "b"}, "array", []string{"a", "b"}},
		{[]any{}, "array", []string{}},
	}
	for _, tc := range cases {
		c, ok := s.Current(Domain{"k": tc.v})
		if tc.typ == "" {
			if ok {
				t.Errorf("%#v: expressible as %v", tc.v, c)
			}
			continue
		}
		if !ok || c == nil || c.Type != tc.typ || !reflect.DeepEqual(c.Values, tc.values) {
			t.Errorf("%#v: got %+v, %t", tc.v, c, ok)
		}
	}
	unordered := Setting{Domain: "d", Key: "k", Type: "unordered-array", Values: []string{"x"}}
	if c, _ := unordered.Current(Domain{"k": []any{"b", "a"}}); c == nil || c.Type != "unordered-array" {
		t.Errorf("unordered-array: got %+v", c)
	}
}

func TestCurrentRefusesWhatNoDeclarationSays(t *testing.T) {
	s := Setting{Domain: "d", Key: "k", Type: "string", Values: []string{"x"}}
	for _, v := range []any{map[string]any{"a": "b"}, []byte("x"), time.Now(), []any{"a", int64(1)}, "two\nlines"} {
		if c, ok := s.Current(Domain{"k": v}); ok {
			t.Errorf("%#v: got %+v", v, c)
		}
	}
}

func TestCurrentOfAnUnsetKeyOrAnEnabledHotkeyIsNoDeclaration(t *testing.T) {
	s := Setting{Domain: "d", Key: "k", Type: "string", Values: []string{"x"}}
	if c, ok := s.Current(Domain{}); !ok || c != nil {
		t.Errorf("unset: got %+v, %t", c, ok)
	}
	h := hotkey([]string{"64", "65535", "49", "1048576"}, "", false)
	enabled := Domain{"AppleSymbolicHotKeys": map[string]any{"64": map[string]any{"enabled": true}}}
	if c, ok := h.Current(enabled); !ok || c != nil {
		t.Errorf("enabled hotkey: got %+v, %t", c, ok)
	}
	if c, ok := h.Current(Domain{}); !ok || c != nil {
		t.Errorf("unset hotkey: got %+v, %t", c, ok)
	}
}

// Each declaration Declaration writes reads back as the setting it was
// written from.
func TestDeclarationReadsBackAsItsSetting(t *testing.T) {
	settings := []Setting{
		{Domain: "NSGlobalDomain", DomainWord: "-g", Key: "KeyRepeat", Type: "int", Values: []string{"2"}},
		{CurrentHost: true, Domain: "com.apple.x", Key: "a key", Type: "string", Values: []string{"it's $HOME ~ {a,b} # no comment"}},
		{Domain: "com.apple.x", Key: "empty", Type: "string", Values: []string{""}},
		{Domain: "com.apple.x", Key: "list", Type: "unordered-array", Values: []string{"a b", "c"}},
		{Domain: "com.apple.x", Key: "none", Type: "array", Values: []string{}},
		hotkey([]string{"64", "65535", "49", "1048576"}, "", false),
	}
	var lines []string
	for _, s := range settings {
		lines = append(lines, s.Declaration())
	}
	path := filepath.Join(t.TempDir(), "macos.sh")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, why := Load(path, "")
	if why != "" {
		t.Fatalf("%s\n%s", why, strings.Join(lines, "\n"))
	}
	for i, got := range l.Settings {
		want := settings[i]
		if got.id() != want.id() || got.Type != want.Type || strings.Join(got.Values, "\x00") != strings.Join(want.Values, "\x00") {
			t.Errorf("line %q read back as %+v", lines[i], got)
		}
	}
	if lines[0] != "setting -g KeyRepeat int 2" {
		t.Errorf("the domain's spelling: %q", lines[0])
	}
}

func TestUnmanagedLeavesTheSettingUnmanaged(t *testing.T) {
	s := Setting{CurrentHost: true, Domain: "NSGlobalDomain", DomainWord: "-g", Key: "k"}
	if got := s.Unmanaged(); got != "unmanaged --current-host -g k" {
		t.Errorf("got %q", got)
	}
	if got := hotkey([]string{"64", "1", "2", "3"}, "", false).Unmanaged(); got != "unmanaged_hotkey 64" {
		t.Errorf("got %q", got)
	}
}

func TestEditRewritesOnlyTheDeclarationKeepingItsComment(t *testing.T) {
	text := "# Keyboard\nsetting -g KeyRepeat int 2 # fast\nsetting -g InitialKeyRepeat int 15\n"
	target := Setting{Domain: "NSGlobalDomain", Key: "KeyRepeat", Type: "int"}
	got, changed, why := Edit("macos.sh", text, target, "setting -g KeyRepeat int 1", true)
	want := "# Keyboard\nsetting -g KeyRepeat int 1 # fast\nsetting -g InitialKeyRepeat int 15\n"
	if why != "" || !changed || got != want {
		t.Errorf("got %q, %t, %q", got, changed, why)
	}
}

func TestEditRewritesTheLastDeclaration(t *testing.T) {
	text := "setting d k int 1\nsetting d k int 2\n"
	got, _, _ := Edit("macos.sh", text, Setting{Domain: "d", Key: "k"}, "setting d k int 3", true)
	if got != "setting d k int 1\nsetting d k int 3\n" {
		t.Errorf("got %q", got)
	}
}

func TestEditDeletesTheDeclarationsLine(t *testing.T) {
	text := "setting d a int 1\nsetting d k int 2 # gone\nsetting d b int 3"
	got, changed, why := Edit("macos.sh", text, Setting{Domain: "d", Key: "k"}, "", false)
	if why != "" || !changed || got != "setting d a int 1\nsetting d b int 3" {
		t.Errorf("got %q, %t, %q", got, changed, why)
	}
	hk := "disabled_hotkey 64 65535 49 1048576\n"
	got, _, _ = Edit("macos.sh", hk, hotkey([]string{"64"}, "", false), "", false)
	if got != "" {
		t.Errorf("hotkey: got %q", got)
	}
}

func TestEditAppendsAfterTheLastDeclarationOfTheDomain(t *testing.T) {
	text := "setting a x int 1\n# B\nsetting b y int 1 # note\n\nsetting c z int 1\n"
	got, changed, _ := Edit("macos.sh", text, Setting{Domain: "b", Key: "new"}, "setting b new int 2", true)
	if !changed || got != "setting a x int 1\n# B\nsetting b y int 1 # note\nsetting b new int 2\n\nsetting c z int 1\n" {
		t.Errorf("got %q", got)
	}
	got, _, _ = Edit("macos.sh", "setting a x int 1", Setting{Domain: "q", Key: "k"}, "setting q k int 2", true)
	if got != "setting a x int 1\nsetting q k int 2\n" {
		t.Errorf("at the end: got %q", got)
	}
	got, _, _ = Edit("macos.sh", "", Setting{Domain: "q", Key: "k"}, "unmanaged q k", true)
	if got != "unmanaged q k\n" {
		t.Errorf("an empty list: got %q", got)
	}
	if got, changed, _ := Edit("macos.sh", text, Setting{Domain: "q", Key: "k"}, "", false); changed || got != text {
		t.Errorf("deleting what no line declares: got %q", got)
	}
}

func TestEditRefusesWhatIsNotOneSimpleLine(t *testing.T) {
	for _, text := range []string{
		"setting d k \\\n  int 1\n",
		"setting d k string 'a\nb'\n",
		"setting d k int 1; setting d j int 2\n",
		"setting d j int 2; setting d k int 1\n",
		"setting d k int 1; restart_on_change d App\n",
	} {
		got, changed, why := Edit("macos.sh", text, Setting{Domain: "d", Key: "k"}, "setting d k int 3", true)
		if why == "" || changed || got != text {
			t.Errorf("%q: got %q, %t, %q", text, got, changed, why)
		}
	}
}

func TestLoadKeepsTheSharedDeclarationALocalOneOverrides(t *testing.T) {
	dir := t.TempDir()
	shared, local := filepath.Join(dir, "macos.sh"), filepath.Join(dir, "macos.local.sh")
	if err := os.WriteFile(shared, []byte("setting d k int 1\nsetting d j int 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte("setting d k int 2\nsetting d k int 3\nsetting d only int 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, why := Load(shared, local)
	if why != "" {
		t.Fatal(why)
	}
	k, j, only := l.Settings[0], l.Settings[1], l.Settings[2]
	if !k.Local || k.Values[0] != "3" || k.Shared == nil || k.Shared.Values[0] != "1" || k.Shared.Local {
		t.Errorf("k: %+v", k)
	}
	if j.Local || j.Shared != nil {
		t.Errorf("j: %+v", j)
	}
	if !only.Local || only.Shared != nil {
		t.Errorf("only: %+v", only)
	}
}

// A domain spelt with ~ is written back with it, so it names each Mac's own
// home.
func TestADeclarationKeepsTheDomainsSpelling(t *testing.T) {
	t.Setenv("HOME", "/Users/me")
	path := filepath.Join(t.TempDir(), "macos.sh")
	if err := os.WriteFile(path, []byte("setting ~/Library/Preferences/x.plist k string a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, why := Load(path, "")
	if why != "" {
		t.Fatal(why)
	}
	s := l.Settings[0]
	if s.Domain != "/Users/me/Library/Preferences/x.plist" {
		t.Errorf("domain %q", s.Domain)
	}
	if got := s.Declaration(); got != "setting ~/Library/Preferences/x.plist k string a" {
		t.Errorf("declaration %q", got)
	}
	if got := s.Unmanaged(); got != "unmanaged ~/Library/Preferences/x.plist k" {
		t.Errorf("unmanaged %q", got)
	}
}

func TestEditAppendsAfterTheLastDeclarationOfTheSameHost(t *testing.T) {
	text := "setting d a int 1\n# This Mac\nsetting --current-host d b int 1\n# Every Mac\nsetting d c int 1\n"
	got, _, _ := Edit("macos.sh", text, Setting{CurrentHost: true, Domain: "d", Key: "n"}, "setting --current-host d n int 2", true)
	if got != "setting d a int 1\n# This Mac\nsetting --current-host d b int 1\nsetting --current-host d n int 2\n# Every Mac\nsetting d c int 1\n" {
		t.Errorf("got %q", got)
	}
}

func TestEditTouchIDFindsItsLinesAndNoSettings(t *testing.T) {
	text := "touch_id_sudo # on\nsetting d k int 1\ntouch_id_sudo\n"
	got, changed, why := EditTouchID("macos.sh", text, "", false)
	if why != "" || !changed || got != "touch_id_sudo # on\nsetting d k int 1\n" {
		t.Errorf("deleting the last: got %q, %t, %q", got, changed, why)
	}
	got, _, _ = EditTouchID("macos.local.sh", "setting d k int 1\n# Mine\ntouch_id_sudo # mine\n", UnmanagedTouchID, true)
	if got != "setting d k int 1\n# Mine\nunmanaged touch_id_sudo # mine\n" {
		t.Errorf("replacing: got %q", got)
	}
	got, _, _ = EditTouchID("macos.local.sh", "setting d k int 1", UnmanagedTouchID, true)
	if got != "setting d k int 1\nunmanaged touch_id_sudo\n" {
		t.Errorf("appending: got %q", got)
	}
	if got, changed, _ := EditTouchID("macos.sh", "setting d k int 1\n", "", false); changed || got != "setting d k int 1\n" {
		t.Errorf("deleting what no line declares: got %q", got)
	}
	if got, changed, _ := Edit("macos.sh", "touch_id_sudo\n", Setting{Domain: "d", Key: "k"}, "", false); changed || got != "touch_id_sudo\n" {
		t.Errorf("a setting's edit: got %q", got)
	}
	got, changed, why = EditTouchID("macos.sh", "setting d k int 1; touch_id_sudo\n", "", false)
	if why != "line 1 declares touch_id_sudo and more" || changed {
		t.Errorf("a line declaring more: got %q, %t, %q", got, changed, why)
	}
}

// Each value reads back as it was, its home folder's part written as a ~.
func TestDeclarationWritesTheHomeFolderAsATilde(t *testing.T) {
	t.Setenv("HOME", "/Users/sam")
	for _, tc := range []struct{ value, word string }{
		{"/Users/sam", "~"},
		{"/Users/sam/", "~/"},
		{"/Users/sam/Shots", "~/Shots"},
		{"/Users/sam/My Shots/it's {a,b}", `~/'My Shots/it'\''s {a,b}'`},
		{"/Users/sam/~", "~/'~'"},
		{"/Users/sam2/x", "/Users/sam2/x"},
		{"file:///Users/sam/x", "file:///Users/sam/x"},
		{"~/Shots", "'~/Shots'"},
	} {
		for _, s := range []Setting{
			{Domain: "d", Key: "k", Type: "string", Values: []string{tc.value}},
			{Domain: "d", Key: "k", Type: "array", Values: []string{"a", tc.value}},
		} {
			line := s.Declaration()
			if !strings.HasSuffix(line, " "+tc.word) {
				t.Errorf("%s: wrote %s, want %s", tc.value, line, tc.word)
			}
			path := filepath.Join(t.TempDir(), "macos.sh")
			if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			l, why := Load(path, path+".none")
			if l == nil || len(l.Settings) != 1 || !reflect.DeepEqual(l.Settings[0].Values, s.Values) {
				t.Errorf("%s: read back %+v, %s", line, l, why)
			}
		}
	}
}

func TestNamesHomeAnywhereButTheStart(t *testing.T) {
	for _, tc := range []struct {
		home, value string
		want        bool
	}{
		{"/Users/sam", "/Users/sam/x", false},
		{"/Users/sam", "/Users/sam", false},
		{"/Users/sam", "file:///Users/sam2/x", false},
		{"/Users/sam", "x", false},
		{"/Users/sam", "file:///Users/sam/x", true},
		{"/Users/sam", "file:///Users/sam", true},
		{"/Users/sam", "/Users/sam/a:/Users/sam/b", true},
		{"/Users/sam b", "file:///Users/sam%20b/x", true},
		{"/Users/sam/", "file:///Users/sam/x", true},
		{"", "x/", false},
	} {
		t.Setenv("HOME", tc.home)
		if got := (Setting{Type: "array", Values: []string{"a", tc.value}}).NamesHome(); got != tc.want {
			t.Errorf("%q in home %q: %t", tc.value, tc.home, got)
		}
	}
}
