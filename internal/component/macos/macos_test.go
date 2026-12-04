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

// touchIDComponent is the component with a settings list that declares
// touch_id_sudo or not, on a Mac with a finger enrolled, a sandbox PAM file
// and a sudo that runs its command, and a terminal that declines.
func touchIDComponent(t *testing.T, declared bool) (*Component, *componenttest.Executor) {
	t.Helper()
	componenttest.Stub(t, "bioutil", "echo 'User: 1 biometric template'")
	componenttest.Stub(t, "sudo", `exec "$@"`)
	c := NewComponent()
	c.SudoLocal = filepath.Join(t.TempDir(), "sudo_local")
	c.list = &settings.List{TouchID: declared}
	return c, &componenttest.Executor{Terminal: true}
}

func TestTouchIDIsOfferedOnlyWhenDeclared(t *testing.T) {
	c, x := touchIDComponent(t, false)
	c.enableTouchIDSudo(x)
	if len(x.Asked) != 0 {
		t.Errorf("offered with no touch_id_sudo: %q", x.Asked)
	}
	c, x = touchIDComponent(t, true)
	c.enableTouchIDSudo(x)
	if len(x.Asked) != 1 || !strings.HasPrefix(x.Asked[0], "Enable Touch ID for sudo in "+c.SudoLocal) {
		t.Errorf("asked %q", x.Asked)
	}
}

// Bootstrap offers before its logged settings step, which writes through
// another executor.
func TestTouchIDDeclinedOnceIsNotOfferedAgain(t *testing.T) {
	c, x := touchIDComponent(t, true)
	c.enableTouchIDSudo(x)
	step := &componenttest.Executor{Terminal: true}
	c.enableTouchIDSudo(step)
	if len(x.Asked)+len(step.Asked) != 1 {
		t.Errorf("asked %d times, want once", len(x.Asked)+len(step.Asked))
	}
	if len(x.Warnings) != 1 || !strings.Contains(x.Warnings[0], "Touch ID for sudo was skipped") {
		t.Errorf("warnings %q", x.Warnings)
	}
}

func TestTouchIDAcceptedAppendsTheLineOnItsOwn(t *testing.T) {
	c, x := touchIDComponent(t, true)
	if err := os.WriteFile(c.SudoLocal, []byte("# no final newline"), 0o644); err != nil {
		t.Fatal(err)
	}
	x.Answer = true
	c.enableTouchIDSudo(x)
	got, _ := os.ReadFile(c.SudoLocal)
	if want := "# no final newline\n" + pamTIDLine + "\n"; string(got) != want {
		t.Errorf("sudo_local %q, want %q", got, want)
	}
	x.Asked = nil
	c.enableTouchIDSudo(x)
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
