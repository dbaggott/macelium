// Package ignored is this Mac's record of what it ignores,
// ~/.config/macelium/ignored: an app's line each, its key, a tab, and its
// name as shown to the operator.
package ignored

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// appKey starts each key, before the app's bundle ID.
const appKey = "app:"

// App is how the app with a bundle ID is recorded.
func App(bundleID, name string) component.Ignored {
	return component.Ignored{Key: appKey + bundleID, Name: name}
}

// File returns the path of the record.
func File(home string) string {
	return filepath.Join(home, ".config/macelium/ignored")
}

// Read returns the apps the record holds, in its order, none without a
// record. A line for anything else has no effect, and the next write drops it.
func Read(home string) ([]component.Ignored, error) {
	text, err := component.ReadText(File(home))
	if err != nil {
		return nil, err
	}
	var out []component.Ignored
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, appKey) {
			continue
		}
		key, name, _ := strings.Cut(line, "\t")
		if name == "" {
			name = key
		}
		out = append(out, component.Ignored{Key: key, Name: name})
	}
	return out, nil
}

// Add records each of items whose key is not recorded, and reports whether
// it wrote the record.
func Add(home string, items []component.Ignored) (bool, error) {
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
	return true, write(home, have)
}

// Remove removes what is recorded under keys.
func Remove(home string, keys []string) error {
	have, err := Read(home)
	if err != nil {
		return err
	}
	return write(home, slices.DeleteFunc(have, func(h component.Ignored) bool { return slices.Contains(keys, h.Key) }))
}

// oneField keeps a name from ending its line or its field.
var oneField = strings.NewReplacer("\t", " ", "\n", " ")

func write(home string, items []component.Ignored) error {
	var b strings.Builder
	for _, item := range items {
		b.WriteString(item.Key + "\t" + oneField.Replace(item.Name) + "\n")
	}
	return component.WriteOverlay(File(home), b.String())
}
