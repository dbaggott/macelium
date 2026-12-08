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
	"github.com/dbaggott/macelium/internal/run"
)

const name = "mise"

type Component struct {
	mise component.Check
	// files are the config files mise loaded at the last Check, the one that
	// wins over the rest first, and missing the
	// versions each tool lacked, as mise install takes them.
	files   []file
	missing map[string][]string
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

// localConfig is this Mac's own config, whose disable_tools is what this Mac
// ignores.
func localConfig(home string) string { return filepath.Join(home, ".config/mise/config.local.toml") }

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

// compare returns a tool's item, whose versions in effect are versions, and its
// entries for this Mac and for the state repo, nil when that requests none.
// mise replaces a tool's whole request, installs and removes a version, and
// ignores a tool, so the tool is the item, and each missing one of several
// versions is an item within it, to install or remove.
func compare(t string, versions, shared []version, isShared bool) (component.Item, component.Entry, *component.Entry) {
	ignore := ignoredTool(t)
	requested, missing := requests(versions, every), requests(versions, lacking)
	source := versions[0].Source
	canEdit := editable(source.Path, isShared)
	it := component.Item{
		Component: name, Kind: component.Missing, Key: ignore.Key, Noun: component.Tool,
		Title: t, Summary: t + " " + component.And(missing) + " not installed",
		Current: "not installed", Declared: requested, Source: source.Path, Local: !isShared,
	}
	if source.Path == "" {
		it.Source = source.Key
	}
	if here := requests(versions, installed); here != "" {
		it.Current = here
	}
	if len(versions) > 1 {
		it.Several = &component.Versions{Missing: missing, Installed: requests(versions, installed)}
		for _, v := range versions {
			if !v.Installed && canEdit {
				it.Several.Items = append(it.Several.Items, versionItem(it, v))
			}
		}
	}
	mac := component.Entry{ID: it.Key, Value: requested, Absent: missing != "", Ignore: ignore}
	if isShared {
		return it, mac, &component.Entry{ID: it.Key, Value: requested, Ignore: ignore, CanRemove: canEdit}
	}
	mac.Exception = &component.Exception{As: component.AsLocal, Value: requested, Stuck: !canEdit}
	if !canEdit {
		return it, mac, nil
	}
	it.InsteadOf = &component.SharedValue{}
	if len(shared) == 0 {
		return it, mac, nil
	}
	from := shared[0].Source.Path
	it.InsteadOf = &component.SharedValue{Shared: requests(shared, every), Source: from, Installed: requests(shared, lacking) == ""}
	return it, mac, &component.Entry{ID: it.Key, Value: it.InsteadOf.Shared, Ignore: ignore, CanRemove: editable(from, true)}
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
	c.files, c.missing = nil, map[string][]string{}
	tools, err := current(env)
	if err == nil {
		c.files, err = files(env)
	}
	if err != nil {
		c.mise.Fail(err.Error())
		return
	}
	isShared := func(v version) bool {
		return slices.ContainsFunc(c.files, func(f file) bool { return f.shared && f.Path == v.Source.Path })
	}
	// What can't be read here is a warning of config ignored's.
	disabled, _ := Disabled(env.Home)
	ownTool, ownMissing := false, false
	for _, versions := range tools {
		if len(versions) > 0 && !isShared(versions[0]) {
			ownTool = true
			ownMissing = ownMissing || slices.ContainsFunc(versions, lacking)
		}
	}
	var shared map[string][]version
	if ownTool || len(disabled) > 0 {
		// With every tool installed, there is nothing to decide that needs it.
		if shared, err = sharedVersions(env, c.files); err != nil && ownMissing {
			c.mise.Fail(err.Error())
			return
		}
	}
	var mac, repo component.Inventory
	var shown []component.Shown
	for _, t := range slices.Sorted(maps.Keys(tools)) {
		versions := tools[t]
		if len(versions) == 0 {
			continue
		}
		it, here, there := compare(t, versions, shared[t], isShared(versions[0]))
		mac = append(mac, here)
		if there != nil {
			repo = append(repo, *there)
		}
		shown = append(shown, component.Shown{ID: it.Key, Item: it})
		for _, v := range versions {
			if !v.Installed {
				c.missing[t] = append(c.missing[t], t+"@"+v.Version)
			}
		}
	}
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

// Restore runs mise install: for every missing version when decisions install
// something for all that was found, else for each that decisions name. A tool
// that now follows the state repo, its own request removed, installs what the
// config requests now.
func (c *Component) Restore(x component.Executor, env *component.Env, decisions []component.Decision) error {
	decided := func(item component.Item) bool {
		return slices.ContainsFunc(decisions, func(d component.Decision) bool { return d.Key == item.Key })
	}
	all := !slices.ContainsFunc(c.mise.Items, func(item component.Item) bool {
		each := item.Several != nil && len(item.Several.Items) > 0 &&
			!slices.ContainsFunc(item.Several.Items, func(v component.Item) bool { return !decided(v) })
		return !decided(item) && !each
	})
	var specs []string
	if !all {
		for _, d := range decisions {
			switch {
			case d.Version != "":
				specs = append(specs, strings.TrimPrefix(d.Key, "mise:"))
			case d.Local && d.Outcome.Mac == component.MacFollow:
				specs = append(specs, tool(d.Item))
			default:
				specs = append(specs, c.missing[tool(d.Item)]...)
			}
		}
		// With no names, mise would install what was skipped too.
		if len(specs) == 0 {
			return nil
		}
	}
	if failed := Install(x, env, specs...); failed != "" {
		return errors.New(failed + " failed")
	}
	return nil
}

// dropsOwn reports whether d removes the request in effect from this Mac's own
// files.
func dropsOwn(d component.Decision) bool {
	return d.Local && d.Outcome.Mac == component.MacFollow
}

// removals returns the files that removing an item's requests edits, the state
// repo's or this Mac's own: the one a version is requested in, or each of the
// state repo's that requests the tool, or of this Mac's own that keeps the state
// repo's request from taking effect. With none in the state repo, that is only
// the file the question names.
func (c *Component) removals(item component.Item, shared bool) []file {
	requests := func(f file) bool { return slices.Contains(f.Tools, tool(item)) }
	inRepo := slices.IndexFunc(c.files, func(f file) bool { return f.shared && requests(f) })
	var found []file
	for i, f := range c.files {
		removes := f.Path == item.Source
		if item.Version == "" && (shared || inRepo >= 0) {
			removes = shared || i < inRepo
		}
		if removes && f.shared == shared && requests(f) && editable(f.Path, shared) {
			found = append(found, f)
		}
	}
	return found
}

// dropOwn removes an item's requests from this Mac's own files, and returns
// those it changed, or why it would not: for one this run added to the state
// repo, which chezmoi would put the request back in.
func (c *Component) dropOwn(env *component.Env, item component.Item) (written []string, refused *component.Refusal, err error) {
	own := c.removals(item, false)
	if len(own) == 0 {
		return nil, nil, nil
	}
	now, err := files(env)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range own {
		if slices.ContainsFunc(now, func(n file) bool { return n.shared && n.Path == f.Path }) {
			return nil, &component.Refusal{Item: item, Why: component.Tilde(env.Home, f.Path) + " is now in the state repo. Run `macelium resolve` again to remove " + item.Title + " there"}, nil
		}
	}
	for _, f := range own {
		changed, err := unuse(env, f.Path, spec(item))
		why := ""
		switch {
		case err != nil:
			why = err.Error()
		case changed:
			written = append(written, f.Path)
			continue
		default:
			// Already gone, as after an edit by hand, or not found by mise.
			still, err := stillRequests(env, f.Path, item)
			if err != nil {
				return written, nil, err
			}
			if !still {
				continue
			}
			why = "mise unuse found no request " + spec(item)
		}
		return written, &component.Refusal{Item: item, Path: f.Path, Why: f.Path + ": " + why}, nil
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

// Record brings this Mac's own configs in line: mise removes the requests there
// of what follows the state repo, and disable_tools in config.local.toml, which
// is written with mode 0600, gains a tool that is ignored and loses one ignored
// no more. An ignored tool's requests stay, for when it is ignored no more.
func (c *Component) Record(_ component.Executor, env *component.Env, decisions []component.Decision) ([]string, []component.Refusal, error) {
	path := localConfig(env.Home)
	var enable []string
	for _, d := range decisions {
		if d.Compared.Treatment() == component.AsIgnored && d.Outcome.Mac != component.MacIgnore {
			enable = append(enable, tool(d.Item))
		}
	}
	var written []string
	wrote := func(paths ...string) {
		for _, p := range paths {
			if !slices.Contains(written, p) {
				written = append(written, p)
			}
		}
	}
	if len(enable) > 0 {
		if err := Enable(env.Home, enable); err != nil {
			return nil, nil, err
		}
		wrote(path)
	}
	var refused []component.Refusal
	for _, d := range decisions {
		if !dropsOwn(d) {
			continue
		}
		changed, refusal, err := c.dropOwn(env, d.Item)
		wrote(changed...)
		if err != nil {
			return written, refused, err
		}
		if refusal != nil {
			refused = append(refused, *refusal)
		}
	}
	before, err := component.ReadText(path)
	if err != nil {
		return written, refused, err
	}
	text := before
	for _, d := range decisions {
		if d.Outcome.Mac != component.MacIgnore {
			continue
		}
		edited, _, why := disable(text, tool(d.Item))
		if why != "" {
			refused = append(refused, component.Refusal{Item: d.Item, Path: path, Why: path + ": " + why})
			continue
		}
		text = edited
	}
	if text == before {
		return written, refused, nil
	}
	if err := component.WriteLocalFile(path, text); err != nil {
		return written, refused, err
	}
	wrote(path)
	return written, refused, nil
}

// Touches returns the sources, relative to the checkout, of the state repo's
// files that removing decisions' requests edits.
func (c *Component) Touches(env *component.Env, decisions []component.Decision) []string {
	var touched []string
	for _, d := range decisions {
		for _, f := range c.removals(d.Item, true) {
			if rel, why := relSource(env, f.Path); why == "" && !slices.Contains(touched, rel) {
				touched = append(touched, rel)
			}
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

// Adopt removes each item's requests from the sources of the state repo's files
// under w's root, so this Mac changes only once resolve brings its deployed
// files in line after the publish. It refuses an item when one of those sources
// is not a plain file, such as a template, or when mise finds no request there.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	var refused []component.Refusal
	err := w.Run(func(root string) error {
		for _, d := range decisions {
			why, err := c.dropShared(env, root, d.Item)
			if err != nil {
				return err
			}
			if why != "" {
				refused = append(refused, component.Refusal{Item: d.Item, Why: why})
			}
		}
		return nil
	})
	return refused, err
}

// dropShared removes an item's requests from the sources under root, or returns
// why it would not.
func (c *Component) dropShared(env *component.Env, root string, item component.Item) (why string, err error) {
	for _, f := range c.removals(item, true) {
		rel, why := relSource(env, f.Path)
		if why != "" {
			return why, nil
		}
		changed, err := unuseSource(env, filepath.Join(root, rel), f.Path, spec(item))
		if err != nil {
			return "", err
		}
		if !changed {
			return "mise unuse found no request " + spec(item) + " in " + rel, nil
		}
	}
	return "", nil
}
