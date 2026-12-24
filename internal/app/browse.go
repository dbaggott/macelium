package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/wording"
)

// change is a run's entry, as the history screen lists it.
type change struct {
	run   history.Run
	entry history.Entry
}

func (c change) is(o change) bool { return c.run.Name == o.run.Name && c.entry.Path == o.entry.Path }

// Browse lists the changes macelium made in the home folder, newest first, and
// shows the one chosen, to restore or to delete its copy, until the user
// quits. It returns history's exit status.
func (s *Session) Browse() int {
	r := s.newRun()
	return r.ended(r.browse())
}

func (r *Run) browse() int {
	var last change
	for first := true; ; first = false {
		runs, err := history.Runs(r.stateDir())
		if err != nil && first {
			fmt.Fprintln(r.Err, "Warning: "+err.Error())
		}
		var changes []change
		for _, run := range runs {
			for _, e := range run.Entries {
				if e.Outcome != history.Left {
					changes = append(changes, change{run, e})
				}
			}
		}
		if len(changes) == 0 {
			r.println(wording.Fill("macelium has no record of changing a file on this {machine}."))
			return 0
		}
		i, ok := r.pickRow(term.List{
			Question: "Choose a change to see it, restore the file or delete its copy.",
			Items:    r.changeRows(changes),
			Start:    slices.IndexFunc(changes, last.is),
		})
		if !ok {
			return 0
		}
		last = changes[i]
		if !r.showChange(last) {
			return 0
		}
	}
}

// changeRows are the rows of changes: when, how, and at what path each was,
// and why it has no copy when it had one.
func (s *Session) changeRows(changes []change) []string {
	rows := make([][]string, len(changes))
	for i, c := range changes {
		path := s.tilde(filepath.Join(s.home, c.entry.Path))
		if c.entry.Effect != history.Create {
			switch kept := c.run.CopyOf(c.entry.Path); {
			case kept.Expired:
				path += " (copy expired)"
			case kept.Deleted:
				path += " (copy deleted)"
			}
		}
		rows[i] = []string{when(c.run), c.did(), path}
	}
	return ui.Columns(rows)
}

func when(run history.Run) string { return run.Started.Local().Format("2006-01-02 15:04") }

// did is how the change was made, or that the run was killed before it knew.
func (c change) did() string {
	if c.entry.Outcome == history.Pending {
		return "interrupted"
	}
	return pastTense(c.entry.Effect)
}

// showChange shows what restoring a change's copy would do, and asks what to
// do with it. It returns false when the user quits.
func (r *Run) showChange(c change) bool {
	path := filepath.Join(r.home, c.entry.Path)
	shown := r.tilde(path)
	kept := c.run.CopyOf(c.entry.Path)
	holder := r.tilde(filepath.Join(r.home, kept.Of))
	for limit := ui.DiffLimit; ; {
		r.ui().Rule(shown + " · " + c.did() + " by " + c.run.Command + " on " + when(c.run))
		restorable, cut := false, false
		switch {
		case c.entry.Effect == history.Create:
			r.println("  Nothing was there before, so there is nothing to restore.")
		case kept.Link:
			r.println("  " + holder + " was a symlink, so its copy holds the symlink and not this file. Restore " + holder + " instead.")
		case kept.Expired:
			r.println("  The copy of what was there before expired.")
		case kept.Deleted:
			r.println("  The copy of what was there before was deleted.")
		case kept.Path == "":
			r.println("  macelium kept no copy of what was there before.")
		default:
			to, err := r.restoreTo(kept.Path, path)
			if err != nil {
				r.println("  " + r.ui().Warning("It can't be restored: "+err.Error()))
				break
			}
			restorable, cut = r.printRestore(kept.Path, to, limit)
		}
		menu := term.Menu{Default: term.NoDefault, GoesBack: true}
		if restorable {
			menu.Choices = append(menu.Choices, term.Choice{Label: "Restore " + shown + " as it was before this", Key: 'r'})
		}
		if cut {
			menu.Choices = append(menu.Choices, wholeDiffChoice)
		}
		if kept.Path != "" {
			label := "Delete this copy"
			if kept.Of != c.entry.Path {
				label = "Delete the copy of " + holder + ", which this is in"
			}
			menu.Choices = append(menu.Choices, term.Choice{Label: label, Key: 'x'})
		}
		menu.Choices = append(menu.Choices, term.Choice{Label: "Back to the list", Key: 'b'})
		if len(menu.Choices) == 1 {
			menu.Default = 0
		}
		i, ok := r.pick(menu)
		if !ok {
			return false
		}
		if i == term.Back {
			return true
		}
		switch menu.Choices[i].Key {
		case 'r':
			// As the command does, whose name its record and messages take.
			s := *r.Session
			s.Sub = "history restore"
			s.Restore([]string{shown, c.run.Name})
			return true
		case 'x':
			return r.deleteOne(c.run.Name, kept.Of)
		case 'b':
			return true
		}
		limit = 0
	}
}

// deleteOne deletes the run's copy of path, once the user is sure. It returns
// false when they quit.
func (r *Run) deleteOne(run, path string) bool {
	// What can't be read is not this copy, which was just shown.
	saved, _ := history.AllSaved(r.stateDir())
	saved = slices.DeleteFunc(saved, func(c history.Saved) bool { return c.Run != run || c.Path != path })
	sure, ok := r.sureToDelete(len(saved), true)
	if sure {
		r.deleteSaved(saved)
	}
	return ok
}

// printRestore prints what putting copy back at path would change, at most
// limit lines of each file when limit is not 0. It reports whether it would
// change anything, and whether it left any lines out.
func (r *Run) printRestore(copy, path string, limit int) (changes, cut bool) {
	if history.Same(copy, path) {
		r.println("  It is the same now, so there is nothing to restore.")
		return false, false
	}
	r.println("  Restoring would change what is there now, later edits included:")
	names := map[string]bool{}
	for _, root := range []string{copy, path} {
		err := filepath.WalkDir(root, func(at string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err == nil && (at == root || !entry.IsDir()) {
				names[at[len(root):]] = true
			}
			return err
		})
		if err != nil {
			r.println("  " + r.ui().Warning("Could not read all of it: "+err.Error()))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		cut = r.printPutBack(copy+name, path+name, name != "", limit) || cut
	}
	return true, cut
}

// printPutBack prints what putting back what is at copy does to path, one file
// of a folder's when named, and reports whether it left any lines out.
func (r *Run) printPutBack(copy, path string, named bool, limit int) (cut bool) {
	was, now := kindOf(copy), kindOf(path)
	if was == folder && now == folder || named && history.Same(copy, path) {
		return false
	}
	if named {
		r.println("  " + r.ui().Strong(r.tilde(path)))
	}
	say := func(text string) { r.ui().Block([]string{text}, 0) }
	switch {
	case was == missing:
		say("It would be deleted.")
	case was == file && now == file:
		change, err := dotfiles.DiffFiles(path, copy)
		switch {
		case err != nil:
			say("Could not compare them: " + err.Error())
		case len(change.Lines) > 0:
			return r.ui().SideDiff(change, ui.Mac, limit)
		case sameBytes(copy, path):
			say("Only its permissions would change.")
		default:
			say("Its contents would change. They aren't text.")
		}
	case was == file:
		if now == missing {
			say("It isn't there now. It would come back:")
		} else {
			say("It is " + now + " now. A file would take its place:")
		}
		data, err := os.ReadFile(copy)
		switch {
		case err != nil:
			say("Could not read the copy: " + err.Error())
		case !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0:
			say(fmt.Sprintf("%d bytes that aren't text", len(data)))
		default:
			return r.ui().Text(string(bytes.TrimSuffix(data, []byte("\n"))), ui.Mac, limit)
		}
	case was == symlink:
		to, _ := os.Readlink(copy)
		say("It would be a symlink to " + to + ".")
	default:
		// The folder's files follow, each on its own.
		say("It would be " + was + " again.")
	}
	return false
}

// The kinds of thing at a path, as they read in a sentence.
const (
	missing = "missing"
	file    = "a file"
	symlink = "a symlink"
	folder  = "a folder"
)

func kindOf(path string) string {
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return missing
	case info.IsDir():
		return folder
	case info.Mode()&fs.ModeSymlink != 0:
		return symlink
	}
	return file
}

func sameBytes(a, b string) bool {
	x, errX := os.ReadFile(a)
	y, errY := os.ReadFile(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}
