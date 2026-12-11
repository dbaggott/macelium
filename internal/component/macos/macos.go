// Package macos is the component for the macOS settings the state repo's
// settings list declares, as this Mac's own list replaces them, and for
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
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/catalog"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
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
	// What each setting the last Check found would adopt, by key: the values
	// resolve showed. Write's own check does not touch it, so a restore that
	// runs before the adoptions cannot change what they write.
	adoptions map[string]adoption
}

// adoption is a setting as the list declares it, and the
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
const touchIDKey = settings.TouchIDItemKey

func New() component.Component { return NewComponent() }

// NewComponent returns the component as its own type, for bootstrap, which
// writes the settings outside a diff.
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
			notes = append(notes, fmt.Sprintf("%s has not run yet, so its settings wait: open %s once, then run `macelium resolve`", sb.App, sb.App))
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

// Check compares the settings the list declares with the machine's, and
// Touch ID for sudo, when it declares it, with sudo's, then finds the
// catalog's settings that are changed and not declared. Each comparison
// exports afresh: resolve's runs after chezmoi apply, whose scripts may have
// written the keys.
func (c *Component) Check(env *component.Env, _ bool) {
	c.adoptions = map[string]adoption{}
	found, ok := c.inspect(env, c.adoptions)
	if !ok {
		return
	}
	c.inspectTouchID(&found)
	c.inspectCatalog(&found)
	c.inspectIgnored(env, &found)
	for i := range found.shown {
		for _, e := range c.Catalog {
			if e.Setting().ItemKey() == found.shown[i].ID {
				found.shown[i].Item.Title = e.Description
			}
		}
	}
	c.macos.Compare(found.mac, found.repo, nil, found.shown)
}

// inventories are both sides' settings, and their items.
type inventories struct {
	mac, repo component.Inventory
	shown     []component.Shown
}

// inspectTouchID adds Touch ID for sudo, when a list declares it. This Mac's
// own declaration is an exception only without the state repo's, since either
// turns it on.
func (c *Component) inspectTouchID(found *inventories) {
	origin := c.list.TouchID
	if origin == nil {
		return
	}
	const on = "on"
	mac := component.Entry{ID: touchIDKey, Value: on, Absent: c.touchIDDiffers(c.list), Ignore: ignored.TouchID()}
	item := component.Item{
		Component: name, Kind: component.Modified, Key: touchIDKey, Noun: component.Setting, Title: "Touch ID for sudo",
		Current: "off", Declared: on, Source: origin.Source, Local: origin.Local,
		Summary: "Touch ID for sudo: off → on",
		// Keeping it off for every Mac deletes the declaration.
		AdoptAlone: true,
	}
	if origin.Local {
		mac.Exception = &component.Exception{As: component.AsLocal, Value: on}
		item.InsteadOf = &component.SharedValue{}
	} else {
		// With this Mac's list declaring it too, deleting the state repo's
		// declaration would keep it on here.
		found.repo = append(found.repo, component.Entry{ID: touchIDKey, Value: on, Ignore: ignored.TouchID(), CanRemove: !origin.Both})
	}
	c.adoptions[touchIDKey] = adoption{touchID: origin}
	found.mac = append(found.mac, mac)
	found.shown = append(found.shown, component.Shown{ID: touchIDKey, Item: item})
}

// export returns a domain's preferences, exported once a check, or why it
// could not.
func (c *Component) export(currentHost bool, domain string) (settings.Domain, string) {
	k := exported{currentHost, c.list.FileKey(currentHost, domain)}
	d, ok := c.exports[k]
	why := ""
	if !ok {
		d, why = exportDomain(currentHost, domain)
		c.exports[k] = d
	}
	return d, why
}

// inspectCatalog adds each catalog setting that neither list names and this
// Mac has in effect at a value other than macOS's default, or at any value
// when it has none, and records what each would adopt. A domain that can't be
// read has none.
func (c *Component) inspectCatalog(found *inventories) {
	for _, e := range c.Catalog {
		setting := e.Setting()
		if c.list.Names(setting) {
			continue
		}
		d, _ := c.export(e.CurrentHost, e.Domain)
		current, expressible := setting.Current(d)
		if !expressible || current == nil || !e.Changed(*current) || !e.InEffect(c.Catalog, d) {
			continue
		}
		key := setting.ItemKey()
		found.mac = append(found.mac, component.Entry{
			ID: key, Value: current.Declared(), Ignore: ignored.Setting(setting),
			Stays: true, CanKeep: true, CanShare: e.Shareable(*current, d),
		})
		found.shown = append(found.shown, component.Shown{ID: key, Item: component.Item{
			Component: name, Kind: component.Unlisted, Key: key, Summary: e.Summary(*current), Noun: component.Setting,
			Title: e.Description, Current: e.Shown(*current),
		}})
		c.adoptions[key] = adoption{setting: &setting, current: current, comment: e.Description}
	}
}

// inspectIgnored adds what this Mac ignores, whether or not a list declares
// it. A value that can't be read counts as not set.
func (c *Component) inspectIgnored(env *component.Env, found *inventories) {
	seen := map[string]bool{}
	add := func(s settings.Setting, key string, shared *settings.Setting) {
		seen[key] = true
		record := component.Ignored{Key: key, Name: s.Name()}
		mac := component.Entry{ID: key, Absent: true, Ignore: record, Stays: true, Exception: &component.Exception{As: component.AsIgnored}}
		if sb := c.list.SandboxOf(s.Domain); sb < 0 || c.list.Sandboxes[sb].State == "readable" {
			d, _ := c.export(s.CurrentHost, s.Domain)
			mac.Value, _ = currentValue(s, shared, d)
			mac.Absent = mac.Value == settings.NotSet
		}
		found.mac = append(found.mac, mac)
		if shared != nil {
			found.repo = append(found.repo, component.Entry{ID: key, Value: shared.Declared(), Ignore: record, CanRemove: true})
		}
	}
	for _, s := range c.list.Ignored {
		add(s, s.ItemKey(), sharedOf(&s))
	}
	// check has read the record.
	recorded, _ := ignored.Keys(env.Home)
	for _, key := range recorded {
		if key == touchIDKey {
			sudo, _ := os.ReadFile(c.SudoLocal)
			found.mac = append(found.mac, component.Entry{
				ID: key, Value: "on", Absent: !pamTID.Match(sudo), Ignore: ignored.TouchID(), Exception: &component.Exception{As: component.AsIgnored},
			})
			if o := c.list.IgnoredTouchID; o != nil && !o.Local {
				found.repo = append(found.repo, component.Entry{ID: key, Value: "on", Ignore: ignored.TouchID(), CanRemove: true})
			}
		} else if s, ok := settings.OfItemKey(key); ok && !seen[key] && !slices.ContainsFunc(c.list.Ignored, func(d settings.Setting) bool { return c.list.SameSetting(s, d) }) {
			add(s, key, nil)
		}
	}
}

// sharedOf returns what the state repo declares of a setting, or nil.
func sharedOf(s *settings.Setting) *settings.Setting {
	if s.Local {
		return s.Shared
	}
	return s
}

// currentValue returns this Mac's value of a setting, spelled as the
// declaration it meets when it meets s or shared, and whether it meets s.
func currentValue(s settings.Setting, shared *settings.Setting, d settings.Domain) (string, bool) {
	value, same := s.Compare(d)
	if same {
		return s.Declared(), true
	}
	if shared != nil {
		if _, atShared := shared.Compare(d); atShared {
			return shared.Declared(), false
		}
	}
	return value, false
}

// check compares the settings the lists declare.
func (c *Component) check(env *component.Env) {
	if found, ok := c.inspect(env, nil); ok {
		c.macos.Compare(found.mac, found.repo, nil, found.shown)
	}
}

// inspect returns the settings the lists declare, recording what each that
// differs would adopt in adoptions, when there is one. ok is false once it
// has ended the check.
func (c *Component) inspect(env *component.Env, adoptions map[string]adoption) (found inventories, ok bool) {
	c.macos = component.Check{Name: "macos"}
	c.list, c.differing, c.notes = nil, nil, nil
	recorded, err := ignored.Keys(env.Home)
	if err != nil {
		c.macos.Fail(err.Error())
		return found, false
	}
	if env.Repo == "" {
		c.macos.Fail(env.RepoDetail)
		return found, false
	}
	if !paths.Exists(env.Settings) {
		c.macos.Result = component.Skipped
		return found, false
	}
	l, detail := settings.Load(env.Settings, settings.LocalList(env.Home), recorded)
	if l == nil {
		c.macos.Fail(detail)
		return found, false
	}
	c.list = l
	c.notes = SandboxNotes(env.Home, l)
	c.exports = map[exported]settings.Domain{}
	for i, setting := range l.Settings {
		if sb := l.SandboxOf(setting.Domain); sb >= 0 && l.Sandboxes[sb].State != "readable" {
			continue
		}
		d, why := c.export(setting.CurrentHost, setting.Domain)
		if d == nil {
			c.macos.Fail(why)
			c.differing = nil
			return found, false
		}
		mac, repo, item := inspectSetting(setting, d, adoptions)
		if mac.Drifted {
			c.differing = append(c.differing, i)
		}
		found.mac = append(found.mac, mac)
		if repo != nil {
			found.repo = append(found.repo, *repo)
		}
		found.shown = append(found.shown, component.Shown{ID: mac.ID, Item: item})
	}
	return found, true
}

// Diff returns only the warnings: diff lists the settings as resolve does.
func (c *Component) Diff(env *component.Env) ([]component.Section, []string) {
	var warnings []string
	if c.macos.Result == component.Skipped && paths.IsFile(settings.LocalList(env.Home)) {
		warnings = append(warnings, "macelium reads ~/.config/macelium/macos.local.sh only with the state repo's settings list, and "+env.Settings+" does not exist: its settings are not checked or written")
	}
	return nil, warnings
}

// Restore writes the settings items name, when the diff found any: every
// setting that differs when every setting item found is chosen, else only
// those. It then turns on Touch ID for sudo, when its item is chosen.
func (c *Component) Restore(x component.Executor, env *component.Env, decisions []component.Decision) error {
	if len(decisions) == 0 {
		return nil
	}
	x.UI().Step("macOS settings")
	chosen := map[string]bool{}
	touchID := false
	for _, d := range decisions {
		if d.Key == touchIDKey {
			touchID = true
		} else {
			chosen[d.Key] = true
		}
	}
	var err error
	if len(chosen) > 0 {
		err = c.writeChosen(x, env, chosen)
	}
	if touchID {
		c.enableTouchID(x)
	}
	return err
}

// writeChosen writes the settings chosen, by key: every one that differs when
// they are all that the check found, else only those.
func (c *Component) writeChosen(x component.Executor, env *component.Env, chosen map[string]bool) error {
	c.only = nil
	for _, item := range c.macos.Items {
		if item.Key != touchIDKey && item.Kind == component.Modified && !chosen[item.Key] {
			c.only = chosen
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
// and asks nothing, so an unattended diff can run it.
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
		x.FailedStep("Touch ID for sudo", "could not write "+c.SudoLocal)
	}
}

// writeSetting writes a setting, recording a failure.
func (c *Component) writeSetting(x component.Executor, i int) bool {
	if x.Interactive("defaults", c.list.Settings[i].WriteArgs()...) != 0 {
		x.Failed("setting "+c.list.Settings[i].Name(), "could not write it")
		return false
	}
	return true
}

func running(app string) bool {
	return exec.Command("pgrep", "-xq", app).Run() == nil
}

// writeSandboxed writes those of a sandboxed app's settings that differ,
// doing nothing to the app when none does.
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
		failed = !c.writeSetting(x, i) || failed
	}
	if failed {
		x.Warn("to write " + box.App + "'s settings, give the terminal Full Disk Access (System Settings → Privacy & Security → Full Disk Access), quit and reopen it, then run `macelium resolve`")
	}
	if wasRunning {
		_ = exec.Command("open", "-ga", box.App).Run()
	}
}

// Write compares the settings again, writes those that differ, then
// restarts the apps that read them. A failed write
// stops none of the rest.
func (c *Component) Write(x component.Executor, env *component.Env) error {
	c.check(env)
	if c.macos.Result == component.Error {
		return errors.New("could not read the macOS settings: " + c.macos.Detail)
	}
	x.Warn(strings.Join(c.notes, "\n"))
	summaries := component.Summaries(c.macos.Items)
	if c.only != nil {
		var differing []int
		summaries = nil
		for n, i := range c.differing {
			if c.only[c.list.Settings[i].ItemKey()] {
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
	for _, i := range c.differing {
		setting := c.list.Settings[i]
		if c.list.SandboxOf(setting.Domain) >= 0 {
			continue
		}
		if !c.writeSetting(x, i) {
			continue
		}
		if setting.Type == "hotkey" {
			hotkeys = true
		}
		apps = append(apps, c.list.RestartsFor(setting.Domain)...)
	}
	for sb := range c.list.Sandboxes {
		c.writeSandboxed(x, sb)
	}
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
	return nil
}
