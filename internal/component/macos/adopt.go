package macos

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/settings"
)

var (
	_ component.Adopter      = (*Component)(nil)
	_ component.LocalAdopter = (*Component)(nil)
	_ component.Overrider    = (*Component)(nil)
)

// inspectSetting returns both sides' entries of a setting whose domain is d on
// this Mac, the state repo's nil when only this Mac's list declares it, and
// its item. For one that differs, it records what adopting it would write in
// adoptions, when there is one. This Mac lacks a setting that is unset, or a
// hotkey that is back on, and a value no declaration can say can only be
// replaced.
func inspectSetting(setting settings.Setting, d settings.Domain, adoptions map[string]adoption) (mac component.Entry, repo *component.Entry, item component.Item) {
	key, shared := setting.ItemKey(), sharedOf(&setting)
	value, same := currentValue(setting, shared, d)
	shown, _ := setting.Compare(d)
	current, expressible := setting.Current(d)
	if adoptions != nil && !same {
		adoptions[key] = adoption{setting: &setting, current: current}
	}
	says := expressible && current != nil
	mac = component.Entry{
		ID: key, Value: value, Ignore: ignored.Setting(setting), Drifted: !same, Absent: !same && expressible && current == nil,
		Stays: true, CanShare: says, CanKeep: says,
	}
	item = component.Item{
		Component: name, Kind: component.Modified, Key: key,
		Current: shown, Declared: setting.Declared(), Source: setting.Source, Local: setting.Local,
		Summary: fmt.Sprintf("%s: %s → %s", setting.Name(), shown, setting.Declared()),
		// Keeping it for every Mac then deletes its declaration.
		AdoptAlone: current == nil,
	}
	if shared != nil {
		repo = &component.Entry{ID: key, Value: shared.Declared(), Ignore: ignored.Setting(setting), CanRemove: true}
	}
	if setting.Local {
		mac.Exception = &component.Exception{As: component.AsLocal, Value: setting.Declared()}
		item.Override = &component.Override{}
		if shared != nil {
			item.Override.Shared, item.Override.Source = shared.Declared(), shared.Source
		}
	}
	return mac, repo, item
}

// editLocal edits this Mac's own list with edit, which edits its text for
// an item's adoption and returns why it would not, writing the list when it
// changed. First it records as ignored each item edited that ignoring gives
// a record for, so the state repo's value never applies in between. It
// returns the files it wrote and the items it refused.
func (c *Component) editLocal(env *component.Env, items []component.Item, ignoring func(a adoption) *component.Ignored, edit func(text string, a adoption) (string, bool, string)) ([]string, []component.Refusal, error) {
	path := settings.LocalList(env.Home)
	text, err := component.ReadText(path)
	if err != nil {
		return nil, nil, err
	}
	var refused []component.Refusal
	var records []component.Ignored
	changed := false
	for _, item := range items {
		a, ok := c.adoptions[item.Key]
		if !ok {
			continue
		}
		edited, did, why := edit(text, a)
		if why != "" {
			refused = append(refused, component.Refusal{Item: item, Path: path, Why: path + ": " + why})
			continue
		}
		text, changed = edited, changed || did
		if record := ignoring(a); record != nil {
			records = append(records, *record)
		}
	}
	var written []string
	if wrote, err := ignored.Add(env.Home, records); err != nil {
		return nil, refused, err
	} else if wrote {
		written = append(written, ignored.File(env.Home))
	}
	if !changed {
		return written, refused, nil
	}
	if err := component.WriteOverlay(path, text); err != nil {
		return written, refused, err
	}
	return append(written, path), refused, nil
}

// AdoptLocal writes each item's value on this Mac into this Mac's own
// list, in place of a declaration of it there, else after the last
// declaration of its domain. For a value no declaration says, or Touch ID
// for sudo kept off, it deletes this Mac's own declaration, and ignores what
// the state repo declares.
func (c *Component) AdoptLocal(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	ignoring := func(a adoption) *component.Ignored {
		var record component.Ignored
		switch {
		case a.touchID != nil && !a.touchID.Local:
			record = ignored.TouchID()
		case a.touchID == nil && a.current == nil && (!a.setting.Local || a.setting.Shared != nil):
			record = ignored.Setting(*a.setting)
		default:
			return nil
		}
		return &record
	}
	return c.editLocal(env, items, ignoring, func(text string, a adoption) (string, bool, string) {
		if a.current != nil {
			return settings.Edit(settings.LocalList(env.Home), text, *a.setting, a.declaration(), true)
		}
		return dropLocal(env, text, a)
	})
}

// DropOverrides deletes every declaration of each item in this Mac's own
// list, so the state repo's applies.
func (c *Component) DropOverrides(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	ignoring := func(adoption) *component.Ignored { return nil }
	return c.editLocal(env, items, ignoring, func(text string, a adoption) (string, bool, string) { return dropLocal(env, text, a) })
}

// dropLocal deletes every declaration of an adoption's item from text, this
// Mac's own list.
func dropLocal(env *component.Env, text string, a adoption) (string, bool, string) {
	if a.touchID != nil {
		return dropAllTouchID(settings.LocalList(env.Home), text)
	}
	return dropAll(settings.LocalList(env.Home), text, *a.setting)
}

// dropAll deletes every line of the list text, the file at path, that
// declares s, since an earlier one applies once a later one is gone.
func dropAll(path, text string, s settings.Setting) (string, bool, string) {
	return dropEvery(text, func(text string) (string, bool, string) {
		return settings.Edit(path, text, s, "", false)
	})
}

// dropAllTouchID deletes every touch_id_sudo line of the list text, the
// file at path, since any one turns it on.
func dropAllTouchID(path, text string) (string, bool, string) {
	return dropEvery(text, func(text string) (string, bool, string) {
		return settings.DropTouchID(path, text)
	})
}

// dropEvery deletes lines from text with drop, one a call, until none is
// left to delete.
func dropEvery(text string, drop func(text string) (string, bool, string)) (string, bool, string) {
	changed := false
	for {
		edited, did, why := drop(text)
		if why != "" || !did {
			return edited, changed, why
		}
		text, changed = edited, true
	}
}

// settingsPath returns the state repo's settings list relative to the
// checkout.
func settingsPath(env *component.Env) (string, error) {
	return filepath.Rel(env.Repo, env.Settings)
}

// Touches returns the state repo's settings list, which every adoption of a
// setting writes.
func (c *Component) Touches(env *component.Env, items []component.Item) []string {
	rel, err := settingsPath(env)
	if err != nil || len(items) == 0 {
		return nil
	}
	return []string{rel}
}

// Adopt writes each item's value on this Mac into the state repo's
// settings list under w's root: in place of its declaration, else after the
// last declaration of its domain, or, for a value no declaration says or
// Touch ID for sudo kept off, by deleting every declaration of it.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, items []component.Item) ([]component.Refusal, error) {
	rel, err := settingsPath(env)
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
		changed := false
		for _, item := range items {
			a, ok := c.adoptions[item.Key]
			if !ok {
				continue
			}
			var edited, why string
			var did bool
			switch {
			case a.touchID != nil:
				edited, did, why = dropAllTouchID(rel, text)
			case a.current != nil:
				edited, did, why = settings.Edit(rel, text, *a.setting, a.declaration(), true)
			default:
				edited, did, why = dropAll(rel, text, *a.setting)
			}
			if why != "" {
				refused = append(refused, component.Refusal{Item: item, Path: rel, Why: rel + ": " + why})
				continue
			}
			text, changed = edited, changed || did
		}
		if !changed {
			return nil, nil
		}
		return []string{rel}, os.WriteFile(path, []byte(text), 0o644)
	})
	return refused, err
}
