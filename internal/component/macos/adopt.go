package macos

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/settings"
)

var (
	_ component.Adopter  = (*Component)(nil)
	_ component.Recorder = (*Component)(nil)
)

// inspectSetting returns both sides' entries of a setting whose domain is d on
// this Mac, the state repo's nil when only this Mac's list declares it, and
// its item. It records what adopting the setting would write in adoptions, when
// there is one. This Mac lacks a setting that is unset, or a
// hotkey that is back on, and a value no declaration can say can only be
// replaced.
func inspectSetting(setting settings.Setting, d settings.Domain, adoptions map[string]adoption) (mac component.Entry, repo *component.Entry, item component.Item) {
	key, shared := setting.ItemKey(), sharedOf(&setting)
	value, same := currentValue(setting, shared, d)
	shown, _ := setting.Compare(d)
	current, expressible := setting.Current(d)
	if adoptions != nil {
		adoptions[key] = adoption{setting: &setting, current: current}
	}
	says := expressible && current != nil
	mac = component.Entry{
		ID: key, Value: value, Ignore: ignored.Setting(setting), Drifted: !same, Absent: !same && expressible && current == nil,
		Stays: true, CanShare: says, CanKeep: says,
	}
	item = component.Item{
		Component: name, Kind: component.Modified, Key: key, Noun: component.Setting, Title: setting.Name(),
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
		item.InsteadOf = &component.SharedValue{}
		if shared != nil {
			item.InsteadOf.Shared, item.InsteadOf.Source = shared.Declared(), shared.Source
		}
	}
	return mac, repo, item
}

// Record brings this Mac's own list, and what it ignores, in line with
// decisions. It writes a value to keep on this Mac only in place of a
// declaration of it there, else after the last declaration of its domain, and
// deletes every declaration of an item that follows the state repo or is
// ignored. What is ignored is recorded first, so the state repo's value never
// applies in between.
func (c *Component) Record(x component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	path := settings.LocalList(env.Home)
	before, err := component.ReadText(path)
	if err != nil {
		return nil, nil, err
	}
	text := before
	var refused []component.Refusal
	var settled []component.Decision
	for _, d := range decisions {
		edited, why := text, ""
		a, ok := c.adoptions[d.Key]
		switch {
		case ok && d.Outcome.Mac == component.MacLocal:
			edited, _, why = settings.Edit(path, text, *a.setting, a.declaration(), true)
		case ok && (d.Outcome.Mac == component.MacIgnore || d.Compared.Treatment() == component.AsLocal):
			edited, _, why = dropLocal(env, text, a)
		}
		if why != "" {
			refused = append(refused, component.Refusal{Item: d.Item, Path: path, Why: path + ": " + why})
			continue
		}
		text = edited
		settled = append(settled, d)
	}
	var written []string
	if wrote, err := ignored.Settle(x.History(), env.Home, settled); err != nil {
		return nil, refused, err
	} else if wrote {
		written = append(written, ignored.File(env.Home))
	}
	if text == before {
		return written, refused, nil
	}
	if err := component.WriteLocalFile(x.History(), "macos-local", history.Followed, path, text); err != nil {
		return written, refused, err
	}
	return append(written, path), refused, nil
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
func (c *Component) Touches(env *component.Env, decisions []component.Decision) []string {
	rel, err := settingsPath(env)
	if err != nil || len(decisions) == 0 {
		return nil
	}
	return []string{rel}
}

// Adopt writes each item's value on this Mac into the state repo's settings
// list under w's root: in place of its declaration, else after the last
// declaration of its domain. It deletes every declaration of an item to
// remove.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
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
		for _, d := range decisions {
			a, ok := c.adoptions[d.Key]
			if !ok {
				continue
			}
			var edited, why string
			var did bool
			switch {
			case a.touchID != nil:
				edited, did, why = dropAllTouchID(rel, text)
			case d.Outcome.Repo == component.RepoMacVersion:
				edited, did, why = settings.Edit(rel, text, *a.setting, a.declaration(), true)
			default:
				edited, did, why = dropAll(rel, text, *a.setting)
			}
			if why != "" {
				refused = append(refused, component.Refusal{Item: d.Item, Path: rel, Why: rel + ": " + why})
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
