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
	"github.com/dbaggott/macelium/internal/ignored"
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

func New() component.Component { return &Component{} }

func (*Component) Name() string                 { return name }
func (*Component) Stage() component.Stage       { return component.Machine }
func (c *Component) Checks() []*component.Check { return []*component.Check{&c.hooks} }
func (c *Component) Warnings() []string         { return nil }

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

// FilesStep is the step that writes the dotfiles, as its failure names it,
// with the file after it for one written on its own.
const FilesStep = "chezmoi apply"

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
	var jobs []component.Job
	var shown []component.Shown
	var failed []string
	if pending, err := pendingItem(env); err != nil {
		failed = append(failed, err.Error())
	} else if pending != nil {
		jobs = append(jobs, component.Job{ID: pendingKey, Name: pending.Summary})
		shown = append(shown, component.Shown{ID: pendingKey, Item: *pending})
	}
	mac, repo, appShown, appFailed := c.checkApps(env)
	c.hooks.Compare(mac, repo, jobs, append(shown, appShown...))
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

// Plan returns nothing: plan lists the apps' items as apply does.
func (c *Component) Plan(*component.Env) ([]component.Section, []string) {
	return nil, nil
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
	hooks, err := Changed(env, changed)
	if err != nil {
		return err
	}
	hash, ok := Hash(env)
	if !ok {
		return errors.New("could not hash the apps hooks: " + hash)
	}
	if len(hooks) > 0 {
		x.UI().Step("Apps hooks")
		if !runHooks(x, env, hooks, nil) {
			return nil
		}
	}
	return record(env, hash)
}

// Changed returns the hooks of the apps whose hook, watches list or a file
// it names is among changed.
func Changed(env *component.Env, changed []string) ([]string, error) {
	rel := strings.TrimPrefix(env.Apps, env.Repo+"/")
	var hooks []string
	for _, hook := range appsHooks(env) {
		dir := rel + "/" + hookApp(hook)
		watches := filepath.Join(filepath.Dir(hook), "watches")
		files, err := listFiles(env, append([]string{dir + "/after-apply", dir + "/watches"}, watchSpecs(watches)...))
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(files, func(f string) bool { return slices.Contains(changed, f) }) {
			hooks = append(hooks, hook)
		}
	}
	return hooks, nil
}

// HookName names a hook among what failed or was not run.
func HookName(hook string) string { return hookApp(hook) + "'s after-apply hook" }

// runHooks runs hooks, each with bash, recording each that fails, which
// stops none after it, and reports whether all ran and succeeded. It does not
// run the hook of an app in blocked, nor one that needs something else that
// failed (needsFailed). MACELIUM_IGNORED has the keys of the app's items that
// this Mac ignores, a line each, for the hook to leave alone, so none runs
// when what this Mac ignores can't be read.
func runHooks(x component.Executor, env *component.Env, hooks []string, blocked map[string]bool) bool {
	ok := true
	failures := x.Failures()
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		x.FailedStep("Apps hooks", err.Error())
	}
	for _, hook := range hooks {
		app := hookApp(hook)
		name := HookName(hook)
		if err != nil || blocked[app] || needsFailed(env, hook, failures) {
			x.NotRun(name)
			ok = false
			continue
		}
		fmt.Fprintln(x.Out(), app)
		cmd := exec.Command("bash", hook)
		cmd.Env = append(os.Environ(), "MACELIUM_IGNORED="+strings.Join(ignored.AppItemKeys(recorded, app), "\n"))
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, x.Out(), x.Err()
		if status := run.Status(cmd.Run()); status != 0 {
			x.Failed(name, fmt.Sprintf("it exited %d", status))
			ok = false
		}
	}
	return ok
}

// needsFailed reports whether a hook needs what one of failures was to do:
// install the package its app is named for, or write the dotfiles, when it
// watches a file of the state repo's.
func needsFailed(env *component.Env, hook string, failures []string) bool {
	for _, f := range failures {
		kind, pkg, _ := strings.Cut(f, " ")
		isPackage := slices.Contains([]string{"cask", "formula", "mas"}, kind)
		if isPackage && strings.EqualFold(pkg[strings.LastIndex(pkg, "/")+1:], hookApp(hook)) {
			return true
		}
	}
	if !slices.ContainsFunc(failures, func(f string) bool { return strings.HasPrefix(f, FilesStep) }) {
		return false
	}
	specs := watchSpecs(filepath.Join(filepath.Dir(hook), "watches"))
	if len(specs) == 0 {
		return false
	}
	files, err := listFiles(env, specs)
	return err != nil || len(files) > 0
}

// Restore restores the items chosen: chezmoi apply for the targets apps
// list, then every hook when they are pending, else the after-apply of each
// app with an item chosen.
func (c *Component) Restore(x component.Executor, env *component.Env, items []component.Item) error {
	var targets []string
	all := false
	apps, blocked := map[string]bool{}, map[string]bool{}
	targetApps := map[string]bool{}
	for _, item := range items {
		meta := c.items[item.Key]
		switch {
		case item.Key == pendingKey:
			all = true
		case meta.target != "":
			targets = append(targets, meta.target)
			targetApps[meta.app] = true
		default:
			apps[meta.app] = true
		}
	}
	if len(targets) > 0 {
		x.UI().Step("chezmoi apply")
		if x.Interactive("chezmoi", append([]string{"apply", "--force", "--recursive=false"}, append(targets, "--keep-going")...)...) != 0 {
			x.Failed("chezmoi apply for the apps' files", "it failed for at least one file")
			blocked = targetApps
		}
	}
	if !all && len(apps) == 0 {
		return nil
	}
	x.UI().Step("Apps hooks")
	if all {
		hash, ok := Hash(env)
		if !ok {
			return errors.New("could not hash the apps hooks: " + hash)
		}
		if !runHooks(x, env, appsHooks(env), blocked) {
			return nil
		}
		return record(env, hash)
	}
	var hooks []string
	for _, hook := range appsHooks(env) {
		if apps[hookApp(hook)] {
			hooks = append(hooks, hook)
		}
	}
	runHooks(x, env, hooks, blocked)
	return nil
}
