package brew

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/wording"
)

var (
	_ component.Adopter  = (*Component)(nil)
	_ component.Recorder = (*Component)(nil)
)

// Record writes what decisions keep on this Mac only into Brewfile.local: an
// entry it adds is no longer ignored, and one whose option this Mac does not
// have has the option rewritten to say what it has, in a copy of the state
// repo's entry when Brewfile.local lists none. It deletes from Brewfile.local
// the entry of an item that follows the state repo or is ignored, and records
// what is ignored. When an entry is in neither Brewfile any more, what is
// ignored is the copy of its app that this Mac still has (leftovers).
func (c *Component) Record(x component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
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
	var unignoring []component.Decision
	var dropped []component.Item
	for _, d := range decisions {
		word, name, ok := leaveEntry(d.Item)
		if !ok {
			continue
		}
		e := entryRef{word, name}
		_, edits := c.edits[d.Key]
		switch {
		case d.Outcome.Mac == component.MacLocal && edits:
			if why := editLocal(local, shared, env, word, name, c.edits[d.Key]); why != "" {
				refused = append(refused, component.Refusal{Item: d.Item, Path: localPath, Why: why})
			}
			continue
		case d.Outcome.Mac == component.MacLocal:
			// Brewfile.local is read after the state repo's Brewfile, so a
			// tap either lists counts.
			have := parseBrewfile(sharedText + "\n" + local.String())
			for _, l := range entryLines(c.onMac, nil, c.storeIDs[d.Key], word, name, have) {
				local.add(l[0], l[1])
			}
			unignoring = append(unignoring, d)
			continue
		}
		if d.Outcome.Mac == component.MacIgnore && !d.Drops() {
			// diff fails on an ignored entry that can't be left out.
			if _, err := leaveIgnored(sharedText, env.Brewfile, []entryRef{e}, true); err != nil {
				refused = append(refused, component.Refusal{Item: d.Item, Why: err.Error()})
				continue
			}
		}
		if d.Outcome.Mac == component.MacIgnore || d.Compared.Treatment() == component.AsLocal {
			if why := dropEntry(local, local.spelled(e, c.spellings[d.Compared.ID])); why != "" {
				refused = append(refused, component.Refusal{Item: d.Item, Path: localPath, Why: localPath + ": " + why})
				continue
			}
		}
		if d.Outcome.Repo == component.RepoMacVersion || d.Compared.Treatment() == component.AsIgnored {
			unignoring = append(unignoring, d)
		}
		if d.Drops() && d.Kind == component.Missing {
			dropped = append(dropped, d.Item)
		}
		if d.Outcome.Mac != component.MacIgnore {
			continue
		}
		record := d.IgnoreRecord()
		if d.Outcome.Repo == component.RepoMacVersion {
			record = ignored.Entry(word, name)
		}
		// Which copy of an app is left to ignore is for leftovers to say.
		_, isApp := ignored.BundleID(record)
		if !d.Drops() || d.Kind != component.Missing || !isApp && !d.Compared.Mac.ByHand {
			ignoring = append(ignoring, record)
		}
	}
	// First, since an app just added can be ignored.
	written, err := c.unignore(x.History(), env, unignoring)
	if err != nil {
		return written, refused, err
	}
	// Before Brewfile.local, so a write that fails leaves nothing to install
	// that was ignored.
	ignore := func(records []component.Ignored) error {
		wrote, err := ignored.Add(x.History(), env.Home, records)
		if err == nil && wrote && !slices.Contains(written, ignored.File(env.Home)) {
			written = append(written, ignored.File(env.Home))
		}
		return err
	}
	if err := ignore(ignoring); err != nil {
		return written, refused, err
	}
	c.skipIgnored(entriesOf(ignoring))
	if text := local.String(); text != parseBrewfile(localText).String() {
		if err := component.WriteLocalFile(x.History(), "brewfile-local", history.Followed, localPath, text); err != nil {
			return written, refused, err
		}
		written = append(written, localPath)
	}
	if len(dropped) == 0 {
		return written, refused, nil
	}
	left, err := c.leftovers(env, dropped)
	if err != nil {
		x.Warn(wording.Fill("could not tell which of the removed packages' apps to ignore on this {machine}: ") + err.Error())
	}
	err = ignore(left)
	return written, refused, err
}

// spelled returns e as b names it: as it is when b has a line for that, and
// else as the first of b's lines for one of others, its other names.
func (b *brewfile) spelled(e entryRef, others []entryRef) entryRef {
	if mentions(b.String(), e) {
		return e
	}
	for _, line := range b.lines {
		if m := anyEntryLine.FindStringSubmatch(line); m != nil {
			if listed := (entryRef{m[1], m[2] + m[3]}); slices.ContainsFunc(others, listed.skippedAs) {
				return listed
			}
		}
	}
	return e
}

// dropEntry deletes e's line from local, or returns why it cannot. A hand edit
// may have deleted it already.
func dropEntry(local *brewfile, e entryRef) string {
	if mentions(local.String(), e) {
		return local.remove(e.word, e.name)
	}
	if _, err := leaveIgnored(local.String(), localName, []entryRef{e}, false); err != nil {
		_, why := local.find(e.word, e.name)
		return why
	}
	return ""
}

// unignore deletes the records of decisions' items that this Mac ignores no
// more, and, for those a Brewfile now lists, of their entries, of the taps they
// come from, of mas for an App Store app, and of the apps an unlisted cask
// provides.
func (c *Component) unignore(rec *history.Record, env *component.Env, decisions []component.Decision) ([]string, error) {
	var listed []entryRef
	var keys []string
	for _, d := range decisions {
		item := d.Item
		word, name, ok := itemEntry(item)
		if d.Compared.Treatment() == component.AsIgnored {
			keys = append(keys, d.Compared.Mac.Ignore.Key)
		} else if item.Kind != component.Unlisted {
			continue
		}
		if !ok {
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
	if err := ignored.Remove(rec, env.Home, keys); err != nil {
		return nil, err
	}
	// Any other entry now listed is skipped for another reason, such as an
	// upgrade that was not offered (PrepareRestore).
	covered := slices.DeleteFunc(listed, func(e entryRef) bool { return !slices.ContainsFunc(c.covered, e.skippedAs) })
	c.unskip(append(entriesOf(recorded), covered...))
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

// brewfilePath returns the state repo's Brewfile relative to the checkout.
func brewfilePath(env *component.Env) (string, error) {
	return filepath.Rel(env.Repo, env.Brewfile)
}

// Touches returns the state repo's Brewfile, which every adoption of a
// brew item writes.
func (c *Component) Touches(env *component.Env, decisions []component.Decision) []string {
	rel, err := brewfilePath(env)
	if err != nil || len(decisions) == 0 {
		return nil
	}
	return []string{rel}
}

// notShared returns the packages that the state repo's Brewfile, whose text is
// shared, does not list once decisions are written to it: those installed, and those
// in Brewfile.local.
func (c *Component) notShared(env *component.Env, shared string, decisions []component.Decision) ([]entryRef, error) {
	local, err := component.ReadText(LocalBrewfile(env.Home))
	if err != nil {
		return nil, err
	}
	listed := listedEntries(shared)
	for _, d := range decisions {
		if word, name, ok := itemEntry(d.Item); ok && d.Outcome.Repo == component.RepoMacVersion {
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

// Adopt writes the state repo's Brewfile under w's root: it deletes the line
// of an item to remove, appends one for an item to add, and rewrites the
// option of an entry this Mac does not have as declared to say what it has.
// It refuses to remove an entry it can't delete the line of, or that the
// Brewfile still lists once it has.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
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
		notShared, err := c.notShared(env, text, decisions)
		if err != nil {
			return nil, err
		}
		changed := false
		for _, d := range decisions {
			word, name, ok := leaveEntry(d.Item)
			if !ok {
				continue
			}
			did, why := true, ""
			if edit, edits := c.edits[d.Key]; d.Outcome.Repo == component.RepoRemove {
				e := b.spelled(entryRef{word, name}, c.spellings[d.Compared.ID])
				before := b.String()
				if why = b.remove(e.word, e.name); why == "" && stillLists(b.String(), e) {
					why = e.word + ` "` + e.name + `" is still listed another way, such as a second line, a loop or a file it reads`
					// A refused item is written nothing of (component.Refusal).
					b = parseBrewfile(before)
				}
			} else if edits {
				did, why = b.edit(word, name, edit)
			} else {
				for _, l := range entryLines(c.onMac, notShared, c.storeIDs[d.Key], word, name, b) {
					b.add(l[0], l[1])
				}
			}
			if why != "" {
				refused = append(refused, component.Refusal{Item: d.Item, Path: rel, Why: rel + ": " + why})
				continue
			}
			changed = changed || did
		}
		if !changed {
			return nil, nil
		}
		return []string{rel}, os.WriteFile(path, []byte(b.String()), 0o644)
	})
	return refused, err
}

// stillLists reports whether a Brewfile's text may still list an entry: a
// line starts it, or Ruby may bring it in.
func stillLists(text string, e entryRef) bool {
	_, err := leaveIgnored(text, "", []entryRef{e}, true)
	return err != nil || mentions(text, e)
}
