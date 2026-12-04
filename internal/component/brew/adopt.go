package brew

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/component"
)

var (
	_ component.Adopter      = (*Component)(nil)
	_ component.LocalAdopter = (*Component)(nil)
)

// overlayMode is the mode macelium writes this Mac's overlay files with.
const overlayMode = 0o600

// readText returns a file's text, or "" when it does not exist.
func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

// writeOverlay writes an overlay file with mode 0600, creating its
// directory.
func writeOverlay(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(text), overlayMode); err != nil {
		return err
	}
	return os.Chmod(path, overlayMode)
}

// AdoptLocal writes items into this Mac's overlay: an unlisted entry is
// appended to Brewfile.local; a missing entry is excluded in
// Brewfile.exclude, or, when it comes from Brewfile.local, deleted there.
func (c *Component) AdoptLocal(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	sharedText, err := readText(env.Brewfile)
	if err != nil {
		return nil, nil, err
	}
	included, err := SharedBrewfile(env)
	if err != nil {
		return nil, nil, err
	}
	localPath, excludePath := LocalBrewfile(env.Home), ExcludeFile(env.Home)
	localText, err := readText(localPath)
	if err != nil {
		return nil, nil, err
	}
	excludeText, err := readText(excludePath)
	if err != nil {
		return nil, nil, err
	}
	shared, local, exclude := parseBrewfile(sharedText), parseBrewfile(localText), parseBrewfile(excludeText)
	var refused []component.Refusal
	localChanged, excludeChanged := false, false
	for _, item := range items {
		word, name, ok := itemEntry(item)
		if !ok {
			continue
		}
		switch {
		case item.Kind == component.Unlisted:
			// Brewfile.local is read after the state repo's Brewfile, less
			// its exclusions, so a tap either lists counts.
			have := parseBrewfile(included + "\n" + local.String())
			for _, l := range entryLines(word, name, have) {
				local.add(l[0], l[1])
			}
			localChanged = true
		case item.Local:
			if why := local.remove(word, name); why != "" {
				refused = append(refused, component.Refusal{Item: item, Path: localPath, Why: localPath + ": " + why})
				continue
			}
			localChanged = true
		default:
			// An exclusion must match a simple single-line entry, or
			// plan fails on it.
			if _, why := shared.find(word, name); why != "" {
				refused = append(refused, component.Refusal{Item: item, Why: env.Brewfile + ": " + why + ", so it cannot be excluded"})
				continue
			}
			if !exclude.has(word, name) {
				exclude.add(word, word+` "`+name+`"`)
				excludeChanged = true
			}
		}
	}
	var written []string
	if localChanged {
		if err := writeOverlay(localPath, local.String()); err != nil {
			return written, refused, err
		}
		written = append(written, localPath)
	}
	if excludeChanged {
		if err := writeOverlay(excludePath, exclude.String()); err != nil {
			return written, refused, err
		}
		written = append(written, excludePath)
	}
	return written, refused, nil
}

// brewfilePath returns the state repo's Brewfile relative to the checkout.
func brewfilePath(env *component.Env) (string, error) {
	return filepath.Rel(env.Repo, env.Brewfile)
}

// Touches returns the state repo's Brewfile, which every adoption of a
// brew item writes.
func (c *Component) Touches(env *component.Env, items []component.Item) []string {
	rel, err := brewfilePath(env)
	if err != nil || len(items) == 0 {
		return nil
	}
	return []string{rel}
}

// Adopt writes items into the state repo's Brewfile under w's root: an
// unlisted entry is appended, and a missing entry's line deleted.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, items []component.Item) ([]component.Refusal, error) {
	rel, err := brewfilePath(env)
	if err != nil {
		return nil, err
	}
	var refused []component.Refusal
	err = w.Edit(func(root string) ([]string, error) {
		path := filepath.Join(root, rel)
		text, err := readText(path)
		if err != nil {
			return nil, err
		}
		b := parseBrewfile(text)
		changed := false
		for _, item := range items {
			word, name, ok := itemEntry(item)
			if !ok {
				continue
			}
			if item.Kind == component.Unlisted {
				for _, l := range entryLines(word, name, b) {
					b.add(l[0], l[1])
				}
				changed = true
				continue
			}
			if why := b.remove(word, name); why != "" {
				refused = append(refused, component.Refusal{Item: item, Path: rel, Why: rel + ": " + why})
				continue
			}
			changed = true
		}
		if !changed {
			return nil, nil
		}
		return []string{rel}, os.WriteFile(path, []byte(b.String()), 0o644)
	})
	return refused, err
}
