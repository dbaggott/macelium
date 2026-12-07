package brew

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

var (
	_ component.Adopter      = (*Component)(nil)
	_ component.LocalAdopter = (*Component)(nil)
)

// AdoptLocal writes items into this Mac's overlay: an unlisted entry is
// appended to Brewfile.local; a missing entry is excluded in
// Brewfile.exclude, or, when it comes from Brewfile.local, deleted there,
// and excluded too when that entry overrides the state repo's. An entry
// whose option this Mac does not have has the option rewritten to say
// what it has: in Brewfile.local, which takes a copy of the state repo's
// entry first when it lists none.
func (c *Component) AdoptLocal(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	sharedText, err := component.ReadText(env.Brewfile)
	if err != nil {
		return nil, nil, err
	}
	included, err := SharedBrewfile(env)
	if err != nil {
		return nil, nil, err
	}
	localPath, excludePath := LocalBrewfile(env.Home), ExcludeFile(env.Home)
	localText, err := component.ReadText(localPath)
	if err != nil {
		return nil, nil, err
	}
	excludeText, err := component.ReadText(excludePath)
	if err != nil {
		return nil, nil, err
	}
	shared, local, exclude := parseBrewfile(sharedText), parseBrewfile(localText), parseBrewfile(excludeText)
	var refused []component.Refusal
	localChanged, excludeChanged := false, false
	for _, item := range items {
		if edit, ok := c.edits[item.Key]; ok {
			word, name, _ := leaveEntry(item)
			if r := editLocal(local, shared, env, word, name, edit); r != "" {
				refused = append(refused, component.Refusal{Item: item, Path: localPath, Why: r})
				continue
			}
			localChanged = true
			continue
		}
		word, name, ok := itemEntry(item)
		if !ok {
			continue
		}
		switch {
		case item.Kind == component.Unlisted:
			// Brewfile.local is read after the state repo's Brewfile, less
			// its exclusions, so a tap either lists counts.
			have := parseBrewfile(included + "\n" + local.String())
			for _, l := range entryLines(c.storeIDs[item.Key], word, name, have) {
				local.add(l[0], l[1])
			}
			localChanged = true
		case item.Local:
			if why := local.remove(word, name); why != "" {
				refused = append(refused, component.Refusal{Item: item, Path: localPath, Why: localPath + ": " + why})
				continue
			}
			localChanged = true
			// The state repo's entry, which the local one overrode, would
			// apply once it is gone.
			if item.Override != nil && !exclude.has(word, name) {
				exclude.add(word, word+` "`+name+`"`)
				excludeChanged = true
			}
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
		if err := component.WriteOverlay(localPath, local.String()); err != nil {
			return written, refused, err
		}
		written = append(written, localPath)
	}
	if excludeChanged {
		if err := component.WriteOverlay(excludePath, exclude.String()); err != nil {
			return written, refused, err
		}
		written = append(written, excludePath)
	}
	return written, refused, nil
}

// editLocal rewrites the option edit names in local's line for the entry,
// or, when local lists none, appends a copy of shared's line, rewritten.
// It returns why it cannot.
func editLocal(local, shared *brewfile, env *component.Env, word, name string, edit optionEdit) string {
	if local.has(word, name) {
		if _, why := local.edit(word, name, edit); why != "" {
			return LocalBrewfile(env.Home) + ": " + why
		}
		return ""
	}
	// A copy would sit beside the entry Brewfile.local lists in a form
	// brew reads but the writer cannot edit.
	if mentions(local.String(), entryRef{word, name}) {
		_, why := local.find(word, name)
		return LocalBrewfile(env.Home) + ": " + why
	}
	i, why := shared.find(word, name)
	if i < 0 {
		return env.Brewfile + ": " + why + ", so it cannot be copied to " + LocalBrewfile(env.Home)
	}
	line, why := editOptions(strings.TrimSpace(shared.lines[i]), edit)
	if why != "" {
		return env.Brewfile + ": " + why + ", so it cannot be copied to " + LocalBrewfile(env.Home)
	}
	local.add(word, line)
	return ""
}

// DropOverrides deletes the entry of each item from Brewfile.local, so the
// state repo's applies.
func (c *Component) DropOverrides(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	path := LocalBrewfile(env.Home)
	text, err := component.ReadText(path)
	if err != nil {
		return nil, nil, err
	}
	local := parseBrewfile(text)
	var refused []component.Refusal
	changed := false
	for _, item := range items {
		word, name, ok := leaveEntry(item)
		if !ok {
			continue
		}
		if why := local.remove(word, name); why != "" {
			refused = append(refused, component.Refusal{Item: item, Path: path, Why: path + ": " + why})
			continue
		}
		changed = true
	}
	if !changed {
		return nil, refused, nil
	}
	if err := component.WriteOverlay(path, local.String()); err != nil {
		return nil, refused, err
	}
	return []string{path}, refused, nil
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
// unlisted entry is appended, a missing entry's line deleted, and an entry
// whose option this Mac does not have has the option rewritten to say
// what it has.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, items []component.Item) ([]component.Refusal, error) {
	rel, err := brewfilePath(env)
	if err != nil {
		return nil, err
	}
	var refused []component.Refusal
	err = w.Edit(func(root string) ([]string, error) {
		path := filepath.Join(root, rel)
		text, err := component.ReadText(path)
		if err != nil {
			return nil, err
		}
		b := parseBrewfile(text)
		changed := false
		for _, item := range items {
			if edit, ok := c.edits[item.Key]; ok {
				word, name, _ := leaveEntry(item)
				did, why := b.edit(word, name, edit)
				if why != "" {
					refused = append(refused, component.Refusal{Item: item, Path: rel, Why: rel + ": " + why})
					continue
				}
				changed = changed || did
				continue
			}
			word, name, ok := itemEntry(item)
			if !ok {
				continue
			}
			if item.Kind == component.Unlisted {
				for _, l := range entryLines(c.storeIDs[item.Key], word, name, b) {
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
