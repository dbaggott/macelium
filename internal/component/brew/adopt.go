package brew

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
)

var (
	_ component.Adopter      = (*Component)(nil)
	_ component.LocalAdopter = (*Component)(nil)
)

// AdoptLocal writes items into this Mac's overlay: an unlisted entry is
// appended to Brewfile.local, and no longer ignored; a missing entry is
// ignored, or, when it comes from Brewfile.local, deleted there, and ignored
// too when that entry overrides the state repo's. An entry whose option this
// Mac does not have has the option rewritten to say what it has: in
// Brewfile.local, which takes a copy of the state repo's entry first when it
// lists none.
func (c *Component) AdoptLocal(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	sharedText, err := component.ReadText(env.Brewfile)
	if err != nil {
		return nil, nil, err
	}
	localPath := LocalBrewfile(env.Home)
	localText, err := component.ReadText(localPath)
	if err != nil {
		return nil, nil, err
	}
	shared, local := parseBrewfile(sharedText), parseBrewfile(localText)
	var refused []component.Refusal
	var ignoring []component.Ignored
	var added []component.Item
	localChanged := false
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
			// Brewfile.local is read after the state repo's Brewfile, so a
			// tap either lists counts.
			have := parseBrewfile(sharedText + "\n" + local.String())
			for _, l := range entryLines(c.onMac, nil, c.storeIDs[item.Key], word, name, have) {
				local.add(l[0], l[1])
			}
			added = append(added, item)
			localChanged = true
		case item.Local:
			// A hand edit may have deleted it already.
			if mentions(local.String(), entryRef{word, name}) {
				if why := local.remove(word, name); why != "" {
					refused = append(refused, component.Refusal{Item: item, Path: localPath, Why: localPath + ": " + why})
					continue
				}
				localChanged = true
			}
			// The state repo's entry, which the local one overrode, would
			// apply once it is gone.
			if item.Override != nil {
				ignoring = append(ignoring, ignored.Entry(word, name))
			}
		default:
			// Only a simple single-line entry can be left out, and plan
			// fails on any other that is ignored.
			if _, why := shared.find(word, name); why != "" {
				refused = append(refused, component.Refusal{Item: item, Why: env.Brewfile + ": " + why + ", so it cannot be ignored on this Mac"})
				continue
			}
			ignoring = append(ignoring, ignored.Entry(word, name))
		}
	}
	// The record comes first, so a write that fails leaves nothing to install
	// that was ignored.
	var written []string
	if wrote, err := ignored.Add(env.Home, ignoring); err != nil {
		return nil, refused, err
	} else if wrote {
		written = append(written, ignored.File(env.Home))
	}
	c.skipIgnored(entriesOf(ignoring))
	if localChanged {
		if err := component.WriteOverlay(localPath, local.String()); err != nil {
			return written, refused, err
		}
		written = append(written, localPath)
	}
	unignored, err := c.Unignore(env, added)
	return append(written, unignored...), refused, err
}

var _ component.Unignorer = (*Component)(nil)

// Unignore deletes the records of the unlisted entries among items, which a
// Brewfile now lists, of the taps they come from, of mas for an App Store
// app, and of the apps an unlisted cask provides.
func (c *Component) Unignore(env *component.Env, items []component.Item) ([]string, error) {
	var listed []entryRef
	var keys []string
	for _, item := range items {
		word, name, ok := itemEntry(item)
		if !ok || item.Kind != component.Unlisted {
			continue
		}
		e := entryRef{word, name}
		listed = append(listed, e)
		if tap := tapOf(e); tap != "" {
			listed = append(listed, entryRef{"tap", tap})
		}
		if word == "mas" {
			listed = append(listed, entryRef{"brew", "mas"})
		}
		keys = append(keys, c.appRecords[item.Key]...)
	}
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		return nil, err
	}
	recorded = slices.DeleteFunc(recorded, func(r component.Ignored) bool {
		word, name, ok := ignored.EntryOf(r)
		return !slices.Contains(keys, r.Key) && (!ok || !slices.ContainsFunc(listed, entryRef{word, name}.skippedAs))
	})
	if len(recorded) == 0 {
		return nil, nil
	}
	keys = nil
	for _, r := range recorded {
		keys = append(keys, r.Key)
	}
	if err := ignored.Remove(env.Home, keys); err != nil {
		return nil, err
	}
	return []string{ignored.File(env.Home)}, nil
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

// notShared returns the packages that the state repo's Brewfile, whose text is
// shared, does not list once items are added to it: those installed, and those
// in Brewfile.local.
func (c *Component) notShared(env *component.Env, shared string, items []component.Item) ([]entryRef, error) {
	local, err := component.ReadText(LocalBrewfile(env.Home))
	if err != nil {
		return nil, err
	}
	listed := listedEntries(shared)
	for _, item := range items {
		if word, name, ok := itemEntry(item); ok && item.Kind == component.Unlisted {
			listed = append(listed, entryRef{word, name})
		}
	}
	have := listedEntries(local)
	if c.onMac != nil {
		for _, b := range c.onMac.dumped {
			have = append(have, b.entry)
		}
	}
	return slices.DeleteFunc(have, func(e entryRef) bool { return slices.ContainsFunc(listed, e.same) }), nil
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
		notShared, err := c.notShared(env, text, items)
		if err != nil {
			return nil, err
		}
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
				for _, l := range entryLines(c.onMac, notShared, c.storeIDs[item.Key], word, name, b) {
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
