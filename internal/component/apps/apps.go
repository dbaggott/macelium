// Package apps is the component for the state repo's apps hooks: each
// <apps>/<app>/after-apply runs with bash after the other restores, and
// runs again whenever a hook, an app's watches list, or a path one of those
// lists changes. A watches list holds a git pathspec a line, relative to the
// state repo's root. The files hashed are those git lists as tracked or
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
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "apps"

type Component struct {
	hooks component.Check
}

var _ component.Restorer = (*Component)(nil)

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
		if !paths.IsFile(w) {
			continue
		}
		data, _ := os.ReadFile(w)
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				specs = append(specs, line)
			}
		}
	}
	cmd := exec.Command("git", append([]string{"-C", env.Repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--"}, specs...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if status := run.Status(cmd.Run()); status != 0 {
		return run.Failure("git ls-files", strings.TrimRight(stdout.String()+stderr.String(), "\n"), status), false
	}
	// Each line pairs a path with its content's hash, so a rename changes
	// the combined hash too.
	var lines bytes.Buffer
	for _, path := range strings.Split(stdout.String(), "\x00") {
		if path == "" || !paths.IsFile(filepath.Join(env.Repo, path)) {
			continue
		}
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

// Check finds the hooks pending: all of them, as one item, when the hash
// differs from the one recorded.
func (c *Component) Check(env *component.Env, _ bool) {
	c.hooks = component.Check{Name: "hooks"}
	if env.Repo == "" {
		c.hooks.Fail(env.RepoDetail)
		return
	}
	if !paths.IsDir(env.Apps) {
		c.hooks.Result = component.Skipped
		return
	}
	hooks := appsHooks(env)
	if len(hooks) == 0 {
		c.hooks.Result = component.Clean
		return
	}
	hash, ok := Hash(env)
	if !ok {
		c.hooks.Fail("could not hash the apps hooks: " + hash)
		return
	}
	recorded, err := os.ReadFile(hashFile(env))
	current := strings.TrimRight(string(recorded), "\n")
	if err == nil && current == hash {
		c.hooks.Result = component.Clean
		return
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
	c.hooks.Found([]component.Item{{
		Component: name, Kind: component.Pending, Key: "app:after-apply",
		Current: current, Declared: hash, Source: env.Apps,
		Summary:     fmt.Sprintf("run %s (%s)", strings.Join(names, ", "), why),
		Resolutions: []component.Resolution{component.Restore},
	}})
}

func (c *Component) Plan(*component.Env) ([]component.Section, []string) {
	return []component.Section{{Text: component.List("Apps hooks", component.Summaries(c.hooks.Items))}}, nil
}

// Run runs every hook, and records the hash when all succeed. One that
// fails stops none after it.
func Run(x component.Executor, env *component.Env) bool {
	hash, ok := Hash(env)
	if !ok {
		fmt.Fprintf(x.Err(), "could not hash the apps hooks: %s\n", hash)
		return false
	}
	var failed []string
	for _, hook := range appsHooks(env) {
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
	err := os.MkdirAll(env.StateDir, 0o755)
	if err == nil {
		err = os.WriteFile(hashFile(env), []byte(hash+"\n"), 0o644)
	}
	if err != nil {
		fmt.Fprintln(x.Err(), err)
		return false
	}
	return true
}

// Restore runs the hooks, when the plan found them pending.
func (c *Component) Restore(x component.Executor, env *component.Env, items []component.Item) error {
	if len(items) == 0 {
		return nil
	}
	x.Heading("Apps hooks")
	if !Run(x, env) {
		return errors.New("an apps hook failed")
	}
	return nil
}
