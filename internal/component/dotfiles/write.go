package dotfiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// editedMeanwhile is why a file edited since it was shown is not written over.
const editedMeanwhile = "it was edited while resolve ran, so it is left as it is"

// contents is the state (stateOf) of a regular file that holds data.
func contents(data []byte) string { return "file " + hashOf(data) }

// stateOf returns what is at path, to compare with what is there later: a
// file's contents, where a symlink leads, or that it is a directory or absent.
func stateOf(path string) string {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "absent"
	case err != nil:
		return err.Error()
	case info.Mode()&os.ModeSymlink != 0:
		to, _ := os.Readlink(path)
		return "symlink " + to
	case !info.Mode().IsRegular():
		return info.Mode().Type().String()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	return contents(data)
}

// asShown reports whether target is still what the last full Check read.
func (c *Component) asShown(target string) bool { return stateOf(target) == c.shown[target] }

// managedTargets returns the targets chezmoi manages, as absolute paths, the
// files it is to delete among them while they exist.
func managedTargets(env *component.Env) (map[string]bool, error) {
	out, status := run.Output("chezmoi", "managed")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi managed", out, status))
	}
	managed := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if line != "" {
			managed[filepath.Join(env.Home, line)] = true
		}
	}
	return managed, nil
}

// upToDate reports whether chezmoi apply would leave target, which it manages,
// as it is.
func upToDate(env *component.Env, target string) bool {
	out, status := run.Output("chezmoi", "status", "--recursive=false", target)
	return status == 0 && !slices.ContainsFunc(strings.Split(out, "\n"), func(line string) bool {
		return statusLine.MatchString(line) && line[1] != ' ' && filepath.Join(env.Home, line[3:]) == target
	})
}

// Live is every managed target's state on this Mac at one moment.
type Live map[string]string

// ReadLive reads the state of every target chezmoi manages.
func ReadLive(env *component.Env) (Live, error) {
	managed, err := managedTargets(env)
	if err != nil {
		return nil, err
	}
	live := Live{}
	for target := range managed {
		live[target] = stateOf(target)
	}
	return live, nil
}

// Pushed is a target whose source the push changed, and its state before.
type Pushed struct{ Path, before string }

// Pushed returns target, whose source the push changed, or false for one
// chezmoi did not manage before, when this Mac has another version of it.
func (l Live) Pushed(env *component.Env, target string) (Pushed, bool) {
	before, ok := l[target]
	if !ok {
		before = stateOf(target)
		ok = before == "absent" || upToDate(env, target)
	}
	return Pushed{target, before}, ok
}

// Writes reports whether d has WriteFiles write its target.
func Writes(d component.Decision) bool {
	if d.Target == "" || d.Kind == component.Pending {
		return false
	}
	return d.Restores() || d.Outcome.Repo == component.RepoMerged || d.Component == name && (d.Outcome.Mac == component.MacLocal || adds(d))
}

// adds reports whether d adds its file to the state repo.
func adds(d component.Decision) bool {
	return isNew(d.Item) && d.Outcome.Repo == component.RepoMacVersion && d.Outcome.Mac == component.MacFollow
}

// RegenerateConfig runs chezmoi init when decisions have it run. When it
// fails, WriteFiles writes nothing and no script runs.
func (c *Component) RegenerateConfig(x component.Executor, decisions []component.Decision) {
	if !slices.ContainsFunc(decisions, func(d component.Decision) bool { return d.Key == staleConfigKey && d.Restores() }) {
		return
	}
	x.UI().Step("chezmoi init")
	if x.Interactive("chezmoi", "init") != 0 {
		x.Failed(apps.FilesStep, "chezmoi init failed")
		c.configFailed = true
	}
}

// WriteFiles writes, with one chezmoi apply, the targets of decisions, which
// can be apps' too, and those pushed. It leaves, and records as failed, each
// that was edited since it was shown, or since before the push, and each that
// chezmoi no longer manages.
func (c *Component) WriteFiles(x component.Executor, env *component.Env, decisions []component.Decision, pushed []Pushed) {
	type file struct {
		path, before string
		merged       bool
	}
	var files []file
	for _, d := range decisions {
		files = append(files, file{d.Target, c.shown[d.Target], d.Outcome.Repo == component.RepoMerged})
	}
	for _, p := range pushed {
		files = append(files, file{path: p.Path, before: p.before})
	}
	if len(files) == 0 {
		return
	}
	notRun := func() {
		for _, f := range files {
			x.NotRun(apps.FileStep(env, f.path))
		}
	}
	if c.configFailed {
		notRun()
		return
	}
	managed, err := managedTargets(env)
	if err != nil {
		x.FailedStep(apps.FilesStep, err.Error())
		notRun()
		return
	}
	var targets []string
	name := func(target string) {
		if managed[target] && !slices.Contains(targets, target) {
			targets = append(targets, target)
		}
	}
	var writing []file
	for _, f := range files {
		if c.unsaved[f.path] || stateOf(f.path) != f.before && !madeDirectory(f.path, f.before) {
			// What chezmoi was to delete, and is gone, it no longer manages.
			done := stateOf(f.path) == "absent"
			if managed[f.path] {
				done = upToDate(env, f.path)
			}
			if !done {
				x.FailedStep(apps.FileStep(env, f.path), editedMeanwhile)
				continue
			}
		} else if !managed[f.path] {
			x.FailedStep(apps.FileStep(env, f.path), "chezmoi no longer manages it, so it is left as it is")
			continue
		}
		writing = append(writing, f)
		name(f.path)
		for _, target := range c.newFiles[f.path].targets {
			name(target)
		}
		// chezmoi fails on a file whose directory is neither there nor named.
		for dir := filepath.Dir(f.path); strings.HasPrefix(dir, env.Home+"/") && stateOf(dir) == "absent"; dir = filepath.Dir(dir) {
			name(dir)
		}
	}
	failed := map[string]bool{}
	if len(targets) > 0 {
		x.UI().Step(apps.FilesStep)
		// Not recursive: what a directory holds can be skipped or ignored.
		if x.Interactive("chezmoi", append(append([]string{"apply", "--force", "--recursive=false"}, targets...), "--keep-going")...) != 0 {
			failed = c.unwrittenOf(x, env, targets)
		}
	}
	for _, f := range writing {
		if f.merged && !failed[f.path] {
			fmt.Fprintln(x.Out(), "Merged both sides' edits into "+f.path)
		}
	}
}

// madeDirectory reports whether target, a directory of the state repo's that
// was absent before, has been made since, as writing one of this Mac's own
// files in it does. chezmoi then changes only its mode.
func madeDirectory(target, before string) bool {
	if before != "absent" || !paths.IsDir(target) {
		return false
	}
	source, status := run.Output("chezmoi", "source-path", target)
	return status == 0 && paths.IsDir(source)
}

// unwrittenOf records as failed, and returns, those of targets that a chezmoi
// apply which failed did not write.
func (c *Component) unwrittenOf(x component.Executor, env *component.Env, targets []string) map[string]bool {
	failed := map[string]bool{}
	managed, err := managedTargets(env)
	for _, target := range targets {
		if err == nil && !managed[target] && stateOf(target) == "absent" || upToDate(env, target) {
			continue
		}
		failed[target] = true
		x.Failed(apps.FileStep(env, target), "it failed")
	}
	if len(failed) == 0 {
		x.Failed(apps.FilesStep, "it failed on at least one of "+strings.Join(targets, ", "))
	}
	return failed
}

// RunScripts runs each of targets, chezmoi's scripts, as a step of its own,
// with prefix before its name.
func (c *Component) RunScripts(x component.Executor, env *component.Env, prefix string, targets []string) {
	for _, target := range targets {
		if c.configFailed {
			x.NotRun(apps.FileStep(env, target))
			continue
		}
		x.LoggedStep(prefix+component.Tilde(env.Home, target), "chezmoi", "apply", "--force", target)
	}
}
