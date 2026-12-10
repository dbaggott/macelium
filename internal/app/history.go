package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/dbaggott/macelium/internal/history"
)

// History lists the runs that changed the home folder, newest first, or with
// a path, each run's entry for it, and returns history's exit status.
func (s *Session) History(args []string) int {
	runs, err := history.Runs(s.stateDir())
	if err != nil {
		fmt.Fprintln(s.Err, "Warning: "+err.Error())
	}
	if len(args) == 0 {
		s.listRuns(runs)
		return 0
	}
	rel, err := s.fromHome(args[0])
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	s.listEntries(runs, rel)
	return 0
}

// listRuns prints each run: its name, command, what it changed and whether
// it ended badly.
func (s *Session) listRuns(runs []history.Run) {
	if len(runs) == 0 {
		s.println("macelium has no record of changing a file on this Mac.")
		return
	}
	w := tabwriter.NewWriter(s.Out, 0, 0, 2, ' ', 0)
	for _, run := range runs {
		counts := map[history.Effect]int{}
		for _, e := range run.Entries {
			if e.Outcome == history.Changed {
				counts[e.Effect]++
			}
		}
		var changed []string
		for _, effect := range []history.Effect{history.Replace, history.Edit, history.Remove, history.Create} {
			if counts[effect] > 0 {
				changed = append(changed, fmt.Sprintf("%d %s", counts[effect], pastTense(effect)))
			}
		}
		line := strings.Join(changed, " · ")
		if line == "" {
			line = "nothing changed"
		}
		switch {
		case run.Interrupted():
			line += "   interrupted"
		case run.Failed() || run.Status != nil && run.Status.State == history.Failed:
			line += "   failed"
		case run.Status != nil && run.Status.State == history.Stopped:
			line += "   stopped"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", run.Name, run.Command, line)
	}
	_ = w.Flush()
}

// listEntries prints each run's entry for rel, a path from the home folder,
// or for a folder or symlink that holds it.
func (s *Session) listEntries(runs []history.Run, rel string) {
	w := tabwriter.NewWriter(s.Out, 0, 0, 2, ' ', 0)
	found := false
	for _, run := range runs {
		e, ok := run.Holding(rel)
		if !ok {
			continue
		}
		found = true
		what := pastTense(e.Effect)
		switch e.Outcome {
		case history.Pending:
			what = "interrupted"
		case history.Left:
			what = "left"
		}
		copy := "no copy"
		switch c := run.CopyOf(rel); {
		case c.Link:
			copy = "inside " + s.tilde(filepath.Join(s.home, c.Of)) + " (symlink)"
		case c.Expired:
			copy = "copy expired"
		case c.Path != "":
			copy = "copy kept"
		}
		line := fmt.Sprintf("%s\t%s\t%s\t%s\t%s", run.Name, run.Command, what, e.Why, copy)
		if e.Reason != "" {
			line += "\t" + e.Reason
		}
		fmt.Fprintln(w, line)
	}
	_ = w.Flush()
	if !found {
		s.println("macelium has no record of changing " + s.tilde(filepath.Join(s.home, rel)) + ".")
	}
}

// pastTense is how history says a change was made.
func pastTense(effect history.Effect) string {
	return map[history.Effect]string{history.Create: "created", history.Replace: "replaced", history.Edit: "edited", history.Remove: "removed"}[effect]
}

// Restore puts back the copy of a path from a run, or from the newest run
// with one that isn't a restore, and returns restore's exit status.
func (s *Session) Restore(args []string) int {
	s.withArgs(args)
	return s.endHistory(s.restore(args))
}

func (s *Session) restore(args []string) int {
	rel, err := s.fromHome(args[0])
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	shown := s.tilde(filepath.Join(s.home, rel))
	runs, err := history.Runs(s.stateDir())
	if err != nil {
		fmt.Fprintln(s.Err, "Warning: "+err.Error())
	}
	run, copy, err := s.copyToRestore(runs, rel, args[1:])
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	path, err := s.restoreTo(copy.Path, filepath.Join(s.home, rel))
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	if err := s.history.Save(history.Change{Path: path, Effect: history.Replace, By: "restore", Why: history.Asked}).Err(); err != nil {
		s.printError(err.Error())
		return 1
	}
	if err := history.Put(copy.Path, path); err != nil {
		s.history.Left(path, err.Error())
		s.printError("could not restore " + shown + ": " + err.Error())
		return 1
	}
	s.println("Restored " + shown + " from " + run + ".")
	return 0
}

// copyToRestore returns the run and its copy of rel to restore: from the run
// named in args, or the newest with one that isn't a restore.
func (s *Session) copyToRestore(runs []history.Run, rel string, args []string) (string, history.Copy, error) {
	shown := s.tilde(filepath.Join(s.home, rel))
	var had []string
	expired := false
	for _, run := range runs {
		c := run.CopyOf(rel)
		chosen := len(args) == 0 && !strings.HasPrefix(run.Command, "restore") || len(args) > 0 && run.Name == args[0]
		switch {
		case chosen && c.Link:
			return "", c, fmt.Errorf("%s was a symlink in %s, so its copy holds the symlink and not %s: restore %s instead", s.tilde(filepath.Join(s.home, c.Of)), run.Name, shown, s.tilde(filepath.Join(s.home, c.Of)))
		case chosen && c.Path != "":
			return run.Name, c, nil
		case c.Path != "":
			had = append(had, run.Name)
		case c.Expired:
			expired = true
		}
	}
	switch {
	case len(args) > 0 && !slices.ContainsFunc(runs, func(r history.Run) bool { return r.Name == args[0] }):
		return "", history.Copy{}, fmt.Errorf("no run %s: `macelium history %s` lists the runs with a copy", args[0], shown)
	case len(args) > 0 && len(had) > 0:
		return "", history.Copy{}, fmt.Errorf("%s has no copy of %s. These do: %s", args[0], shown, strings.Join(had, ", "))
	case len(had) > 0:
		// Only restores kept one.
		return "", history.Copy{}, fmt.Errorf("only restores kept a copy of %s, which a run must be named to put back: %s", shown, strings.Join(had, ", "))
	case expired:
		return "", history.Copy{}, fmt.Errorf("the copy of %s expired: copies are kept for %d days", shown, history.Days)
	}
	return "", history.Copy{}, errors.New("macelium kept no copy of " + shown)
}

// restoreTo returns where the copy of path goes: what is at path, through any
// symlink on the way, and through one at path when the copy is a file. It
// must be in the home folder and outside the state repo's checkout, which
// must be found to say so.
func (s *Session) restoreTo(copy, path string) (string, error) {
	dir, err := s.history.LandsOn(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	to := filepath.Join(dir, filepath.Base(path))
	if info, err := os.Lstat(copy); err == nil && info.Mode().IsRegular() {
		if to, err = s.history.LandsOn(to); err != nil {
			return "", err
		}
	}
	leads := s.tilde(path) + " leads to " + s.tilde(to)
	checkout, err := chezmoiCheckout()
	if err == nil {
		checkout, err = s.history.LandsOn(checkout)
	}
	if err != nil {
		return "", errors.New("the state repo's checkout, which nothing is restored into, could not be found: " + err.Error())
	}
	if to == checkout || strings.HasPrefix(to, checkout+"/") {
		return "", errors.New(leads + ", which is in the state repo's checkout")
	}
	if !strings.HasPrefix(to, s.home+"/") {
		return "", errors.New(leads + ", which is outside your home folder")
	}
	return to, nil
}

// fromHome returns arg, a path as the user types it, from the home folder.
func (s *Session) fromHome(arg string) (string, error) {
	path := arg
	switch {
	case path == "~":
		path = s.home
	case strings.HasPrefix(path, "~/"):
		path = filepath.Join(s.home, path[2:])
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(s.home); err == nil {
		if rel, ok := strings.CutPrefix(path, real+"/"); ok {
			path = filepath.Join(s.home, rel)
		}
	}
	rel, ok := strings.CutPrefix(path, s.home+"/")
	if !ok {
		return "", errors.New(arg + " is not in your home folder")
	}
	return rel, nil
}
