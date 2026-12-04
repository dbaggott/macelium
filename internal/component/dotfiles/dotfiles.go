// Package dotfiles is the component for the files chezmoi manages from the
// state repo.
package dotfiles

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "dotfiles"

// Status lines are two state columns and a path relative to the home
// directory.
var statusLine = regexp.MustCompile(`^[ ADMR]{2} `)

type Component struct {
	chezmoi component.Check
	// Whether chezmoi's config was rendered from an older config template,
	// and the diff of the targets chezmoi status lists.
	configStale bool
	diff        string
}

var _ component.Restorer = (*Component)(nil)

func New() component.Component { return &Component{} }

func (*Component) Name() string           { return name }
func (*Component) Stage() component.Stage { return component.Machine }
func (c *Component) Warnings() []string   { return nil }
func (c *Component) Checks() []*component.Check {
	return []*component.Check{&c.chezmoi}
}

// lastWritten describes chezmoi status's first column: the target's change
// since chezmoi last wrote it.
var lastWritten = map[byte]string{
	' ': "as chezmoi last wrote it",
	'A': "created since chezmoi last wrote it",
	'D': "removed since chezmoi last wrote it",
	'M': "edited since chezmoi last wrote it",
	'R': "a script chezmoi last ran",
}

// toApply describes chezmoi status's second column: what chezmoi apply
// would do to the target.
var toApply = map[byte]string{
	' ': "as the source has it",
	'A': "to be created",
	'D': "to be removed",
	'M': "to be changed",
	'R': "a script to run",
}

var kinds = map[byte]component.Kind{'A': component.Missing, 'R': component.Pending}

// item returns the drift item of a status line.
func item(line, source string) component.Item {
	target := line[3:]
	kind, ok := kinds[line[1]]
	if !ok {
		kind = component.Modified
	}
	return component.Item{
		Component: name, Kind: kind, Key: "dotfile:" + path.Join("~", target),
		Current: lastWritten[line[0]], Declared: toApply[line[1]], Source: source,
		Summary: line, Resolutions: []component.Resolution{component.Restore},
	}
}

// staleConfig is the item for a config rendered from an older template,
// which plan leaves undecided.
func staleConfig(source string) component.Item {
	return component.Item{
		Component: name, Kind: component.Modified, Key: "dotfile:chezmoi-config",
		Current: "rendered from an older config template", Declared: "the config template as it is",
		Source:  source,
		Summary: "chezmoi's config is from an older config template (undecided: `chezmoi init` regenerates it)",
	}
}

// sourceDir returns the directory chezmoi reads the state repo's dotfiles
// from: the one its .chezmoiroot names, else the checkout itself.
func sourceDir(repo string) string {
	if root, err := os.ReadFile(filepath.Join(repo, ".chezmoiroot")); err == nil {
		if dir := strings.TrimSpace(string(root)); dir != "" {
			return filepath.Join(repo, dir)
		}
	}
	return repo
}

// Check takes full to diff the targets chezmoi status lists.
func (c *Component) Check(env *component.Env, full bool) {
	c.chezmoi = component.Check{Name: "chezmoi"}
	c.configStale, c.diff = false, ""
	out, status := run.Capture(nil, "chezmoi", "status")
	if status != 0 {
		c.chezmoi.Fail(run.Failure("chezmoi status", out, status))
		return
	}
	// Of the warnings, only the config template's means the machine differs
	// from the repo: its config file was rendered from an older template.
	source := sourceDir(env.Repo)
	var items []component.Item
	for _, line := range strings.Split(out, "\n") {
		if statusLine.MatchString(line) {
			items = append(items, item(line, source))
		}
		if strings.HasPrefix(line, "warning: config file template has changed") {
			c.configStale = true
		}
	}
	targets := len(items)
	if c.configStale {
		items = append(items, staleConfig(source))
	}
	c.chezmoi.Found(items)
	if full && targets > 0 {
		color := "false"
		if env.Color {
			color = "true"
		}
		out, status := run.Capture(nil, "chezmoi", "diff", "--no-pager", "--color="+color)
		if status != 0 {
			c.chezmoi.Fail(run.Failure("chezmoi diff", out, status))
		} else {
			c.diff = out
		}
	}
}

func (c *Component) Plan(*component.Env) ([]component.Section, []string) {
	text := component.List("Files", component.Summaries(c.chezmoi.Items))
	if c.diff != "" {
		text += "\n" + c.diff + "\n"
	}
	return []component.Section{{Text: text}}, nil
}

// Restore runs chezmoi apply over the targets items name: over every
// target when every item that has a restore is chosen, as before triage,
// else naming only theirs.
func (c *Component) Restore(x component.Executor, env *component.Env, items []component.Item) error {
	args := []string{"apply", "--force"}
	if len(items) < restorable(c.chezmoi.Items) {
		if len(items) == 0 {
			return nil
		}
		for _, item := range items {
			args = append(args, filepath.Join(env.Home, strings.TrimPrefix(item.Key, "dotfile:~/")))
		}
	}
	x.Heading("chezmoi apply")
	if x.Interactive("chezmoi", args...) != 0 {
		return errors.New("chezmoi apply failed")
	}
	return nil
}

// restorable counts the items that have a restore.
func restorable(items []component.Item) int {
	n := 0
	for _, item := range items {
		if item.Offers(component.Restore) {
			n++
		}
	}
	return n
}
