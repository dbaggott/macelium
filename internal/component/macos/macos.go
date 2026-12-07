// Package macos is the component for the macOS settings the state repo's
// settings list declares, as this Mac's own list overrides them, and for
// those of the catalog that neither declares and this Mac has changed.
package macos

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/catalog"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/settings"
)

const name = "macos"

// Apple's /etc/pam.d/sudo_local.template carries this line commented out;
// /etc/pam.d/sudo includes sudo_local, which survives system updates.
const pamTIDLine = "auth       sufficient     pam_tid.so"

// SudoLocal is the PAM file a new component turns Touch ID for sudo on in.
var SudoLocal = "/etc/pam.d/sudo_local"

const activateSettings = "/System/Library/PrivateFrameworks/SystemAdministration.framework/Resources/activateSettings"

var (
	pamTID     = regexp.MustCompile(`(?m)^[[:space:]]*auth[[:space:]]+sufficient[[:space:]]+pam_tid\.so`)
	enrolledRe = regexp.MustCompile(`[1-9][0-9]* biometric template`)
)

type Component struct {
	// SudoLocal is the PAM file Touch ID for sudo goes in.
	SudoLocal string
	// Catalog is the settings noticed without a list declaring them.
	Catalog []catalog.Entry

	macos component.Check
	// The settings list as the last check read it, the indexes of the
	// settings that differ, and the notes on sandboxed apps whose settings
	// were not compared.
	list      *settings.List
	differing []int
	notes     []string
	// The domains the last check exported.
	exports map[exported]settings.Domain
	// Whether the last write had a key to write.
	written bool
	// The keys of the items a restore writes, or nil for every setting
	// that differs.
	only map[string]bool
	// What each item the last Check found would adopt, by key: the values
	// apply showed. Write's own check leaves it alone, so a restore that
	// runs before the adoptions cannot change what they write.
	adoptions map[string]adoption
}

// adoption is a setting that differs, as the list declares it, and the
// declaration of its value on this Mac, nil when no declaration says it,
// or, for Touch ID for sudo, where touch_id_sudo is declared. comment goes
// after the declaration of a catalog setting.
type adoption struct {
	setting, current *settings.Setting
	comment          string
	touchID          *settings.Origin
}

// declaration returns the line that declares this Mac's value.
func (a adoption) declaration() string {
	if a.comment == "" {
		return a.current.Declaration()
	}
	return a.current.Declaration() + " # " + a.comment
}

// exported names an exported domain, by its FileKey.
type exported struct {
	host bool
	key  string
}

var (
	_ component.Restorer = (*Component)(nil)
)

// touchIDKey is the key of the item for Touch ID for sudo, which the list
// declares and sudo does not take.
const touchIDKey = "macos:touch_id_sudo"

func New() component.Component { return NewComponent() }

// NewComponent returns the component as its own type, for bootstrap, which
// writes the settings outside a plan.
func NewComponent() *Component { return &Component{SudoLocal: SudoLocal, Catalog: catalog.Entries} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.macos} }
func (c *Component) Warnings() []string         { return c.notes }

// SandboxNotes sets each of the list's sandboxed apps' state, and returns
// why the settings of those that cannot be compared are not, a line each.
// The container is visible without Full Disk Access, and listing its
// preferences is what fails, while defaults export prints an empty domain
// either way.
func SandboxNotes(home string, l *settings.List) []string {
	var notes []string
	for i := range l.Sandboxes {
		sb := &l.Sandboxes[i]
		container := filepath.Join(home, "Library/Containers", sb.Domain)
		switch {
		case !paths.IsDir(container):
			sb.State = "absent"
			notes = append(notes, fmt.Sprintf("%s has not run yet, so its settings wait: open %s once, then run `macelium apply`", sb.App, sb.App))
		case func() bool {
			_, err := os.ReadDir(filepath.Join(container, "Data/Library/Preferences"))
			return err == nil
		}():
			sb.State = "readable"
		default:
			sb.State = "unreadable"
			notes = append(notes, sb.App+"'s settings were not checked: reading them needs Full Disk Access for the terminal (System Settings → Privacy & Security → Full Disk Access)")
		}
	}
	return notes
}

// exportDomain returns a domain's preferences as defaults exports them, or
// why it could not.
func exportDomain(currentHost bool, domain string) (settings.Domain, string) {
	var args []string
	if currentHost {
		args = append(args, "-currentHost")
	}
	args = append(args, "export", domain, "-")
	cmd := exec.Command("defaults", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	status := run.Status(cmd.Run())
	if status != 0 {
		return nil, run.Failure("defaults "+strings.Join(args[:len(args)-1], " "), strings.TrimRight(stderr.String(), "\n"), status)
	}
	d, err := settings.ParseDomain(stdout.Bytes())
	if err != nil {
		return nil, fmt.Sprintf("defaults %s printed no plist: %v", strings.Join(args[:len(args)-1], " "), err)
	}
	return d, ""
}

// key returns a setting's item key: its domain and key, the current host's
// marked, and a hotkey's id.
func key(s settings.Setting) string {
	k := "macos:"
	if s.CurrentHost {
		k += "currentHost:"
	}
	k += s.Domain + ":" + s.Key
	if s.Type == "hotkey" {
		k += ":" + s.Values[0]
	}
	return k
}

// Check compares the settings the list declares with the machine's, and
// Touch ID for sudo, when it declares it, with sudo's, then finds the
// catalog's settings that are changed and not declared. Each comparison
// exports afresh: apply's runs after chezmoi apply, whose scripts may have
// written the keys.
func (c *Component) Check(env *component.Env, _ bool) {
	c.adoptions = map[string]adoption{}
	c.check(env, c.adoptions)
	if c.macos.Result != component.Error && c.touchIDDiffers(c.list) {
		origin := *c.list.TouchID
		c.adoptions[touchIDKey] = adoption{touchID: &origin}
		item := component.Item{
			Component: name, Kind: component.Modified, Key: touchIDKey,
			Current: "off", Declared: "on", Source: origin.Source, Local: origin.Local,
			Summary: "Touch ID for sudo: off → on",
			// Keeping it off for every Mac deletes the declaration.
			AdoptAlone: true,
		}
		item.Resolutions, item.Override = touchIDResolutions(origin)
		c.macos.Found(append(c.macos.Items, item))
	}
	if c.list != nil && c.macos.Result != component.Error {
		c.macos.Found(append(c.macos.Items, c.changed()...))
	}
}

// changed returns an item for each catalog setting that neither list names
// and this Mac has in effect at a value other than macOS's default, and
// records what each would adopt. A domain that can't be read has none.
func (c *Component) changed() []component.Item {
	var items []component.Item
	for _, e := range c.Catalog {
		setting := e.Setting()
		if c.list.Names(setting) {
			continue
		}
		k := exported{e.CurrentHost, c.list.FileKey(e.CurrentHost, e.Domain)}
		d, ok := c.exports[k]
		if !ok {
			d, _ = exportDomain(e.CurrentHost, e.Domain)
			c.exports[k] = d
		}
		current, expressible := setting.Current(d)
		if !expressible || current == nil || !e.Changed(*current) || !e.InEffect(c.Catalog, d) {
			continue
		}
		item := component.Item{
			Component: name, Kind: component.Unlisted, Key: key(setting), Summary: e.Summary(*current),
			Noun: component.Setting, Resolutions: []component.Resolution{component.AdoptLocal},
		}
		if e.Shareable(*current, d) {
			item.Resolutions = append(item.Resolutions, component.AdoptAll)
		}
		c.adoptions[item.Key] = adoption{setting: &setting, current: current, comment: e.Description}
		items = append(items, item)
	}
	return items
}

// check compares the settings, recording what each item would adopt in
// adoptions, when there is one.
func (c *Component) check(env *component.Env, adoptions map[string]adoption) {
	c.macos = component.Check{Name: "macos"}
	c.list, c.differing, c.notes = nil, nil, nil
	if env.Repo == "" {
		c.macos.Fail(env.RepoDetail)
		return
	}
	if !paths.Exists(env.Settings) {
		c.macos.Result = component.Skipped
		return
	}
	l, detail := settings.Load(env.Settings, settings.LocalList(env.Home))
	if l == nil {
		c.macos.Fail(detail)
		return
	}
	c.list = l
	c.notes = SandboxNotes(env.Home, l)
	c.exports = map[exported]settings.Domain{}
	var items []component.Item
	for i, setting := range l.Settings {
		if sb := l.SandboxOf(setting.Domain); sb >= 0 && l.Sandboxes[sb].State != "readable" {
			continue
		}
		k := exported{setting.CurrentHost, l.FileKey(setting.CurrentHost, setting.Domain)}
		d, ok := c.exports[k]
		if !ok {
			var why string
			if d, why = exportDomain(setting.CurrentHost, setting.Domain); d == nil {
				c.macos.Fail(why)
				c.differing = nil
				return
			}
			c.exports[k] = d
		}
		current, same := setting.Compare(d)
		if same {
			continue
		}
		c.differing = append(c.differing, i)
		item := component.Item{
			Component: name, Kind: component.Modified, Key: key(setting),
			Current: current, Declared: setting.Declared(), Source: setting.Source, Local: setting.Local,
			Summary: fmt.Sprintf("%s: %s → %s", setting.Name(), current, setting.Declared()),
		}
		item.Resolutions, item.Override, item.AdoptAlone = resolutions(setting, d, adoptions)
		items = append(items, item)
	}
	c.macos.Found(items)
}

// Plan returns only the warnings: plan lists the settings as apply does.
func (c *Component) Plan(env *component.Env) ([]component.Section, []string) {
	var warnings []string
	if c.macos.Result == component.Skipped && paths.IsFile(settings.LocalList(env.Home)) {
		warnings = append(warnings, "macelium reads ~/.config/macelium/macos.local.sh only with the state repo's settings list, and "+env.Settings+" does not exist: its settings are not checked or written")
	}
	return nil, warnings
}

// Restore writes the settings items name, when the plan found any: every
// setting that differs when every setting item found is chosen, else only
// those. It then turns on Touch ID for sudo, when its item is chosen.
func (c *Component) Restore(x component.Executor, env *component.Env, items []component.Item) error {
	if len(items) == 0 {
		return nil
	}
	x.UI().Step("macOS settings")
	var chosen []component.Item
	touchID := false
	for _, item := range items {
		if item.Key == touchIDKey {
			touchID = true
		} else {
			chosen = append(chosen, item)
		}
	}
	if len(chosen) > 0 {
		if err := c.writeChosen(x, env, chosen); err != nil {
			return err
		}
	}
	if touchID {
		c.enableTouchID(x)
	}
	return nil
}

// writeChosen writes the settings chosen, which are every one found when
// they number as many as the declared settings found.
func (c *Component) writeChosen(x component.Executor, env *component.Env, chosen []component.Item) error {
	found := 0
	for _, item := range c.macos.Items {
		if item.Key != touchIDKey && item.Kind == component.Modified {
			found++
		}
	}
	c.only = nil
	if len(chosen) < found {
		c.only = map[string]bool{}
		for _, item := range chosen {
			c.only[item.Key] = true
		}
	}
	defer func() { c.only = nil }()
	if err := c.Write(x, env); err != nil {
		return err
	}
	if !c.written {
		fmt.Fprintln(x.Out(), "No macOS settings differ any more.")
	}
	return nil
}

// touchIDDiffers reports whether l declares touch_id_sudo, this Mac has a
// finger enrolled and sudo does not take Touch ID. It reads without sudo
// and asks nothing, so an unattended plan can run it.
func (c *Component) touchIDDiffers(l *settings.List) bool {
	if l == nil || l.TouchID == nil {
		return false
	}
	current, _ := os.ReadFile(c.SudoLocal)
	if pamTID.Match(current) {
		return false
	}
	// A Mac without Touch ID, or with no finger enrolled, has nothing to
	// turn on.
	enrolled, _ := run.Output("bioutil", "-c")
	return enrolledRe.MatchString(enrolled)
}

// enableTouchID turns on Touch ID for sudo, when sudo does not take it
// already, writing its line with sudo, which may ask for the password.
func (c *Component) enableTouchID(x component.Executor) {
	current, _ := os.ReadFile(c.SudoLocal)
	if pamTID.Match(current) {
		return
	}
	// An existing file's last line may lack its newline; the line goes on
	// one of its own.
	line := pamTIDLine + "\n"
	if len(current) > 0 && current[len(current)-1] != '\n' {
		line = "\n" + line
	}
	cmd := exec.Command("sudo", "tee", "-a", c.SudoLocal)
	cmd.Stdin = strings.NewReader(line)
	cmd.Stderr = x.Err()
	if cmd.Run() != nil {
		x.Warn("could not write " + c.SudoLocal + ", so Touch ID for sudo was skipped")
	}
}

func (c *Component) writeSetting(x component.Executor, i int) bool {
	return x.Interactive("defaults", c.list.Settings[i].WriteArgs()...) == 0
}

func running(app string) bool {
	return exec.Command("pgrep", "-xq", app).Run() == nil
}

// writeSandboxed writes those of a sandboxed app's settings that differ,
// leaving the app alone when none does. A failed write warns, and the rest
// still run.
func (c *Component) writeSandboxed(x component.Executor, sb int) {
	box := c.list.Sandboxes[sb]
	var keys []int
	for _, i := range c.differing {
		if c.list.SandboxOf(c.list.Settings[i].Domain) == sb {
			keys = append(keys, i)
		}
	}
	if len(keys) == 0 {
		return
	}
	wasRunning := running(box.App)
	if wasRunning {
		_ = exec.Command("killall", box.App).Run()
		for range 50 {
			if !running(box.App) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	failed := false
	for _, i := range keys {
		if !c.writeSetting(x, i) {
			x.Warn("could not write " + c.list.Settings[i].Name() + ", skipped it")
			failed = true
		}
	}
	if failed {
		x.Warn("to write " + box.App + "'s settings, give the terminal Full Disk Access (System Settings → Privacy & Security → Full Disk Access), quit and reopen it, then run `macelium apply`")
	}
	if wasRunning {
		_ = exec.Command("open", "-ga", box.App).Run()
	}
}

// Write compares the settings again, writes those that differ, then
// restarts the apps that read them. A failed write
// stops it, but for a sandboxed app's, which warns.
func (c *Component) Write(x component.Executor, env *component.Env) error {
	c.check(env, nil)
	if c.macos.Result == component.Error {
		return errors.New("could not read the macOS settings: " + c.macos.Detail)
	}
	x.Warn(strings.Join(c.notes, "\n"))
	summaries := component.Summaries(c.macos.Items)
	if c.only != nil {
		var differing []int
		summaries = nil
		for n, i := range c.differing {
			if c.only[key(c.list.Settings[i])] {
				differing = append(differing, i)
				summaries = append(summaries, c.macos.Items[n].Summary)
			}
		}
		c.differing = differing
	}
	c.written = false
	if len(c.differing) == 0 {
		return nil
	}
	c.written = true
	fmt.Fprintln(x.Out(), "Writing:")
	fmt.Fprintln(x.Out(), component.Indent(strings.Join(summaries, "\n")))
	var apps []string
	hotkeys := false
	failed := ""
	for _, i := range c.differing {
		setting := c.list.Settings[i]
		if c.list.SandboxOf(setting.Domain) >= 0 {
			continue
		}
		if !c.writeSetting(x, i) {
			failed = setting.Name()
			break
		}
		if setting.Type == "hotkey" {
			hotkeys = true
		}
		apps = append(apps, c.list.RestartsFor(setting.Domain)...)
	}
	if failed == "" {
		for sb := range c.list.Sandboxes {
			c.writeSandboxed(x, sb)
		}
	}
	// The keys written before a failed write still take effect.
	// activateSettings, a private tool, applies the keyboard shortcut
	// changes without a logout.
	if hotkeys && x.Interactive(activateSettings, "-u") != 0 {
		x.Warn("could not activate the keyboard shortcuts: log out and in to apply them")
	}
	// One that is not running is skipped.
	var restarted []string
	seen := map[string]bool{}
	for _, app := range apps {
		if seen[app] {
			continue
		}
		seen[app] = true
		if exec.Command("killall", app).Run() == nil {
			restarted = append(restarted, app)
		}
	}
	if len(restarted) > 0 {
		fmt.Fprintln(x.Out(), "Restarted: "+strings.Join(restarted, " "))
	}
	if failed != "" {
		return errors.New("could not write " + failed)
	}
	return nil
}
