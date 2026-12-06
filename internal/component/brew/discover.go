package brew

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// editors are the commands brew bundle looks for, in order, to list, install
// and uninstall VS Code extensions.
var editors = []string{"code", "codium", "cursor", "code-insiders"}

// appleApps are the bundle IDs of the App Store apps a new Mac comes with or
// offers: GarageBand, iMovie, Keynote, Numbers and Pages, the last three
// under the IDs of the Mac-only apps and of those that replaced them in the
// App Store.
var appleApps = []string{
	"com.apple.garageband10", "com.apple.iMovieApp",
	"com.apple.iWork.Keynote", "com.apple.iWork.Numbers", "com.apple.iWork.Pages",
	"com.apple.Keynote", "com.apple.Numbers", "com.apple.Pages",
}

// newItem is an item for e, which this Mac has and neither Brewfile lists.
func newItem(env *component.Env, e entry, summary string, as component.Ignored) component.Item {
	item := component.Item{
		Component: name, Kind: component.Unlisted, Key: e.key(),
		Current: "installed", Declared: "not listed", Source: env.Brewfile, Summary: summary,
		Resolutions: []component.Resolution{component.AdoptAll, component.AdoptLocal},
		Ignored:     as,
	}
	item.Noun = entryNoun(item)
	return item
}

// storeApps returns an item for each App Store app in Applications whose ID
// the Brewfiles, whose text is brewfiles, do not hold, less one this Mac
// ignores and one an installed cask installs, as a cask that took over the
// App Store's copy does. brew bundle cleanup finds none until a Brewfile
// lists one, and needs mas.
func storeApps(env *component.Env, brewfiles string) []component.Item {
	files, _ := os.ReadDir(Applications)
	code := digitSeparator.ReplaceAllString(withoutComments(brewfiles), "$1$2")
	// apply and plan warn of a record they can't read.
	recorded, _ := ignored.Read(env.Home)
	skip := map[string]bool{}
	for _, r := range recorded {
		skip[r.Key] = true
	}
	for _, id := range appleApps {
		skip[appKey+id] = true
	}
	var items []component.Item
	var bundles []string
	for _, f := range files {
		path := filepath.Join(Applications, f.Name())
		if !strings.HasSuffix(f.Name(), ".app") || !paths.Exists(filepath.Join(path, "Contents/_MASReceipt")) {
			continue
		}
		id, status := run.Output("mdls", "-raw", "-name", "kMDItemAppStoreAdamID", path)
		if status != 0 || !appID.MatchString(id) || skip[masKey+id] || regexp.MustCompile(`\b`+id+`\b`).MatchString(code) {
			continue
		}
		// Removing a cask's line records the app this Mac has by its bundle
		// ID, wherever the app came from.
		if app, ok := ignoredApp(path); ok && skip[app.Key] {
			continue
		}
		name := storeName(strings.TrimSuffix(f.Name(), ".app"))
		if name == "" {
			name = id
		}
		items = append(items, newItem(env, entry{"App", name}, storeAppLabel+" "+name, component.Ignored{Key: masKey + id, Name: name}))
		bundles = append(bundles, f.Name())
	}
	if len(items) == 0 {
		return nil
	}
	// When brew info fails, each app is reported.
	owners, _ := installedApps()
	var unmanaged []component.Item
	for i, item := range items {
		if owners[bundles[i]] == "" {
			unmanaged = append(unmanaged, item)
		}
	}
	return unmanaged
}

// What an App Store app and a VS Code extension are called where a row names
// their kind, and the prefixes of the keys in the ignored record, before an
// App Store ID and a bundle ID.
const (
	storeAppLabel  = "App Store app"
	extensionLabel = "VS Code extension"
	masKey         = "mas:"
	appKey         = "app:"
)

var (
	// Ruby reads 497_799_835 as a number.
	digitSeparator = regexp.MustCompile(`(\d)_(\d)`)
	appID          = regexp.MustCompile(`^[1-9][0-9]*$`)
	interpolation  = regexp.MustCompile(`#+([{$@])`)
)

// storeName returns an app's name with nothing in it that a Ruby string in
// double quotes reads as more than text, since a Brewfile is Ruby that brew
// runs. The entry's ID, not its name, says which app it is.
func storeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || !unicode.IsGraphic(r) {
			return -1
		}
		return r
	}, name)
	return strings.TrimSpace(interpolation.ReplaceAllString(name, "$1"))
}

// extensions returns an item for each VS Code extension that the Brewfiles,
// whose text is brewfiles, do not name, in any case, or why brew could not
// list the extensions.
func extensions(env *component.Env, brewfiles string) ([]component.Item, string) {
	out, errs, status := run.Split("brew", "bundle", "dump", "--vscode", "--file=-")
	if status != 0 {
		return nil, run.Failure("brew bundle dump --vscode", errs, status)
	}
	code := strings.ToLower(withoutComments(brewfiles))
	var items []component.Item
	for _, line := range strings.Split(out, "\n") {
		word, id, ok := simpleEntry(line)
		if id = strings.ToLower(id); !ok || word != "vscode" || wholeName(id).MatchString(code) {
			continue
		}
		item := newItem(env, entry{"VSCode Extension", id}, extensionLabel+" "+id, component.Ignored{Key: "vscode:" + id, Name: id})
		item.Resolutions = append(item.Resolutions, component.Restore)
		item.Destructive = true
		items = append(items, item)
	}
	return items, ""
}

// wholeName matches name where it is not part of a longer package name.
func wholeName(name string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[^\w./@-])` + regexp.QuoteMeta(name) + `($|[^\w./@-])`)
}

// withoutComments returns a Brewfile's text with each line's comment cut and
// its strings kept.
func withoutComments(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i], _ = splitComment(line)
	}
	return strings.Join(lines, "\n")
}

// listsMas reports whether a simple, top-level line of b lists the mas
// formula, from any tap.
func (b *brewfile) listsMas() bool {
	for i, line := range b.lines {
		word, name, ok := simpleEntry(line)
		if ok && b.depth[i] == 0 && word == "brew" && (name == "mas" || strings.HasSuffix(name, "/mas")) {
			return true
		}
	}
	return false
}

var _ component.AdoptFinisher = (*Component)(nil)

// FinishAdopting installs mas when an App Store app was listed and mas is
// absent: without it, brew bundle check reports every listed App Store app
// as missing.
func (c *Component) FinishAdopting(x component.Executor, items []component.Item) error {
	listed := slices.ContainsFunc(items, func(item component.Item) bool {
		word, _, ok := itemEntry(item)
		return ok && word == "mas" && item.Kind == component.Unlisted
	})
	if !listed || run.LookBrewPath("mas") != "" {
		return nil
	}
	// With no terminal on stdin, brew install does not ask to go ahead.
	if x.LoggedStepInput("brew install mas", "", "brew", "install", "mas") != 0 {
		return errors.New("brew install mas failed, so the next plan reports the App Store apps as missing")
	}
	return nil
}

// uninstallExtensions uninstalls the unlisted extensions among items, with
// the editor they were listed from. Uninstalling an extension pack also
// uninstalls the extensions in it, so one already gone is passed over. One
// that fails, as one another extension depends on does, is a warning.
func (c *Component) uninstallExtensions(x component.Executor, items []component.Item) {
	for _, item := range items {
		word, id, ok := itemEntry(item)
		if item.Kind != component.Unlisted || !ok || word != "vscode" {
			continue
		}
		have, status := run.Output(c.editor, "--list-extensions")
		if status == 0 && !slices.ContainsFunc(strings.Fields(have), func(h string) bool { return strings.EqualFold(h, id) }) {
			continue
		}
		if x.LoggedStep(filepath.Base(c.editor)+" --uninstall-extension "+id, c.editor, "--uninstall-extension", id) != 0 {
			x.Warn(item.Summary + " was not uninstalled, so the next plan shows it again")
		}
	}
}
