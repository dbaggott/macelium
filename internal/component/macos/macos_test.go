package macos

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/settings"
)

// touchIDComponent is the component on a Mac with a finger enrolled, a
// sandbox PAM file, a sudo that runs its command and a defaults that
// exports every domain empty, and a state repo whose settings list is list.
func touchIDComponent(t *testing.T, list string) (*Component, *component.Env) {
	t.Helper()
	componenttest.Stub(t, "bioutil", "echo 'User: 1 biometric template'")
	componenttest.Stub(t, "sudo", `exec "$@"`)
	componenttest.Stub(t, "defaults", `[ "$1" = export ] || exit 0
echo '<plist version="1.0"><dict/></plist>'`)
	componenttest.Stub(t, "killall", "exit 1")
	home := t.TempDir()
	path := filepath.Join(home, "macos.sh")
	componenttest.Write(t, path, list)
	c := NewComponent()
	c.SudoLocal = filepath.Join(home, "sudo_local")
	return c, &component.Env{Home: home, Repo: home, Settings: path}
}

func touchIDItem(items []component.Item) *component.Item {
	for i := range items {
		if items[i].Key == touchIDKey {
			return &items[i]
		}
	}
	return nil
}

func TestTouchIDIsAnItemOnlyWhenDeclaredAndOff(t *testing.T) {
	c, env := touchIDComponent(t, "")
	c.Check(env, false)
	if item := touchIDItem(c.macos.Items); item != nil {
		t.Errorf("an item with no touch_id_sudo: %+v", item)
	}
	c, env = touchIDComponent(t, "touch_id_sudo\n")
	c.Check(env, false)
	item := touchIDItem(c.macos.Items)
	if item == nil {
		t.Fatalf("no item; check %+v", c.macos)
	}
	componenttest.AssertItem(t, *item, "macos", component.Modified)
	if _, ok := reconcile.Update(*item); !ok || item.Source != env.Settings || item.Summary != "Touch ID for sudo: off → on" {
		t.Errorf("item %+v: want a restore, from %s", item, env.Settings)
	}
	componenttest.Write(t, c.SudoLocal, pamTIDLine+"\n")
	c.Check(env, false)
	if c.macos.Result != component.Clean {
		t.Errorf("with sudo taking Touch ID: %+v", c.macos)
	}
}

func TestTouchIDIsNoItemWithNoFingerEnrolled(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\n")
	componenttest.Stub(t, "bioutil", "echo 'User: 0 biometric templates'")
	c.Check(env, false)
	if c.macos.Result != component.Clean {
		t.Errorf("check %+v", c.macos)
	}
}

// Choosing the item in resolve is the question: its restore asks nothing.
func TestRestoringTouchIDAsksNothing(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\n")
	c.Check(env, false)
	x := &componenttest.Executor{Terminal: true}
	if err := c.Restore(x, env, componenttest.Decide(reconcile.Follow, c.macos.Items...)); err != nil {
		t.Fatal(err)
	}
	if len(x.Asked) != 0 {
		t.Errorf("asked %q", x.Asked)
	}
	if got, _ := os.ReadFile(c.SudoLocal); string(got) != pamTIDLine+"\n" {
		t.Errorf("sudo_local %q", got)
	}
}

func TestRestoringASettingLeavesTouchIDAlone(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\nsetting com.example.d k int 2\n")
	c.Check(env, false)
	if len(c.macos.Items) != 2 {
		t.Fatalf("items %+v", c.macos.Items)
	}
	var setting []component.Item
	for _, item := range c.macos.Items {
		if item.Key != touchIDKey {
			setting = append(setting, item)
		}
	}
	x := &componenttest.Executor{Terminal: true, Answer: true}
	if err := c.Restore(x, env, componenttest.Decide(reconcile.Follow, setting...)); err != nil {
		t.Fatal(err)
	}
	if len(x.Asked) != 0 || !c.written {
		t.Errorf("asked %q, written %v", x.Asked, c.written)
	}
	if _, err := os.Stat(c.SudoLocal); err == nil {
		t.Error("sudo_local written")
	}
}

func TestTouchIDRestoredAppendsTheLineOnItsOwn(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\n")
	componenttest.Write(t, c.SudoLocal, "# no final newline")
	c.Check(env, false)
	if len(c.macos.Items) != 1 || c.macos.Items[0].Key != touchIDKey {
		t.Fatalf("items %+v", c.macos.Items)
	}
	x := &componenttest.Executor{Terminal: true, Answer: true}
	if err := c.Restore(x, env, componenttest.Decide(reconcile.Follow, c.macos.Items...)); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(c.SudoLocal)
	if want := "# no final newline\n" + pamTIDLine + "\n"; string(got) != want {
		t.Errorf("sudo_local %q, want %q", got, want)
	}
	c.Check(env, false)
	if len(c.macos.Items) != 0 {
		t.Errorf("an item once sudo takes Touch ID: %+v", c.macos.Items)
	}
}

// defaults exports every domain empty, so each declared setting differs.
func TestItemsCarryEveryField(t *testing.T) {
	componenttest.Stub(t, "defaults", `cat <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict/></plist>
PLIST`)
	home := t.TempDir()
	list := filepath.Join(home, "macos.sh")
	componenttest.Write(t, list, "setting NSGlobalDomain KeyRepeat int 2\nsetting --current-host com.apple.screensaver idleTime int 0\n")
	c := New()
	c.Check(&component.Env{Home: home, Repo: home, Settings: list}, true)
	items := componenttest.Items(c)
	if len(items) != 2 {
		t.Fatalf("items %+v, want 2; check %+v", items, c.Checks()[0])
	}
	for _, item := range items {
		componenttest.AssertItem(t, item, "macos", component.Modified)
		if !item.Compared.Allows(component.RepoAsIs, component.MacFollow) || item.Local || item.Source != list {
			t.Errorf("%+v: want a restore, from %s", item, list)
		}
	}
	if items[0].Key != "macos:NSGlobalDomain:KeyRepeat" || items[1].Key != "macos:currentHost:com.apple.screensaver:idleTime" {
		t.Errorf("keys %q, %q", items[0].Key, items[1].Key)
	}
	if items[0].Declared != "2" || items[0].Summary != "NSGlobalDomain KeyRepeat: (not set) → 2" {
		t.Errorf("item %+v", items[0])
	}
}

// defaults exports every domain empty, so each declared setting differs.
func TestAnItemNamesTheListItsDeclarationCameFrom(t *testing.T) {
	componenttest.Stub(t, "defaults", `cat <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict/></plist>
PLIST`)
	home := t.TempDir()
	list := filepath.Join(home, "macos.sh")
	componenttest.Write(t, list, "setting NSGlobalDomain KeyRepeat int 2\nsetting NSGlobalDomain InitialKeyRepeat int 15\n")
	componenttest.Write(t, settings.LocalList(home), "setting -g KeyRepeat int 1\n")
	c := New()
	c.Check(&component.Env{Home: home, Repo: home, Settings: list}, true)
	items := componenttest.Items(c)
	if len(items) != 2 {
		t.Fatalf("items %+v, want 2; check %+v", items, c.Checks()[0])
	}
	if items[0].Declared != "1" || items[0].Source != settings.LocalList(home) || !items[0].Local {
		t.Errorf("replaced %+v: want 1, from %s", items[0], settings.LocalList(home))
	}
	if items[1].Source != list || items[1].Local {
		t.Errorf("shared %+v: want from %s", items[1], list)
	}
}

// A restore's own check, which runs before the adoptions, leaves what they
// write as the check resolve showed found it.
func TestWriteLeavesTheAdoptionsAsTheLastCheckFoundThem(t *testing.T) {
	dir := t.TempDir()
	value := filepath.Join(dir, "value")
	componenttest.Write(t, value, "5")
	componenttest.Stub(t, "defaults", `[ "$1" = export ] || exit 0
printf '<plist version="1.0"><dict><key>k</key><integer>%s</integer><key>j</key><integer>%s</integer></dict></plist>' "$(cat `+value+`)" "$(cat `+value+`)"`)
	componenttest.Stub(t, "killall", "exit 1")
	list := filepath.Join(dir, "macos.sh")
	componenttest.Write(t, list, "setting com.example.d k int 2\nsetting com.example.d j int 2\n")
	env := &component.Env{Home: dir, Repo: dir, Settings: list}
	c := NewComponent()
	c.Check(env, false)
	if len(c.macos.Items) != 2 {
		t.Fatalf("items %+v", c.macos.Items)
	}
	componenttest.Write(t, value, "7")
	if err := c.Restore(&componenttest.Executor{}, env, componenttest.Decide(reconcile.Follow, c.macos.Items[1:]...)); err != nil {
		t.Fatal(err)
	}
	a := c.adoptions["macos:com.example.d:k"]
	if a.current == nil || a.current.Values[0] != "5" {
		t.Errorf("the adoption of k: %+v", a.current)
	}
}

func TestTouchIDOffersAdoptionsByWhereItIsDeclared(t *testing.T) {
	for _, tc := range []struct {
		name, shared, local, offers string
		both                        bool
	}{
		{"the state repo's list alone", "touch_id_sudo\n", "", "rmi", false},
		{"this machine's list alone", "", "touch_id_sudo\n", "ol", true},
		{"both lists", "touch_id_sudo\n", "touch_id_sudo\n", "ri", false},
	} {
		c, env := touchIDComponent(t, tc.shared)
		if tc.local != "" {
			componenttest.Write(t, settings.LocalList(env.Home), tc.local)
		}
		c.Check(env, false)
		item := touchIDItem(c.macos.Items)
		if item == nil {
			t.Fatalf("%s: no item; check %+v", tc.name, c.macos)
		}
		if offers := componenttest.Offers(*item); offers != tc.offers {
			t.Errorf("%s: offers %q", tc.name, offers)
		}
		if (item.InsteadOf != nil) != tc.both || tc.both && *item.InsteadOf != (component.SharedValue{}) {
			t.Errorf("%s: instead of %+v", tc.name, item.InsteadOf)
		}
	}
}

func TestTouchIDIgnoredIsNoItemAndNoQuestion(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\n")
	componenttest.Write(t, ignored.File(env.Home), "macos:touch_id_sudo\n")
	c.Check(env, false)
	if c.macos.Result != component.Clean {
		t.Errorf("check %+v", c.macos)
	}
}

func TestAdoptingTouchIDOffForThisMac(t *testing.T) {
	for _, tc := range []struct{ name, shared, local, want, record string }{
		{"the state repo's list alone", "touch_id_sudo\n", "setting d k int 1\n", "setting d k int 1\n", "macos:touch_id_sudo\tTouch ID for sudo\n"},
		{"this machine's list alone", "", "touch_id_sudo\nsetting d k int 1\ntouch_id_sudo # again\n", "setting d k int 1\n", ""},
		{"both lists", "touch_id_sudo\n", "touch_id_sudo # mine\nsetting d k int 1\ntouch_id_sudo\n", "setting d k int 1\n", "macos:touch_id_sudo\tTouch ID for sudo\n"},
	} {
		c, env := touchIDComponent(t, tc.shared)
		path := settings.LocalList(env.Home)
		componenttest.Write(t, path, tc.local)
		c.Check(env, false)
		item := touchIDItem(c.macos.Items)
		if item == nil {
			t.Fatalf("%s: no item; check %+v", tc.name, c.macos)
		}
		off := reconcile.Ignore
		if tc.record == "" {
			off = reconcile.Follow
		}
		written, refused, err := c.Record(&componenttest.Executor{}, env, componenttest.Decide(off, *item))
		if err != nil || len(refused) != 0 || len(written) == 0 {
			t.Fatalf("%s: wrote %q, refused %+v, %v", tc.name, written, refused, err)
		}
		if got, _ := os.ReadFile(path); string(got) != tc.want {
			t.Errorf("%s: macos.local.sh %q, want %q", tc.name, got, tc.want)
		}
		if got, _ := component.ReadText(ignored.File(env.Home)); got != tc.record {
			t.Errorf("%s: ignored %q, want %q", tc.name, got, tc.record)
		}
		if info, _ := os.Stat(written[len(written)-1]); info.Mode().Perm() != 0o600 {
			t.Errorf("%s: mode %v", tc.name, info.Mode().Perm())
		}
		c.Check(env, false)
		if touchIDItem(c.macos.Items) != nil {
			t.Errorf("%s: Touch ID still an item", tc.name)
		}
		if _, err := os.Stat(c.SudoLocal); err == nil {
			t.Errorf("%s: sudo_local written", tc.name)
		}
	}
}

// editWriter is a StateWriter that edits under root.
type editWriter struct{ root string }

func (w editWriter) Edit(edit func(root string) ([]string, error)) error {
	_, err := edit(w.root)
	return err
}

func (w editWriter) Run(write func(root string) error) (func() ([]string, error), error) {
	return func() ([]string, error) { return nil, nil }, write(w.root)
}

func (editWriter) Revert(...string) ([]string, error) { return nil, nil }

func (editWriter) OnDiscard(func() error)         {}
func (editWriter) Accept(string, []int, []string) {}

func TestAdoptingTouchIDOffForEveryMacDeletesEveryLine(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo # one\nsetting d k int 1\ntouch_id_sudo\n")
	c.Check(env, false)
	item := touchIDItem(c.macos.Items)
	if item == nil {
		t.Fatalf("no item; check %+v", c.macos)
	}
	refused, err := c.Adopt(&componenttest.Executor{}, editWriter{env.Repo}, env, componenttest.Decide(reconcile.Remove, *item))
	if err != nil || len(refused) != 0 {
		t.Fatalf("refused %+v, %v", refused, err)
	}
	if got, _ := os.ReadFile(env.Settings); string(got) != "setting d k int 1\n" {
		t.Errorf("macos.sh %q", got)
	}
	if got := c.Touches(env, componenttest.Decide(reconcile.Remove, *item)); len(got) != 1 || got[0] != "macos.sh" {
		t.Errorf("touches %q", got)
	}
}

// domainsComponent is the component with a settings list, no catalog, and a
// defaults that exports every domain empty. calls returns the defaults
// commands run since it was last called, the home folder written ~.
func domainsComponent(t *testing.T, list string) (c *Component, env *component.Env, calls func() []string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	log := filepath.Join(home, "defaults.log")
	componenttest.Stub(t, "defaults", `echo "$*" >>'`+log+`'
echo '<plist version="1.0"><dict/></plist>'`)
	componenttest.Stub(t, "killall", "exit 1")
	componenttest.Stub(t, "pgrep", "exit 1")
	path := filepath.Join(home, "macos.sh")
	componenttest.Write(t, path, list)
	c = NewComponent()
	c.Catalog = nil
	return c, &component.Env{Home: home, Repo: home, Settings: path}, func() []string {
		data, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), home, "~")), "\n")
	}
}

func TestCheckExportsAPreferencesFileOnce(t *testing.T) {
	const both = "setting com.example.d k int 1\nsetting ~/Library/Preferences/com.example.d.plist j int 1\n"
	for _, tc := range []struct {
		list string
		want []string
	}{
		{both, []string{"export com.example.d -"}},
		{both + "sandboxed_app com.example.d Example\n", []string{"export com.example.d -", "export ~/Library/Preferences/com.example.d.plist -"}},
		{strings.ReplaceAll(both, "setting", "setting --current-host"), []string{"-currentHost export com.example.d -", "-currentHost export ~/Library/Preferences/com.example.d.plist -"}},
	} {
		c, env, calls := domainsComponent(t, tc.list)
		if err := os.MkdirAll(filepath.Join(env.Home, "Library/Containers/com.example.d/Data/Library/Preferences"), 0o755); err != nil {
			t.Fatal(err)
		}
		c.Check(env, false)
		if got := calls(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: ran %q, want %q", tc.list, got, tc.want)
		}
		if len(c.macos.Items) != 2 {
			t.Errorf("%q: items %+v", tc.list, c.macos.Items)
		}
	}
}

func TestAContainerPathSettingIsItsSandboxedApps(t *testing.T) {
	const container = "~/Library/Containers/com.example.d/Data/Library/Preferences"
	c, env, calls := domainsComponent(t, "setting "+container+"/com.example.d.plist k int 1\nsandboxed_app com.example.d Example\n")
	c.Check(env, false)
	if len(c.macos.Items) != 0 || len(c.notes) != 1 {
		t.Errorf("with no container: items %+v, notes %q", c.macos.Items, c.notes)
	}
	if err := os.MkdirAll(strings.Replace(container, "~", env.Home, 1), 0o755); err != nil {
		t.Fatal(err)
	}
	calls()
	if err := c.Write(&componenttest.Executor{}, env); err != nil {
		t.Fatal(err)
	}
	want := []string{"export " + container + "/com.example.d.plist -", "write " + container + "/com.example.d.plist k -int 1"}
	if got := calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("ran %q, want %q", got, want)
	}
}
