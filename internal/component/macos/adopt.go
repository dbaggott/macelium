package macos

import (
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/settings"
)

var (
	_ component.Adopter      = (*Component)(nil)
	_ component.LocalAdopter = (*Component)(nil)
	_ component.Overrider    = (*Component)(nil)
)

// resolutions returns the ways a setting that differs from d can be
// resolved, besides Skip, and, when this Mac's own list declares it, what
// the state repo declares. It records what adopting it would write in
// adoptions, when there is one.
//
// A setting this Mac's own list declares offers to restore the state
// repo's value too, when there is one, removing the local declaration. When
// the Mac has that value already, that is the only change it offers but
// restoring the local one. Keeping the Mac's value is offered when a
// declaration can say it; for every Mac only when that differs from
// keeping it for this Mac, which, for a value no declaration says that
// only this Mac's list declares, is deleting the local declaration either
// way.
func resolutions(setting settings.Setting, d settings.Domain, adoptions map[string]adoption) ([]component.Resolution, *component.Override) {
	resolutions := []component.Resolution{component.Restore}
	current, expressible := setting.Current(d)
	if adoptions != nil {
		adoptions[key(setting)] = adoption{&setting, current}
	}
	var override *component.Override
	atShared := false
	if setting.Local {
		override = &component.Override{}
		if shared := setting.Shared; shared != nil {
			override.Shared, override.Source = shared.Declared(), shared.Source
			_, atShared = shared.Compare(d)
			resolutions = append(resolutions, component.RestoreShared)
		}
	}
	if expressible && !atShared {
		resolutions = append(resolutions, component.AdoptLocal)
		if current != nil || !setting.Local || setting.Shared != nil {
			resolutions = append(resolutions, component.AdoptAll)
		}
	}
	return resolutions, override
}

// editLocal edits this Mac's own list with edit, which edits its text for
// an item's adoption and returns why it would not, writing the list when it
// changed. It returns the files it wrote and the items it refused.
func (c *Component) editLocal(env *component.Env, items []component.Item, edit func(text string, a adoption) (string, bool, string)) ([]string, []component.Refusal, error) {
	path := settings.LocalList(env.Home)
	text, err := component.ReadText(path)
	if err != nil {
		return nil, nil, err
	}
	var refused []component.Refusal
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
	}
	if !changed {
		return nil, refused, nil
	}
	if err := component.WriteOverlay(path, text); err != nil {
		return nil, refused, err
	}
	return []string{path}, refused, nil
}

// AdoptLocal writes each item's value on this Mac into this Mac's own
// list, in place of a declaration of it there, else after the last
// declaration of its domain. A value no declaration says is an unmanaged
// line, or, when only this Mac's list declares the setting, no line.
func (c *Component) AdoptLocal(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	return c.editLocal(env, items, func(text string, a adoption) (string, bool, string) {
		path := settings.LocalList(env.Home)
		switch {
		case a.current != nil:
			return settings.Edit(path, text, *a.setting, a.current.Declaration(), true)
		case a.setting.Local && a.setting.Shared == nil:
			return dropAll(path, text, *a.setting)
		}
		return settings.Edit(path, text, *a.setting, a.setting.Unmanaged(), true)
	})
}

// DropOverrides deletes every declaration of each item in this Mac's own
// list, so the state repo's applies.
func (c *Component) DropOverrides(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	return c.editLocal(env, items, func(text string, a adoption) (string, bool, string) {
		return dropAll(settings.LocalList(env.Home), text, *a.setting)
	})
}

// dropAll deletes every line of the list text, the file at path, that
// declares s, since an earlier one applies once a later one is gone.
func dropAll(path, text string, s settings.Setting) (string, bool, string) {
	changed := false
	for {
		edited, did, why := settings.Edit(path, text, s, "", false)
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
// last declaration of its domain, or, for a value no declaration says, by
// deleting every declaration of it.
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
			if a.current != nil {
				edited, did, why = settings.Edit(rel, text, *a.setting, a.current.Declaration(), true)
			} else {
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
