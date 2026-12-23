package dotfiles

import (
	"errors"
	"fmt"
	"io"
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
// file's mode and contents, where a symlink leads, or that it is a directory
// or absent.
func stateOf(path string) string {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return absent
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
	return fileState(info.Mode(), data)
}

// shownState is stateOf, but of a symlink leading to a regular file, other
// than one the state repo gives, also the mode and contents of that file,
// which are what its screen showed and what adopting it shares.
func (c *Component) shownState(target string) string {
	if !c.repoLinks[target] {
		if ft, err := readFileTarget(target); err == nil && ft.isLink() {
			return ft.state()
		}
	}
	return stateOf(target)
}

// asShown reports whether target is still what the last full Check read.
func (c *Component) asShown(target string) bool { return c.shownState(target) == c.snapshot[target] }

// readShown returns the contents of target, a regular file or a symlink
// leading to one, when they, its mode and where any link points are what the
// last full Check read, from one read, so that a write between a check and a
// read can't get through; else why not (editedSince). Its error is a file
// opened as shown that can't be read.
func (c *Component) readShown(target string) (data []byte, why string, err error) {
	shown := c.snapshot[target]
	open := target
	if isLinked(shown) {
		if open, err = filepath.EvalSymlinks(target); err != nil {
			return nil, editedSince, nil
		}
	}
	// Not through a symlink, and not waiting on a pipe. What was shown is a
	// file that could be read, so a path that can't be opened as one changed.
	f, err := os.OpenFile(open, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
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
	now := fileState(info.Mode(), data)
	if isLinked(shown) {
		to, err := os.Readlink(target)
		if err != nil {
			return nil, editedSince, nil
		}
		now = linkedState(to, info.Mode(), data)
	}
	if now != shown {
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
	now := c.shownState(target)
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
	return before == "symlink "+strings.TrimRight(string(out), "\n") || strings.HasPrefix(before, "file ") && strings.HasSuffix(before, " "+hashOf(out))
}

// chezmoi's filters for its scripts, and for everything else.
const (
	onlyScripts = "--include=scripts"
	onlyFiles   = "--exclude=scripts"
	// The targets of chezmoi symlink_ sources.
	onlySymlinks = "--include=symlinks"
)

// Managed returns the files chezmoi manages for this machine, as absolute paths.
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

// managedTargets returns the targets for this machine that filter names
// (managedHere), as absolute paths.
func managedTargets(env *component.Env, filter string) ([]string, error) {
	here, _, err := managedHere(env, filter)
	return inHome(env, here), err
}

// statuses returns chezmoi status's code for each of targets that differs, in
// order as chezmoi would write or run them, and why chezmoi can't tell for any
// one of them. A failure no one target accounts for, which keeps chezmoi from
// telling for every target not in failed, is shared instead.
func statuses(env *component.Env, filter string, targets []string) (order []string, codes, failed map[string]string, shared string) {
	codes, failed = map[string]string{}, map[string]string{}
	out, _, status := chezmoi.Status(targets, filter)
	if status != 0 {
		// One template that fails has chezmoi list nothing.
		findFailing(filter, targets, failed)
		if shared = sharedBy(targets, failed); shared != "" {
			return nil, codes, map[string]string{}, shared
		}
		rest := slices.DeleteFunc(slices.Clone(targets), func(target string) bool { return failed[target] != "" })
		var errs string
		out, errs, status = chezmoi.Status(rest, filter)
		if status != 0 {
			// No one target reproduces this failure, so chezmoi can't tell
			// for any of them, whatever it printed.
			return nil, codes, failed, run.Failure("chezmoi status", errs, status)
		}
	}
	for _, line := range inRunOrder(env, strings.Split(out, "\n")) {
		if !statusLine.MatchString(line) || line[1] == ' ' {
			continue
		}
		if target := filepath.Join(env.Home, line[3:]); slices.Contains(targets, target) {
			order, codes[target] = append(order, target), line[:2]
		}
	}
	return order, codes, failed, ""
}

// inRunOrder returns chezmoi status's lines with its scripts in the order
// chezmoi runs them: a before_ script first, and an after_ one last. Given
// targets, chezmoi status lists them by name.
func inRunOrder(env *component.Env, lines []string) []string {
	order := map[string]int{}
	for _, line := range lines {
		if statusLine.MatchString(line) && line[1] == 'R' {
			order[line] = 0
		}
	}
	if len(order) < 2 {
		return lines
	}
	for line := range order {
		source, _ := chezmoi.SourcePath(filepath.Join(env.Home, line[3:]))
		order[line] = scriptOrder(filepath.Base(source))
	}
	lines = slices.Clone(lines)
	slices.SortStableFunc(lines, func(a, b string) int { return order[a] - order[b] })
	return lines
}

// scriptOrder returns when chezmoi runs the script with a source's name: -1
// before it writes the files, 1 after, or 0 as it does.
func scriptOrder(source string) int {
	name := strings.TrimPrefix(source, "run_")
	name = strings.TrimPrefix(strings.TrimPrefix(name, "once_"), "onchange_")
	switch {
	case strings.HasPrefix(name, "before_"):
		return -1
	case strings.HasPrefix(name, "after_"):
		return 1
	}
	return 0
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
	_, errs, status := chezmoi.Status(targets, filter)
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

// Replaces is the package's Replaces, which also agrees to adopt a target
// that was a symlink to a file when the last full Check read it, by sharing
// this Mac's version of it.
func (c *Component) Replaces(d component.Decision) bool {
	shares := d.Component == name && d.Outcome.Repo == component.RepoMacVersion && d.Outcome.Mac == component.MacFollow
	return Replaces(d) || shares && isLinked(c.snapshot[d.Target])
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
	// adopt puts a copy of the folder a symlink leads to in its place
	// (adoptFolder).
	adopt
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
func (w write) changes() bool { return w.effect == replace || w.effect == remove || w.effect == adopt }

// change returns what w does, for the run's record, or false when it changes
// nothing this Mac has.
func (w write) change() (history.Change, bool) {
	effect, ok := map[effect]history.Effect{create: history.Create, replace: history.Replace, remove: history.Remove, adopt: history.Replace}[w.effect]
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
		if !w.dropped && w.effect != adopt {
			targets = append(targets, w.target)
		}
	}
	return targets
}

// ToWrite returns what writing the files does, given the decisions that
// replace theirs, the targets that can't be written, and what a failure of
// chezmoi status no one target accounts for holds back. Nothing is written
// under a linked folder (linkedFolder) that is not adopted first.
func (c *Component) ToWrite(env *component.Env, replacing []component.Decision) (plan Plan, failed []failure, held withheld, err error) {
	ignores, err := ignoring(env)
	if err != nil {
		return nil, nil, held, err
	}
	managed, err := managedTargets(env, onlyFiles)
	if err != nil {
		return nil, nil, held, err
	}
	rules, err := readOSRules(env)
	if err != nil {
		return nil, nil, held, err
	}
	manages := map[string]bool{}
	var agreed []string
	adopting := map[string]bool{}
	for _, d := range replacing {
		if adoptsFolder(d) {
			plan = append(plan, write{target: d.Target, effect: adopt, asked: true})
			adopting[d.Target] = true
			continue
		}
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
	_, codes, unknown, shared := statuses(env, onlyFiles, slices.DeleteFunc(slices.Clone(candidates), func(target string) bool { return !manages[target] }))
	held.why = shared
	for _, target := range candidates {
		isAgreed := slices.Contains(agreed, target)
		code, differs := codes[target]
		switch {
		case slices.ContainsFunc(plan, func(w write) bool { return w.target == target }):
		case rules.forOtherOS(strings.TrimPrefix(target, env.Home+"/")):
			// The contract this run raised says so of its name.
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
			// a conflict with this Mac's own file.
			if isAgreed || !c.matched[target] {
				plan = append(plan, write{target: target, effect: recordOnly})
			}
		case !isAgreed && (!c.matched[target] && stateOf(target) != absent || code[1] == 'D' || isFolder(target) && !repoHasDirectory(target)):
			// This Mac's own version, or a deletion, that no one was asked about.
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
	plan = slices.DeleteFunc(plan, func(w write) bool {
		for _, dir := range c.foldersOn(env.Home, w.target) {
			if !adopting[dir] {
				if w.asked {
					failed = append(failed, failure{w.target, leftWith(env, dir)})
				}
				return true
			}
		}
		return false
	})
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
	for _, w := range plan {
		if change, ok := w.change(); ok {
			changes = append(changes, change)
		}
		// An adopted folder's copy keeps what is in it.
		if w.changes() && w.effect != adopt {
			saving = append(saving, w.target)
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
		// while copies were saved is not overwritten. A folder to adopt is
		// checked as it is adopted.
		case w.changes() && w.effect != adopt && c.edited(w.target), w.effect == create && stateOf(w.target) != absent:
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
	// Outer folders first, and nothing under a folder that is still a link,
	// whatever Check saw there: one that failed to be adopted, or that became
	// a link while resolve ran.
	slices.SortStableFunc(plan, func(a, b write) int { return strings.Count(a.target, "/") - strings.Count(b.target, "/") })
	under := func(w write) bool {
		dirs := c.foldersOn(env.Home, w.target)
		if len(dirs) == 0 {
			return false
		}
		if w.asked {
			fail(failure{w.target, leftWith(env, dirs[0])})
		} else {
			x.History().Left(w.target, leftWith(env, dirs[0]))
		}
		return true
	}
	// Each adopted folder is copied with the outermost one it is adopted with.
	var adopting []string
	for _, w := range plan {
		if w.effect == adopt {
			adopting = append(adopting, w.target)
		}
	}
	for _, w := range plan {
		if w.effect != adopt || outerOf(adopting, w.target) != "" {
			continue
		}
		var nested []string
		for _, n := range adopting {
			if outerOf([]string{w.target}, n) != "" {
				nested = append(nested, n)
			}
		}
		if under(w) {
			for _, n := range nested {
				fail(failure{n, leftWith(env, w.target)})
			}
			continue
		}
		x.UI().Step("Adopting " + component.Tilde(env.Home, w.target))
		why, left := c.adoptFolders(env, w.target, nested)
		if why != "" {
			fail(failure{w.target, why})
		}
		for _, n := range nested {
			switch {
			case why != "":
				fail(failure{n, leftWith(env, w.target)})
			case left[n] != "":
				fail(failure{n, left[n]})
			}
		}
	}
	plan = slices.DeleteFunc(plan, func(w write) bool { return w.effect == adopt || under(w) })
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
	if chezmoi.Apply(x.Interactive, targets, "--force", "--keep-going") == 0 {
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
	if _, ok := c.folderLinks[target]; ok {
		return "Adopt " + component.Tilde(env.Home, target)
	}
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
		if chezmoi.Apply(logged(x, component.Tilde(env.Home, script)), []string{script}, "--force") != 0 && !c.differed[script] {
			failed[script] = true
		}
	}
	return failed
}

// scriptsStep is the step that finds which of chezmoi's scripts to run.
const scriptsStep = "chezmoi's scripts"

// ConfigStale reports whether chezmoi's config was rendered from an older
// config template, as chezmoi status warns, asked to compare nothing of the
// targets it is given, so that it renders none.
func ConfigStale(env *component.Env) bool {
	here, _, err := managedHere(env)
	if err != nil {
		return false
	}
	out, errs, _ := chezmoi.Status(inHome(env, here), "--include=none")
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
