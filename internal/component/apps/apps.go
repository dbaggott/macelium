// Package apps is the component for the state repo's apps: each
// <apps>/<app>/after-apply runs with bash after the other restores, and
// runs again whenever a hook, an app's watches list, or a path one of those
// lists changes. An app can also report drift of its own and resolve it,
// through the scripts protocol.go names. A watches list holds a git
// pathspec a line, relative to the state repo's root. The files hashed are those git lists as tracked or
// untracked and not ignored, and that still exist. The state directory
// keeps the hash from the last run in which every hook succeeded.
package apps

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "apps"

type Component struct {
	hooks component.Check
	// What the resolutions of each app item the last Check found need, by
	// key.
	items map[string]appItem
}

var (
	_ component.Restorer     = (*Component)(nil)
	_ component.Adopter      = (*Component)(nil)
	_ component.LocalAdopter = (*Component)(nil)
	_ component.Overrider    = (*Component)(nil)
)

func New() component.Component { return NewComponent() }

// NewComponent returns the component as its own type, for bootstrap, which
// runs the hooks as a step of its own.
func NewComponent() *Component { return &Component{} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.hooks} }
func (c *Component) Warnings() []string         { return nil }

// Hooks returns the hooks check as the last Check left it.
func (c *Component) Hooks() *component.Check { return &c.hooks }

func hashFile(env *component.Env) string {
	return filepath.Join(env.StateDir, "apps-hooks.sha256")
}

// appsHooks returns each hook's path.
func appsHooks(env *component.Env) []string {
	matches, _ := filepath.Glob(filepath.Join(env.Apps, "*", "after-apply"))
	var hooks []string
	for _, m := range matches {
		if paths.IsFile(m) {
			hooks = append(hooks, m)
		}
	}
	return hooks
}

func hookApp(hook string) string {
	return filepath.Base(filepath.Dir(hook))
}

// Hash returns the combined hash of the hooks, the watches lists and the
// files they name, or why git could not list them. The hash is sha256 over
// shasum -a 256's lines for the files, so a machine keeps the hash the
// shell version of macelium recorded.
func Hash(env *component.Env) (string, bool) {
	rel := strings.TrimPrefix(env.Apps, env.Repo+"/")
	specs := []string{rel + "/*/after-apply", rel + "/*/watches"}
	watches, _ := filepath.Glob(filepath.Join(env.Apps, "*", "watches"))
	for _, w := range watches {
		specs = append(specs, watchSpecs(w)...)
	}
	files, err := listFiles(env, specs)
	if err != nil {
		return err.Error(), false
	}
	// Each line pairs a path with its content's hash, so a rename changes
	// the combined hash too.
	var lines bytes.Buffer
	for _, path := range files {
		data, err := os.ReadFile(filepath.Join(env.Repo, path))
		if err != nil {
			return err.Error(), false
		}
		sum := sha256.Sum256(data)
		lines.WriteString(shasumLine(hex.EncodeToString(sum[:]), path))
	}
	sum := sha256.Sum256(lines.Bytes())
	return hex.EncodeToString(sum[:]), true
}

// watchSpecs returns the pathspecs a watches list holds, none when it is
// not a file.
func watchSpecs(watches string) []string {
	if !paths.IsFile(watches) {
		return nil
	}
	data, _ := os.ReadFile(watches)
	var specs []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			specs = append(specs, line)
		}
	}
	return specs
}

// listFiles returns the files, relative to the state repo's root, that
// specs match and git lists as tracked or untracked and not ignored, and
// that still exist.
func listFiles(env *component.Env, specs []string) ([]string, error) {
	cmd := exec.Command("git", append([]string{"-C", env.Repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--"}, specs...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if status := run.Status(cmd.Run()); status != 0 {
		return nil, errors.New(run.Failure("git ls-files", strings.TrimRight(stdout.String()+stderr.String(), "\n"), status))
	}
	var files []string
	for _, path := range strings.Split(stdout.String(), "\x00") {
		if path != "" && paths.IsFile(filepath.Join(env.Repo, path)) {
			files = append(files, path)
		}
	}
	return files, nil
}

// shasumLine returns the line shasum prints for a file: its hash, two
// spaces and its path, the line led by a backslash and the path's
// backslashes and newlines escaped when it has either.
func shasumLine(hash, path string) string {
	if strings.ContainsAny(path, "\\\n") {
		path = strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(path)
		return `\` + hash + "  " + path + "\n"
	}
	return hash + "  " + path + "\n"
}

// pendingKey is the key of the item for the hooks pending.
const pendingKey = "app:after-apply"

// Check finds the hooks pending, all of them as one item when the hash
// differs from the one recorded, and the items each app's check reports. A
// check that fails is the hooks check's error, naming its app, with the
// items the rest found.
func (c *Component) Check(env *component.Env, _ bool) {
	c.hooks = component.Check{Name: "hooks"}
	c.items = nil
	if env.Repo == "" {
		c.hooks.Fail(env.RepoDetail)
		return
	}
	if !paths.IsDir(env.Apps) {
		c.hooks.Result = component.Skipped
		return
	}
	var items []component.Item
	var failed []string
	if pending, err := pendingItem(env); err != nil {
		failed = append(failed, err.Error())
	} else if pending != nil {
		items = append(items, *pending)
	}
	appItems, appFailed := c.checkApps(env)
	c.hooks.Found(append(items, appItems...))
	if failed = append(failed, appFailed...); len(failed) > 0 {
		c.hooks.Fail(strings.Join(failed, "\n"))
	}
}

// pendingItem returns the item for the hooks pending, or nil when none is.
func pendingItem(env *component.Env) (*component.Item, error) {
	hooks := appsHooks(env)
	if len(hooks) == 0 {
		return nil, nil
	}
	hash, ok := Hash(env)
	if !ok {
		return nil, errors.New("could not hash the apps hooks: " + hash)
	}
	recorded, err := os.ReadFile(hashFile(env))
	current := strings.TrimRight(string(recorded), "\n")
	if err == nil && current == hash {
		return nil, nil
	}
	names := make([]string, len(hooks))
	for i, h := range hooks {
		names[i] = hookApp(h)
	}
	why := "a hook, or a file one watches, changed since they last ran"
	if !paths.Exists(hashFile(env)) {
		why = "not run on this machine yet"
		current = "never run"
	}
	return &component.Item{
		Component: name, Kind: component.Pending, Key: pendingKey,
		Current: current, Declared: hash, Source: env.Apps,
		Summary:     fmt.Sprintf("run %s (%s)", strings.Join(names, ", "), why),
		Resolutions: []component.Resolution{component.Restore},
	}, nil
}

// Plan lists the hooks pending, then the apps' own items.
func (c *Component) Plan(*component.Env) ([]component.Section, []string) {
	var pending, own []string
	for _, item := range c.hooks.Items {
		if item.Key == pendingKey {
			pending = append(pending, item.Summary)
		} else {
			own = append(own, item.Summary)
		}
	}
	return []component.Section{{Text: component.List("Apps hooks", pending) + component.List("Apps", own)}}, nil
}

// Run runs every hook, and records the hash when all succeed. One that
// fails stops none after it.
func Run(x component.Executor, env *component.Env) bool {
	hash, ok := Hash(env)
	if !ok {
		fmt.Fprintf(x.Err(), "could not hash the apps hooks: %s\n", hash)
		return false
	}
	if !runHooks(x, appsHooks(env)) {
		return false
	}
	if err := record(env, hash); err != nil {
		fmt.Fprintln(x.Err(), err)
		return false
	}
	return true
}

func record(env *component.Env, hash string) error {
	if err := os.MkdirAll(env.StateDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(hashFile(env), []byte(hash+"\n"), 0o644)
}

// Current reports whether no hook is pending: there is none, or the hash
// recorded is the current one.
func Current(env *component.Env) (bool, error) {
	if env.Repo == "" || !paths.IsDir(env.Apps) {
		return true, nil
	}
	item, err := pendingItem(env)
	return item == nil && err == nil, err
}

// Converge runs the hooks of the apps whose hook, watches list or a file it
// names is among changed, paths relative to the state repo's root, then
// records the hash, which also takes in whatever else changed that no hook
// watches. The caller calls it only when no hook was pending before those
// paths changed (Current), so the other apps' hooks have nothing to run
// for. A changed path that no longer exists may be one a hook watched,
// which git can no longer match, so then nothing runs and the hooks stay
// pending.
func Converge(x component.Executor, env *component.Env, changed []string) error {
	if env.Repo == "" || !paths.IsDir(env.Apps) {
		return nil
	}
	for _, p := range changed {
		if !paths.Exists(filepath.Join(env.Repo, p)) {
			return nil
		}
	}
	rel := strings.TrimPrefix(env.Apps, env.Repo+"/")
	var hooks []string
	for _, hook := range appsHooks(env) {
		dir := rel + "/" + hookApp(hook)
		watches := filepath.Join(filepath.Dir(hook), "watches")
		files, err := listFiles(env, append([]string{dir + "/after-apply", dir + "/watches"}, watchSpecs(watches)...))
		if err != nil {
			return err
		}
		if slices.ContainsFunc(files, func(f string) bool { return slices.Contains(changed, f) }) {
			hooks = append(hooks, hook)
		}
	}
	hash, ok := Hash(env)
	if !ok {
		return errors.New("could not hash the apps hooks: " + hash)
	}
	if len(hooks) > 0 {
		x.Heading("Apps hooks")
		if !runHooks(x, hooks) {
			return errors.New("an apps hook failed")
		}
	}
	return record(env, hash)
}

// runHooks runs hooks, each with bash, saying which failed. One that fails
// stops none after it.
func runHooks(x component.Executor, hooks []string) bool {
	var failed []string
	for _, hook := range hooks {
		app := hookApp(hook)
		fmt.Fprintln(x.Out(), app)
		cmd := exec.Command("bash", hook)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, x.Out(), x.Err()
		if cmd.Run() != nil {
			failed = append(failed, app)
		}
	}
	if len(failed) > 0 {
		fmt.Fprintf(x.Err(), "after-apply failed for %s\n", strings.Join(failed, ", "))
		return false
	}
	return true
}

// Restore restores the items chosen: chezmoi apply for the targets apps
// list, then every hook when they are pending, else the after-apply of each
// app with an item chosen.
func (c *Component) Restore(x component.Executor, env *component.Env, items []component.Item) error {
	var targets []string
	all := false
	apps := map[string]bool{}
	for _, item := range items {
		meta := c.items[item.Key]
		switch {
		case item.Key == pendingKey:
			all = true
		case meta.target != "":
			targets = append(targets, meta.target)
		default:
			apps[meta.app] = true
		}
	}
	if len(targets) > 0 {
		x.Heading("chezmoi apply")
		if x.Interactive("chezmoi", append([]string{"apply", "--force"}, targets...)...) != 0 {
			return errors.New("chezmoi apply failed")
		}
	}
	if !all && len(apps) == 0 {
		return nil
	}
	x.Heading("Apps hooks")
	if all {
		if !Run(x, env) {
			return errors.New("an apps hook failed")
		}
		return nil
	}
	var hooks []string
	for _, hook := range appsHooks(env) {
		if apps[hookApp(hook)] {
			hooks = append(hooks, hook)
		}
	}
	if !runHooks(x, hooks) {
		return errors.New("an apps hook failed")
	}
	return nil
}
