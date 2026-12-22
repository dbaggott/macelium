// Package guard is the component for the checkout's guard hooks: a
// pre-commit hook and a pre-push hook that scan commits and pushes made by
// hand in the checkout for secrets, as macelium's own writes are scanned.
// They go in the directory git runs the checkout's hooks from, unless
// core.hooksPath points somewhere macelium does not write: a directory set
// for every repo, in git's global or system config, or one inside the work
// tree, which only the state repo's write path may change.
package guard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/wording"
)

const name = "guard"

type Component struct {
	// path is the folders the hooks look for macelium in after those of PATH, as
	// PATH has them.
	path  string
	guard component.Check
}

var (
	_ component.Component = (*Component)(nil)
	_ component.Restorer  = (*Component)(nil)
	_ component.Describer = (*Component)(nil)
)

// New returns the component, whose hooks look for macelium in the folders of
// path after those of PATH.
func New(path string) *Component { return &Component{path: path} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.guard} }
func (c *Component) Warnings() []string         { return nil }

// Guard returns the guard check as the last Check left it.
func (c *Component) Guard() *component.Check { return &c.guard }

// Dir is where the checkout's hooks run from, and, when macelium may not
// write there, why: the config that sets it there.
type Dir struct {
	Path    string
	Foreign string
}

// HooksDir returns the directory the checkout at repo runs its hooks from.
func HooksDir(repo string) (Dir, error) {
	out, status := run.Capture(nil, "git", "-C", repo, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if status != 0 {
		return Dir{}, errors.New(run.Failure("git rev-parse --git-path hooks", out, status))
	}
	d := Dir{Path: out}
	setting, status := run.Capture(nil, "git", "-C", repo, "config", "--show-scope", "--get", "core.hooksPath")
	switch status {
	case 0:
	case 1:
		// Unset: the repo's own hooks directory.
		return d, nil
	default:
		return Dir{}, errors.New(run.Failure("git config --get core.hooksPath", setting, status))
	}
	scope, _, _ := strings.Cut(setting, "\t")
	if scope != "local" && scope != "worktree" {
		d.Foreign = "core.hooksPath is set in git's " + scope + " config"
		return d, nil
	}
	top, status := run.Capture(nil, "git", "-C", repo, "rev-parse", "--show-toplevel")
	if status != 0 {
		return Dir{}, errors.New(run.Failure("git rev-parse --show-toplevel", top, status))
	}
	gitDir, status := run.Capture(nil, "git", "-C", repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if status != 0 {
		return Dir{}, errors.New(run.Failure("git rev-parse --git-common-dir", gitDir, status))
	}
	// The git directory may sit inside the work tree, but is no part of it.
	if path := resolve(d.Path); within(path, resolve(top)) && !within(path, resolve(gitDir)) {
		d.Foreign = "core.hooksPath is set to a directory inside the work tree, which only macelium's commits change"
	}
	return d, nil
}

// resolve returns path with its symlinks resolved, as far as it exists.
func resolve(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolve(parent), filepath.Base(path))
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// Check compares each hook with what this macelium writes. It only reads.
func (c *Component) Check(env *component.Env, _ bool) {
	c.guard = component.Check{Name: name}
	if env.Repo == "" {
		c.guard.Fail(env.RepoDetail)
		return
	}
	dir, err := HooksDir(env.Repo)
	if err != nil {
		c.guard.Fail(err.Error())
		return
	}
	var mac, repo component.Inventory
	var shown []component.Shown
	for _, hook := range Hooks {
		item, differs, err := c.inspect(dir, hook, env.Home)
		item.FollowLabel, item.SkipLabel = reinstallLabel(item), "Skip for now, leaving "+checks[hook]+" unchecked"
		if err != nil {
			c.guard.Fail(err.Error())
			return
		}
		here := component.Entry{ID: item.Key, Value: item.Declared}
		if differs {
			here.Value, here.Absent = item.Current, item.Kind == component.Missing
			if item.Current == wording.Fill(Edited) {
				here.Changed = component.ChangedHereAtLeast
			}
			if dir.Foreign != "" || item.Blocked {
				here.CannotFollow = item.Summary
			}
		}
		mac = append(mac, here)
		repo = append(repo, component.Entry{ID: item.Key, Value: item.Declared})
		shown = append(shown, component.Shown{ID: item.Key, Item: item})
	}
	c.guard.Compare(mac, repo, nil, shown)
}

// inspect returns the item for the hook, and whether it differs from what
// this macelium writes. home is the home directory, which the item's
// summary writes as ~.
func (c *Component) inspect(dir Dir, hook, home string) (component.Item, bool, error) {
	path := filepath.Join(dir.Path, hook)
	item := component.Item{
		Component: name, Key: "guard:hook:" + hook, Source: path,
		Declared: fmt.Sprintf("macelium-guard v%d", Version),
	}
	text, exists, err := read(path)
	if err != nil {
		return item, false, err
	}
	info, _ := os.Stat(path)
	v, ours := marker(text)
	item.Kind = component.Modified
	// A reinstall that loses and moves nothing is silent, one that replaces
	// the operator's hook or edits is asked about alone, and one whose
	// install always fails is blocked.
	silent, alone, blocked := false, false, false
	switch {
	case !exists:
		item.Kind, item.Current = component.Missing, "missing"
		item.Summary = hook + ": missing from " + dir.Path
		silent = true
	case !ours && dir.Foreign != "":
		// macelium never wrote a hook here, so nothing replaced one.
		item.Current = "not macelium's"
		item.Summary = fmt.Sprintf("%s: %s is not macelium's", hook, component.Tilde(home, path))
	case !ours && paths.Exists(path+".local"):
		item.Current = Replaced
		short := component.Tilde(home, path)
		item.Summary = fmt.Sprintf("macelium's %s hook protects against accidentally %s secrets into source control. Another hook has replaced it, and %s.local exists too: merge them into %s.local and remove %s before reinstalling", hook, guards[hook], short, short, short)
		blocked = true
	case !ours:
		item.Current = Replaced
		item.Summary = fmt.Sprintf("macelium's %s hook protects against accidentally %s secrets into source control. Another hook has replaced it: %s", hook, guards[hook], component.Tilde(home, path))
		alone = true
	case v != fmt.Sprint(Version):
		item.Current = "macelium-guard v" + v
		item.Summary = fmt.Sprintf("%s: macelium-guard v%s, and this macelium writes v%d", hook, v, Version)
		silent = true
	case text != Script(hook, c.path):
		item.Current = wording.Fill(Edited)
		item.Summary = fmt.Sprintf(wording.Fill("macelium's %s hook protects against accidentally %s secrets into source control. It has been edited on this {machine}: %s"), hook, guards[hook], component.Tilde(home, path))
		alone = true
	case info == nil || info.Mode().Perm()&0o111 == 0:
		// git skips a hook it cannot execute.
		item.Current = "not executable"
		item.Summary = hook + ": " + path + " is not executable, so git does not run it"
		silent = true
	default:
		return item, false, nil
	}
	if dir.Foreign != "" {
		// Nothing to restore: skipping is the only choice.
		item.Summary += fmt.Sprintf(" (%s, where macelium writes no hooks: to scan commits and pushes made by hand, put the hook in %s yourself)", dir.Foreign, dir.Path)
	} else {
		item.Silent, item.Alone, item.Blocked = silent, alone, blocked
		// The secret scan is worth having: a hook asked about alone is
		// reinstalled unless the answer says otherwise.
		item.RestoreByDefault = alone
	}
	return item, true, nil
}

// How a hook asked about alone differs: another hook has taken its place,
// or macelium's has been edited.
const (
	Replaced                = "replaced by another hook"
	Edited   wording.Phrase = "edited on this {machine}"
)

// guards says what each hook keeps secrets out of source control by
// checking, and checks names what it checks.
var (
	guards = map[string]string{"pre-commit": "committing", "pre-push": "pushing"}
	checks = map[string]string{"pre-commit": "commits", "pre-push": "pushes"}
)

func hookName(item component.Item) string {
	return strings.TrimPrefix(item.Key, "guard:hook:")
}

// Describe names a hook's item by the hook, and how it differs.
func (c *Component) Describe(_ *component.Env, item component.Item) (string, string, bool) {
	return hookName(item) + " hook", item.Current, true
}

// reinstallLabel is the choice to reinstall a hook, keeping a hook that
// replaced it as its .local, which runs first.
func reinstallLabel(item component.Item) string {
	switch item.Current {
	case Replaced:
		return "Reinstall macelium's hook, and keep the other one running as " + hookName(item) + ".local"
	case wording.Fill(Edited):
		return "Reinstall macelium's hook, discarding the edits"
	}
	return "Reinstall macelium's hook"
}

// Diff returns nothing: diff lists the hooks as resolve does.
func (c *Component) Diff(*component.Env) ([]component.Section, []string) {
	return nil, nil
}

// Restore installs the hooks decisions name.
func (c *Component) Restore(x component.Executor, env *component.Env, decisions []component.Decision) error {
	if len(decisions) == 0 {
		return nil
	}
	x.UI().Step("Guard hooks")
	var items []component.Item
	for _, d := range decisions {
		items = append(items, d.Item)
	}
	return c.installItems(x, env, items)
}

func (c *Component) installItems(x component.Executor, env *component.Env, items []component.Item) error {
	if len(items) == 0 {
		return nil
	}
	dir, err := HooksDir(env.Repo)
	if err != nil {
		return err
	}
	if dir.Foreign != "" {
		return errors.New(dir.Foreign + ", so macelium writes no hooks in " + dir.Path)
	}
	for _, item := range items {
		hook := strings.TrimPrefix(item.Key, "guard:hook:")
		if err := install(dir.Path, hook, Script(hook, c.path)); err != nil {
			return err
		}
		fmt.Fprintf(x.Out(), "Installed %s\n", filepath.Join(dir.Path, hook))
	}
	return nil
}

// read returns the hook's text, and whether anything is at its path: a
// symlink that leads nowhere is there, with no text.
func read(path string) (string, bool, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	} else if err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", true, err
	}
	return string(data), true, nil
}

// install writes the hook, script, into dir. A hook there that is not macelium's
// moves to <hook>.local first, for macelium's to run.
func install(dir, hook, script string) error {
	path := filepath.Join(dir, hook)
	text, exists, err := read(path)
	if err != nil {
		return err
	}
	if exists {
		if _, ours := marker(text); !ours {
			local := path + ".local"
			if paths.Exists(local) {
				return fmt.Errorf("%s is not macelium's, and %s exists too: merge them into %s and remove %s, then run macelium resolve again", path, local, local, path)
			}
			if err := os.Rename(path, local); err != nil {
				return err
			}
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Written beside the hook and renamed over it, so git never runs half
	// of one.
	tmp, err := os.CreateTemp(dir, "."+hook+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(script); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Install checks the hooks, then installs each that differs from what this
// macelium writes, where macelium may write it, as setup does. It
// reports whether it left any out for that.
func (c *Component) Install(x component.Executor, env *component.Env) (skipped bool, err error) {
	c.Check(env, false)
	if c.guard.Result == component.Error {
		return false, errors.New(c.guard.Detail)
	}
	if len(c.guard.Items) == 0 {
		fmt.Fprintln(x.Out(), "Installed already.")
		return false, nil
	}
	var restore []component.Item
	for _, item := range c.guard.Items {
		// One that can't be installed until the operator acts says so.
		if item.Blocked || item.Compared.Allows(component.RepoAsIs, component.MacFollow) {
			restore = append(restore, item)
		} else {
			skipped = true
			fmt.Fprintln(x.Out(), "Not installed: "+item.Summary)
		}
	}
	return skipped, c.installItems(x, env, restore)
}
