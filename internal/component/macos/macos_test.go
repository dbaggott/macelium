package macos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/componenttest"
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
	if !item.Decided() || item.Offers(component.AdoptAll) || item.Offers(component.AdoptLocal) || item.Source != env.Settings || item.Summary != "Touch ID for sudo: off → on" {
		t.Errorf("item %+v: want a restore only, from %s", item, env.Settings)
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

// Choosing the item in apply is the question: its restore asks nothing.
func TestRestoringTouchIDAsksNothing(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\n")
	c.Check(env, false)
	x := &componenttest.Executor{Terminal: true}
	if err := c.Restore(x, env, c.macos.Items); err != nil {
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
	if err := c.Restore(x, env, setting); err != nil {
		t.Fatal(err)
	}
	if len(x.Asked) != 0 || !c.written {
		t.Errorf("asked %q, written %v", x.Asked, c.written)
	}
	if _, err := os.Stat(c.SudoLocal); err == nil {
		t.Error("sudo_local written")
	}
}

// Bootstrap offers before its settings step, whose write asks nothing.
func TestBootstrapAsksAboutTouchIDOnce(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\nsetting com.example.d k int 2\n")
	l, why := settings.Load(env.Settings, settings.LocalList(env.Home))
	if l == nil {
		t.Fatal(why)
	}
	x := &componenttest.Executor{Terminal: true}
	c.OfferTouchID(x, l)
	if len(x.Asked) != 1 || !strings.HasPrefix(x.Asked[0], "Enable Touch ID for sudo in "+c.SudoLocal) {
		t.Errorf("asked %q", x.Asked)
	}
	if len(x.Warnings) != 1 || !strings.Contains(x.Warnings[0], "run `macelium apply` to turn it on") {
		t.Errorf("warnings %q", x.Warnings)
	}
	step := &componenttest.Executor{Terminal: true, Answer: true}
	if err := c.Write(step, env); err != nil {
		t.Fatal(err)
	}
	if len(step.Asked) != 0 {
		t.Errorf("the settings step asked %q", step.Asked)
	}
}

func TestTouchIDAcceptedAppendsTheLineOnItsOwn(t *testing.T) {
	c, env := touchIDComponent(t, "touch_id_sudo\n")
	componenttest.Write(t, c.SudoLocal, "# no final newline")
	l, _ := settings.Load(env.Settings, settings.LocalList(env.Home))
	x := &componenttest.Executor{Terminal: true, Answer: true}
	c.OfferTouchID(x, l)
	got, _ := os.ReadFile(c.SudoLocal)
	if want := "# no final newline\n" + pamTIDLine + "\n"; string(got) != want {
		t.Errorf("sudo_local %q, want %q", got, want)
	}
	x.Asked = nil
	c.OfferTouchID(x, l)
	if len(x.Asked) != 0 {
		t.Error("offered again once sudo takes Touch ID")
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
		if !item.Offers(component.Restore) || item.Local || item.Source != list {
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
		t.Errorf("overridden %+v: want 1, from %s", items[0], settings.LocalList(home))
	}
	if items[1].Source != list || items[1].Local {
		t.Errorf("shared %+v: want from %s", items[1], list)
	}
}

// A restore's own check, which runs before the adoptions, leaves what they
// write as the check apply showed found it.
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
	if err := c.Restore(&componenttest.Executor{}, env, c.macos.Items[1:]); err != nil {
		t.Fatal(err)
	}
	a := c.adoptions["macos:com.example.d:k"]
	if a.current == nil || a.current.Values[0] != "5" {
		t.Errorf("the adoption of k: %+v", a.current)
	}
}

// Bootstrap leaves a setting whose adoption for every Mac awaits a pull
// request.
func TestWriteLeavesTheSettingsLeaveHolds(t *testing.T) {
	c, env := touchIDComponent(t, "setting com.example.d k int 2\nsetting com.example.d j int 2\n")
	componenttest.Stub(t, "defaults", `echo "defaults $*" >>`+filepath.Join(env.Home, "calls")+`
[ "$1" = export ] || exit 0
echo '<plist version="1.0"><dict/></plist>'`)
	c.Leave = map[string]bool{"macos:com.example.d:k": true}
	if err := c.Write(&componenttest.Executor{}, env); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(filepath.Join(env.Home, "calls"))
	if strings.Contains(string(calls), "write com.example.d k ") || !strings.Contains(string(calls), "write com.example.d j ") {
		t.Errorf("defaults calls:\n%s", calls)
	}
}
