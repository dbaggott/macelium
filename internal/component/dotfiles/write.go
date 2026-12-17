package dotfiles

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// WriteFiles brings this Mac's files in line with the state repo and this
// Mac's records, wherever their contents came from. It writes a target only
// when nothing of this Mac's is lost: it matched the state repo when the last
// Check ran, or replacing it was agreed to (Replaces), and it was not edited
// since. Any other difference is left for the next diff. Before it changes or
// removes what is at a path, it saves a copy (component.Executor's History).

// absent is the state of a target that is not on this Mac.
const absent = "absent"

// fileState is the state of a regular file with mode that holds data.
func fileState(mode os.FileMode, data []byte) string {
	return fmt.Sprintf("file %o %s", mode.Perm(), hashOf(data))
}

// stateOf returns what is at path, to compare with what is there later: a
// file's mode and contents, where a symlink leads (along with the mode and
// contents of the file it leads to when that is a regular file), or that it is
// a directory or absent.
func stateOf(path string) string {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return absent
	case err != nil:
		return err.Error()
	case info.Mode()&os.ModeSymlink != 0:
		if ft, ferr := readFileTarget(path); ferr == nil {
			return ft.state()
		}
		to, _ := os.Readlink(path)
		return "symlink " + to
	case !info.Mode().IsRegular():
		return info.Mode().Type().String()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err.Error()
	}
	return fileState(info.Mode(), data)
}

// asShown reports whether target is still what the last full Check read.
func (c *Component) asShown(target string) bool { return stateOf(target) == c.snapshot[target] }

// readShown returns the contents of target, a regular file or symlink leading
// to one, when they, its mode, and any link destination are what the last
// full Check read, from one read, so that a write between a check and a read
// can't get through; else why not (editedSince). Its error is a file opened as
// shown that can't be read.
func (c *Component) readShown(target string) (data []byte, why string, err error) {
	snapshot := c.snapshot[target]
	openPath := target
	var expectedLink string
	if dest, ok := stateLinkDest(snapshot); ok {
		if _, hasFile := stateFileSuffix(snapshot); !hasFile {
			return nil, editedSince, nil
		}
		to, err := os.Readlink(target)
		if err != nil || to != dest {
			return nil, editedSince, nil
		}
		real, err := filepath.EvalSymlinks(target)
		if err != nil {
			return nil, editedSince, nil
		}
		expectedLink, openPath = dest, real
	}
	// Not through a symlink, and not waiting on a pipe. What was shown is a
	// file that could be read, so a path that can't be opened as one changed.
	f, err := os.OpenFile(openPath, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, editedSince, nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, editedSince, nil
	}
	if data, err = io.ReadAll(f); err != nil {
		return nil, "", err
	}
	if expectedLink != "" {
		if to, err := os.Readlink(target); err != nil || to != expectedLink || symlinkFileState(to, info.Mode(), data) != snapshot {
			return nil, editedSince, nil
		}
		return data, "", nil
	}
	if fileState(info.Mode(), data) != snapshot {
		return nil, editedSince, nil
	}
	return data, "", nil
}

// isFolder reports whether path is a directory, which a symlink to one is not.
func isFolder(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// edited reports whether target changed since the last full Check. A directory
// has no contents of its own, so one the state repo has too is not edited.
func (c *Component) edited(target string) bool {
	before, ok := c.snapshot[target]
	if !ok {
		before = absent
	}
	now := stateOf(target)
	return now != before && ((now != absent && !isFolder(target)) || !repoHasDirectory(target))
}

// repoHasDirectory reports whether target is a directory in the state repo.
func repoHasDirectory(target string) bool {
	source, status := chezmoi.SourcePath(target)
	return status == 0 && paths.IsDir(source)
}

// repoUnchanged reports whether the state repo's version of target, which
// matched it, is still what the last full Check read on this Mac.
func (c *Component) repoUnchanged(target string) bool {
	out, _, status := chezmoi.Cat(target)
	if status != 0 {
		return false
	}
	before := c.snapshot[target]
	if dest, ok := stateLinkDest(before); ok && dest == strings.TrimRight(string(out), "\n") {
		return true
	}
	fs, ok := stateFileSuffix(before)
	return ok && strings.HasSuffix(fs, " "+hashOf(out))
}

// chezmoi's filters for its scripts, and for everything else.
const (
	onlyScripts = "--include=scripts"
	onlyFiles   = "--exclude=scripts"
)

// Managed returns the files chezmoi manages, as absolute paths.
func Managed(env *component.Env) ([]string, error) { return managedTargets(env, onlyFiles) }

// Manages reports whether chezmoi manages target, so that the state repo has it.
func Manages(target string) bool {
	_, status := chezmoi.SourcePath(target)
	return status == 0
}

// Seeded reports whether chezmoi only creates target, which it manages, when it
// is missing, and leaves what it holds to this Mac.
func Seeded(target string) bool {
	source, status := chezmoi.SourcePath(target)
	return status == 0 && strings.HasPrefix(filepath.Base(source), "create_")
}

// managedTargets returns the targets chezmoi manages that filter names, as
// absolute paths, what it is to delete among them while that exists.
func managedTargets(env *component.Env, filter string) ([]string, error) {
	out, errs, status := chezmoi.Managed(filter)
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi managed", errs, status))
	}
	var managed []string
	for _, line := range strings.Split(out, "\n") {
		if line != "" {
			managed = append(managed, filepath.Join(env.Home, line))
		}
	}
	return managed, nil
}

// statuses returns chezmoi status's code for each of targets that differs, in
// order as chezmoi would write or run them, and why chezmoi can't tell for any
// one of them. A failure no one target accounts for, which keeps chezmoi from
// telling for every target not in failed, is shared instead.
func statuses(env *component.Env, filter string, targets []string) (order []string, codes, failed map[string]string, shared string) {
	codes, failed = map[string]string{}, map[string]string{}
	if len(targets) == 0 {
		return nil, codes, failed, ""
	}
	out, _, status := chezmoi.Status(filter)
	if status != 0 {
		// One template that fails has chezmoi list nothing.
		findFailing(filter, targets, failed)
		if shared = sharedBy(targets, failed); shared != "" {
			return nil, codes, map[string]string{}, shared
		}
		rest := slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return failed[target] != "" })
		out = ""
		if len(rest) > 0 {
			var errs string
			out, errs, status = chezmoi.Status(append([]string{filter, "--recursive=false"}, rest...)...)
			if status != 0 {
				// No one target reproduces this failure, so chezmoi can't tell
				// for any of them, whatever it printed.
				return nil, codes, failed, run.Failure("chezmoi status", errs, status)
			}
		}
	}
	lines, _, err := differingStatusLines(env.Home, "", out, targets)
	if err != nil {
		return nil, codes, failed, err.Error()
	}
	for _, line := range lines {
		target := filepath.Join(env.Home, line[3:])
		order, codes[target] = append(order, target), line[:2]
	}
	return order, codes, failed, ""
}

// sharedBy returns the failure every one of targets failed with, such as a
// config chezmoi can't read, or "" when they don't all fail alike. One target's
// failure is its own, as chezmoi's error for a template names it.
func sharedBy(targets []string, failed map[string]string) string {
	if len(targets) < 2 {
		return ""
	}
	for _, target := range targets {
		if failed[target] != failed[targets[0]] {
			return ""
		}
	}
	return failed[targets[0]]
}

// findFailing adds to failed each of targets that chezmoi status fails on, and
// why, halving the targets until each is found.
func findFailing(filter string, targets []string, failed map[string]string) {
	if len(targets) == 0 {
		return
	}
	_, errs, status := chezmoi.Status(append([]string{filter, "--recursive=false"}, targets...)...)
	switch {
	case status == 0:
	case len(targets) == 1:
		failed[targets[0]] = run.Failure("chezmoi status", errs, status)
	default:
		half := len(targets) / 2
		findFailing(filter, targets[:half], failed)
		findFailing(filter, targets[half:], failed)
	}
}

// Replaces reports whether d agrees to replace its target on this Mac. Saving
// this Mac's version in the state repo does not: an app's adopt can take only
// part of a file. Adding a file does, since what is added can differ from it.
func Replaces(d component.Decision) bool {
	if d.Target == "" || d.Kind == component.Pending {
		return false
	}
	return d.Restores() || d.Outcome.Repo == component.RepoMerged || d.Component == name && (d.Outcome.Mac == component.MacLocal || adds(d))
}

// Replaces reports whether d agrees to replace its target on this Mac,
// including sharing a dotfile that was a symlink when the last full Check ran.
func (c *Component) Replaces(d component.Decision) bool {
	if Replaces(d) {
		return true
	}
	_, hasLink := stateLinkDest(c.snapshot[d.Target])
	return d.Component == name && d.Outcome.Repo == component.RepoMacVersion && d.Outcome.Mac == component.MacFollow && hasLink
}

// adds reports whether d adds its file to the state repo, or adds a dropped
// one back.
func adds(d component.Decision) bool {
	return (isNew(d.Item) || isDropped(d.Item)) && d.Outcome.Repo == component.RepoMacVersion && d.Outcome.Mac == component.MacFollow
}

// editedSince is why a file changed since the last full Check is not written.
const editedSince = "it was edited while resolve ran, so it is left as it is"

// failure is a target that has something to write to it, and why it was not.
type failure struct{ target, why string }

// withheld is a failure of chezmoi status that no one target accounts for, and
// the decided targets it keeps from being written, which are not run.
type withheld struct {
	why     string
	targets []string
}

// effect is what writing a target does to what this Mac has at it.
type effect int

const (
	// recordOnly changes nothing this Mac has, but has chezmoi record the
	// target as written. A folder that stays one is this too, since it has no
	// contents of its own.
	recordOnly effect = iota
	create
	replace
	remove
)

// write is a target to write, and what that does.
type write struct {
	target string
	effect effect
	// dropped is a file chezmoi no longer manages, which macelium deletes.
	dropped bool
	// asked is a write the user chose in this run.
	asked bool
}

// changes reports whether w changes or removes what this Mac has at its
// target, which is saved first.
func (w write) changes() bool { return w.effect == replace || w.effect == remove }

// change returns what w does, for the run's record, or false when it changes
// nothing this Mac has.
func (w write) change() (history.Change, bool) {
	effect, ok := map[effect]history.Effect{create: history.Create, replace: history.Replace, remove: history.Remove}[w.effect]
	why := history.Followed
	if w.asked {
		why = history.Asked
	}
	return history.Change{Path: w.target, Effect: effect, By: name, Why: why}, ok
}

// Plan is what writing the files does, a write per target.
type Plan []write

// Targets returns the targets for chezmoi to write.
func (p Plan) Targets() []string {
	var targets []string
	for _, w := range p {
		if !w.dropped {
			targets = append(targets, w.target)
		}
	}
	return targets
}

// ToWrite returns what writing the files does, given the decisions that
// replace theirs, the targets that can't be written, and what a failure of
// chezmoi status no one target accounts for holds back.
func (c *Component) ToWrite(env *component.Env, replacing []component.Decision) (plan Plan, failed []failure, held withheld, err error) {
	ignores, err := ignoring(env)
	if err != nil {
		return nil, nil, held, err
	}
	managed, err := managedTargets(env, onlyFiles)
	if err != nil {
		return nil, nil, held, err
	}
	manages := map[string]bool{}
	var agreed []string
	for _, d := range replacing {
		if _, ok := c.dropped[d.Target]; ok && d.Outcome.Repo != component.RepoMacVersion {
			switch {
			case stateOf(d.Target) == absent:
			case !c.asShown(d.Target):
				failed = append(failed, failure{d.Target, editedSince})
			default:
				plan = append(plan, write{d.Target, remove, true, true})
			}
			continue
		}
		agreed = append(agreed, d.Target)
		if adds(d) {
			agreed = append(agreed, c.newFiles[d.Target].targets...)
		}
	}
	candidates := slices.Clone(agreed)
	for _, target := range managed {
		manages[target] = true
		if !ignores(target) && !env.NeverShared.Has(target) && !c.differed[target] && !slices.Contains(agreed, target) {
			candidates = append(candidates, target)
		}
	}
	_, codes, unknown, shared := statuses(env, onlyFiles, candidates)
	held.why = shared
	for _, target := range candidates {
		isAgreed := slices.Contains(agreed, target)
		code, differs := codes[target]
		ft, ftErr := readFileTarget(target)
		isLinkedFile := ftErr == nil && ft.isLink && !isSymlinkSource(target)
		switch {
		case slices.Contains(plan.Targets(), target):
		case !manages[target]:
			// chezmoi no longer manages what it was to delete, once it is gone.
			if paths.Exists(target) || c.snapshot[target] == absent {
				failed = append(failed, failure{target, "chezmoi no longer manages it, so it is left as it is"})
			}
		case unknown[target] != "":
			failed = append(failed, failure{target, unknown[target]})
		case shared != "":
			// What chezmoi would write is unknown, so nothing is.
			if isAgreed {
				held.targets = append(held.targets, target)
			}
		case !differs:
			// chezmoi apply changes nothing, but has chezmoi record it as
			// written, without which its next change in the state repo reads as
			// a conflict with this Mac's own file. A linked target decided here
			// is replaced with a regular file (saved in history first); an
			// undecided one is left alone.
			switch {
			case isAgreed && isLinkedFile:
				if c.unsaved[target] || c.edited(target) {
					failed = append(failed, failure{target, editedSince})
				} else {
					plan = append(plan, write{target: target, effect: replace, asked: true})
				}
			case isAgreed || !c.matched[target] && !isLinkedFile:
				plan = append(plan, write{target: target, effect: recordOnly})
			}
		case !isAgreed && (isLinkedFile || !c.matched[target] && stateOf(target) != absent || code[1] == 'D' || isFolder(target) && !repoHasDirectory(target)):
			// This Mac's own version, a symlink, or a deletion, that no one was asked about.
		case c.unsaved[target] || c.edited(target):
			if isAgreed || !c.repoUnchanged(target) {
				failed = append(failed, failure{target, editedSince})
			}
		default:
			plan = append(plan, write{target: target, effect: effectOf(target, code), asked: isAgreed})
		}
	}
	// chezmoi fails on a file whose directory is neither there nor named, and
	// gives one made since the last Check its mode only when it is named.
	for _, target := range plan.Targets() {
		for dir := filepath.Dir(target); strings.HasPrefix(dir, env.Home+"/"); dir = filepath.Dir(dir) {
			write := stateOf(dir) == absent || c.withFiles[dir] && isFolder(dir)
			if write && manages[dir] && !slices.Contains(plan.Targets(), dir) {
				plan = append(plan, writeOf(dir))
			}
		}
	}
	return plan, failed, held, nil
}

// effectOf returns what writing target does, given chezmoi status's code for it.
func effectOf(target, code string) effect {
	switch {
	case stateOf(target) == absent:
		return create
	case code[1] == 'D':
		return remove
	case isFolder(target) && repoHasDirectory(target):
		return recordOnly
	}
	return replace
}

// writeOf returns the write of a directory that is absent or stays one.
func writeOf(dir string) write {
	if stateOf(dir) == absent {
		return write{target: dir, effect: create}
	}
	return write{target: dir, effect: recordOnly}
}

// WriteFiles carries out the plan ToWrite returns: it saves what each write
// changes or removes (component.Executor's History), deletes the files no
// longer tracked, then has chezmoi write the rest. It returns, by path, those
// that have something to write to them and were not written, each recorded as
// failed. What can't be saved is left as it is.
func (c *Component) WriteFiles(x component.Executor, env *component.Env, replacing []component.Decision) map[string]bool {
	unwritten := map[string]bool{}
	plan, failed, held, err := c.ToWrite(env, replacing)
	if err != nil {
		x.FailedStep(filesStep, err.Error())
		// Which of the rest have something to write to them is unknown.
		unwritten[env.Home] = true
		for _, d := range replacing {
			x.NotRun(FileStep(env, d.Target))
			unwritten[d.Target] = true
		}
		return unwritten
	}
	var saving []string
	var changes []history.Change
	// The symlinks to be replaced or removed, as they are: chezmoi writes a
	// target inside one it failed to replace through it, over a file elsewhere.
	links := map[string]string{}
	for _, w := range plan {
		if change, ok := w.change(); ok {
			changes = append(changes, change)
		}
		if w.changes() {
			saving = append(saving, w.target)
			if state := stateOf(w.target); strings.HasPrefix(state, "symlink ") {
				links[w.target] = state
			}
		}
	}
	unsaved := x.History().Save(changes...)
	// Dropped files inside what is replaced or removed go with it:
	// deleted on their own, through a symlink, they could be files elsewhere.
	var goWithOuter []string
	plan = slices.DeleteFunc(plan, func(w write) bool {
		why := ""
		switch err := unsaved.Why(w.target); {
		case err != nil:
			why = "no copy of it could be saved, so it is left as it is: " + err.Error()
		// Checked after the copy, so the copy is what was shown, and an edit made
		// while copies were saved is not overwritten.
		case w.changes() && c.edited(w.target), w.effect == create && stateOf(w.target) != absent:
			why = editedSince
		case w.dropped && outerOf(saving, w.target) != "":
			goWithOuter = append(goWithOuter, w.target)
			return true
		default:
			return false
		}
		failed = append(failed, failure{w.target, why})
		return true
	})
	fail := func(f failure) {
		x.FailedStep(c.stepOf(env, f.target), f.why)
		x.History().Left(f.target, f.why)
		unwritten[f.target] = true
	}
	if held.why != "" {
		x.FailedStep(filesStep, held.why)
		// Which of the rest have something to write to them is unknown.
		unwritten[env.Home] = true
		for _, target := range held.targets {
			x.NotRun(FileStep(env, target))
			unwritten[target] = true
		}
	}
	for _, f := range failed {
		fail(f)
	}
	var removing []string
	for _, w := range plan {
		if w.dropped {
			removing = append(removing, w.target)
		}
	}
	for _, f := range removeDropped(x, env, removing) {
		fail(f)
	}
	targets := plan.Targets()
	if len(targets) > 0 {
		x.UI().Step(filesStep)
	}
	inner := slices.DeleteFunc(slices.Clone(targets), func(target string) bool {
		outer := outerOf(slices.Collect(maps.Keys(links)), target)
		return outer == ""
	})
	if len(inner) > 0 {
		outer := slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return links[target] == "" })
		c.apply(x, env, outer, unwritten)
		targets = slices.DeleteFunc(targets, func(target string) bool {
			if links[target] != "" {
				return true
			}
			if link := outerOf(slices.Collect(maps.Keys(links)), target); link != "" && stateOf(link) == links[link] {
				x.FailedStep(FileStep(env, target), leftWith(env, link))
				x.History().Left(target, leftWith(env, link))
				unwritten[target] = true
				return true
			}
			return false
		})
	}
	c.apply(x, env, targets, unwritten)
	for _, target := range goWithOuter {
		if stateOf(target) != absent {
			fail(failure{target, leftWith(env, outerOf(saving, target))})
		}
	}
	return unwritten
}

// outerOf returns the path among paths that holds path, other than path
// itself, or "".
func outerOf(paths []string, path string) string {
	for _, outer := range paths {
		if outer != path && within([]string{outer}, path) {
			return outer
		}
	}
	return ""
}

// leftWith is why a target inside outer, which is left as it is, is too.
func leftWith(env *component.Env, outer string) string {
	return "it is inside " + component.Tilde(env.Home, outer) + ", which is left as it is, so it is too"
}

// apply has chezmoi write targets, adding those it did not to unwritten, each
// recorded as failed.
func (c *Component) apply(x component.Executor, env *component.Env, targets []string, unwritten map[string]bool) {
	if len(targets) == 0 {
		return
	}
	// Not recursive: what a directory holds can be skipped or ignored.
	if chezmoi.Apply(x.Interactive, append(append([]string{"--force", "--recursive=false"}, targets...), "--keep-going")...) == 0 {
		return
	}
	if managed, err := managedTargets(env, onlyFiles); err == nil {
		// What it deleted, it no longer manages.
		targets = slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return !slices.Contains(managed, target) })
	}
	_, codes, unknown, shared := statuses(env, onlyFiles, targets)
	shown := false
	for _, target := range targets {
		if codes[target] != "" || unknown[target] != "" || shared != "" {
			x.Failed(FileStep(env, target), "it failed")
			x.History().Left(target, "chezmoi apply failed")
			unwritten[target], shown = true, true
		}
	}
	if !shown {
		x.Failed(filesStep, "it failed, though every file is as it should be")
	}
}

// stepOf names the step that writes target, or removes it when it is a dropped
// file not added back.
func (c *Component) stepOf(env *component.Env, target string) string {
	if _, ok := c.dropped[target]; ok && !Manages(target) {
		return "Remove " + component.Tilde(env.Home, target)
	}
	return FileStep(env, target)
}

// filesStep is the step that writes the files.
const filesStep = "chezmoi apply"

// FileStep names the writing of the file at path, among what failed or was not
// run.
func FileStep(env *component.Env, path string) string {
	return filesStep + " " + component.Tilde(env.Home, path)
}

// RunScripts runs each of chezmoi's scripts that is pending, as a step of its
// own, but for those the last Check found that decisions do not run. A script
// whose status chezmoi can't tell is not run. It returns, by path, those that
// failed and were not pending then, which the state repo's new commit made so,
// or the home directory when chezmoi can't list them or tell for every one.
func (c *Component) RunScripts(x component.Executor, env *component.Env, decisions []component.Decision) map[string]bool {
	failed := map[string]bool{}
	scripts, err := managedTargets(env, onlyScripts)
	if err != nil {
		x.FailedStep(scriptsStep, err.Error())
		return map[string]bool{env.Home: true}
	}
	pending, _, unknown, shared := statuses(env, onlyScripts, scripts)
	// A script the last Check found pending that decisions do not run is left
	// as it is, whatever chezmoi says of it now.
	left := func(script string) bool {
		return c.differed[script] && !slices.ContainsFunc(decisions, func(d component.Decision) bool { return d.Run && d.Target == script })
	}
	reported := false
	for _, script := range scripts {
		switch {
		case left(script):
		case unknown[script] != "":
			x.FailedStep(component.Tilde(env.Home, script), unknown[script])
			if !c.differed[script] {
				failed[script] = true
			}
		case shared != "":
			if !reported {
				x.FailedStep(scriptsStep, shared)
				failed[env.Home], reported = true, true
			}
			if c.differed[script] {
				// Chosen to run, so not run for the failure.
				x.NotRun(component.Tilde(env.Home, script))
			}
		}
	}
	for _, script := range pending {
		if left(script) {
			continue
		}
		if chezmoi.Apply(logged(x, component.Tilde(env.Home, script)), "--force", script) != 0 && !c.differed[script] {
			failed[script] = true
		}
	}
	return failed
}

// scriptsStep is the step that finds which of chezmoi's scripts to run.
const scriptsStep = "chezmoi's scripts"

// ConfigStale reports whether chezmoi's config was rendered from an older
// config template, as chezmoi status warns even when it then fails.
func ConfigStale() bool {
	out, errs, _ := chezmoi.Status(onlyScripts)
	return slices.ContainsFunc(strings.Split(out+"\n"+errs, "\n"), warnsOfStaleConfig)
}

// warnsOfStaleConfig reports whether a line chezmoi printed is its warning of
// a config rendered from an older template, which newer versions of it start
// with their name.
func warnsOfStaleConfig(line string) bool {
	return strings.HasPrefix(strings.TrimPrefix(line, "chezmoi: "), "warning: config file template has changed")
}

// LeaveConfig keeps a stale config out of what later Checks find.
func (c *Component) LeaveConfig() { c.configLeft = true }

// logged returns a chezmoi.Runner that runs its command through x as the step
// named step.
func logged(x component.Executor, step string) chezmoi.Runner {
	return func(name string, args ...string) int {
		return x.LoggedStep(step, append([]string{name}, args...)...)
	}
}
