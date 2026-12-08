// Package dotfiles is the component for the files chezmoi manages from the
// state repo.
package dotfiles

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoistate"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

const name = "dotfiles"

// Status lines are two state columns and a path relative to the home
// directory.
var statusLine = regexp.MustCompile(`^[ ADMR]{2} `)

type Component struct {
	chezmoi component.Check
	// Whether chezmoi's config was rendered from an older config template,
	// and the diff of the targets chezmoi status lists, by target (Diffs).
	configStale bool
	diffs       map[string]gitdiff.File
	// Whether chezmoi status listed a target an app lists, whose item is
	// the app's.
	appTargets bool
	// What chezmoi recorded of each target it wrote, and the contents hash
	// of each, by path, once read, whether each target asked about is edited
	// on both sides, and the sides of those that can be compared (Sides).
	stateRead bool
	stateErr  error
	recorded  map[string]chezmoistate.Entry
	written   map[string]string
	both      map[string]bool
	sides     map[string]Sides
	// The targets on this Mac that chezmoi never wrote, which differ from
	// the state repo's.
	unwritten map[string]bool
	// What Record and Merge left FinishAdopting to write, by target.
	moved  map[string]movedLines
	merged map[string]mergedFile
	// The files the state repo lacks, and what each .zshrc or .gitconfig that
	// chezmoi never wrote has to keep, by target, once a full Check read them,
	// and whether this Mac ignores any file.
	newFiles map[string]NewFile
	taking   map[string]Taking
	ignores  bool
}

var (
	_ component.Restorer  = (*Component)(nil)
	_ component.Adopter   = (*Component)(nil)
	_ component.Recorder  = (*Component)(nil)
	_ component.Describer = (*Component)(nil)
	_ component.Merger    = (*Component)(nil)
)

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

// inspect returns the item of a status line, whose target's source is under
// the directory source, and this Mac's and the state repo's entries for it.
// Only a file edited on this Mac that chezmoi apply would change, MM, can be
// adopted, and how depends on its source. Other codes are deletions, whose
// adoption has no clear meaning, or, for " M", a source changed in the repo
// that adopting would revert.
//
// A file chezmoi never wrote (unwritten) is this Mac's own, which chezmoi
// status cannot tell from one it wrote: " M" for one the state repo has
// another version of, adopted as MM is, and " D" for one it removes. Each
// is asked about alone, since restoring it loses this Mac's version.
func inspect(env *component.Env, line, source string, unwritten bool) (it component.Item, mac, repo component.Entry) {
	target := line[3:]
	kind, ok := kinds[line[1]]
	if !ok {
		kind = component.Modified
	}
	it = component.Item{
		Component: name, Kind: kind, Key: targetID(target),
		Current: lastWritten[line[0]], Declared: toApply[line[1]], Source: source,
		Summary: line, Target: filepath.Join(env.Home, target), Noun: component.File, LocalFile: localFile(target),
	}
	mac = component.Entry{
		ID: it.Key, Value: it.Current, Absent: line[1] == 'A', Drifted: true,
		Edited: unwritten || line[0] == 'M' || line[0] == 'A',
	}
	repo = component.Entry{ID: it.Key, Value: it.Declared, Deletes: line[1] == 'D'}
	if unwritten {
		it.Alone = true
		it.Destructive = line[1] == 'D'
	}
	if line[:2] != "MM" && (!unwritten || line[:2] != " M") {
		return it, mac, repo
	}
	// Output, not Capture: chezmoi warns on stderr, of a stale config say.
	out, status := run.Output("chezmoi", "source-path", filepath.Join(env.Home, target))
	if status != 0 || !inCheckout(env, out) {
		return it, mac, repo
	}
	it.Source = out
	// chezmoi re-add takes a file into a file's source only.
	if unwritten && (!regular(it.Target) || !regular(it.Source)) {
		return it, mac, repo
	}
	switch sourceKind(it.Source) {
	case plainFile:
		mac.CanShare = true
		_, mac.CanKeep = localLines(env, it)
	case editedFile:
		mac.CanShare = true
	}
	return it, mac, repo
}

// targetID is the ID and the item key of a target, given from the home
// directory.
func targetID(target string) string { return "dotfile:" + path.Join("~", target) }

func regular(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// staleConfigKey is the key of the item for a config rendered from an
// older template.
const staleConfigKey = "dotfile:chezmoi-config"

// staleConfig is the item for a config rendered from an older template.
// Its restore, chezmoi init, can ask the config template's questions, so
// restoring a whole section leaves it for resolve to ask about on its own.
func staleConfig(source string) component.Item {
	return component.Item{
		Component: name, Kind: component.Modified, Key: staleConfigKey,
		Current: "rendered from an older config template", Declared: "the config template as it is",
		Source:  source,
		Summary: "chezmoi's config is from an older config template (undecided: Restore runs `chezmoi init`, which can ask the template's questions)",
		Prompts: true,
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

// Check takes full to diff the targets chezmoi status lists. A target an
// app lists is the app's item, not one of these.
func (c *Component) Check(env *component.Env, full bool) {
	c.chezmoi = component.Check{Name: "chezmoi"}
	c.configStale, c.diffs, c.appTargets = false, nil, false
	c.stateRead, c.stateErr, c.recorded, c.written, c.both, c.sides = false, nil, nil, nil, nil, nil
	c.unwritten = map[string]bool{}
	c.newFiles, c.taking = map[string]NewFile{}, map[string]Taking{}
	ignoring, err := apps.IgnoredFiles(env)
	if err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	c.ignores = len(ignoring) > 0
	out, status := run.Capture(nil, "chezmoi", "status")
	if status != 0 {
		c.chezmoi.Fail(run.Failure("chezmoi status", out, status))
		return
	}
	removeSavedBases(env)
	// chezmoi status gives only what differs, and chezmoi dump, which renders
	// every file's contents, neither what chezmoi last wrote nor what it removes.
	managed, errs, status := run.Split("chezmoi", "managed", "--include=files,symlinks")
	if status != 0 {
		c.chezmoi.Fail(run.Failure("chezmoi managed", errs, status))
		return
	}
	// Of the warnings, only the config template's means the machine differs
	// from the repo: its config file was rendered from an older template.
	source := sourceDir(env.Repo)
	listed := apps.Targets(env)
	c.readState()
	var mac, repo component.Inventory
	var jobs []component.Job
	var shown []component.Shown
	differs := map[string]bool{}
	files := strings.Split(managed, "\n")
	// ignore sets how an entry's target is ignored, unless it is a directory,
	// whose record could not cover what it holds, and whether it is.
	ignore := func(target string, here, there *component.Entry) {
		info, err := os.Lstat(filepath.Join(env.Home, target))
		if err == nil && info.IsDir() || err != nil && !slices.Contains(files, target) {
			return
		}
		here.Ignore = ignored.Dotfile(target)
		there.Ignore = here.Ignore
		if ignoring[filepath.Join(env.Home, target)] {
			here.Exception = &component.Exception{As: component.AsIgnored}
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if statusLine.MatchString(line) {
			target := filepath.Join(env.Home, line[3:])
			differs[targetID(line[3:])] = true
			unwritten := chezmoistate.NeverWritten(c.recorded, line[:2], target)
			if unwritten && companions[line[3:]] != "" && !ignoring[target] && full && paths.IsFile(target) {
				t, err := readTaking(env, line[3:], line[1] == 'D')
				if err != nil {
					c.chezmoi.Fail(err.Error())
					return
				}
				c.taking[target] = t
			}
			if _, ok := listed[target]; ok {
				c.appTargets = true
				continue
			}
			// Without chezmoi's record, this Mac's own file would pass for
			// one to overwrite with the rest.
			if unwritten && c.stateErr != nil {
				c.chezmoi.Fail(c.stateErr.Error())
				return
			}
			if unwritten {
				c.unwritten[target] = true
			}
			it, here, there := inspect(env, line, source, unwritten)
			if it.Kind == component.Pending {
				jobs = append(jobs, component.Job{ID: it.Key, Name: line[3:]})
			} else {
				if here.CanShare && sourceKind(it.Source) == plainFile {
					here.CanMerge = c.compareSides(env, it)
				}
				ignore(line[3:], &here, &there)
				here.RepoEdited = line[:2] == " M" || line[:2] == "MM" && c.bothSides(target)
				mac, repo = append(mac, here), append(repo, there)
			}
			shown = append(shown, component.Shown{ID: it.Key, Item: it})
		}
		if strings.HasPrefix(line, "warning: config file template has changed") {
			c.configStale = true
		}
	}
	for _, target := range files {
		if id := targetID(target); target != "" && !differs[id] {
			const value = "as the source has it"
			here, there := component.Entry{ID: id, Value: value}, component.Entry{ID: id, Value: value}
			ignore(target, &here, &there)
			mac, repo = append(mac, here), append(repo, there)
		}
	}
	targets := len(shown)
	found, err := findNew(env, differs)
	if err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	for _, rel := range found {
		skip := ignoring[filepath.Join(env.Home, rel)]
		it, here, err := c.inspectNew(env, rel, full && !skip)
		if err != nil {
			c.chezmoi.Fail(err.Error())
			return
		}
		if skip {
			here.Exception = &component.Exception{As: component.AsIgnored}
		}
		mac = append(mac, here)
		shown = append(shown, component.Shown{ID: it.Key, Item: it})
	}
	if c.configStale {
		it := staleConfig(source)
		jobs = append(jobs, component.Job{ID: it.Key, Name: "chezmoi init"})
		shown = append(shown, component.Shown{ID: it.Key, Item: it})
	}
	c.chezmoi.Compare(mac, repo, jobs, shown)
	if full && (targets > 0 || c.appTargets) {
		if d, err := Diffs(env); err != nil {
			c.chezmoi.Fail(err.Error())
		} else {
			c.diffs = d
		}
	}
}

// FileDiffs returns the diff of each target the last full Check found, by
// its path on this Mac, and whether that Check settled them: it diffed
// them, or it failed, leaving none to show.
func (c *Component) FileDiffs() (map[string]gitdiff.File, bool) {
	if c.diffs == nil && c.chezmoi.Result == component.Error {
		return map[string]gitdiff.File{}, true
	}
	return c.diffs, c.diffs != nil
}

// Diff returns no sections: diff lists the files as resolve does.
func (c *Component) Diff(*component.Env) ([]component.Section, []string) {
	return nil, nil
}

// Restore regenerates a stale config with chezmoi init, then runs chezmoi
// apply over the targets items name: over every target when every item found
// is chosen, no target is an app's and no file is ignored, else naming only
// theirs. A file being added is not chosen here: FinishAdopting writes it.
// The scripts are left out of that, then each runs as a step of its own. A
// failure stops nothing after it, but for the config's, which the rest reads.
func (c *Component) Restore(x component.Executor, env *component.Env, decisions []component.Decision) error {
	var targets, scripts []component.Item
	stale := false
	for _, d := range decisions {
		item := d.Item
		switch {
		case item.Key == staleConfigKey:
			stale = true
		case item.Kind == component.Pending:
			scripts = append(scripts, item)
		default:
			targets = append(targets, item)
		}
	}
	if stale {
		x.UI().Step("chezmoi init")
		if x.Interactive("chezmoi", "init") != 0 {
			x.Failed(apps.FilesStep, "chezmoi init failed")
			for _, item := range append(targets, scripts...) {
				x.NotRun("chezmoi apply " + strings.TrimPrefix(item.Key, "dotfile:"))
			}
			return nil
		}
	}
	if len(targets) > 0 {
		args := []string{"apply", "--force"}
		if c.appTargets || c.ignores || len(targets)+len(scripts) < len(targetItems(c.chezmoi.Items)) {
			// A directory's item is the directory alone: what it holds that
			// differs has items of its own, which may be skipped.
			args = append(args, "--recursive=false")
			for _, item := range targets {
				args = append(args, targetPath(env, item))
			}
		} else {
			// Nor any script that the state repo's new commit made pending.
			args = append(args, "--exclude", "scripts")
		}
		x.UI().Step("chezmoi apply")
		if x.Interactive("chezmoi", append(args, "--keep-going")...) != 0 {
			x.Failed(apps.FilesStep, "it failed for at least one file")
		}
	}
	for _, item := range scripts {
		x.LoggedStep(strings.TrimPrefix(item.Key, "dotfile:"), "chezmoi", "apply", "--force", targetPath(env, item))
	}
	return nil
}

// targetItems returns the items that are files or scripts, all but a stale
// config.
func targetItems(items []component.Item) []component.Item {
	var out []component.Item
	for _, item := range items {
		if item.Key != staleConfigKey {
			out = append(out, item)
		}
	}
	return out
}

// targetPath returns the path of an item's target on this Mac.
func targetPath(env *component.Env, item component.Item) string {
	return filepath.Join(env.Home, strings.TrimPrefix(item.Key, "dotfile:~/"))
}
