// Package mise is the component for the runtimes mise's global config pins.
package mise

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "mise"

type Component struct {
	mise component.Check
}

var _ component.Restorer = (*Component)(nil)

func New() component.Component { return &Component{} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.mise} }
func (c *Component) Warnings() []string         { return nil }

// item returns the drift item of a line mise ls --missing marks missing:
// the tool, the version, "(missing)", then the config file that pins it
// when mise names one.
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
	return it
}

// Check lists the runtimes the mise global config pins that are not
// installed. mise also loads the config files in the current directory and
// its parents, so it runs from the home directory to keep a project's own
// pins out. It exits 0 whether or not a version is missing, and marks each
// one it lists.
func (c *Component) Check(env *component.Env, _ bool) {
	c.mise = component.Check{Name: "mise"}
	out, status := run.Capture(nil, "mise", "-C", env.Home, "ls", "--missing")
	if status != 0 {
		c.mise.Fail(run.Failure("mise ls --missing", out, status))
		return
	}
	var items []component.Item
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "(missing)") {
			items = append(items, item(line))
		}
	}
	c.mise.Found(items)
}

func (c *Component) Plan(*component.Env) ([]component.Section, []string) {
	return []component.Section{{Text: component.List("Runtimes", component.Summaries(c.mise.Items))}}, nil
}

const installStep = "mise install"

// Install runs mise install as a logged step, installing the runtimes
// specs name, as <tool>@<version>, or with none every missing one. It
// returns the step's name when it fails.
func Install(x component.Executor, env *component.Env, specs ...string) string {
	if x.LoggedStep(installStep, append([]string{"mise", "-C", env.Home, "install"}, specs...)...) != 0 {
		return installStep
	}
	return ""
}

// Restore runs mise install: for every missing runtime when every item is
// chosen, as before triage, else for each runtime items name.
func (c *Component) Restore(x component.Executor, env *component.Env, items []component.Item) error {
	var specs []string
	if len(items) < len(c.mise.Items) {
		if len(items) == 0 {
			return nil
		}
		for _, item := range items {
			specs = append(specs, strings.TrimPrefix(item.Key, "mise:"))
		}
	}
	if failed := Install(x, env, specs...); failed != "" {
		return errors.New(failed + " failed")
	}
	return nil
}
