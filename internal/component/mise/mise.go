// Package mise is the component for the runtimes mise's global config pins.
package mise

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// item returns the item of a line of mise ls --current: the tool, the
// version, any mark, such as "(missing)" when it is not installed, then the config file that
// requests it and the request as written there, when mise names them.
// Declared is the request, else the version.
func item(line string) component.Item {
	fields := strings.Fields(line)
	// A mark such as (missing) or (lazy).
	if len(fields) > 2 && strings.HasPrefix(fields[2], "(") {
		fields = slices.Delete(fields, 2, 3)
	}
	it := component.Item{
		Component: name, Kind: component.Missing, Key: "mise:" + line,
		Current: "not installed", Summary: line,
	}
	if len(fields) >= 2 {
		it.Key, it.Declared = "mise:"+fields[0]+"@"+fields[1], fields[1]
	}
	if len(fields) >= 3 {
		it.Source = fields[2]
		it.Local = strings.HasSuffix(filepath.Base(it.Source), ".local.toml")
	}
	if len(fields) >= 4 {
		it.Declared = fields[3]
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
	// stdout alone is the value; stderr can carry warnings.
	cmd := exec.Command("mise", "-C", home, "config", "get", "--file", path, "tools."+quoteKey(tool))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if status := run.Status(cmd.Run()); status != 0 {
		if strings.Contains(stderr.String(), "Key not found") {
			return "", nil
		}
		return "", errors.New(run.Failure("mise config get", strings.TrimSpace(stdout.String()+stderr.String()), status))
	}
	out := stdout.String()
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

// missingMark is how mise ls marks a version that is not installed.
const missingMark = "(missing)"

// inspect returns an item's entry for this Mac, with whether it has the
// runtime, and for the state repo, nil when its global config requests none.
// A missing runtime can be ignored through disable_tools. One this Mac's own
// config requests is local, and overrides what the global one requests. A
// local request under a key other than the name mise lists, such as the alias
// nodejs for node, is not one macelium can find, so it can't be deleted, nor
// can one in any other file: disable_tools still turns it off.
func inspect(env *component.Env, it *component.Item, installed bool) (mac component.Entry, repo *component.Entry, err error) {
	ignore := ignoredTool(tool(*it))
	mac = component.Entry{ID: it.Key, Value: it.Declared, Absent: !installed, Ignore: ignore}
	if expand(env.Home, it.Source) == sharedConfig(env.Home) {
		return mac, &component.Entry{ID: it.Key, Value: it.Declared, Ignore: ignore, CanRemove: true}, nil
	}
	mac.Exception = &component.Exception{As: component.AsLocal, Value: it.Declared, Stuck: true}
	if expand(env.Home, it.Source) != localConfig(env.Home) {
		return mac, nil, nil
	}
	local, err := component.ReadText(localConfig(env.Home))
	if err != nil {
		return mac, nil, err
	}
	if i, why := request(local, tool(*it)); i < 0 && why == "" {
		return mac, nil, nil
	}
	mac.Exception.Stuck = false
	shared, err := requested(env.Home, sharedConfig(env.Home), tool(*it))
	// With the runtime installed, there is nothing to decide that needs it.
	if err != nil && !installed {
		return mac, nil, err
	}
	it.Override = &component.Override{Shared: shared}
	if shared == "" {
		return mac, nil, nil
	}
	it.Override.Source = sharedConfig(env.Home)
	return mac, &component.Entry{ID: it.Key, Value: shared, Ignore: ignore, CanRemove: true}, nil
}

// ignoredTool is a tool ignored on this Mac, which disable_tools records.
func ignoredTool(tool string) component.Ignored {
	return component.Ignored{Key: "mise:" + tool, Name: "mise tool " + tool}
}

// Check compares the runtimes the mise global config, and this Mac's own,
// request with those installed. mise also loads the config files in the
// current directory and its parents, so it runs from the home directory to
// keep a project's own requests out. It leaves out the tools disable_tools
// names.
func (c *Component) Check(env *component.Env, _ bool) {
	c.mise = component.Check{Name: "mise"}
	out, errs, status := run.Split("mise", "-C", env.Home, "ls", "--current")
	if status != 0 {
		c.mise.Fail(run.Failure("mise ls --current", strings.TrimSpace(out+"\n"+errs), status))
		return
	}
	var mac, repo component.Inventory
	var shown []component.Shown
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		it := item(line)
		here, there, err := inspect(env, &it, !strings.Contains(line, missingMark))
		if err != nil {
			c.mise.Fail(err.Error())
			return
		}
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
		var versions []string
		installed, _ := run.Output("mise", "-C", env.Home, "ls", "--installed", t)
		for _, line := range strings.Split(installed, "\n") {
			if fields := strings.Fields(line); len(fields) > 1 {
				versions = append(versions, fields[1])
			}
		}
		mac = append(mac, component.Entry{ID: ignore.Key, Value: strings.Join(versions, ", "), Absent: len(versions) == 0, Ignore: ignore, Exception: &component.Exception{As: component.AsIgnored}})
		if shared, err := requested(env.Home, sharedConfig(env.Home), t); err == nil && shared != "" {
			repo = append(repo, component.Entry{ID: ignore.Key, Value: shared, Ignore: ignore, CanRemove: true})
		}
	}
	c.mise.Compare(mac, repo, nil, shown)
}

// Plan returns nothing: plan lists the runtimes as apply does.
func (c *Component) Plan(*component.Env) ([]component.Section, []string) {
	return nil, nil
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

// Restore runs mise install: for every missing runtime when every item
// found is chosen, as before triage, else for each runtime items name. A
// runtime whose local request is gone, as restoring the shared request
// removes it, installs what the config requests now.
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

// Adopt leaves each item's runtime uninstalled on all Macs: it removes the
// item's request from the global config's source under w's root with mise
// unuse --no-prune --path, which edits that one file and uninstalls
// nothing, so this Mac changes only once apply brings its deployed files in
// line after the publish. It refuses every item when that source is not a
// plain file, such as a template, and an item whose request there, as mise
// reads it, is not one version, such as a table, which unuse would remove
// whole, or whose unuse removed nothing, as mise reports that only as a
// warning.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, items []component.Item) ([]component.Refusal, error) {
	var refused []component.Refusal
	source, why := dotfiles.PlainSource(env, sharedConfig(env.Home))
	if why != "" {
		for _, item := range items {
			refused = append(refused, component.Refusal{Item: item, Why: why})
		}
		return refused, nil
	}
	rel, err := filepath.Rel(env.Repo, source)
	if err != nil {
		return nil, err
	}
	err = w.Run(func(root string) error {
		path := filepath.Join(root, rel)
		before, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, item := range items {
			request, err := requested(env.Home, path, tool(item))
			if err != nil {
				return err
			}
			if !simple(request) {
				why := rel + " requests " + tool(item) + " as something other than one version"
				if request == "" {
					why = rel + " does not request " + tool(item) + " under that name"
				}
				refused = append(refused, component.Refusal{Item: item, Why: why})
				continue
			}
			spec := tool(item) + "@" + request
			if out, status := run.Capture(nil, "mise", "-C", env.Home, "unuse", "--no-prune", "--path", path, spec); status != 0 {
				return errors.New(run.Failure("mise unuse "+spec, out, status))
			}
			after, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Equal(after, before) {
				refused = append(refused, component.Refusal{Item: item, Why: "mise unuse found no request " + spec + " in " + rel})
			}
			before = after
		}
		return nil
	})
	return refused, err
}
