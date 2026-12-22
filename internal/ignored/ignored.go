// Package ignored is this Mac's record of what it ignores,
// ~/.config/macelium/ignored: a line per item, its key, a tab, and its name.
// A key starts with the kind of item it is.
package ignored

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/machine"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/settings"
	"github.com/dbaggott/macelium/internal/wording"
)

// The kinds of key besides a Brewfile entry's, which is its word.
const (
	appKind     = "app"
	appItemKind = "app-item"
	settingKind = "macos"
	dotfileKind = "file"
	patternKind = "files"
	folderKind  = "folder"
)

// PatternContract is the first Mac contract whose record takes a catalog
// pattern.
const PatternContract = 2

// FolderContract is the first Mac contract whose record takes a folder.
const FolderContract = 3

// entryLabels is what each kind of Brewfile entry is called, by its word.
var entryLabels = map[string]string{
	"brew": "formula", "cask": "cask", "tap": "tap", "mas": "App Store app", "vscode": "VS Code extension",
}

// App is how the app with a bundle ID is recorded. It covers a copy of the
// app that Homebrew does not manage.
func App(bundleID, name string) component.Ignored {
	return component.Ignored{Key: appKind + ":" + bundleID, Name: name}
}

// BundleID returns the bundle ID of a recorded app, and whether item is one.
func BundleID(item component.Ignored) (string, bool) {
	return strings.CutPrefix(item.Key, appKind+":")
}

// AppItem is how an item that a state repo app's check reports, under key, is
// recorded, or zero for a key that a line of the record can't hold.
func AppItem(app, key string) component.Ignored {
	if key == "" || strings.TrimSpace(key) != key {
		return component.Ignored{}
	}
	return component.Ignored{Key: appItemKind + ":" + app + ":" + key, Name: "app item " + app + " " + key}
}

// AppItemKeys returns the key of each of recorded that is an item of app's, as
// its check reports it.
func AppItemKeys(recorded []component.Ignored, app string) []string {
	var keys []string
	for _, r := range recorded {
		if key, ok := strings.CutPrefix(r.Key, appItemKind+":"+app+":"); ok {
			keys = append(keys, key)
		}
	}
	return keys
}

// IsAppItem reports whether item is a recorded AppItem.
func IsAppItem(item component.Ignored) bool { return strings.HasPrefix(item.Key, appItemKind+":") }

// Entry is how the Brewfile entry of a word, such as cask, and a name is
// recorded.
func Entry(word, name string) component.Ignored {
	return component.Ignored{Key: word + ":" + name, Name: entryLabels[word] + " " + name}
}

// EntryOf returns the word and name of a recorded Brewfile entry, and
// whether item is one.
func EntryOf(item component.Ignored) (word, name string, ok bool) {
	word, name, _ = strings.Cut(item.Key, ":")
	_, ok = entryLabels[word]
	return word, name, ok
}

// Setting is how a macOS setting is recorded.
func Setting(s settings.Setting) component.Ignored {
	return component.Ignored{Key: s.ItemKey(), Name: settingName(s.Name())}
}

func settingName(name string) string { return "setting " + name }

// TouchID is how Touch ID for sudo is recorded.
func TouchID() component.Ignored {
	return component.Ignored{Key: settings.TouchIDItemKey, Name: "Touch ID for sudo"}
}

// Dotfile is how a file, named by its path from the home directory, is
// recorded, or zero for a path that a line of the record can't hold.
func Dotfile(rel string) component.Ignored {
	if rel == "" || strings.TrimSpace(rel) != rel || strings.ContainsAny(rel, "\t\n") {
		return component.Ignored{}
	}
	return component.Ignored{Key: dotfileKind + ":" + rel, Name: "file ~/" + rel}
}

// DotfileOf returns the path from the home directory of a recorded file, and
// whether item is one.
func DotfileOf(item component.Ignored) (string, bool) {
	return strings.CutPrefix(item.Key, dotfileKind+":")
}

// Pattern is how a catalog pattern, from the home directory as its catalog
// line holds it, is recorded: every file the pattern takes into the catalog.
func Pattern(p string) component.Ignored {
	if p == "" || strings.TrimSpace(p) != p || strings.ContainsAny(p, "\t\n") {
		return component.Ignored{}
	}
	return component.Ignored{Key: patternKind + ":" + p, Name: "files ~/" + p}
}

// PatternOf returns the pattern of a recorded catalog pattern, and whether item
// is one.
func PatternOf(item component.Ignored) (string, bool) {
	return strings.CutPrefix(item.Key, patternKind+":")
}

// Folder is how a folder, named by its path from the home directory, is
// recorded: the folder and everything under it, whatever is there, or zero
// for a path that a line of the record can't hold.
func Folder(rel string) component.Ignored {
	if rel == "" || strings.TrimSpace(rel) != rel || strings.ContainsAny(rel, "\t\n") {
		return component.Ignored{}
	}
	return component.Ignored{Key: folderKind + ":" + rel, Name: "folder ~/" + rel}
}

// FolderOf returns the path from the home directory of a recorded folder, and
// whether item is one.
func FolderOf(item component.Ignored) (string, bool) {
	return strings.CutPrefix(item.Key, folderKind+":")
}

// FolderHolding returns the folder among recorded that holds path, or is it,
// with home the home folder the record names folders from, and whether
// there is one.
func FolderHolding(recorded []component.Ignored, home, path string) (component.Ignored, bool) {
	for _, r := range recorded {
		if rel, ok := FolderOf(r); ok {
			if dir := filepath.Join(home, rel); path == dir || strings.HasPrefix(path, dir+"/") {
				return r, true
			}
		}
	}
	return component.Ignored{}, false
}

// Label is what a list of ignored items calls item.
func Label(item component.Ignored) string {
	if _, ok := BundleID(item); ok {
		return "app " + item.Name
	}
	return item.Name
}

// File returns the path of the record.
func File(home string) string {
	return filepath.Join(paths.MaceliumConfig(home), "ignored")
}

// Read returns the items the record holds, in its order, none without a
// record. A line whose kind it does not know is an error, since taking it to
// ignore nothing could let Homebrew install something.
func Read(home string) ([]component.Ignored, error) {
	failed := wording.Fill("couldn't read what this {machine} ignores: ")
	text, err := component.ReadText(File(home))
	if err != nil {
		return nil, fmt.Errorf(failed+"%w", err)
	}
	var out []component.Ignored
	for i, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, name, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		item, ok := parse(strings.TrimSpace(key))
		if !ok {
			return nil, fmt.Errorf(failed+"%s:%d: not an item macelium can ignore: %s", File(home), i+1, line)
		}
		if name != "" {
			item.Name = name
		}
		out = append(out, item)
	}
	return out, nil
}

// parse returns the item of a key, with the name one written by hand with
// none goes by, and whether its kind is known.
func parse(key string) (component.Ignored, bool) {
	kind, rest, _ := strings.Cut(key, ":")
	_, isEntry := entryLabels[kind]
	switch {
	case rest == "":
		return component.Ignored{}, false
	case isEntry:
		return Entry(kind, rest), true
	case kind == appKind:
		return App(rest, rest), true
	case kind == appItemKind:
		app, itemKey, _ := strings.Cut(rest, ":")
		item := AppItem(app, itemKey)
		return item, app != "" && item.Key != ""
	case kind == patternKind:
		item := Pattern(strings.TrimPrefix(rest, "~/"))
		return item, item.Key != ""
	case kind == folderKind:
		item := Folder(strings.TrimSuffix(strings.TrimPrefix(rest, "~/"), "/"))
		return item, item.Key != ""
	case kind == dotfileKind:
		// As written by hand, ~/.zshrc is .zshrc.
		return Dotfile(strings.TrimPrefix(rest, "~/")), rest != "~/"
	case key == settings.TouchIDItemKey:
		return TouchID(), true
	case kind == settingKind && strings.Contains(rest, ":"):
		return component.Ignored{Key: key, Name: settingName(strings.ReplaceAll(rest, ":", " "))}, true
	}
	return component.Ignored{}, false
}

// Keys returns the keys the record holds.
func Keys(home string) ([]string, error) {
	items, err := Read(home)
	keys := make([]string, len(items))
	for i, item := range items {
		keys[i] = item.Key
	}
	return keys, err
}

// Add records each of items whose key is not recorded, and reports whether
// it wrote the record.
func Add(rec *history.Record, home string, items []component.Ignored) (bool, error) {
	have, err := Read(home)
	if err != nil {
		return false, err
	}
	n := len(have)
	for _, item := range items {
		if !slices.ContainsFunc(have, func(h component.Ignored) bool { return h.Key == item.Key }) {
			have = append(have, item)
		}
	}
	if len(have) == n {
		return false, nil
	}
	return true, write(rec, home, have)
}

// Remove removes what is recorded under keys.
func Remove(rec *history.Record, home string, keys []string) error {
	have, err := Read(home)
	if err != nil {
		return err
	}
	return write(rec, home, slices.DeleteFunc(have, func(h component.Ignored) bool { return slices.Contains(keys, h.Key) }))
}

// oneField keeps a name from ending its line or its field.
var oneField = strings.NewReplacer("\t", " ", "\n", " ")

// write writes the record, raising this Mac's contract to PatternContract when
// it holds a pattern, and to FolderContract when it holds a folder.
func write(rec *history.Record, home string, items []component.Ignored) error {
	var b strings.Builder
	contract := machine.BaseContract
	for _, item := range items {
		b.WriteString(item.Key + "\t" + oneField.Replace(item.Name) + "\n")
		if _, ok := PatternOf(item); ok {
			contract = max(contract, PatternContract)
		}
		if _, ok := FolderOf(item); ok {
			contract = FolderContract
		}
	}
	return machine.WriteFile(rec, "ignored-list", history.Asked, home, contract, File(home), b.String())
}

// Settle brings the record in line with decisions, adding what they ignore and
// deleting what they ignore no more, and reports whether it wrote it.
func Settle(rec *history.Record, home string, decisions []component.Decision) (wrote bool, err error) {
	var add []component.Ignored
	var remove []string
	for _, d := range decisions {
		if d.Outcome.Mac == component.MacIgnore {
			add = append(add, d.IgnoreRecord())
		} else if d.Compared.Treatment() == component.AsIgnored {
			remove = append(remove, d.Compared.Mac.Ignore.Key)
		}
	}
	if len(remove) > 0 {
		if err := Remove(rec, home, remove); err != nil {
			return false, err
		}
	}
	added, err := Add(rec, home, add)
	return added || len(remove) > 0, err
}
