package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/machine"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/wording"
)

// History lists the runs that have a record, newest first, or with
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

// warnOfCutOff warns that the last run to apply changes was cut off, when it
// was and no run has told the user (tellCutOff), and returns that run. The
// caller's command holds macelium's lock.
func (r *Run) warnOfCutOff() (history.Run, bool) {
	last, ok := history.CutOff(r.stateDir())
	if ok {
		r.warn(cutOffLine(last))
	}
	return last, ok
}

// tellCutOff is warnOfCutOff for a command that settles what differs: the run
// it warns of isn't warned of again.
func (r *Run) tellCutOff() {
	last, ok := r.warnOfCutOff()
	if !ok {
		return
	}
	if err := last.MarkTold(); err != nil {
		r.warn("could not record that you were told of it: " + err.Error())
	}
}

// cutOffLine says that run was cut off, when it started, and what it was
// doing.
func cutOffLine(run history.Run) string {
	doing := "applying changes"
	if run.Step != nil {
		doing = "running " + run.Step.Name
		if len(run.Step.Packages) > 0 {
			doing += ": " + strings.Join(run.Step.Packages, ", ")
		}
	}
	return term.OneLine("The last " + run.Command + ", on " + run.Started.Local().Format("Jan 2 at 15:04") + ", was cut off while " + doing + ".")
}

// listRuns prints each run: its name, command, what it changed and whether
// it ended badly. On a terminal, the paths it changed follow it; elsewhere
// each run stays one line, for scripts.
func (s *Session) listRuns(runs []history.Run) {
	if len(runs) == 0 {
		s.println(wording.Fill("macelium has no record of changing a file on this {machine}."))
		return
	}
	var table strings.Builder
	w := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "RUN\tCOMMAND\tCHANGED")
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
			if run.Applying != nil {
				// It may have changed packages or settings.
				line = "no files changed"
			}
		}
		switch {
		case run.Interrupted():
			line += "   interrupted"
		case run.Failed() || run.Status != nil && run.Status.State == history.Failed:
			line += "   failed"
		case run.Status != nil && run.Status.State == history.Stopped:
			line += "   stopped"
		}
		// A command names paths, which can hold a newline or a tab.
		fmt.Fprintf(w, "%s\t%s\t%s\n", run.Name, term.OneLine(run.Command), line)
	}
	_ = w.Flush()
	f := s.outFile()
	if f == nil || !term.IsTerminal(f) {
		s.printf("%s", table.String())
		return
	}
	// The header, then a line for each run.
	for i, line := range strings.Split(strings.TrimSuffix(table.String(), "\n"), "\n") {
		s.println(line)
		if i == 0 {
			continue
		}
		var rows [][]string
		for _, e := range runs[i-1].Entries {
			if e.Outcome == history.Changed {
				rows = append(rows, []string{pastTense(e.Effect), term.OneLine(s.tilde(filepath.Join(s.home, e.Path)))})
			}
		}
		s.ui().Rows(rows)
	}
}

// listEntries prints each run's entry for rel, a path from the home folder,
// or for a folder or symlink that holds it, or for the file a write to rel
// lands on.
func (s *Session) listEntries(runs []history.Run, rel string) {
	keys := s.lookups(rel)
	var lines []string
	noted := false
	for _, run := range runs {
		key, e, ok := holding(run, keys)
		if !ok {
			continue
		}
		what := pastTense(e.Effect)
		switch e.Outcome {
		case history.Pending:
			what = "interrupted"
		case history.Left:
			what = "left"
		}
		copy := "none"
		switch c := run.CopyOf(key); {
		case c.Link:
			copy = "inside " + s.tilde(filepath.Join(s.home, c.Of)) + " (symlink)"
		case c.Expired:
			copy = "expired"
		case c.Deleted:
			copy = "deleted"
		case c.Path != "":
			copy = "kept"
		}
		who, ok := decidedBy[e.Why]
		if !ok {
			who = string(e.Why)
		}
		line := fmt.Sprintf("%s\t%s\t%s\t%s\t%s", run.Name, run.Command, what, who, copy)
		if e.Reason != "" {
			line += "\t" + e.Reason
			noted = true
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		s.println(s.noRecord(runs, rel))
		return
	}
	header := "RUN\tCOMMAND\tCHANGE\tDECIDED BY\tCOPY"
	if noted {
		header += "\tNOTE"
	}
	w := tabwriter.NewWriter(s.Out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, header)
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
	_ = w.Flush()
}

// decidedBy is who history says made the decision to change a file.
var decidedBy = map[history.Why]string{history.Asked: "you", history.Followed: "macelium"}

// noRecord returns that macelium has no record of rel, a path from the home
// folder, naming the recorded paths closest to it, since that is often a typo.
func (s *Session) noRecord(runs []history.Run, rel string) string {
	path := filepath.Join(s.home, rel)
	lines := []string{"macelium has no record of changing " + s.tilde(path) + "."}
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		lines[0] = s.tilde(path) + " doesn't exist, and macelium has no record of changing it."
	}
	if near := nearest(recorded(runs), rel); len(near) > 0 {
		for i, p := range near {
			near[i] = "~/" + p
		}
		lines = append(lines, "Did you mean "+strings.Join(near, " or ")+"?")
	}
	return strings.Join(append(lines, "Run `macelium history local` to list every run."), "\n")
}

// recorded returns the paths the runs have an entry for, from the home
// folder, sorted.
func recorded(runs []history.Run) []string {
	var paths []string
	for _, run := range runs {
		for _, e := range run.Entries {
			paths = append(paths, e.Path)
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// RecordedPaths returns the paths the history has a record of that start
// with typed, written from ~ and from the home folder. The shell's completion
// script expands a ~ before macelium sees it, so typed can't say which form
// is on the command line, and the shell keeps the one that matches. A
// relative path has none.
func (s *Session) RecordedPaths(typed string) []string {
	if typed != "" && !strings.HasPrefix(typed, "/") && !strings.HasPrefix(typed, "~") {
		return nil
	}
	runs, _ := history.Runs(s.stateDir())
	var matched []string
	for _, rel := range recorded(runs) {
		for _, path := range []string{"~/" + rel, s.home + "/" + rel} {
			if strings.HasPrefix(path, typed) || strings.HasPrefix(path, s.tilde(typed)) {
				matched = append(matched, path)
			}
		}
	}
	return matched
}

// nearest returns the up to three paths closest to rel by edit distance,
// closest first, leaving out those too far from it to be a typo of it.
func nearest(paths []string, rel string) []string {
	most := max(2, len(rel)/3)
	type scored struct {
		path     string
		distance int
	}
	var close []scored
	for _, p := range paths {
		if d := distance(p, rel); d <= most {
			close = append(close, scored{p, d})
		}
	}
	slices.SortStableFunc(close, func(a, b scored) int { return a.distance - b.distance })
	var near []string
	for _, c := range close[:min(3, len(close))] {
		near = append(near, c.path)
	}
	return near
}

// distance returns the Levenshtein distance between a and b, by bytes.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// pastTense is how history says a change was made.
func pastTense(effect history.Effect) string {
	return map[history.Effect]string{history.Create: "created", history.Replace: "replaced", history.Edit: "edited", history.Remove: "removed"}[effect]
}

// Restore puts back the copy of a path from a run, or from the newest run
// with one that isn't a restore, and returns restore's exit status.
func (s *Session) Restore(args []string) int {
	r := s.newRun()
	// Named from the home folder, wherever it was typed from.
	if rel, err := r.fromHome(args[0]); err == nil {
		r.withArgs(append([]string{r.tilde(filepath.Join(r.home, rel))}, args[1:]...))
	} else {
		r.withArgs(args)
	}
	status := r.ended(r.restore(args))
	r.endRecord(status)
	return status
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
	keys := s.lookups(rel)
	if !slices.ContainsFunc(runs, func(run history.Run) bool { _, _, ok := holding(run, keys); return ok }) {
		s.printError(s.noRecord(runs, rel))
		return 1
	}
	run, key, copy, err := s.copyToRestore(runs, rel, keys, args[1:])
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	path, err := s.restoreTo(copy.Path, filepath.Join(s.home, key))
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	if err := s.refuseLowerContract(copy.Path, path); err != nil {
		s.printError(err.Error())
		return 1
	}
	if err := s.history.Save(history.Change{Path: path, Effect: history.Replace, By: restoreWriter, Why: history.Asked}).Err(); err != nil {
		s.printError(err.Error())
		return 1
	}
	if err := history.Put(copy.Path, path); err != nil {
		s.history.Left(path, err.Error())
		s.printError("could not restore " + shown + ": " + err.Error())
		return 1
	}
	if s.repo == "" {
		s.findCheckout()
	}
	if err := dotfiles.RecordSync(s.env(), path); err != nil {
		fmt.Fprintln(s.Err, "Warning: could not record whether "+shown+" is as last synced: "+err.Error())
	}
	s.println("Restored " + shown + " as it was before " + run.Command + " on " + run.Started.Local().Format("2006-01-02 15:04") + ".")
	return 0
}

// refuseLowerContract returns why the copy can't be put back at path when
// the file declaring this Mac's contract is path or inside it: a copy that
// would leave a lower contract than the file declares now, since nothing
// macelium does lowers it, or one declaring none this macelium reads. A copy
// of a folder without the file declares the base contract, as a Mac does.
func (s *Session) refuseLowerContract(copy, path string) error {
	file := machine.ContractFile(s.home)
	lands, err := s.history.LandsOn(file)
	if err != nil {
		return err
	}
	inside, ok := strings.CutPrefix(lands, path)
	if !ok || inside != "" && !strings.HasPrefix(inside, "/") {
		return nil
	}
	shown := s.tilde(file)
	current, err := machine.ReadContract(s.home)
	if err != nil {
		return err
	}
	restored := machine.BaseContract
	data, err := os.ReadFile(copy + inside)
	switch {
	case err == nil:
		if restored, err = machine.ParseContract(shown+"'s copy", data); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist) || inside == "":
		return err
	}
	if restored < current {
		return fmt.Errorf(wording.Fill("%s can't go back to {machine} contract %d: this {machine}'s files are written to contract %d"), shown, restored, current)
	}
	return nil
}

// restoreWriter is the writer a restore's entries name.
const restoreWriter = "restore"

// isRestore reports whether the run was a restore: one whose every entry is
// the restore's.
func isRestore(run history.Run) bool {
	return len(run.Entries) > 0 && !slices.ContainsFunc(run.Entries, func(e history.Entry) bool { return e.By != restoreWriter })
}

// copyToRestore returns the run, the one of keys, rel's lookups, its copy is
// of, and the copy to restore: from the run named in args, or the newest with
// one that isn't a restore.
func (s *Session) copyToRestore(runs []history.Run, rel string, keys []string, args []string) (history.Run, string, history.Copy, error) {
	shown := s.tilde(filepath.Join(s.home, rel))
	var had []string
	expired, deleted := false, false
	for _, run := range runs {
		key, _, ok := holding(run, keys)
		if !ok {
			continue
		}
		c := run.CopyOf(key)
		chosen := len(args) == 0 && !isRestore(run) || len(args) > 0 && run.Name == args[0]
		switch {
		case chosen && c.Link:
			return history.Run{}, "", c, fmt.Errorf("%s was a symlink in %s, so its copy holds the symlink and not %s: restore %s instead", s.tilde(filepath.Join(s.home, c.Of)), run.Name, shown, s.tilde(filepath.Join(s.home, c.Of)))
		case chosen && c.Path != "":
			return run, key, c, nil
		case c.Path != "":
			had = append(had, run.Name)
		case c.Expired:
			expired = true
		case c.Deleted:
			deleted = true
		}
	}
	switch {
	case len(args) > 0 && !slices.ContainsFunc(runs, func(r history.Run) bool { return r.Name == args[0] }):
		return history.Run{}, "", history.Copy{}, fmt.Errorf("no run %s: `macelium history local %s` lists the runs with a copy", args[0], shown)
	case len(args) > 0 && len(had) > 0:
		return history.Run{}, "", history.Copy{}, fmt.Errorf("%s has no copy of %s. These do: %s", args[0], shown, strings.Join(had, ", "))
	case len(had) > 0:
		// Only restores kept one.
		return history.Run{}, "", history.Copy{}, fmt.Errorf("only restores kept a copy of %s, which a run must be named to put back: %s", shown, strings.Join(had, ", "))
	case expired:
		if days, ok := s.historyDays(); ok {
			return history.Run{}, "", history.Copy{}, fmt.Errorf("the copy of %s expired: copies are kept for %d days (macelium config get %s)", shown, days, historyDaysKey)
		}
		return history.Run{}, "", history.Copy{}, fmt.Errorf("the copy of %s expired", shown)
	case deleted:
		return history.Run{}, "", history.Copy{}, fmt.Errorf("the copy of %s was deleted with `macelium history forget`", shown)
	}
	return history.Run{}, "", history.Copy{}, errors.New("macelium kept no copy of " + shown)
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

// lookups returns the paths from the home folder that a run records a change
// to rel under: rel, then the file a write to rel lands on when a symlink
// leads elsewhere in the home folder, since a writer records the file it
// changed. The symlink is followed as it is now; one that can't be followed
// leaves rel alone, which is looked up as typed.
func (s *Session) lookups(rel string) []string {
	keys := []string{rel}
	lands, err := s.history.LandsOn(filepath.Join(s.home, rel))
	if err != nil {
		return keys
	}
	if landed, ok := strings.CutPrefix(lands, s.home+"/"); ok && landed != rel {
		keys = append(keys, landed)
	}
	return keys
}

// holding returns the first of keys the run holds an entry for, and that
// entry. The run's copy is looked up under the same key, so both are of one
// change.
func holding(run history.Run, keys []string) (string, history.Entry, bool) {
	for _, key := range keys {
		if e, ok := run.Holding(key); ok {
			return key, e, true
		}
	}
	return "", history.Entry{}, false
}

// fromHome returns arg, a path as the user types it, from the home folder.
func (s *Session) fromHome(arg string) (string, error) {
	path := arg
	switch {
	case path == "":
		// Abs would make it the working directory.
		return "", errors.New("no path given")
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
