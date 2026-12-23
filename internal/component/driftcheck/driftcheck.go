// Package driftcheck is the component for the parts of the drift check that
// macelium installs where the OS has nothing for it to use: a part for each
// shell in use, which has a new terminal print what the last check found and
// starts a check when none has run for a while, and a systemd timer that runs
// the checks. Both are macelium's own, so a missing one is put back without
// asking.
package driftcheck

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
)

const name = "driftcheck"

// Places are where the shells' parts and the timer find macelium and its logs,
// from the home directory.
type Places struct {
	Command, Logs string
}

// fill returns text with the places it names, as @command@ and @logs@, put in.
func (p Places) fill(text string) string {
	return strings.NewReplacer("@command@", p.Command, "@logs@", p.Logs).Replace(text)
}

type Component struct {
	places Places
	// loginShell returns the path of the user's login shell.
	loginShell func() (string, error)
	check      component.Check
	// loaders are the startup files, by their items' keys, that the state repo
	// can be changed to have load their .local file.
	loaders map[string]dotfiles.Startup
}

var (
	_ component.Component = (*Component)(nil)
	_ component.Restorer  = (*Component)(nil)
	_ component.Adopter   = (*Component)(nil)
	_ component.Describer = (*Component)(nil)
)

// New returns the component, for a macelium at places and the user whose login
// shell loginShell returns.
func New(places Places, loginShell func() (string, error)) *Component {
	return &Component{places: places, loginShell: loginShell}
}

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.check} }
func (c *Component) Warnings() []string         { return nil }

// OwnFiles returns the files, from the home directory, that macelium writes
// whole in other programs' folders.
func OwnFiles() []string {
	return []string{fishLoader, unitDir + "/" + serviceUnit, unitDir + "/" + timerUnit, unitDir + "/timers.target.wants/" + timerUnit}
}

// Check looks for each shell's part, what loads it, and the timer.
func (c *Component) Check(env *component.Env, _ bool) {
	c.check = component.Check{Name: "drift_check"}
	c.loaders = map[string]dotfiles.Startup{}
	var here, repo component.Inventory
	var shown []component.Shown
	differs := func(item component.Item, mac component.Entry, declared string) {
		item.Component = name
		mac.ID = item.Key
		here = append(here, mac)
		repo = append(repo, component.Entry{ID: item.Key, Value: declared})
		shown = append(shown, component.Shown{ID: item.Key, Item: item})
	}
	silent := func(key, called, status string, how condition, cannotFollow string) {
		item := component.Item{Key: "drift:" + key, Kind: component.Modified, Current: status, Summary: called + ": " + status, Silent: true}
		if how == missing {
			item.Kind = component.Missing
		}
		differs(item, component.Entry{Value: status, Absent: how == missing, CannotFollow: cannotFollow}, "installed")
	}
	for _, sh := range c.shellsHere(env.Home) {
		s, err := c.state(sh, env)
		if err != nil {
			c.check.Fail(err.Error())
			return
		}
		switch how := s.condition(); how {
		case missing:
			silent("message:"+sh.name, messageItem, "missing from new "+sh.name+" shells", how, "")
		case outdated:
			silent("message:"+sh.name, messageItem, "out of date in new "+sh.name+" shells", how, "")
		}
		for _, f := range s.files {
			lacks := fmt.Sprintf("~/%s doesn't load ~/%s", f.Rel, f.Local)
			if !f.Loads && isStateRepos(f) {
				silent("loads:"+f.Rel, messageItem, "not loaded: "+lacks, outdated, "only the state repo's version can load it")
			}
			if f.Source == "" {
				continue
			}
			item := component.Item{
				Key: "drift:loader:" + f.Rel, Kind: component.Modified, Source: f.Source, Alone: true,
				Current: "to be loaded", Summary: "The state repo's " + lacks + ", which has a new " + sh.name + " shell say when this machine has drifted",
				ShareLabel: "Add the line that loads it",
			}
			c.loaders[item.Key] = f
			differs(item, component.Entry{Value: "loaded", CanShare: true, CannotFollow: "the line is to go in the state repo"}, "not loaded")
		}
	}
	switch how, applies, err := c.timerCondition(env.Home); {
	case err != nil:
		c.check.Fail(err.Error())
		return
	case applies && how == missing:
		silent("timer", timerItem, "missing", how, "")
	case applies && how == outdated:
		silent("timer", timerItem, "out of date", how, "")
	}
	c.check.Compare(here, repo, nil, shown)
}

// What the items are called.
const (
	messageItem = "drift message"
	timerItem   = "drift timer"
)

// Describe names an item by what it is of the drift check, or by the startup
// file to change.
func (c *Component) Describe(_ *component.Env, item component.Item) (string, string, bool) {
	if f, ok := c.loaders[item.Key]; ok {
		return "~/" + f.Rel, "doesn't load ~/" + f.Local, true
	}
	called, _, _ := strings.Cut(item.Summary, ": ")
	return called, item.Current, true
}

// Diff returns nothing: diff lists the items as resolve does.
func (c *Component) Diff(*component.Env) ([]component.Section, []string) { return nil, nil }

// Restore installs what is missing as this machine now is, whatever decisions
// say, since the run may have written the startup files that are to load a
// shell's part. What can't be installed stops nothing else.
func (c *Component) Restore(x component.Executor, env *component.Env, _ []component.Decision) error {
	stepped := false
	var failed []error
	step := func(installing string) {
		if !stepped {
			x.UI().Step("Drift check")
			stepped = true
		}
		fmt.Fprintln(x.Out(), "Installing "+installing)
	}
	for _, sh := range c.shellsHere(env.Home) {
		s, err := c.state(sh, env)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if s.condition() == installed {
			continue
		}
		step("the drift message in new " + sh.name + " shells")
		if err := s.install(x.History(), env); err != nil {
			failed = append(failed, err)
		}
	}
	how, applies, err := c.timerCondition(env.Home)
	if err == nil && applies && how != installed {
		step("the drift timer")
		err = c.installTimer(x, env)
	}
	return errors.Join(append(failed, err)...)
}

// Touches returns the sources of the startup files decisions change.
func (c *Component) Touches(env *component.Env, decisions []component.Decision) []string {
	var sources []string
	for _, d := range decisions {
		if rel, err := filepath.Rel(env.Repo, c.loaders[d.Key].Source); err == nil {
			sources = append(sources, rel)
		}
	}
	return sources
}

// Adopt has the state repo's version of each startup file decided load its
// .local file.
func (c *Component) Adopt(_ component.Executor, w component.StateWriter, env *component.Env, decisions []component.Decision) ([]component.Refusal, error) {
	var refused []component.Refusal
	for _, d := range decisions {
		source, why, err := dotfiles.ShareLoader(w, env, c.loaders[d.Key])
		if err != nil {
			return nil, err
		}
		if why != "" {
			refused = append(refused, component.Refusal{Item: d.Item, Path: source, Why: why})
		}
	}
	return refused, nil
}
