package dotfiles

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps/targets"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// Class is what the file inventory makes of a file.
type Class int

const (
	// ClassManaged is a target the state repo gives this Mac.
	ClassManaged Class = iota
	// ClassNew is a file the catalog matches that the state repo has no source for.
	ClassNew
	// ClassDropped is a file on this Mac that the state repo gave it as this Mac
	// last synced it, and no longer does (the sync record).
	ClassDropped
)

// File is a target of the file inventory.
type File struct {
	// Rel is its path from the home directory.
	Rel   string
	Class Class
	// Status is two columns, as chezmoi status's, for a managed target that
	// differs, or "": the first is the target's change on this Mac since it
	// was last synced, from the sync record, not chezmoi's, and the second what
	// chezmoi apply would do.
	Status string
	// Unwritten is a managed target that differs, on this Mac with no sync
	// record entry, which chezmoi apply would replace or remove: this Mac's own.
	// A directory that stays one is not, since only its mode changes; one the
	// state repo removes, or has a file or a symlink in place of, is, with all
	// it holds.
	Unwritten bool
	// AddBack is a dropped file, not a symlink, that the state repo has no
	// source for at all: neither chezmoi managed nor chezmoi ignored lists it,
	// nor a folder it is in.
	AddBack bool
	// File is a target chezmoi manages as a file or a symlink, not a folder
	// or a script, and every file the catalog matches.
	File bool
	// App is the app whose targets list it, or "".
	App string
	// Ignored is a file this Mac ignores.
	Ignored bool
}

// Line returns chezmoi status's line of a managed target that differs.
func (f File) Line() string { return f.Status + " " + f.Rel }

// Files is the file inventory.
type Files struct {
	Files []File
	// Held are macelium's own files that the state repo gives this Mac, from
	// the home directory: no Mac is given one.
	Held []string
	// Notes are chezmoi status's lines that are not a target's, its warnings.
	Notes []string
	// managed are the files and symlinks chezmoi manages, held ones included.
	managed []string
	// Record is the sync record it was read with.
	Record *syncrecord.Record
}

// Inventory returns the files macelium inventories on this Mac: those the
// state repo gives it, as chezmoi says, those it gave this Mac as last synced
// and no longer does, and those the catalog matches that the state repo has no
// source for, less macelium's own files, each with the app that lists it and
// whether this Mac ignores it. It is the one place a file is found dropped.
func Inventory(env *component.Env) (Files, error) {
	inv := Files{Record: readRecord(env)}
	ignoring, err := targets.IgnoredFiles(env)
	if err != nil {
		return inv, err
	}
	stdout, stderr, status := chezmoi.Status()
	// Its warnings, of a stale config say, are on stderr, and become Notes.
	out := strings.Trim(stdout+"\n"+stderr, "\n")
	if status != 0 {
		return inv, errors.New(run.Failure("chezmoi status", out, status))
	}
	// chezmoi status gives only what differs, and chezmoi dump, which renders
	// every file's contents, neither what chezmoi last wrote nor what it removes.
	managed, errs, status := chezmoi.Managed("--include=files,symlinks")
	if status != 0 {
		return inv, errors.New(run.Failure("chezmoi managed", errs, status))
	}
	inv.managed = strings.Split(managed, "\n")
	listed := targets.Read(env)
	// keep adds the target rel of class, or, when it is macelium's own, holds a
	// file the state repo gives this Mac and leaves out the rest.
	keep := func(f File) {
		path := filepath.Join(env.Home, f.Rel)
		f.File = f.Class != ClassManaged || slices.Contains(inv.managed, f.Rel)
		if env.NeverShared.Has(path) {
			if f.Class == ClassManaged && f.File {
				inv.Held = append(inv.Held, f.Rel)
			}
			return
		}
		if f.Class != ClassDropped {
			f.App = listed[path].App
		}
		f.Ignored = ignoring[path]
		inv.Files = append(inv.Files, f)
	}
	differs := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if !statusLine.MatchString(line) {
			inv.Notes = append(inv.Notes, line)
			continue
		}
		// One that apply would leave as it is matches the state repo, whatever
		// chezmoi recorded of it.
		if line[1] == ' ' {
			continue
		}
		differs[targetID(line[3:])] = true
		keep(inv.differing(env, line[3:], line[1]))
	}
	for _, rel := range inv.managed {
		if rel != "" && !differs[targetID(rel)] {
			keep(File{Rel: rel, Class: ClassManaged})
		}
	}
	dropped, err := inv.dropped(env, differs)
	if err != nil {
		return inv, err
	}
	for _, f := range dropped {
		keep(f)
	}
	// What the checkout has says what is shared, and the catalog only where else
	// to look.
	if env.Repo == "" {
		return inv, nil
	}
	list, err := ReadList(env.Repo)
	if err != nil {
		return inv, err
	}
	var looked []string
	for _, a := range BuiltIn() {
		looked = append(looked, a.Files...)
	}
	looked = append(looked, list.Added()...)
	found, err := findUnmanaged(env, looked, differs, inv.managed)
	if err != nil {
		return inv, err
	}
	for _, rel := range found {
		if !slices.ContainsFunc(dropped, func(f File) bool { return f.Rel == rel }) {
			keep(File{Rel: rel, Class: ClassNew})
		}
	}
	return inv, nil
}

// differing returns the file of rel, a managed target that differs, given what
// chezmoi apply would do to it, apply, a column of chezmoi status. The change
// on this Mac since the last sync is from the sync record: D for a file this
// Mac no longer has, and M for one whose content is not what was synced. A
// target with no entry shows none, and is Unwritten when this Mac has it and
// apply would replace or remove it.
func (inv Files) differing(env *component.Env, rel string, apply byte) File {
	target := filepath.Join(env.Home, rel)
	since := byte(' ')
	entry, synced := inv.Record.Get(target)
	_, err := os.Lstat(target)
	here := err == nil
	// One that can't be read was edited, for all that can be told.
	hash, _ := syncrecord.Hash(target)
	switch {
	case apply == 'R':
	case synced && !here:
		since = 'D'
	case synced && hash != entry.Hash:
		since = 'M'
	}
	f := File{Rel: rel, Class: ClassManaged, Status: string([]byte{since, apply})}
	if !synced && here && (apply == 'M' || apply == 'D') {
		f.Unwritten = !paths.IsDir(target) || apply == 'D' || !repoHasDirectory(target)
	}
	return f
}

// dropped returns the files the sync record has that this Mac has, and the
// state repo no longer gives it, each with whether it can be added back. It
// gives this Mac those differs, the IDs chezmoi status lists, too.
func (inv Files) dropped(env *component.Env, differs map[string]bool) ([]File, error) {
	managed := map[string]bool{}
	for _, rel := range inv.managed {
		if rel != "" {
			managed[paths.Comparable(filepath.Join(env.Home, rel), false)] = true
		}
	}
	var rels []string
	regular := map[string]bool{}
	for _, path := range inv.Record.Paths() {
		rel, ok := strings.CutPrefix(path, env.Home+"/")
		info, err := os.Lstat(path)
		// A folder has no content of its own to drop: its files are dropped.
		if !ok || err != nil || info.IsDir() || managed[paths.Comparable(path, false)] || differs[targetID(rel)] {
			continue
		}
		rels, regular[rel] = append(rels, rel), info.Mode().IsRegular()
	}
	if len(rels) == 0 {
		return nil, nil
	}
	sourced, err := sourcedElsewhere()
	if err != nil {
		return nil, err
	}
	files := make([]File, len(rels))
	for i, rel := range rels {
		files[i] = File{Rel: rel, Class: ClassDropped, AddBack: regular[rel] && !within(sourced, rel) && !within(inv.managed, rel)}
	}
	return files, nil
}

// sourcedElsewhere returns the paths, from the home directory, that the state
// repo has a source for that chezmoi managed --include=files,symlinks leaves
// out: those its .chezmoiignore leaves out here, and its externals, which are
// listed without what they hold.
func sourcedElsewhere() ([]string, error) {
	ignored, errs, status := chezmoi.Ignored()
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi ignored", errs, status))
	}
	externals, errs, status := chezmoi.Managed("--include=externals")
	if status != 0 {
		return nil, errors.New(run.Failure("chezmoi managed --include=externals", errs, status))
	}
	return append(strings.Split(ignored, "\n"), strings.Split(externals, "\n")...), nil
}

// holds reports whether the state repo gives this Mac a file or symlink in the
// folder rel.
func (inv Files) holds(rel string) bool {
	return slices.ContainsFunc(inv.managed, func(file string) bool { return strings.HasPrefix(file, rel+"/") })
}
