// Package mise is the component for the runtimes mise's global config pins.
package mise

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "mise"

type Component struct {
	mise component.Check
}

var (
	_ component.Restorer     = (*Component)(nil)
	_ component.Adopter      = (*Component)(nil)
	_ component.LocalAdopter = (*Component)(nil)
	_ component.Overrider    = (*Component)(nil)
)

func New() component.Component { return &Component{} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.mise} }
func (c *Component) Warnings() []string         { return nil }

// sharedConfig is mise's global config, a dotfile chezmoi manages, and
// localConfig this Mac's own, which mise loads after it and which wins.
func sharedConfig(home string) string { return filepath.Join(home, ".config/mise/config.toml") }
func localConfig(home string) string  { return filepath.Join(home, ".config/mise/config.local.toml") }

// expand returns a path mise names, which can start with ~, as an absolute
// one.
func expand(home, path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return path
}

// tool returns an item's tool.
func tool(item component.Item) string {
	spec := strings.TrimPrefix(item.Key, "mise:")
	if i := strings.LastIndex(spec, "@"); i > 0 {
		return spec[:i]
	}
	return spec
}

// item returns the drift item of a line mise ls --missing marks missing:
// the tool, the version, "(missing)", then the config file that requests
// it and the request as written there, when mise names them. Declared is
// the request, else the version.
func item(line string) component.Item {
	fields := strings.Fields(line)
	it := component.Item{
		Component: name, Kind: component.Missing, Key: "mise:" + line,
		Current: "not installed", Summary: line,
		Resolutions: []component.Resolution{component.Restore},
	}
	if len(fields) >= 2 {
		it.Key, it.Declared = "mise:"+fields[0]+"@"+fields[1], fields[1]
	}
	if len(fields) >= 4 && fields[2] == "(missing)" {
		it.Source = fields[3]
		it.Local = strings.HasSuffix(filepath.Base(it.Source), ".local.toml")
	}
	if len(fields) >= 5 && fields[2] == "(missing)" {
		it.Declared = fields[4]
	}
	return it
}

// requested returns what the config at path requests for tool, as mise
// reads it, with each line of a table's on one, or "" when it requests
// nothing.
func requested(home, path, tool string) (string, error) {
	if !paths.Exists(path) {
		return "", nil
	}
	out, status := run.Capture(nil, "mise", "-C", home, "config", "get", "--file", path, "tools."+quoteKey(tool))
	if status != 0 {
		if strings.Contains(out, "Key not found") {
			return "", nil
		}
		return "", errors.New(run.Failure("mise config get", out, status))
	}
	var parts []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "; "), nil
}

// quoteKey quotes a tool's name as a TOML key part, as a backend's, such as
// npm:prettier, needs.
func quoteKey(tool string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(tool) + `"`
}

// simple reports whether a request is one version, as mise unuse takes it.
func simple(request string) bool {
	return request != "" && !strings.ContainsAny(request, "[]{}=; \"'")
}

// resolve sets what an item offers. Every missing runtime can be left
// uninstalled on this Mac only, through disable_tools. One the global
// config requests can be left uninstalled on all Macs, by removing its
// request there. One this Mac's own config requests overrides what the
// global one requests, if anything: it offers to restore that, removing
// the local request, and, with nothing requested there, removing the local
// request is all leaving it uninstalled could mean, so it offers no
// adoption for all Macs.
func resolve(env *component.Env, it *component.Item) error {
	it.Resolutions = append(it.Resolutions, component.AdoptLocal)
	switch expand(env.Home, it.Source) {
	case sharedConfig(env.Home):
		it.Resolutions = append(it.Resolutions, component.AdoptAll)
	case localConfig(env.Home):
		request, err := requested(env.Home, sharedConfig(env.Home), tool(*it))
		if err != nil {
			return err
		}
		it.Override = &component.Override{Shared: request}
		if request != "" {
			it.Override.Source = sharedConfig(env.Home)
			it.Resolutions = append(it.Resolutions, component.AdoptAll, component.RestoreShared)
		}
	}
	return nil
}

// Check lists the runtimes the mise global config requests that are not
// installed. mise also loads the config files in the current directory and
// its parents, so it runs from the home directory to keep a project's own
// requests out. It exits 0 whether or not a version is missing, and marks
// each one it lists.
func (c *Component) Check(env *component.Env, _ bool) {
	c.mise = component.Check{Name: "mise"}
	out, status := run.Capture(nil, "mise", "-C", env.Home, "ls", "--missing")
	if status != 0 {
		c.mise.Fail(run.Failure("mise ls --missing", out, status))
		return
	}
	var items []component.Item
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, "(missing)") {
			continue
		}
		it := item(line)
		if err := resolve(env, &it); err != nil {
			c.mise.Fail(err.Error())
			return
		}
		items = append(items, it)
	}
	c.mise.Found(items)
}

func (c *Component) Plan(*component.Env) ([]component.Section, []string) {
	return []component.Section{{Text: component.List("Runtimes", component.Summaries(c.mise.Items))}}, nil
}

const installStep = "mise install"

// Install runs mise install as a logged step, installing the runtimes
// specs name, as <tool>@<version>, or as <tool> for the version the config
// requests, or with none every missing one. It returns the step's name when
// it fails.
func Install(x component.Executor, env *component.Env, specs ...string) string {
	if x.LoggedStep(installStep, append([]string{"mise", "-C", env.Home, "install"}, specs...)...) != 0 {
		return installStep
	}
	return ""
}

// Restore runs mise install: for every missing runtime when every item is
// chosen, as before triage, else for each runtime items name. A runtime
// whose local request is gone, as restoring the shared request removes it,
// installs what the config requests now.
func (c *Component) Restore(x component.Executor, env *component.Env, items []component.Item) error {
	var specs []string
	if len(items) < len(c.mise.Items) {
		if len(items) == 0 {
			return nil
		}
		for _, item := range items {
			spec := strings.TrimPrefix(item.Key, "mise:")
			if item.Override != nil {
				local, err := requested(env.Home, localConfig(env.Home), tool(item))
				if err != nil {
					return err
				}
				if local == "" {
					spec = tool(item)
				}
			}
			specs = append(specs, spec)
		}
	}
	if failed := Install(x, env, specs...); failed != "" {
		return errors.New(failed + " failed")
	}
	return nil
}

// editLocal edits this Mac's own config with edit, for each item, writing
// it with mode 0600 when it changed. It returns the files it wrote and the
// items it refused.
func editLocal(env *component.Env, items []component.Item, edit func(text string, item component.Item) (string, bool, string)) ([]string, []component.Refusal, error) {
	path := localConfig(env.Home)
	text, err := component.ReadText(path)
	if err != nil {
		return nil, nil, err
	}
	var refused []component.Refusal
	changed := false
	for _, item := range items {
		edited, did, why := edit(text, item)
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

// dropLocalRequest deletes the line of this Mac's own config's text that
// requests an item's tool. Finding none, it asks mise whether the config
// still requests the tool, as after an edit by hand, and refuses when it
// does, since the line is one it cannot read.
func dropLocalRequest(env *component.Env, text string, item component.Item) (string, bool, string) {
	edited, dropped, why := dropRequest(text, tool(item))
	if why != "" || dropped {
		return edited, dropped, why
	}
	still, err := requested(env.Home, localConfig(env.Home), tool(item))
	switch {
	case err != nil:
		return text, false, err.Error()
	case still != "":
		return text, false, "no line in [tools] that macelium can read requests " + tool(item)
	}
	return text, false, ""
}

// AdoptLocal leaves each item's runtime uninstalled on this Mac only: it
// adds the tool to disable_tools in this Mac's own config, in place of the
// request there for an item that config requests.
func (c *Component) AdoptLocal(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	return editLocal(env, items, func(text string, item component.Item) (string, bool, string) {
		dropped := false
		if item.Override != nil {
			var why string
			if text, dropped, why = dropLocalRequest(env, text, item); why != "" {
				return text, false, why
			}
		}
		edited, did, why := disable(text, tool(item))
		return edited, did || dropped, why
	})
}

// DropOverrides removes the request of each item's tool from this Mac's own
// config, so the global config's applies.
func (c *Component) DropOverrides(_ component.Executor, env *component.Env, items []component.Item) ([]string, []component.Refusal, error) {
	return editLocal(env, items, func(text string, item component.Item) (string, bool, string) {
		return dropLocalRequest(env, text, item)
	})
}

// Touches returns the global config's source, relative to the checkout,
// which every adoption of a runtime for all Macs writes.
func (c *Component) Touches(env *component.Env, items []component.Item) []string {
	source, why := dotfiles.PlainSource(env, sharedConfig(env.Home))
	if why != "" || len(items) == 0 {
		return nil
	}
	rel, err := filepath.Rel(env.Repo, source)
	if err != nil {
		return nil
	}
	return []string{rel}
}

// unuseRequest returns what mise unuse takes to remove an item's request
// from the global config: the request as written there, or "" when it is
// not one version.
func unuseRequest(item component.Item) string {
	request := item.Declared
	if item.Override != nil {
		request = item.Override.Shared
	}
	if !simple(request) {
		return ""
	}
	return tool(item) + "@" + request
}

// Adopt leaves each item's runtime uninstalled on all Macs: it removes its
// request from the global config with mise unuse --path, which, unlike
// unuse -g, leaves an identical request in this Mac's own config alone,
// then writes that config into its source under w's root with chezmoi
// re-add. It refuses every item when that source is not a plain file, such
// as a template, or when the config differs from it already, since re-add
// would commit that too; and an item whose request is not one version, or
// whose unuse removed nothing.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, items []component.Item) ([]component.Refusal, error) {
	target := sharedConfig(env.Home)
	var refused []component.Refusal
	refuseAll := func(why string) ([]component.Refusal, error) {
		for _, item := range items {
			refused = append(refused, component.Refusal{Item: item, Why: why})
		}
		return refused, nil
	}
	source, why := dotfiles.PlainSource(env, target)
	if why != "" {
		return refuseAll(why)
	}
	before, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	if was, err := os.ReadFile(source); err != nil || !bytes.Equal(was, before) {
		return refuseAll(target + " has changes its source " + source + " does not, which re-add would commit with it; resolve them as dotfile drift first")
	}
	unused := 0
	for _, item := range items {
		spec := unuseRequest(item)
		if spec == "" {
			refused = append(refused, component.Refusal{Item: item, Why: target + " requests " + tool(item) + " as something other than one version"})
			continue
		}
		if out, status := run.Capture(nil, "mise", "-C", env.Home, "unuse", "--path", target, spec); status != 0 {
			return refused, errors.New(run.Failure("mise unuse "+spec, out, status))
		}
		after, err := os.ReadFile(target)
		if err != nil {
			return refused, err
		}
		if bytes.Equal(after, before) {
			refused = append(refused, component.Refusal{Item: item, Why: "mise unuse found no request " + spec + " in " + target})
			continue
		}
		before = after
		unused++
	}
	if unused == 0 {
		return refused, nil
	}
	return refused, dotfiles.ReAdd(w, []string{target})
}
