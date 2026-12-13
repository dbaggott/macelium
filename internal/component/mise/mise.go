// Package mise is the component for the tools mise's configs request.
package mise

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "mise"

type Component struct {
	mise component.Check
	// stacks are the tools' requests at the last Check, and missing the
	// versions they requested that were not installed, as <tool>@<version>.
	stacks  map[string]stack
	missing map[string]bool
}

var (
	_ component.Restorer = (*Component)(nil)
	_ component.Adopter  = (*Component)(nil)
	_ component.Recorder = (*Component)(nil)
)

func New() component.Component { return &Component{} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.mise} }
func (c *Component) Warnings() []string         { return nil }

// LocalConfig is this Mac's own config, whose disable_tools is what this Mac
// ignores.
func LocalConfig(home string) string { return filepath.Join(home, ".config/mise/config.local.toml") }

// tool returns the tool of an item, which is a tool or one of its versions.
func tool(item component.Item) string {
	t := strings.TrimPrefix(item.Key, "mise:")
	if item.Version != "" {
		t = strings.TrimSuffix(t, "@"+item.Version)
	}
	return t
}

// spec returns what mise unuse takes for an item: every request for the tool,
// or the version's.
func spec(item component.Item) string {
	if item.Version != "" {
		return tool(item) + "@" + item.Declared
	}
	return tool(item)
}

// requests lists the requests of those of versions that which holds for.
func requests(versions []version, which func(version) bool) string {
	var out []string
	for _, v := range versions {
		if which(v) {
			out = append(out, v.request())
		}
	}
	return strings.Join(out, ", ")
}

func every(version) bool       { return true }
func installed(v version) bool { return v.Installed }
func lacking(v version) bool   { return !v.Installed }

// ignoredTool is a tool ignored on this Mac, which disable_tools records.
func ignoredTool(tool string) component.Ignored {
	return component.Ignored{Key: "mise:" + tool, Name: "mise tool " + tool}
}

// compare returns a tool's item, and its entries for this Mac and for the state
// repo, nil when that requests none. mise replaces a tool's whole request,
// installs and removes a version, and ignores a tool, so the tool is the item,
// and each missing one of several versions is an item within it, to install or
// remove.
func compare(t string, s stack) (component.Item, component.Entry, *component.Entry) {
	ignore := ignoredTool(t)
	top := s.top()
	requested, missing, here := requests(top.versions, every), requests(top.versions, lacking), requests(top.versions, installed)
	it := component.Item{
		Component: name, Kind: component.Missing, Key: ignore.Key, Noun: component.Tool,
		Title: t, Summary: t + " " + component.And(missing) + " not installed",
		Current: "not installed", Declared: requested, Source: top.where(), Local: !top.shared,
	}
	if here != "" {
		it.Current = here
	}
	if len(top.versions) > 1 {
		it.Several = &component.Versions{Missing: missing, Installed: here}
		for _, v := range top.versions {
			if !v.Installed && top.editable() {
				it.Several.Items = append(it.Several.Items, versionItem(it, v))
			}
		}
	}
	mac := component.Entry{ID: it.Key, Value: requested, Absent: missing != "", Partial: here != "" && missing != "", Ignore: ignore}
	var repo *component.Entry
	if s.shared != nil {
		repo = &component.Entry{ID: it.Key, Value: requests(s.shared.versions, every), Ignore: ignore, CanRemove: s.shared.editable()}
	}
	if top.shared {
		return it, mac, repo
	}
	mac.Exception = &component.Exception{As: component.AsLocal, Value: requested, Stuck: !top.editable()}
	if mac.Exception.Stuck {
		return it, mac, repo
	}
	it.InsteadOf = &component.SharedValue{}
	if repo == nil {
		// Removing the request does what ignoring the tool would.
		mac.Ignore = component.Ignored{}
		return it, mac, nil
	}
	it.InsteadOf = &component.SharedValue{Shared: repo.Value, Source: s.shared.where(), Installed: requests(s.shared.versions, lacking) == ""}
	for _, r := range s.own[1:] {
		it.Behind = append(it.Behind, component.SavedValue{Value: requests(r.versions, every), Source: r.where()})
	}
	return it, mac, repo
}

// versionItem returns the item of a missing version of the tool that is it.
// Only the whole tool can be ignored.
func versionItem(it component.Item, v version) component.Item {
	it.Key += "@" + v.Version
	it.Version, it.Declared, it.Current = v.Version, v.request(), "not installed"
	it.Title += " " + v.request()
	it.Summary = it.Title + " not installed"
	it.Several = nil
	mac := component.Entry{ID: it.Key, Value: it.Declared, Absent: true}
	var repo component.Inventory
	if it.Local {
		mac.Exception = &component.Exception{As: component.AsLocal, Value: it.Declared}
	} else {
		repo = component.Inventory{{ID: it.Key, Value: it.Declared, CanRemove: true}}
	}
	it.Compared = &component.Compare(component.Inventory{mac}, repo)[0]
	return it
}

// Check compares the tools mise's configs request with those installed. It
// leaves out the tools disable_tools names. The state repo's requests are those
// in the files chezmoi manages, and the rest are this Mac's own.
func (c *Component) Check(env *component.Env, _ bool) {
	c.mise = component.Check{Name: "mise"}
	c.stacks = nil
	var loaded []file
	var shared map[string][]version
	tools, err := current(env)
	c.missing = missingVersions(tools)
	if err == nil {
		loaded, err = files(env)
	}
	if err == nil {
		c.stacks, shared, err = stacks(env, loaded, tools)
	}
	if err != nil {
		c.mise.Fail(err.Error())
		return
	}
	var mac, repo component.Inventory
	var shown []component.Shown
	for _, t := range slices.Sorted(maps.Keys(c.stacks)) {
		it, here, there := compare(t, c.stacks[t])
		mac = append(mac, here)
		if there != nil {
			repo = append(repo, *there)
		}
		shown = append(shown, component.Shown{ID: it.Key, Item: it})
	}
	// What can't be read here is a warning of config ignored's.
	disabled, _ := Disabled(env.Home)
	for _, t := range disabled {
		ignore := ignoredTool(t)
		// Named, a disabled tool is listed too, a version a line.
		var here []string
		out, _ := run.Output("mise", "-C", env.Home, "ls", "--installed", t)
		for _, line := range strings.Split(out, "\n") {
			if fields := strings.Fields(line); len(fields) > 1 {
				here = append(here, fields[1])
			}
		}
		mac = append(mac, component.Entry{ID: ignore.Key, Value: strings.Join(here, ", "), Absent: len(here) == 0, Ignore: ignore, Exception: &component.Exception{As: component.AsIgnored}})
		if value := requests(shared[t], every); value != "" {
			repo = append(repo, component.Entry{ID: ignore.Key, Value: value, Ignore: ignore, CanRemove: true})
		}
	}
	c.mise.Compare(mac, repo, nil, shown)
}

// Diff returns nothing: diff lists the tools as resolve does.
func (c *Component) Diff(*component.Env) ([]component.Section, []string) {
	return nil, nil
}

const installStep = "mise install"

// Install runs mise install as a logged step, installing what specs name, as
// <tool>@<version>, or as <tool> for the version the config requests, or with
// none every missing one. It returns the step's name when it fails.
func Install(x component.Executor, env *component.Env, specs ...string) string {
	if x.LoggedStep(installStep, append([]string{"mise", "-C", env.Home, "install"}, specs...)...) != 0 {
		return installStep
	}
	return ""
}

// Restore runs mise install for each version that decisions install, and
// each that a config written since the last Check newly requests of a tool
// no decision names, read once the files are written: one missing now that
// was not then, so not one that was skipped or is ignored. A tool a decision
// names installs what that decision says alone, so removing this Mac's own
// request installs nothing, and a tool that now follows the state repo, its
// own request removed, installs what the config requests now. With none, it
// runs nothing.
func (c *Component) Restore(x component.Executor, env *component.Env, decisions []component.Decision) error {
	var specs []string
	named := map[string]bool{}
	for _, d := range decisions {
		named[tool(d.Item)] = true
		switch {
		case d.Version != "":
			specs = append(specs, strings.TrimPrefix(d.Key, "mise:"))
		case d.Local && d.Outcome.Mac == component.MacFollow:
			specs = append(specs, tool(d.Item))
		default:
			for _, v := range c.stacks[tool(d.Item)].top().versions {
				if !v.Installed {
					specs = append(specs, tool(d.Item)+"@"+v.Version)
				}
			}
		}
	}
	now, err := current(env)
	if err != nil {
		x.FailedStep("reading what mise's config requests now", err.Error())
	}
	for _, t := range slices.Sorted(maps.Keys(now)) {
		for _, v := range now[t] {
			if spec := t + "@" + v.Version; !v.Installed && !named[t] && !c.missing[spec] {
				specs = append(specs, spec)
			}
		}
	}
	if len(specs) == 0 {
		return nil
	}
	if failed := Install(x, env, specs...); failed != "" {
		return errors.New(failed + " failed")
	}
	return nil
}

// missingVersions returns the versions in effect of tools that are not
// installed, as <tool>@<version>.
func missingVersions(tools map[string][]version) map[string]bool {
	missing := map[string]bool{}
	for t, versions := range tools {
		for _, v := range versions {
			if !v.Installed {
				missing[t+"@"+v.Version] = true
			}
		}
	}
	return missing
}

// ownFiles returns this Mac's own files that removing an item's request edits:
// a version's, or those its question shows of a tool.
func (c *Component) ownFiles(item component.Item) []string {
	if item.Version != "" {
		return []string{item.Source}
	}
	var paths []string
	for _, r := range c.stacks[tool(item)].own {
		paths = append(paths, r.path())
	}
	return paths
}

// sharedFile returns the state repo's file that removing an item's request
// edits, the one its question shows, or "".
func (c *Component) sharedFile(item component.Item) string {
	if s := c.stacks[tool(item)].shared; s != nil {
		return s.path()
	}
	return ""
}

// dropOwn removes an item's requests from this Mac's own files, and returns
// those it changed, or why it would not: for one this run added to the state
// repo, which chezmoi would put the request back in.
func (c *Component) dropOwn(rec *history.Record, env *component.Env, item component.Item) (written []string, refused *component.Refusal, err error) {
	own := c.ownFiles(item)
	now, err := files(env)
	if err != nil {
		return nil, nil, err
	}
	for _, path := range own {
		if slices.ContainsFunc(now, func(n file) bool { return n.shared && n.Path == path }) {
			return nil, &component.Refusal{Item: item, Why: component.Tilde(env.Home, path) + " is now in the state repo. Run `macelium resolve` again to remove " + item.Title + " there"}, nil
		}
	}
	for _, path := range own {
		if err := rec.SaveFile(history.Change{Path: path, Effect: history.Edit, By: "mise", Why: history.Followed}); err != nil {
			return written, nil, err
		}
		changed, err := unuse(env, path, spec(item))
		why := ""
		switch {
		case err != nil:
			why = err.Error()
		case changed:
			written = append(written, path)
			continue
		default:
			// Already gone, as after an edit by hand, or not found by mise.
			still, err := stillRequests(env, path, item)
			if err != nil {
				return written, nil, err
			}
			if !still {
				continue
			}
			why = "mise unuse found no request " + spec(item)
		}
		return written, &component.Refusal{Item: item, Path: path, Why: path + ": " + why}, nil
	}
	return written, nil, nil
}

// stillRequests reports whether the config file at path requests an item.
func stillRequests(env *component.Env, path string, item component.Item) (bool, error) {
	if item.Version == "" {
		now, err := files(env)
		return slices.ContainsFunc(now, func(f file) bool { return f.Path == path && slices.Contains(f.Tools, tool(item)) }), err
	}
	tools, err := current(env)
	return slices.ContainsFunc(tools[tool(item)], func(v version) bool {
		return v.Source.Path == path && v.request() == item.Declared
	}), err
}

// Record has mise bring this Mac's own configs in line: it removes the requests
// there of what follows the state repo, and adds a tool that is ignored to
// disable_tools, or takes one ignored no more out of it. An ignored tool's
// requests stay, for when it is ignored no more.
func (c *Component) Record(x component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	var written, enabling, disabling []string
	var refused []component.Refusal
	wrote := func(paths ...string) {
		for _, p := range paths {
			if !slices.Contains(written, p) {
				written = append(written, p)
			}
		}
	}
	for _, d := range decisions {
		switch {
		case d.Outcome.Mac == component.MacIgnore:
			disabling = append(disabling, tool(d.Item))
		case d.Compared.Treatment() == component.AsIgnored:
			enabling = append(enabling, tool(d.Item))
		case d.Local && d.Outcome.Mac == component.MacFollow:
			changed, refusal, err := c.dropOwn(x.History(), env, d.Item)
			wrote(changed...)
			if err != nil {
				return written, refused, err
			}
			if refusal != nil {
				refused = append(refused, *refusal)
			}
		}
	}
	for _, edit := range []struct {
		tools []string
		make  func(*history.Record, string, []string) error
	}{{enabling, Enable}, {disabling, disable}} {
		if len(edit.tools) == 0 {
			continue
		}
		if err := edit.make(x.History(), env.Home, edit.tools); err != nil {
			return written, refused, err
		}
		wrote(LocalConfig(env.Home))
	}
	if len(written) > 0 {
		c.keepMissing(env)
	}
	return written, refused, nil
}

// keepMissing adds to the versions missing at the last Check those that
// this Mac's own files, as Record left them, request and lack: a request
// those edits brought into effect, such as the state repo's once this Mac's
// own is removed, is installed only by a decision, not taken for one a
// config written in this run requests (Restore).
func (c *Component) keepMissing(env *component.Env) {
	now, err := current(env)
	if err != nil {
		return
	}
	for spec := range missingVersions(now) {
		c.missing[spec] = true
	}
}

// Touches returns the sources, relative to the checkout, of the state repo's
// files that removing decisions' requests edits.
func (c *Component) Touches(env *component.Env, decisions []component.Decision) []string {
	var touched []string
	for _, d := range decisions {
		if rel, why := relSource(env, c.sharedFile(d.Item)); why == "" && !slices.Contains(touched, rel) {
			touched = append(touched, rel)
		}
	}
	return touched
}

// relSource returns the source of the file at path, relative to the checkout,
// or why it can't be edited.
func relSource(env *component.Env, path string) (rel, why string) {
	source, why := dotfiles.PlainSource(env, path)
	if why != "" {
		return "", why
	}
	rel, err := filepath.Rel(env.Repo, source)
	if err != nil {
		return "", err.Error()
	}
	return rel, ""
}

// Adopt removes each item's request from the source, under w's root, of the
// state repo's file that has it, so this Mac changes only once resolve brings its
// deployed files in line after the publish. It refuses an item when that source
// is not a plain file, such as a template, or when mise finds no request there.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	var refused []component.Refusal
	err := w.Run(func(root string) error {
		for _, d := range decisions {
			target := c.sharedFile(d.Item)
			rel, why := relSource(env, target)
			if why == "" {
				changed, err := unuseSource(env, filepath.Join(root, rel), target, spec(d.Item))
				if err != nil {
					return err
				}
				if changed {
					continue
				}
				why = "mise unuse found no request " + spec(d.Item) + " in " + rel
			}
			refused = append(refused, component.Refusal{Item: d.Item, Why: why})
		}
		return nil
	})
	return refused, err
}
