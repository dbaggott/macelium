package brew

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// brew bundle installs a missing cask with --adopt, which fails, and the
// whole brew bundle with it, when this Mac has a different copy of the app.
// So a missing cask whose app this Mac has, and which does not update
// itself, is installed by a step of its own (TakeOver), and kept out of
// every brew bundle.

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

// findTakeOvers finds the missing casks among items whose app this Mac has.
// One whose app is an installed cask's gets a question with no restore, and
// one whose app is of another version, or of one it can't compare, the
// question whether to replace it. One of the same version stays as it is,
// for TakeOver to adopt, and one that updates itself is left to brew
// bundle, which adopts any version of it.
func (c *Component) findTakeOvers(d declarations, brewfiles string, items []component.Item) {
	for _, line := range strings.Split(brewfiles, "\n") {
		// On a line that is no entry's own, it is cask_args', for them all.
		if _, _, entry := simpleAnyEntry(line); !entry && appsElsewhere(line) {
			return
		}
	}
	missing := map[int]string{}
	var names []string
	for i, item := range items {
		word, name, ok := itemEntry(item)
		if !ok || word != "cask" || !strings.HasPrefix(item.Current, "not installed") {
			continue
		}
		line := d.local.line(word, name)
		if line == "" {
			line = d.shared.line(word, name)
		}
		if !appsElsewhere(line) {
			missing[i] = name
			names = append(names, name)
		}
	}
	infos := caskInfos(names)
	if !slices.ContainsFunc(names, func(name string) bool { return len(infos[name].appsHere()) > 0 }) {
		return
	}
	owners, why := installedApps()
	if why != "" {
		c.ownersUnknown = why
		return
	}
	for i := range items {
		info := infos[missing[i]]
		apps := info.appsHere()
		if len(apps) == 0 {
			continue
		}
		item := &items[i]
		t := takeOver{missing[i], apps}
		owned := slices.IndexFunc(apps, func(app string) bool { return owners[filepath.Base(app)] != "" })
		switch {
		case owned >= 0:
			item.Alone = true
			item.Question = t.cask + " can't be installed: " + owners[filepath.Base(apps[owned])] + " already provides " + appName(apps[owned]) + "."
			item.Resolutions = slices.DeleteFunc(slices.Clone(item.Resolutions), func(r component.Resolution) bool {
				return r == component.Restore || r == component.RestoreShared
			})
		case info.AutoUpdates:
			continue
		default:
			theirs := shownVersion(info.Version)
			for _, app := range apps {
				yours := plistValue(app, "CFBundleShortVersionString")
				order, comparable := compareVersions(yours, theirs)
				if yours == "" || theirs == "" {
					askToReplace(item, app, "", "", false)
					break
				}
				if !comparable || order != 0 {
					askToReplace(item, app, yours, theirs, order > 0)
					break
				}
			}
		}
		c.takeOvers[item.Key] = t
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
	// Replacing the app leaves both Brewfiles as they are, so there is no
	// choice of which one to restore.
	item.Resolutions = slices.DeleteFunc(slices.Clone(item.Resolutions), func(r component.Resolution) bool {
		return r == component.RestoreShared
	})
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

var versionSeparator = regexp.MustCompile(`[^0-9A-Za-z]+`)

// compareVersions compares two versions part by part, a part one lacks
// being 0: order is negative when a is older than b, and positive when it
// is newer. ok is false when the first parts to differ are not both numbers.
func compareVersions(a, b string) (order int, ok bool) {
	as, bs := versionSeparator.Split(a, -1), versionSeparator.Split(b, -1)
	for i := range max(len(as), len(bs)) {
		x, y := "0", "0"
		if i < len(as) {
			x = as[i]
		}
		if i < len(bs) {
			y = bs[i]
		}
		if x == y {
			continue
		}
		if strings.Trim(x, "0123456789")+strings.Trim(y, "0123456789") != "" {
			return 0, false
		}
		x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
		if len(x) != len(y) {
			return len(x) - len(y), true
		}
		if x != y {
			return strings.Compare(x, y), true
		}
	}
	return 0, true
}

// differentApp is in Homebrew's error when it won't adopt an app.
const differentApp = "is different from the one being installed"

// TakeOver installs the casks among items whose apps this Mac has: it
// replaces the app of an item that asked to, and has Homebrew adopt any
// other's. It returns those Homebrew found to be different from its own,
// each asking whether to replace its app, and the steps that failed.
func (c *Component) TakeOver(x component.Executor, items []component.Item) (refused []component.Item, failed []string) {
	for _, item := range items {
		t, ok := c.takeOvers[item.Key]
		if !ok {
			continue
		}
		if item.Replace == "" {
			argv := []string{"brew", "install", "--cask", "--adopt", t.cask}
			step := strings.Join(argv, " ")
			switch status, differs := x.Attempt(step, differentApp, argv...); {
			case differs:
				askToReplace(&item, t.apps[0], "", "", false)
				refused = append(refused, item)
			case status != 0:
				failed = append(failed, step)
			}
			continue
		}
		if !askToQuit(x, t.apps) {
			continue
		}
		argv := []string{"brew", "install", "--cask", "--force", t.cask}
		step := strings.Join(argv, " ")
		if x.LoggedStep(step, argv...) != 0 {
			failed = append(failed, step)
		}
	}
	return refused, failed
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
