// Package dotfiles is the component for the files chezmoi manages from the
// state repo.
package dotfiles

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/syncrecord"
	"github.com/dbaggott/macelium/internal/wording"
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
	// The sync record the last Check read, whether each target asked about is
	// edited on both sides, and the sides of those that can be compared
	// (Sides).
	record *syncrecord.Record
	repo   map[string]repoState
	sides  map[string]Sides
	// The targets on this Mac never synced, which differ from the state repo's.
	unwritten map[string]bool
	// The state (stateOf) of each target chezmoi managed as the last full Check
	// began, and of each file offered for the state repo as it was shown, to
	// tell whether it was edited since.
	snapshot map[string]string
	// The state of the source of each target that can be merged, as it was
	// shown, to tell whether the state repo's version changed since.
	sourceShown map[string]string
	// Of the targets chezmoi managed then, those that matched the state repo,
	// and those that differed, scripts to run among them.
	matched, differed map[string]bool
	// The folders this Mac lacked then, which are written with any of their
	// files rather than asked about.
	withFiles map[string]bool
	// Why removableSources failed, or nil.
	removableErr error
	// macelium's own files that the state repo has, which no Mac is given.
	held []string
	// The catalog patterns that match more than WideMatches files here, with
	// how many, and the targets the state repo's .chezmoiignore leaves off
	// this Mac, as the inventory found them.
	wide    map[string]int
	leftOff []string
	// The targets edited before the lines they were to lose were copied to
	// their .local files, which WriteFiles must leave.
	unsaved map[string]bool
	// Whether a stale config is left as it is (LeaveConfig).
	configLeft bool
	// The files the state repo lacks, and what each file with a .local file
	// that never synced has to keep, by target, once a full Check read them.
	newFiles map[string]NewFile
	taking   map[string]Taking
	// The numbers of the lines that look like secrets in what sharing each
	// target edited on this Mac adds to the state repo, by target, once a
	// full Check scanned it.
	edits map[string][]int
	// What looks wrong for this machine in the state repo's version of each file
	// it was never given, by target, once a full Check read them.
	unsuited map[string]Unsuited
	// The move of the lines for the other OS in each of those files, by target,
	// where it is offered.
	moves map[string]move
	// The files whose names say, now that a decision raised the state repo's
	// contract, which OS they are for (NowForOneOS).
	nowForOneOS []string
	// The dropped files, by target, with what their screens show once a full
	// Check read them.
	dropped map[string]Dropped
	// The notes of the items whose files are symlinks, by target.
	linkNotes map[string]LinkNote
	// The targets the state repo gives as symlinks, from chezmoi symlink_
	// sources.
	repoLinks map[string]bool
	// Where each linked folder the last Check made an item of leads, every
	// symlink on the way followed, which adopting it checks.
	folderLinks map[string]string
}

var (
	_ component.Adopter   = (*Component)(nil)
	_ component.Recorder  = (*Component)(nil)
	_ component.Describer = (*Component)(nil)
)

func New() component.Component { return &Component{} }

func (*Component) Name() string           { return name }
func (*Component) Stage() component.Stage { return component.Machine }
func (c *Component) Checks() []*component.Check {
	return []*component.Check{&c.chezmoi}
}

// Warnings warns that no file this Mac lacks can be removed from the state
// repo, when their sources could not be looked up, and of each of macelium's
// own files the state repo has.
func (c *Component) Warnings() []string {
	var warnings []string
	if c.removableErr != nil {
		warnings = append(warnings, "could not look up which files can be removed from the state repo, so resolve does not offer it: "+c.removableErr.Error())
	}
	for _, rel := range c.held {
		warnings = append(warnings, "the state repo has "+path.Join("~", rel)+", one of macelium's own files, which are never shared, so macelium never writes it to a machine. Remove it from the state repo.")
	}
	for _, p := range slices.Sorted(maps.Keys(c.wide)) {
		warnings = append(warnings, fmt.Sprintf(wording.Fill("the catalog's %s matches %d files on this {machine}, which slows every check and resolve. To narrow it, run `macelium config catalog remove '%s'` and add a narrower pattern."), p, c.wide[p], p))
	}
	if n := len(c.leftOff); n > 0 {
		shown := make([]string, n)
		for i, rel := range c.leftOff {
			shown[i] = path.Join("~", rel)
		}
		files := "1 file"
		if n > 1 {
			files = fmt.Sprintf("%d files", n)
		}
		warnings = append(warnings, "the state repo's .chezmoiignore keeps "+files+wording.Fill(" off this {machine}: ")+strings.Join(shown, ", ")+
			". macelium doesn't manage .chezmoiignore. To keep a file off one machine, choose Ignore in `macelium resolve`.")
	}
	return warnings
}

// lastSynced describes a status's first column: the target's change on this
// Mac since it was last synced.
var lastSynced = map[byte]string{
	' ': "as last synced",
	'D': "removed since it was last synced",
	'M': "edited since it was last synced",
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
// A file never synced (unwritten) is this Mac's own: " M" for one the state
// repo has another version of, adopted as MM is, and " D" for one it removes.
// Each is asked about alone, since restoring it loses this Mac's version.
func inspect(env *component.Env, line, source string, unwritten bool, removable func() map[string]string) (it component.Item, mac, repo component.Entry) {
	target := line[3:]
	kind, ok := kinds[line[1]]
	if !ok {
		kind = component.Modified
	}
	it = component.Item{
		Component: name, Kind: kind, Key: targetID(target),
		Current: lastSynced[line[0]], Declared: toApply[line[1]], Source: source,
		Summary: line, Target: filepath.Join(env.Home, target), Noun: component.File, LocalFile: localOf(target).shown(),
	}
	mac = component.Entry{
		ID: it.Key, Value: it.Current, Absent: line[1] == 'A', Drifted: true,
		Changed: ChangedBy(line, unwritten),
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
	out, status := chezmoi.SourcePath(filepath.Join(env.Home, target))
	if status != 0 || !inCheckout(env, out) {
		return it, mac, repo
	}
	it.Source = out
	// Only a file on this Mac goes into a file's source.
	if !adoptable(it.Target) || !regular(it.Source) {
		return it, mac, repo
	}
	switch sourceKind(it.Source) {
	case plainFile:
		mac.CanShare = true
		if data, err := os.ReadFile(it.Target); err == nil {
			_, mac.CanKeep = localLines(it, data)
		}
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

// SourceDir returns the directory chezmoi reads the state repo's dotfiles
// from: the one its .chezmoiroot names, else the checkout itself.
func SourceDir(repo string) string {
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
	c.record, c.repo, c.sides, c.sourceShown = syncrecord.New(), map[string]repoState{}, map[string]Sides{}, map[string]string{}
	c.unwritten, c.held, c.wide, c.leftOff = map[string]bool{}, nil, nil, nil
	c.unsuited, c.moves, c.nowForOneOS = map[string]Unsuited{}, map[string]move{}, nil
	c.newFiles, c.taking, c.edits = map[string]NewFile{}, map[string]Taking{}, map[string][]int{}
	c.snapshot, c.dropped, c.linkNotes = map[string]string{}, map[string]Dropped{}, map[string]LinkNote{}
	c.matched, c.differed, c.unsaved = map[string]bool{}, map[string]bool{}, map[string]bool{}
	c.withFiles, c.removableErr, c.folderLinks = map[string]bool{}, nil, map[string]string{}
	var compared []string
	var err error
	if c.repoLinks, err = repoLinks(env); err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	if full {
		// Before chezmoi status, so that an edit made in between shows as one.
		if compared, err = managedTargets(env, onlyFiles); err != nil {
			c.chezmoi.Fail(err.Error())
			return
		}
		for _, target := range compared {
			c.snapshot[target] = c.shownState(target)
		}
	}
	inv, err := Inventory(env)
	if err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	rules, err := readOSRules(env)
	if err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	linux, err := UsedWithLinux(env)
	if err != nil {
		c.chezmoi.Fail(err.Error())
		return
	}
	// markable is o, the OS resolve can offer to mark f for, or "" when it
	// can't: only something for any OS now that the user can mark, in a state repo used
	// with Linux.
	markable := func(f File, o OS) string {
		if !linux || f.Ignored || !CanList(f.Rel) || rules.osOf(f.Rel) != "" || CannotMark(f.Rel) != "" {
			return ""
		}
		return string(o)
	}
	c.held, c.record, c.wide, c.leftOff = inv.Held, inv.Record, inv.Wide, inv.LeftOff
	removeSavedBases(env)
	source := SourceDir(env.Repo)
	var mac, repo component.Inventory
	var jobs []component.Job
	var shown []component.Shown
	// targets counts the items of targets that differ.
	targets := 0
	// ignore sets how an entry's target is ignored, unless it is a directory,
	// whose record could not cover what it holds, and whether it is.
	ignore := func(f File, here, there *component.Entry) {
		info, err := os.Lstat(filepath.Join(env.Home, f.Rel))
		if err == nil && info.IsDir() || err != nil && !f.File {
			return
		}
		here.Ignore = ignored.Dotfile(f.Rel)
		there.Ignore = here.Ignore
		if f.Ignored {
			here.Exception = &component.Exception{As: component.AsIgnored}
		}
	}
	// The linked folders that are items, each with whether this Mac ignores
	// it, and under, which notes those that target is in, unless it is ignored.
	folders := map[string]bool{}
	under := func(f File, target string) {
		if f.Ignored {
			return
		}
		for _, dir := range c.foldersOn(env.Home, target) {
			if _, ok := folders[dir]; !ok {
				folders[dir] = false
			}
		}
	}
	removable := sync.OnceValue(func() (sources map[string]string) {
		sources, c.removableErr = removableSources(env)
		return sources
	})
	gives := sync.OnceValue(func() []string {
		// Without them, a line is at worst pointed out for no reason.
		externals, _, _ := managedHere(env, "--include=externals")
		return append(externals, inv.managed...)
	})
	for _, f := range inv.Files {
		target := filepath.Join(env.Home, f.Rel)
		switch {
		case f.Class == ClassManaged && f.Status != "":
			line := f.Line()
			c.differed[target] = true
			unwritten := f.Unwritten
			if unwritten && localOf(f.Rel).path != "" && !f.Ignored && full && adoptable(target) {
				data, err := os.ReadFile(target)
				if err != nil {
					c.chezmoi.Fail(err.Error())
					return
				}
				t, err := readTaking(env, f.Rel, data, f.Status[1] == 'D')
				if err != nil {
					c.chezmoi.Fail(err.Error())
					return
				}
				c.taking[target] = t
			}
			under(f, target)
			if c.linkedFolder(target) {
				folders[target] = f.Ignored
				continue
			}
			if _, synced := c.record.Get(target); full && f.File && !f.Ignored && !synced && f.Status[1] != 'D' && !c.repoLinks[target] {
				c.readUnsuited(env, target, gives)
				if u := c.unsuited[target]; linux && f.App == "" && len(u.Lines) > 0 {
					if m, ok := readMove(env, f.Rel, u.OS); ok {
						c.moves[target] = m
					}
				}
			}
			if f.App != "" {
				c.appTargets = true
				continue
			}
			// A folder this Mac lacks is written with any of its files (ToWrite), so
			// not at all when they are all left off (osRules),
			// and goes from the state repo with the last of them, so they are
			// what is asked about.
			if f.Status[1] == 'A' && inv.holds(f.Rel) {
				c.withFiles[target] = true
				continue
			}
			if unwritten {
				c.unwritten[target] = true
			}
			it, here, there := inspect(env, line, source, unwritten, removable)
			if f.Status[1] == 'R' || f.File && f.Status[1] != 'D' {
				it.OnlyFor = markable(f, otherOS())
			}
			if m, ok := c.moves[target]; ok {
				it.Moves = &component.LineMove{Count: len(m.numbers), To: m.companion.shown(), OS: string(c.unsuited[target].OS)}
			}
			if it.Kind == component.Pending {
				jobs = append(jobs, component.Job{ID: it.Key, Name: f.Rel})
			} else {
				if here.CanShare && sourceKind(it.Source) == plainFile {
					here.CanMerge = c.compareSides(env, it)
					if full && !f.Ignored {
						c.scanEdit(env, &it)
					}
				}
				ignore(f, &here, &there)
				if here.Changed == component.ChangedHereAtLeast && !unwritten {
					here.Changed = c.changedHere(target, it.Source)
				}
				// Removing from the state repo a file deleted here by hand loses what
				// changed there since, so it is asked about alone, saying so.
				if f.Status == "DA" && there.CanRemove && here.Changed == component.ChangedBoth {
					it.Alone = true
				}
				if full && !f.Ignored {
					c.noteLink(env, f, here)
				}
				mac, repo = append(mac, here), append(repo, there)
			}
			shown = append(shown, component.Shown{ID: it.Key, Item: it})
			targets++
		case f.Class == ClassManaged:
			const value = "as the source has it"
			id := targetID(f.Rel)
			here, there := component.Entry{ID: id, Value: value}, component.Entry{ID: id, Value: value}
			ignore(f, &here, &there)
			mac, repo = append(mac, here), append(repo, there)
		case f.Class == ClassDropped:
			under(f, target)
			it, here, there, err := c.inspectDropped(env, f, full && !f.Ignored)
			if err != nil {
				c.chezmoi.Fail(err.Error())
				return
			}
			if f.Ignored {
				here.Exception = &component.Exception{As: component.AsIgnored}
			}
			mac, repo = append(mac, here), append(repo, there)
			shown = append(shown, component.Shown{ID: it.Key, Item: it})
		default:
			under(f, target)
			it, here, err := c.inspectNew(env, f.Rel, full && !f.Ignored)
			if err != nil {
				c.chezmoi.Fail(err.Error())
				return
			}
			if f.Pattern != "" {
				it.Pattern = Line{Path: f.Pattern}.Shown()
			}
			it.OnlyFor = markable(f, thisOS)
			if f.Ignored {
				here.Exception = &component.Exception{As: component.AsIgnored}
			}
			mac = append(mac, here)
			shown = append(shown, component.Shown{ID: it.Key, Item: it})
		}
	}
	for _, dir := range slices.Sorted(maps.Keys(folders)) {
		it, here, there := c.folderItem(env, dir, folders[dir])
		c.differed[dir] = true
		mac, repo = append(mac, here), append(repo, there)
		shown = append(shown, component.Shown{ID: it.Key, Item: it})
		targets++
	}
	for _, line := range inv.Notes {
		// Of the warnings, only the config template's means the machine differs
		// from the repo: its config file was rendered from an older template.
		if warnsOfStaleConfig(line) && !c.configLeft {
			c.configStale = true
		}
	}
	for _, target := range compared {
		c.matched[target] = !c.differed[target]
	}
	if c.configStale {
		it := staleConfig(source)
		jobs = append(jobs, component.Job{ID: it.Key, Name: "chezmoi init"})
		shown = append(shown, component.Shown{ID: it.Key, Item: it})
	}
	c.chezmoi.Compare(mac, repo, jobs, shown)
	if full && (targets > 0 || c.appTargets) {
		if d, err := diffs(env, c.repoLinks); err != nil {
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

// LinkNote returns the symlink note for target from the last full Check, if any.
func (c *Component) LinkNote(target string) (LinkNote, bool) {
	n, ok := c.linkNotes[target]
	return n, ok
}

// noteLink keeps the link note of f, a file the state repo has, whose entry
// on this Mac is here.
func (c *Component) noteLink(env *component.Env, f File, here component.Entry) {
	target := filepath.Join(env.Home, f.Rel)
	taking := c.taking[target]
	note, ok := c.linkNote(env.Home, f.Rel, here.CanKeep || taking.Moves > 0 || taking.KeepsIdentity)
	if !ok {
		return
	}
	note.Removes = f.Status[1] == 'D'
	c.linkNotes[target] = note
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
