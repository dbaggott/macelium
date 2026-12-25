package brew

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/versions"
	"github.com/dbaggott/macelium/internal/wording"
)

// brew bundle installs a missing cask with --adopt, which fails, and the
// whole brew bundle with it, when this Mac has a different copy of the app.
// So a missing cask whose app this Mac has, and which does not update
// itself, is installed by a brew bundle of its own over its Brewfile line
// (TakeOver), and kept out of every other (keptOut). So is an app this Mac
// has only in a form no step may install over: another cask's, the App
// Store's, or, for an App Store entry, any other copy.

// takeOver is such a cask, and the paths of its apps that this Mac has.
type takeOver struct {
	cask string
	apps []string
}

var (
	_ component.TakerOver = (*Component)(nil)

	appdir = regexp.MustCompile(`\bappdir\b`)
	// An app folder set to /Applications, where casks put their apps anyway.
	appdirDefault = regexp.MustCompile(`\bappdir(?::|"?\s*=>)\s*["']/Applications/?["']`)
)

// appsElsewhere reports whether a Brewfile line sets an app folder that may
// not be /Applications, where an app in /Applications is in no cask's way.
func appsElsewhere(line string) bool {
	return appdir.MatchString(codeOf(line)) && !appdirDefault.MatchString(line)
}

// keptOut is an entry every brew bundle leaves out, whatever its Brewfile
// line: the environment variable listing what brew bundle skips of its kind,
// and what that calls it, or "" when brew bundle can only be given a
// Brewfile without its line.
type keptOut struct {
	entryRef
	skips, as string
}

func keepOutCask(name string) keptOut {
	return keptOut{entryRef{"cask", name}, caskSkip, skipName(name)}
}

// copies is what this Mac's own copies of the app of an entry that Homebrew
// has not installed come to: the apps, whether they are the App Store's own of
// an App Store entry, whether Homebrew would take them over, and how ignoring
// them is then recorded, or why the entry can't be installed. switchFrom is
// the installed cask that is all that is in its way, and that no Brewfile
// names, or "".
type copies struct {
	apps        []macApp
	own, byHand bool
	record      component.Ignored
	cannot      string
	switchFrom  string
}

// copiesFor returns the copies of the app of an entry not installed.
func (cs *census) copiesFor(d declarations, e entryRef) copies {
	switch e.word {
	case "cask":
		// brew info can't describe one of a tap this Mac does not have, and it
		// may be of an ignored app this Mac has its own copy of.
		if why := cs.unknownBeside(e.name); why != "" {
			return copies{cannot: e.name + " can't be installed yet: " + why}
		}
		line := d.local.line(e.word, e.name)
		if line == "" {
			line = d.shared.line(e.word, e.name)
		}
		if !cs.appdirElsewhere && !appsElsewhere(line) {
			return cs.caskCopies(e.name)
		}
	case "mas":
		return cs.storeCopies(e.name)
	}
	return copies{}
}

// settleMissing decides what becomes of item, an entry brew bundle check found
// missing, when this Mac has its app. What this Mac ignores is not one. One
// that can't be installed gets a question with no restore, unless uninstalling
// the cask in its way is all it needs (switchFrom).
func (c *Component) settleMissing(d declarations, cs *census, item *component.Item) copies {
	word, name, ok := itemEntry(*item)
	if !ok || !strings.HasPrefix(item.Current, "not installed") {
		return copies{}
	}
	if _, gone := c.appGone[item.Key]; gone {
		c.keptOut[item.Key] = keepOutCask(name)
		return copies{}
	}
	found := cs.copiesFor(d, entryRef{word, name})
	if word == "mas" && len(found.apps) > 0 {
		c.entryApps[item.Key] = found.apps[0]
	}
	switch {
	case found.cannot != "":
		item.Alone, item.Question, item.SwitchFrom = true, found.cannot, found.switchFrom
		c.keptOut[item.Key] = keepOutCask(name)
		if word == "mas" {
			c.keptOut[item.Key] = keptOut{entryRef{"mas", name}, masSkip, cs.masID(name)}
		}
	case found.byHand:
		c.settleByHand(cs, name, found.apps, item)
	}
	return found
}

// unknownBeside returns why the missing cask named must not be installed,
// when brew info can't describe it and this Mac has its own copy of an
// ignored app, or "".
func (cs *census) unknownBeside(name string) string {
	app := cs.ignoredCopy()
	if _, known := cs.infos[name]; known || app == "" {
		return ""
	}
	return wording.Fill("Homebrew can't describe it, so it could take over an app this {machine} ignores, such as ") + app + ". To see why, run `brew info --cask " + name + "`."
}

var _ component.IgnoredProtector = (*Component)(nil)

// ProtectIgnored keeps the missing casks that brew info can't describe out of
// every brew bundle from here on, when this Mac has its own copy of an app
// now ignored. Restore warns of those chosen to install.
func (c *Component) ProtectIgnored(env *component.Env) error {
	if c.cs == nil {
		return nil
	}
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		return err
	}
	cs := *c.cs
	cs.ignored = recorded
	for _, item := range c.missing.Items {
		word, name, ok := itemEntry(item)
		if _, kept := c.keptOut[item.Key]; kept || !ok || word != "cask" || !strings.HasPrefix(item.Current, "not installed") {
			continue
		}
		if why := cs.unknownBeside(name); why != "" {
			k := keepOutCask(name)
			c.keptOut[item.Key], c.heldLate[item.Key] = k, name+" was not installed: "+why
			addSkips(k.skips, []string{k.as})
		}
	}
	return nil
}

// caskCopies returns the copies of the app of the cask named. One whose app is
// another cask's or the App Store's can't be installed while that one is, and
// says how to switch, or gives the cask to switch from, when no Brewfile names
// that other cask. Nor can one whose app may be another
// cask's, when brew info can't say whose it is: Homebrew would take it over.
func (cs *census) caskCopies(name string) copies {
	why, _, _ := strings.Cut(cs.ownersUnknown, "\n")
	info, known := cs.infos[name]
	if cs.ownersUnknown != "" && !known && len(cs.apps) > 0 {
		return copies{cannot: name + " can't be installed yet: Homebrew can't describe it or list the installed casks (" + why + "), so it could take over an app that another cask provides."}
	}
	apps := cs.of(info)
	if len(apps) == 0 {
		return copies{}
	}
	if i := slices.IndexFunc(apps, func(a macApp) bool { return !a.byHand() }); i >= 0 {
		by, toSwitch, from := apps[i].cask, "", ""
		if by == "" {
			by = "the App Store"
		}
		// While any of the apps is listed or the App Store's, uninstalling is no switch.
		if !slices.ContainsFunc(apps, func(a macApp) bool { return !a.byHand() && (a.cask == "" || cs.namesCask(a.cask)) }) {
			if slices.ContainsFunc(apps, func(a macApp) bool { return a.cask != by }) {
				toSwitch = " To switch, uninstall " + by + " and skip this, then run `macelium resolve` again."
			} else {
				from = by
			}
		}
		found := copies{apps: apps, switchFrom: from, cannot: name + " can't be installed: " + by + " already provides " + appName(apps[i].path) + "." + toSwitch}
		if from != "" {
			found.cannot = from + " already provides " + appName(apps[i].path) + ", and Homebrew can't install " + name + " beside it."
		}
		found.keep()
		return found
	}
	if cs.ownersUnknown != "" {
		return copies{apps: apps, cannot: name + " can't be installed yet: another cask may provide " + appName(apps[0].path) + ", and Homebrew can't list the installed casks (" + why + ")."}
	}
	found := copies{apps: apps, byHand: true}
	found.keep()
	return found
}

// keep sets how the first of the copies that no installed cask provides is
// recorded once nothing lists it.
func (c *copies) keep() {
	for _, a := range c.apps {
		if a.id != "" && a.cask == "" {
			c.record = a.asIgnored()
			return
		}
	}
}

// settleByHand settles item, the missing cask named, whose apps were installed
// by hand. One whose app is of another version, or of one it can't compare,
// gets the question whether to replace it. One of the same version stays as it
// is, for TakeOver to adopt, and one that updates itself is left to brew
// bundle, which adopts any version of it.
func (c *Component) settleByHand(cs *census, name string, apps []macApp, item *component.Item) {
	c.changesApps[item.Key] = pathsOf(apps)
	if info := cs.infos[name]; !info.AutoUpdates {
		askIfDifferent(item, apps, info.Version)
		c.takeOvers[item.Key] = takeOver{name, pathsOf(apps)}
		c.keptOut[item.Key] = keepOutCask(name)
	}
}

// storeCopies returns the copy of the App Store entry named. The App Store's
// own, which brew bundle check misses without mas, is left to brew bundle.
// With any other, the entry can't be installed.
func (cs *census) storeCopies(name string) copies {
	a, own, ok := cs.storeEntryApp(name)
	if !ok {
		return copies{}
	}
	found := copies{apps: []macApp{a}, own: own}
	if !own {
		why := wording.Fill("this {machine} already has a copy.")
		if a.cask != "" {
			why = a.cask + " already provides it."
		}
		found.cannot = name + " can't be installed from the App Store: " + why
		found.keep()
	}
	return found
}

func pathsOf(apps []macApp) []string {
	var paths []string
	for _, a := range apps {
		paths = append(paths, a.path)
	}
	return paths
}

// askIfDifferent has item ask whether to replace the first of apps, of a
// cask of the version given, that is not of the same version.
func askIfDifferent(item *component.Item, apps []macApp, version string) {
	theirs := shownVersion(version)
	for _, a := range apps {
		yours := plistValue(a.path, "CFBundleShortVersionString")
		order, comparable := versions.Compare(yours, theirs)
		if yours == "" || theirs == "" {
			askToReplace(item, a.path, "", "", false)
			return
		}
		if !comparable || order != 0 {
			askToReplace(item, a.path, yours, theirs, order > 0)
			return
		}
	}
}

// askToReplace has item ask whether to replace this Mac's copy of an app,
// of version yours, with Homebrew's, theirs, or, with neither known, with
// one that may differ. newer is whether this Mac's is the newer one.
func askToReplace(item *component.Item, app, yours, theirs string, newer bool) {
	item.Alone, item.Noun = true, component.App
	item.Question = "Homebrew can't take over your copy of " + appName(app) + ": "
	switch {
	case yours == "" || theirs == "":
		item.Question += "it may be a different version."
		item.Replace = "Replace it with Homebrew's version"
	default:
		item.Question += "you have " + yours + ", Homebrew has " + theirs + "."
		item.Replace = "Replace it with Homebrew's " + theirs
		if newer {
			item.Replace = "Replace it with Homebrew's older " + theirs
		}
	}
}

// shownVersion is a cask's version up to its first comma, after which comes
// what no app's own version has, or "" for one that names no version.
func shownVersion(version string) string {
	version, _, _ = strings.Cut(version, ",")
	if version == "latest" {
		return ""
	}
	return version
}

// differentApp is in Homebrew's error when it won't adopt an app.
const differentApp = "is different from the one being installed"

// TakeOver installs the casks among items whose apps this Mac has: it
// replaces the app of an item that asked to, and has Homebrew adopt any
// other's. It returns those it installed, and those Homebrew found to be
// different from its own, each asking whether to replace its app or ignore it.
func (c *Component) TakeOver(x component.Executor, env *component.Env, items []component.Item) (installed, refused []component.Item) {
	var l *listing
	for _, item := range items {
		t, ok := c.takeOvers[item.Key]
		if !ok {
			continue
		}
		if l == nil {
			var err error
			if l, err = readListing(env); err != nil {
				x.FailedStep("brew bundle, taking over apps", err.Error())
				return installed, refused
			}
		}
		replace := item.Replace != ""
		if replace && !askToQuit(x, t.apps) {
			continue
		}
		ok, differs := c.installCask(x, env, l, item, t.cask, replace)
		if ok {
			installed = append(installed, item)
		}
		if differs {
			askToReplace(&item, t.apps[0], "", "", false)
			refused = append(refused, item)
		}
	}
	return installed, refused
}

// installCask has brew bundle install item, the cask named, over its app,
// from its own Brewfile line (lift): replacing the app, or adopting it. It
// reports whether it did, and whether Homebrew, asked to adopt the app, found
// it different from its own. Any other failure is recorded as the cask's.
func (c *Component) installCask(x component.Executor, env *component.Env, l *listing, item component.Item, cask string, replace bool) (ok, differs bool) {
	shared, local, refusals := l.lift(env, []component.Item{item})
	if len(refusals) > 0 {
		x.FailedStep(strings.TrimSuffix(item.Summary, "."), refusals[0].Why)
		return false, false
	}
	// One Brewfile lists the item, so one of the two is its text.
	b := bundleRun{step: "brew bundle, adopting the app of cask " + cask, text: cmp.Or(shared, local), refusal: differentApp}
	if replace {
		b = bundleRun{step: "brew bundle --force, replacing the app of cask " + cask, text: b.text, flags: []string{"--force"}}
	}
	skips, set := os.LookupEnv(caskSkip)
	// Every other brew bundle keeps the cask out (keptOut).
	os.Setenv(caskSkip, strings.Join(slices.DeleteFunc(strings.Fields(skips), func(n string) bool { return n == skipName(cask) }), " "))
	defer restoreEnv(caskSkip, skips, set)
	_, ok, differs = c.runBundle(x, b)
	return ok, differs
}

// askToQuit asks to quit each of apps that is running, until none is, and
// reports whether to go on and replace them.
func askToQuit(x component.Executor, apps []string) bool {
	bundles := make([]string, len(apps))
	for i, app := range apps {
		bundles[i] = filepath.Base(app)
	}
	for {
		running := runningApps(bundles)
		i := slices.IndexFunc(bundles, func(bundle string) bool { return running[bundle] })
		if i < 0 {
			return true
		}
		choice, ok := x.Pick(term.Menu{
			Question: "Quit " + appName(apps[i]) + " to replace it.",
			Choices:  []term.Choice{{Label: "Replace it now", Key: 'r', Color: ui.Repo}, {Label: "Skip for now", Key: 's'}},
			Default:  term.NoDefault,
		})
		if !ok || choice != 0 {
			return false
		}
	}
}

// appName is the name of the app at path, as the operator knows it.
func appName(path string) string { return strings.TrimSuffix(filepath.Base(path), ".app") }

// plistValue returns the value of key in an app's Info.plist, or "".
func plistValue(app, key string) string {
	value, status := run.Output("plutil", "-extract", key, "raw", filepath.Join(app, "Contents/Info.plist"))
	if status != 0 {
		return ""
	}
	return strings.TrimSpace(value)
}
