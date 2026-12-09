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
	"sync"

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
	// The state (stateOf) of each target chezmoi managed as the last full Check
	// began, and of each file offered for the state repo as it was shown, to
	// tell whether it was edited since.
	snapshot map[string]string
	// Of the targets chezmoi managed then, those that matched the state repo,
	// and those that differed, scripts to run among them.
	matched, differed map[string]bool
	// The folders this Mac lacked then, which are written with any of their
	// files rather than asked about.
	withFiles map[string]bool
	// Why removableSources failed, or nil.
	removableErr error
	// The targets edited before the lines they were to lose were copied to
	// their .local files, which WriteFiles must leave.
	unsaved map[string]bool
	// Whether a stale config is left as it is (LeaveConfig).
	configLeft bool
	// The files the state repo lacks, and what each file with a .local file
	// that chezmoi never wrote has to keep, by target, once a full Check read them.
	newFiles map[string]NewFile
	taking   map[string]Taking
	// The files no longer tracked, by target, with what their screens show once
	// a full Check read them.
	untracked map[string]string
}

var (
	_ component.Adopter   = (*Component)(nil)
	_ component.Recorder  = (*Component)(nil)
	_ component.Describer = (*Component)(nil)
	_ component.Merger    = (*Component)(nil)
)

func New() component.Component { return &Component{} }

func (*Component) Name() string           { return name }
func (*Component) Stage() component.Stage { return component.Machine }
func (c *Component) Checks() []*component.Check {
	return []*component.Check{&c.chezmoi}
}

// Warnings warns that no file this Mac lacks can be removed from the state
// repo, when their sources could not be looked up.
func (c *Component) Warnings() []string {
	if c.removableErr == nil {
		return nil
	}
	return []string{"could not look up which files can be removed from the state repo, so resolve does not offer it: " + c.removableErr.Error()}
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
// adopted, and how depends on its source. One this Mac lacks can be removed
// from the state repo when removable, by target, has its source. For " M", the
// source changed in the repo, which adopting would revert.
//
// A file chezmoi never wrote (unwritten) is this Mac's own, which chezmoi
// status cannot tell from one it wrote: " M" for one the state repo has
// another version of, adopted as MM is, and " D" for one it removes. Each
// is asked about alone, since restoring it loses this Mac's version.
func inspect(env *component.Env, line, source string, unwritten bool, removable func() map[string]string) (it component.Item, mac, repo component.Entry) {
	target := line[3:]
	kind, ok := kinds[line[1]]
	if !ok {
		kind = component.Modified
	}
	it = component.Item{
		Component: name, Kind: kind, Key: targetID(target),
		Current: lastWritten[line[0]], Declared: toApply[line[1]], Source: source,
		Summary: line, Target: filepath.Join(env.Home, target), Noun: component.File, LocalFile: localOf(target).shown(),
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
	if mac.Absent {
		if from, ok := removable()[target]; ok {
			it.Source, repo.CanRemove = from, true
		}
		return it, mac, repo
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
// resolve offers chezmoi init, which brings it in line, before it compares
// anything, so only diff shows it.
func staleConfig(source string) component.Item {
	return component.Item{
		Component: name, Kind: component.Modified, Key: staleConfigKey,
		Current: "rendered from an older config template", Declared: "the config template as it is",
		Source:  source,
		Summary: "chezmoi's config is from an older config template (`macelium resolve` offers to run `chezmoi init`)",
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
	c.snapshot, c.untracked = map[string]string{}, map[string]string{}
	c.matched, c.differed, c.unsaved = map[string]bool{}, map[string]bool{}, map[string]bool{}
	c.withFiles, c.removableErr = map[string]bool{}, nil
	ignoring, err := apps.IgnoredFiles(env)
	if err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	var compared []string
	if full {
		// Before chezmoi status, so that an edit made in between shows as one.
		if compared, err = managedTargets(env, onlyFiles); err != nil {
			c.chezmoi.Fail(err.Error())
			return
		}
		for _, target := range compared {
			c.snapshot[target] = stateOf(target)
		}
	}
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
	removable := sync.OnceValue(func() (sources map[string]string) {
		sources, c.removableErr = removableSources(env)
		return sources
	})
	// A folder this Mac lacks is written with any of its files (ToWrite), and
	// goes from the state repo with the last of them, so they are what is asked
	// about.
	followsFiles := func(line string) bool {
		return line[1] == 'A' && slices.ContainsFunc(files, func(file string) bool { return strings.HasPrefix(file, line[3:]+"/") })
	}
	for _, line := range strings.Split(out, "\n") {
		if statusLine.MatchString(line) {
			target := filepath.Join(env.Home, line[3:])
			differs[targetID(line[3:])] = true
			c.differed[target] = true
			unwritten := chezmoistate.NeverWritten(c.recorded, line[:2], target)
			if unwritten && localOf(line[3:]).path != "" && !ignoring[target] && full && paths.IsFile(target) {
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
			if followsFiles(line) {
				c.withFiles[target] = true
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
			it, here, there := inspect(env, line, source, unwritten, removable)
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
		if warnsOfStaleConfig(line) && !c.configLeft {
			c.configStale = true
		}
	}
	for _, target := range compared {
		c.matched[target] = !c.differed[target]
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
	// What the checkout has says what is shared, and the catalog only where else
	// to look.
	var looked, retired []string
	if env.Repo != "" {
		list, err := ReadList(env.Repo)
		if err != nil {
			c.chezmoi.Fail(err.Error())
			return
		}
		for _, a := range BuiltIn() {
			looked = append(looked, a.Files...)
		}
		looked, retired = append(looked, list.Added()...), list.retired()
	}
	found, err := findUnmanaged(env, slices.Concat(looked, retired), differs, files)
	if err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	for _, rel := range found {
		skip := ignoring[filepath.Join(env.Home, rel)]
		if slices.Contains(retired, rel) {
			it, here, there, err := c.inspectUntracked(env, rel, full && !skip)
			if err != nil {
				c.chezmoi.Fail(err.Error())
				return
			}
			if skip {
				here.Exception = &component.Exception{As: component.AsIgnored}
			}
			mac, repo = append(mac, here), append(repo, there)
			shown = append(shown, component.Shown{ID: it.Key, Item: it})
			continue
		}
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

// targetPath returns the path of an item's target on this Mac.
func targetPath(env *component.Env, item component.Item) string {
	return filepath.Join(env.Home, homePath(item))
}

// homePath returns the path of an item's target from the home directory.
func homePath(item component.Item) string { return strings.TrimPrefix(item.Key, "dotfile:~/") }
