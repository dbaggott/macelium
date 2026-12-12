package dotfiles

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps/targets"
	"github.com/dbaggott/macelium/internal/run"
)

// Class is what the file inventory makes of a file.
type Class int

const (
	// ClassManaged is a target the state repo gives this Mac.
	ClassManaged Class = iota
	// ClassNew is a file the catalog matches that the state repo has no source for.
	ClassNew
	// ClassUntracked is a file only a removed catalog line names, that the state
	// repo has no source for: no longer tracked.
	ClassUntracked
)

// File is a target of the file inventory.
type File struct {
	// Rel is its path from the home directory.
	Rel   string
	Class Class
	// Status is chezmoi status's two columns for a managed target that
	// differs, or "".
	Status string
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
}

// Inventory returns the files macelium inventories on this Mac: those the
// state repo gives it, as chezmoi says, and those the catalog matches that
// the state repo has no source for, less macelium's own files, each with the
// app that lists it and whether this Mac ignores it.
func Inventory(env *component.Env) (Files, error) {
	var inv Files
	ignoring, err := targets.IgnoredFiles(env)
	if err != nil {
		return inv, err
	}
	out, status := run.Capture(nil, "chezmoi", "status")
	if status != 0 {
		return inv, errors.New(run.Failure("chezmoi status", out, status))
	}
	// chezmoi status gives only what differs, and chezmoi dump, which renders
	// every file's contents, neither what chezmoi last wrote nor what it removes.
	managed, errs, status := run.Split("chezmoi", "managed", "--include=files,symlinks")
	if status != 0 {
		return inv, errors.New(run.Failure("chezmoi managed", errs, status))
	}
	inv.managed = strings.Split(managed, "\n")
	listed := targets.Read(env)
	// keep adds the target rel of class, or, when it is macelium's own, holds a
	// file the state repo gives this Mac and leaves out the rest.
	keep := func(rel string, class Class, status string) {
		path := filepath.Join(env.Home, rel)
		file := class != ClassManaged || slices.Contains(inv.managed, rel)
		if env.NeverShared.Has(path) {
			if class == ClassManaged && file {
				inv.Held = append(inv.Held, rel)
			}
			return
		}
		inv.Files = append(inv.Files, File{
			Rel: rel, Class: class, Status: status, File: file, App: listed[path].App, Ignored: ignoring[path],
		})
	}
	differs := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if !statusLine.MatchString(line) {
			inv.Notes = append(inv.Notes, line)
			continue
		}
		differs[targetID(line[3:])] = true
		keep(line[3:], ClassManaged, line[:2])
	}
	for _, rel := range inv.managed {
		if rel != "" && !differs[targetID(rel)] {
			keep(rel, ClassManaged, "")
		}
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
	looked, retired := append(looked, list.Added()...), list.retired()
	found, err := findUnmanaged(env, slices.Concat(looked, retired), differs, inv.managed)
	if err != nil {
		return inv, err
	}
	for _, rel := range found {
		class := ClassNew
		if slices.Contains(retired, rel) {
			class = ClassUntracked
		}
		keep(rel, class, "")
	}
	return inv, nil
}

// holds reports whether the state repo gives this Mac a file or symlink in the
// folder rel.
func (inv Files) holds(rel string) bool {
	return slices.ContainsFunc(inv.managed, func(file string) bool { return strings.HasPrefix(file, rel+"/") })
}
