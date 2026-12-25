package brew

import (
	"slices"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/wording"
)

// replace uninstalls each cask of removing that a cask of installing conflicts
// with, since Homebrew won't install one beside the other, and each cask that
// one of installing takes the place of (SwitchFrom). It does so once the
// new cask is known to be installable and is downloaded, so that one that
// isn't leaves the old one in place. It returns
// what is left to install and to remove, and the entries it left out of the
// first because a step before their install failed.
func (c *Component) replace(x component.Executor, env *component.Env, installing, removing []component.Item) (install, remove []component.Item, failed []entryRef) {
	switches := map[string]string{}
	for _, item := range installing {
		name, ok := caskOfItem(item)
		if !ok || item.SwitchFrom == "" {
			continue
		}
		switches[name] = item.SwitchFrom
		if slices.ContainsFunc(removing, func(r component.Item) bool { return isCask(r, item.SwitchFrom) }) {
			continue
		}
		entry := entryRef{"cask", name}
		if why := listedNow(env, item.SwitchFrom); why != "" {
			x.FailedStep("install "+entry.label(), why)
			failed = append(failed, entry)
			continue
		}
		removing = append(slices.Clone(removing), component.Item{Component: item.Component, Kind: component.Unlisted, Key: "brew:cask:" + item.SwitchFrom, Summary: entryRef{"cask", item.SwitchFrom}.label()})
	}
	remove = slices.Clone(removing)
	var casks []string
	if slices.ContainsFunc(removing, func(item component.Item) bool { _, ok := caskOfItem(item); return ok }) {
		for _, item := range installing {
			if name, ok := caskOfItem(item); ok && !slices.Contains(failed, entryRef{"cask", name}) {
				casks = append(casks, name)
			}
		}
	}
	infos := c.describe(casks)
	// The casks uninstalled, which another of casks may take the place of too.
	var gone []component.Item
	for _, name := range casks {
		var old []component.Item
		for _, item := range remove {
			if removed, ok := caskOfItem(item); ok && (infos[name].conflictsWith(removed) || isCask(item, switches[name])) {
				old = append(old, item)
			}
		}
		entry, from := entryRef{"cask", name}, switches[name]
		if len(old) == 0 {
			if from != "" && !slices.ContainsFunc(gone, func(r component.Item) bool { return isCask(r, from) }) {
				x.NotRun("install " + entry.label())
				failed = append(failed, entry)
			}
			continue
		}
		if why := c.cannotInstall(infos[name], removing); why != "" {
			x.FailedStep("install "+entry.label(), why)
			failed = append(failed, entry)
			continue
		}
		ok := x.LoggedStep("brew fetch --cask "+name, "brew", "fetch", "--cask", name) == 0 && (from == "" || c.forgetApps(x, env, from))
		for _, item := range old {
			if !ok {
				break
			}
			if ok = c.uninstall(x, item); ok {
				gone = append(gone, item)
			}
			remove = slices.DeleteFunc(remove, func(r component.Item) bool { return r.Key == item.Key })
		}
		if !ok {
			x.NotRun("install " + entry.label())
			failed = append(failed, entry)
		}
	}
	install = slices.DeleteFunc(slices.Clone(installing), func(item component.Item) bool {
		word, name, ok := leaveEntry(item)
		return ok && slices.ContainsFunc(failed, entryRef{word, name}.skippedAs)
	})
	for _, item := range install {
		if name, ok := caskOfItem(item); ok && item.SwitchFrom != "" {
			c.unskip([]entryRef{{"cask", name}})
		}
	}
	return install, remove, failed
}

// cannotInstall returns why Homebrew won't install the cask even once removing
// are uninstalled, or "" when nothing known stops it.
func (c *Component) cannotInstall(info cask, removing []component.Item) string {
	if info.Disabled {
		return "Homebrew has disabled it"
	}
	if !runsHere(info.DependsOn) {
		return wording.Fill("it doesn't run on this {machine}'s macOS or processor")
	}
	others := c.describe(info.Conflicts.Cask)
	for _, other := range info.Conflicts.Cask {
		if others[other].Installed != nil && !slices.ContainsFunc(removing, func(item component.Item) bool {
			name, ok := caskOfItem(item)
			return ok && skipName(name) == skipName(other)
		}) {
			return "it conflicts with cask " + other + wording.Fill(", which is staying on this {machine}")
		}
	}
	return ""
}

// listedNow returns why the cask named, which no Brewfile listed when this Mac
// was compared, is not to be uninstalled: the run has listed it since, or the
// Brewfiles can't be read. It is "" when neither is so.
func listedNow(env *component.Env, name string) string {
	text, err := listedText(env)
	if err != nil {
		return err.Error()
	}
	if mentions(text, entryRef{"cask", name}) {
		return "cask " + name + " provides the same app, and a Brewfile lists it now"
	}
	return ""
}

// forgetApps deletes the records of the ignored apps that the installed cask
// named provides, which would have this Mac ignore the cask that takes its
// place while neither is installed. It reports whether it could.
func (c *Component) forgetApps(x component.Executor, env *component.Env, name string) bool {
	keys := c.appRecords["brew:cask:"+name]
	if len(keys) == 0 {
		return true
	}
	if err := ignored.Remove(x.History(), env.Home, keys); err != nil {
		x.FailedStep("no longer ignore the app of cask "+name, err.Error())
		return false
	}
	return true
}

// isCask reports whether item is the entry of the cask named. Either name may
// have its tap.
func isCask(item component.Item, name string) bool {
	cask, ok := caskOfItem(item)
	return ok && skipName(cask) == skipName(name)
}

// caskOfItem returns the name of the cask whose entry item is.
func caskOfItem(item component.Item) (string, bool) {
	word, name, ok := itemEntry(item)
	return name, ok && word == "cask"
}

// conflictsWith reports whether Homebrew won't install the cask while the one
// named is installed. Either name may have its tap.
func (c cask) conflictsWith(name string) bool {
	return slices.ContainsFunc(c.Conflicts.Cask, func(other string) bool { return skipName(other) == skipName(name) })
}
