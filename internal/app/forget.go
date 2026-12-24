package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/secrets"
	"github.com/dbaggott/macelium/internal/term"
)

// Forget deletes copies the history keeps, and returns history forget's exit
// status: with all, every one; with args, a path's, from the run named after
// it or from every run; and with neither, those chosen of the ones that look
// like they hold secrets. It asks before deleting, unless yes.
func (s *Session) Forget(args []string, all, yes bool) int {
	r := s.newRun()
	return r.ended(r.forget(args, all, yes))
}

func (r *Run) forget(args []string, all, yes bool) int {
	saved, err := history.AllSaved(r.stateDir())
	status := r.warnLeft(err)
	switch {
	case all:
	case len(args) > 0:
		var holders []string
		if saved, holders, err = r.savedOf(saved, args); err != nil {
			r.printError(err.Error())
			return 1
		}
		if len(holders) > 0 {
			status = r.warnLeft(fmt.Errorf("another copy stays, in that of %s, which is deleted only whole: forget %s too", strings.Join(holders, " and "), strings.Join(holders, " and ")))
		}
		for _, c := range saved {
			r.println(r.savedLine(c))
		}
	default:
		return max(status, r.forgetSecrets(saved))
	}
	if len(saved) == 0 {
		r.println("macelium keeps no copies.")
		return status
	}
	if !yes {
		if !interactive() {
			r.refuse("needs a terminal to ask before deleting, or --yes")
			return 1
		}
		sure, ok := r.sureToDelete(len(saved), false)
		if !ok {
			r.stopUnanswered()
			return 1
		}
		if !sure {
			return status
		}
	}
	return max(status, r.deleteSaved(saved))
}

// warnLeft warns of what a scan or a delete couldn't cover, and returns the
// exit status that makes: a copy left may hold a secret.
func (s *Session) warnLeft(err error) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(s.Err, "Warning: "+err.Error())
	return 1
}

// savedOf returns the copies of the path args names, and of what is in it, from
// the run it names or from every run; and the folders whose copies, among
// those, hold the path too.
func (s *Session) savedOf(saved []history.Saved, args []string) (found []history.Saved, holders []string, err error) {
	rel, err := s.fromHome(args[0])
	if err != nil {
		return nil, nil, err
	}
	shown := s.tilde(filepath.Join(s.home, rel))
	keys := s.lookups(rel)
	for _, c := range saved {
		if len(args) > 1 && c.Run != args[1] {
			continue
		}
		for _, key := range keys {
			if c.Path == key || strings.HasPrefix(c.Path, key+"/") {
				found = append(found, c)
				break
			}
			// A symlink's copy holds the link alone.
			in, ok := strings.CutPrefix(key, c.Path+"/")
			if ok && kindOf(c.At) == folder && kindOf(filepath.Join(c.At, in)) != missing {
				holders = append(holders, s.tilde(filepath.Join(s.home, c.Path)))
				break
			}
		}
	}
	slices.Sort(holders)
	holders = slices.Compact(holders)
	switch {
	case len(found) > 0:
		return found, holders, nil
	case len(holders) > 0:
		in := strings.Join(holders, " and ")
		return nil, nil, fmt.Errorf("%s is in the copy of %s, which is deleted only whole: forget %s instead", shown, in, in)
	case len(args) > 1:
		return nil, nil, fmt.Errorf("%s has no copy of %s: `macelium history local %s` lists the runs with one", args[1], shown, shown)
	}
	// Runs' own error is in AllSaved's, which is given already.
	runs, _ := history.Runs(s.stateDir())
	if slices.ContainsFunc(runs, func(run history.Run) bool { _, _, ok := holding(run, keys); return ok }) {
		return nil, nil, errors.New("macelium keeps no copy of " + shown)
	}
	return nil, nil, errors.New(s.noRecord(runs, rel))
}

// savedLine names a copy on a line: its path, its run, and what it is when not
// a file.
func (s *Session) savedLine(c history.Saved) string {
	line := s.tilde(filepath.Join(s.home, c.Path)) + "  " + c.Run
	info, err := os.Lstat(c.At)
	switch {
	case err != nil:
	case info.IsDir():
		if files, err := c.Files(); err == nil {
			line += "  " + counted(len(files), "file") + " in a folder"
		}
	case info.Mode()&os.ModeSymlink != 0:
		line += "  a symlink"
	}
	return line
}

// counted is n of noun, in the plural unless n is 1.
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	if stem, ok := strings.CutSuffix(noun, "y"); ok {
		noun = stem + "ie"
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// forgetSecrets lists the copies that look like they hold secrets, and on a
// terminal deletes those chosen.
func (r *Run) forgetSecrets(saved []history.Saved) int {
	if len(saved) == 0 {
		r.println("macelium keeps no copies.")
		return 0
	}
	var suspect []history.Saved
	var found [][]string
	var errs []error
	r.withSpinner("Scanning "+counted(len(saved), "copy")+" for secrets", func() {
		for _, c := range saved {
			lines, err := secretsIn(c)
			if len(lines) > 0 {
				suspect, found = append(suspect, c), append(found, lines)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("could not scan all of %s from %s: %w", r.tilde(filepath.Join(r.home, c.Path)), c.Run, err))
			}
		}
	})
	status := r.warnLeft(errors.Join(errs...))
	if len(suspect) == 0 {
		r.println("Found nothing that looks like a secret in " + counted(len(saved), "copy") + ".")
		r.println("A scan can miss one: `macelium history forget <path>` deletes a file's copies.")
		return status
	}
	r.println(counted(len(suspect), "copy") + " of " + fmt.Sprint(len(saved)) + " may hold secrets:")
	items := make([]string, len(suspect))
	for i, c := range suspect {
		items[i] = r.savedLine(c)
		r.println("\n" + r.ui().Strong(items[i]))
		r.ui().Block(found[i], 0)
	}
	if !interactive() {
		r.println("\nTo delete one: macelium history forget <path> <run>")
		return status
	}
	checked, ok := r.checkOrStop(term.Checklist{Question: "Delete the checked copies?", Items: items})
	if !ok {
		return 1
	}
	var chosen []history.Saved
	for i, c := range suspect {
		if checked[i] {
			chosen = append(chosen, c)
		}
	}
	if len(chosen) == 0 {
		return status
	}
	sure, ok := r.sureToDelete(len(chosen), false)
	if !ok {
		r.stopUnanswered()
		return 1
	}
	if !sure {
		return status
	}
	return max(status, r.deleteSaved(chosen))
}

// secretsIn returns a line for each line of the copy's files that looks like
// it holds a secret. What can't be read is in the error.
func secretsIn(c history.Saved) ([]string, error) {
	files, err := c.Files()
	errs := []error{err}
	var lines []string
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		// The path the file had, not its copy's, for the rules that go by it.
		found, err := secrets.InFile(c.Path+strings.TrimPrefix(file, c.At), string(data))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		in := ""
		if rel, err := filepath.Rel(c.At, file); err == nil && rel != "." {
			in = rel + " "
		}
		for i, f := range found {
			where := fmt.Sprintf("line %d", f.First)
			switch {
			case f.First == 0:
				where = "the whole file"
			case f.Last > f.First:
				where = fmt.Sprintf("lines %d–%d", f.First, f.Last)
			}
			line := in + where + "  " + f.Rule
			// A finding masks its own secret alone, so lines that may hold
			// another are not shown.
			if f.First > 0 && f.Last == f.First && !strings.Contains(f.Line, "\n") && !slices.ContainsFunc(slices.Delete(slices.Clone(found), i, i+1), func(o secrets.Finding) bool {
				return o.First <= f.Last && f.First <= o.Last
			}) {
				line += "  " + term.Cut(f.Line, 100)
			}
			lines = append(lines, line)
		}
	}
	return lines, errors.Join(errs...)
}

// sureToDelete asks whether to delete n copies, Esc answering no when goesBack
// and nothing otherwise.
func (r *Run) sureToDelete(n int, goesBack bool) (sure, ok bool) {
	what, them, keep := "this copy", "it", "Keep it"
	if n != 1 {
		what, them, keep = "these "+counted(n, "copy"), "them", "Keep them"
	}
	i, ok := r.pick(term.Menu{
		Question: "Delete " + what + " for good? macelium can't restore " + them + " after.",
		Choices:  []term.Choice{{Label: keep, Key: 'k'}, {Label: "Delete " + them, Key: 'd'}},
		GoesBack: goesBack,
	})
	return ok && i == 1, ok
}

// deleteSaved deletes copies, says how many it did, and returns the exit
// status.
func (r *Run) deleteSaved(saved []history.Saved) int {
	deleted := 0
	for _, c := range saved {
		if err := c.Delete(); err != nil {
			r.printError("could not delete the copy of " + r.tilde(filepath.Join(r.home, c.Path)) + " from " + c.Run + ": " + err.Error())
			continue
		}
		deleted++
	}
	if deleted > 0 {
		r.ui().Done("Deleted " + counted(deleted, "copy") + ".")
		r.println("If one held a password or key, change that too: a backup or the state repo's git history may still have it.")
	}
	if deleted < len(saved) {
		return 1
	}
	return 0
}
