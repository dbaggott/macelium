package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/repo"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/miseconfig"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/wording"
)

// catalogWord is config's command that shows the catalog, or, with addWord or
// removeWord and a path, changes the user's part of it, in the state repo.
const (
	catalogWord = "catalog"
	addWord     = "add"
	removeWord  = "remove"
	osWord      = "os"
)

// userList returns the user's part of the catalog and their marks, and whether
// this Mac has a state repo to hold them.
func (s *Session) userList() (list dotfiles.SharedList, ok bool, err error) {
	s.findCheckout()
	switch {
	case s.repo != "":
		list, err = dotfiles.ReadList(s.repo)
		return list, true, err
	case s.missingManifest, s.neverSetUp():
		return list, false, nil
	}
	return list, false, errors.New(s.repoDetail)
}

// CatalogEntries returns the paths `macelium config catalog remove` takes that
// start with typed. The shell gives a path typed with ~ as an absolute one.
func (s *Session) CatalogEntries(typed string) []string {
	list, _, _ := s.userList()
	var entries []string
	for _, entry := range list.Lines.Added() {
		if strings.HasPrefix(entry, s.tilde(typed)) || strings.HasPrefix(entry, "!"+s.tilde(strings.TrimPrefix(typed, "!"))) {
			entries = append(entries, entry)
		}
	}
	return entries
}

// configCatalog runs `macelium config catalog` with args, and returns its exit
// status. On a state repo written to a newer contract, it offers the upgrade
// that reads it, after which the upgraded macelium runs the command as typed.
func (r *Run) configCatalog(args []string) int {
	// cobra drops a `--` from args, which os.Args keeps.
	r.argv = os.Args[1:]
	r.upgradedFrom()
	switch {
	case len(args) == 0:
		return r.printCatalog()
	case args[0] != addWord && args[0] != removeWord && args[0] != osWord:
		r.printError("unknown command '" + args[0] + "': catalog takes add <path>, remove <path>, or os <path> macos|linux|both")
		return 1
	case args[0] == osWord && len(args) != 3:
		r.printError("os takes a path, then macos, linux or both. Put quotes around a path with spaces.")
		return 1
	case args[0] != osWord && len(args) != 2:
		r.printError(args[0] + " takes one path. Put quotes around one with spaces, or a pattern.")
		return 1
	}
	r.findCheckout()
	if r.manifestFailed {
		r.refuseManifest()
		return 1
	}
	if r.repo == "" {
		r.refuseMissingCheckout()
		return 1
	}
	if !r.requireIgnored() {
		return 1
	}
	var err error
	switch args[0] {
	case addWord:
		err = r.addToCatalog(args[1])
	case removeWord:
		err = r.removeFromCatalog(args[1])
	case osWord:
		err = r.markForOS(args[1], args[2])
	}
	if err != nil {
		// The manifest refused only once the pull brought a newer one.
		if r.manifestFailed {
			r.refuseManifest()
			return 1
		}
		return r.printFailure(err)
	}
	return 0
}

// printFailure prints err, a config command's failure, with its detail when it
// is a stopError, and returns 1.
func (s *Session) printFailure(err error) int {
	s.printError(err.Error())
	stop := &stopError{}
	if errors.As(err, &stop) && stop.detail != "" {
		fmt.Fprintln(s.Err, component.Indent(stop.detail))
	}
	return 1
}

// printCatalog prints the default files by app, the files the user added, then
// what the catalog is.
func (r *Run) printCatalog() int {
	list, _, err := r.userList()
	switch {
	case err != nil && r.manifestFailed:
		r.refuseManifest()
		return 1
	case err != nil:
		r.printError(err.Error())
		return 1
	}
	r.println("Default:")
	var rows [][]string
	for _, a := range dotfiles.BuiltIn() {
		rows = append(rows, []string{a.Name, strings.Join(fromHome(a.Files), ", ")})
	}
	r.ui().Rows(rows)
	if added := list.Lines.Added(); len(added) > 0 {
		r.println("\nAdded by you:\n  " + strings.Join(added, "\n  "))
	}
	if len(list.Marks) > 0 {
		r.println("\nMarked by you:")
		var rows [][]string
		for _, m := range list.Marks {
			rows = append(rows, []string{"~/" + m.Path, m.OS.Only()})
		}
		r.ui().Rows(rows)
	}
	intro := "The catalog above tells macelium what to look for during diff and resolve.\n" +
		"Entries can be exact paths, glob patterns (~/.zsh/**), or exclusions (!~/.zsh/*.local.zsh).\n" +
		"Rules are read top to bottom—if multiple lines match a file, the last one wins."
	r.println("\n" + intro)
	if r.repo != "" {
		r.println("To add an entry, or remove one you've added:")
		r.println(r.ui().Paint("  macelium config catalog add|remove <path or pattern>", ui.Dim))
	}
	return 0
}

func fromHome(rels []string) []string {
	shown := make([]string, len(rels))
	for i, rel := range rels {
		shown[i] = "~/" + rel
	}
	return shown
}

// pathFromHome returns the path a command was given, absolute, from ~/ or from
// the current folder, as one from the home directory. It follows no symlink.
func (s *Session) pathFromHome(given string) (string, error) {
	path := given
	if rest, ok := strings.CutPrefix(given+"/", "~/"); ok {
		path = filepath.Join(s.home, rest)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(s.home, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New(path + " is outside your home folder.")
	}
	return rel, nil
}

// neverShared returns macelium's own files, derived from where it puts them:
// its folders, whole, the checkout, chezmoi's config, and the local files it
// writes in other tools' folders.
func (s *Session) neverShared() component.NeverShared {
	thisMac := func(shown string) string {
		return shown + wording.Fill(" is for this {machine} only, so it can't be added.")
	}
	own := component.NeverShared{
		component.NewOwn(paths.MaceliumConfig(s.home), true, thisMac),
		component.NewOwn(s.stateDir(), true, thisMac),
		component.NewOwn(s.logsDir(), true, thisMac),
		component.NewOwn(miseconfig.LocalConfig(s.home), false, thisMac),
		component.NewOwn(s.reposDir(), true, func(shown string) string {
			return shown + " is in a state repo's clone, so it can't be added."
		}),
		component.NewOwn(s.chezmoiConfigDir(), true, func(shown string) string {
			return "chezmoi can't manage its own config, " + shown + "."
		}),
	}
	for _, rel := range dotfiles.Companions() {
		own = append(own, component.NewOwn(filepath.Join(s.home, rel), false, thisMac))
	}
	for _, rel := range platform.Current().OwnFiles {
		own = append(own, component.NewOwn(filepath.Join(s.home, rel), false, thisMac))
	}
	if s.repo != "" {
		own = append(own, component.NewOwn(s.repo, true, func(shown string) string {
			return shown + " is in " + s.stateRepoName() + "'s checkout, so it can't be added."
		}))
	}
	return own
}

// cannotCatalog returns why the file rel can't be added to the catalog, or nil.
func (s *Session) cannotCatalog(rel string) error {
	target := filepath.Join(s.home, rel)
	shown := s.tilde(target)
	own, refused := s.neverShared().Of(target)
	switch {
	case paths.IsDir(target):
		return errors.New(shown + " is a folder. Add " + shown + "/* for its own files, or " + shown + "/** for every file in it.")
	case refused:
		return errors.New(own.Why(shown))
	case !dotfiles.CanList(rel):
		return errors.New(strconv.Quote(shown) + " can't be added: its path has a tab, a line break, or a space at its start or end.")
	}
	return nil
}

// catalogLine returns the catalog line a command was given: a path or a
// pattern, absolute, from ~/ or from the current folder, starting ! for an
// exclusion.
func (s *Session) catalogLine(given string) (dotfiles.Line, error) {
	rest, exclude := strings.CutPrefix(given, "!")
	rel, err := s.pathFromHome(rest)
	if err != nil {
		return dotfiles.Line{}, err
	}
	return dotfiles.Line{Path: rel, Exclude: exclude}, nil
}

func (r *Run) addToCatalog(given string) error {
	line, err := r.catalogLine(given)
	if err != nil {
		return err
	}
	if !line.Exclude && !line.IsPattern() {
		return r.addFile(line)
	}
	if !dotfiles.CanList(line.Path) {
		return errors.New(strconv.Quote(line.Shown()) + " can't be added: it has a tab, a line break, or a space at its start or end.")
	}
	list, err := r.latestList()
	if err != nil {
		return err
	}
	at := list.Lines.Index(line.Path)
	if at >= 0 && list.Lines[at].Exclude == line.Exclude {
		elsewhere, err := r.patternSharedElsewhere(list, line)
		if err != nil {
			return err
		}
		r.println(strings.TrimSpace(line.Shown() + " is already in the catalog. " + elsewhere))
		return r.stopIgnoringPattern(line)
	}
	before, err := dotfiles.NewCatalog(list.Lines).Matches(r.env())
	if err != nil {
		return err
	}
	if at >= 0 {
		list.Lines = slices.Delete(list.Lines, at, at+1)
	}
	list.Lines = append(list.Lines, line)
	after, err := dotfiles.NewCatalog(list.Lines).Matches(r.env())
	if err != nil {
		return err
	}
	var files []string
	if line.Exclude {
		for _, m := range before {
			kept := slices.ContainsFunc(after, func(a dotfiles.Match) bool { return a.Rel == m.Rel })
			if !kept && paths.IsFile(filepath.Join(r.home, m.Rel)) {
				files = append(files, m.Rel)
			}
		}
	} else {
		for _, m := range after {
			if m.Pattern == line.Path {
				files = append(files, m.Rel)
			}
		}
	}
	slices.Sort(files)
	elsewhere, err := r.patternSharedElsewhere(list, line)
	if err != nil {
		return err
	}
	if elsewhere == "" && !r.previewLine(line, files) {
		r.println("Nothing was changed.")
		return nil
	}
	change := "add " + line.Shown() + " to the catalog"
	if err := r.pushCatalog(list, change); err != nil {
		return err
	}
	switch {
	case line.Exclude:
		r.println("Added " + line.Shown() + " to the catalog: macelium no longer looks at what it matches.")
	case elsewhere != "":
		r.println("Added " + line.Shown() + " to the catalog. " + elsewhere)
	default:
		r.println("Added " + line.Shown() + " to the catalog. Run `macelium resolve` to add the files " + r.stateRepoName() + " lacks.")
	}
	err = r.stopIgnoringPattern(line)
	if r.isPublic() {
		r.println(r.stateRepoName() + " is public: anyone can read this pattern.")
	}
	return err
}

// previewLine lists the files on this Mac a line adds to or, as an exclusion,
// takes out of the catalog, and reports whether to save it. Past
// dotfiles.WideMatches, it asks twice, saying that the pattern is likely a
// mistake, then that it slows every check.
func (s *Session) previewLine(line dotfiles.Line, files []string) bool {
	what := "matches"
	if line.Exclude {
		what = "takes out"
	}
	switch n := len(files); {
	case n == 0:
		s.println(line.Shown() + " " + what + wording.Fill(" no file on this {machine}."))
		return true
	case n <= dotfiles.WideMatches:
		s.println(fmt.Sprintf(wording.Fill("%s %s %s on this {machine}:"), line.Shown(), what, plural(n, "file")))
		for _, rel := range files {
			s.println("  ~/" + rel)
		}
		return true
	case line.Exclude:
		s.println(fmt.Sprintf(wording.Fill("%s %s %d files on this {machine}."), line.Shown(), what, n))
		return true
	default:
		mistake := fmt.Sprintf(wording.Fill("%s matches %d files on this {machine}, more than %d, so it is likely a mistake. Add it anyway?"), line.Shown(), n, dotfiles.WideMatches)
		slow := fmt.Sprintf("Every check, the scheduled one included, and every resolve will look at all %d files, which slows them. Add it?", n)
		return s.confirm(mistake, false) == 0 && s.confirm(slow, false) == 0
	}
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// addFile adds the catalog line that names one file.
func (r *Run) addFile(line dotfiles.Line) error {
	rel := line.File()
	line = dotfiles.FileLine(rel, false)
	already := "~/" + rel + " is already in the catalog."
	if dotfiles.IsBuiltIn(rel) {
		r.println(already)
		return r.stopIgnoring(rel)
	}
	if err := r.cannotCatalog(rel); err != nil {
		return err
	}
	list, err := r.latestList()
	if err != nil {
		return err
	}
	elsewhere, err := r.sharedElsewhere(rel)
	if err != nil {
		return err
	}
	if dotfiles.NewCatalog(list.Lines).Has(rel) {
		r.println(strings.TrimSpace(already + " " + elsewhere))
		return r.stopIgnoring(rel)
	}
	if at := list.Lines.Index(line.Path); at >= 0 {
		list.Lines = slices.Delete(list.Lines, at, at+1)
	}
	list.Lines = append(list.Lines, line)
	if err := r.pushCatalog(list, "add ~/"+rel+" to the catalog"); err != nil {
		return err
	}
	target := filepath.Join(r.home, rel)
	next := "Run `macelium resolve` to add the file to " + r.stateRepoName() + "."
	if elsewhere != "" {
		next = elsewhere
	} else if dotfiles.Manages(target) {
		next = r.stateRepoName() + " already has the file."
	} else if !paths.IsFile(target) {
		next = wording.Fill("The file isn't on this {machine}.")
	}
	r.println("Added ~/" + rel + " to the catalog. " + next)
	err = r.stopIgnoring(rel)
	if r.isPublic() {
		r.println(r.stateRepoName() + " is public: anyone can read this path.")
	}
	return err
}

// sharedElsewhere returns where to share the file rel from when it is for
// another OS, so that resolve says nothing of it here, or "".
func (r *Run) sharedElsewhere(rel string) (string, error) {
	o, err := dotfiles.OtherOSOf(r.env(), rel)
	if err != nil || o == "" {
		return "", err
	}
	return "It is for " + o.Only() + ", so it can only be shared from " + o.Machine() + ": create or change it on one, then run `macelium resolve` there.", nil
}

// patternSharedElsewhere is sharedElsewhere for the files on this machine that
// line, a pattern in list, matches, when they are all for another OS. It
// returns "" for an exclusion.
func (r *Run) patternSharedElsewhere(list dotfiles.SharedList, line dotfiles.Line) (string, error) {
	if line.Exclude {
		return "", nil
	}
	o, err := dotfiles.NewCatalog(list.Lines).OtherOSOf(r.env(), line.Path)
	if err != nil || o == "" {
		return "", err
	}
	return wording.Fill("The files it matches on this {machine} are for ") + o.Only() + ", so they can only be shared from " + o.Machine() + ": create or change them on one, then run `macelium resolve` there.", nil
}

func (r *Run) removeFromCatalog(given string) error {
	line, err := r.catalogLine(given)
	if err != nil {
		return err
	}
	shown, file := line.Shown(), !line.Exclude && !line.IsPattern()
	rel := line.File()
	if file {
		line = dotfiles.FileLine(rel, false)
		shown = r.tilde(filepath.Join(r.home, rel))
		if dotfiles.IsBuiltIn(rel) {
			return errors.New("~/" + rel + wording.Fill(" is a default file, so it can't be removed. To ignore it on this {machine}, run `macelium resolve`."))
		}
	}
	list, err := r.latestList()
	if err != nil {
		return err
	}
	at := list.Lines.Index(line.Path)
	if at < 0 || list.Lines[at].Exclude != line.Exclude {
		if by, ok := dotfiles.NewCatalog(list.Lines).Decider(rel); ok && file && !by.Exclude {
			return errors.New(shown + " is in the catalog through " + by.Shown() + ". To leave it out, run `macelium config catalog add '" + dotfiles.FileLine(rel, true).Shown() + "'`.")
		}
		return errors.New(shown + " isn't in the catalog.")
	}
	list.Lines = slices.Delete(list.Lines, at, at+1)
	if err := r.pushCatalog(list, "remove "+line.Shown()+" from the catalog"); err != nil {
		return err
	}
	removed := "Removed " + shown + " from the catalog."
	if file && dotfiles.Manages(filepath.Join(r.home, rel)) {
		removed += " " + r.stateRepoName() + " still has the file, so it keeps syncing."
	}
	r.println(removed)
	return nil
}

// markForOS marks the file or script given as for the OS word names alone, or
// for both, on every machine.
func (r *Run) markForOS(given, word string) error {
	o, ok := dotfiles.ParseOS(word)
	if !ok {
		return errors.New("'" + word + "' is not macos, linux or both.")
	}
	rel, err := r.pathFromHome(given)
	if err != nil {
		return err
	}
	list, err := r.latestList()
	if err != nil {
		return err
	}
	rel, folder, err := dotfiles.Target(r.env(), rel)
	if err != nil {
		return err
	}
	if err := r.cannotMark(rel, folder); err != nil {
		return err
	}
	shown := "~/" + rel
	marks := list.Marks.With(rel, o)
	if slices.Equal(marks, list.Marks) {
		r.println(shown + " is already for " + o.Only() + ".")
		return nil
	}
	list.Marks = marks
	byName, err := dotfiles.NowForOneOS(r.env())
	if err != nil {
		return err
	}
	if err := r.pushCatalog(list, "mark "+shown+" as for "+o.Only()); err != nil {
		return err
	}
	r.println(shown + " is now for " + o.Only() + ".")
	for _, line := range byName {
		r.ui().Warn(line)
	}
	if r.isPublic() {
		r.println(r.stateRepoName() + " is public: anyone can read this path.")
	}
	return nil
}

// cannotMark returns why the target rel can't be marked for an OS, or nil;
// folder is whether the state repo has a folder there.
func (s *Session) cannotMark(rel string, folder bool) error {
	target := filepath.Join(s.home, rel)
	shown := s.tilde(target)
	why := dotfiles.CannotMark(rel)
	switch own, refused := s.neverShared().Of(target); {
	case folder || paths.IsDir(target):
		return errors.New(shown + " is a folder. Mark each file in it.")
	case refused:
		return errors.New(own.Why(shown))
	case why != "":
		return errors.New(why)
	case !dotfiles.CanList(rel):
		return errors.New(strconv.Quote(shown) + " can't be marked: its path has a tab, a line break, or a space at its start or end.")
	case dotfiles.Line{Path: rel}.IsPattern() && !paths.IsFile(target) && !dotfiles.Manages(target):
		return errors.New(shown + " is a pattern. Mark one path at a time.")
	}
	return nil
}

// pushCatalog pushes the user's part of the catalog and their marks as list,
// with the change it makes, raising the state repo's contract with it to what
// the list needs when the state repo is written to an older one.
func (r *Run) pushCatalog(list dotfiles.SharedList, change string) error {
	files, err := dotfiles.ListFiles(r.repo, list, 0)
	if err != nil {
		return err
	}
	return r.pushStateFiles(files, change)
}

// stopIgnoringPattern stops ignoring a pattern line's files on this Mac, and
// says so when they were ignored.
func (s *Session) stopIgnoringPattern(line dotfiles.Line) error {
	if line.Exclude {
		return nil
	}
	keys, err := ignored.Keys(s.home)
	if err != nil {
		return err
	}
	want := paths.FoldCase(ignored.Pattern(line.Path).Key)
	keys = slices.DeleteFunc(keys, func(k string) bool { return paths.FoldCase(k) != want })
	if len(keys) == 0 {
		return nil
	}
	s.println(wording.Fill("Its files are no longer ignored on this {machine}."))
	return ignored.Remove(s.history, s.home, keys)
}

// stopIgnoring stops ignoring the file rel on this Mac, and says so when it was
// ignored.
func (s *Session) stopIgnoring(rel string) error {
	was, err := apps.StopIgnoring(s.history, s.env(), filepath.Join(s.home, rel))
	if was && err == nil {
		s.println(wording.Fill("It is no longer ignored on this {machine}."))
	}
	return err
}

// latestList returns the user's part of the catalog and their marks once the checkout has the
// commits it lacked, as latestCheckout has it.
func (s *Session) latestList() (dotfiles.SharedList, error) {
	if err := s.latestCheckout(); err != nil {
		return dotfiles.SharedList{}, err
	}
	return dotfiles.ReadList(s.repo)
}

// latestCheckout gives the checkout the commits it lacks. It fails with any
// commit not yet pushed, which a push of a change would push too.
func (s *Session) latestCheckout() error {
	r := repo.New().(*repo.Component)
	s.withSpinner("Fetching the state repo", func() { r.Check(s.env(), false) })
	if check := r.Checks()[0]; check.Result == component.Error {
		return &stopError{first: "couldn't fetch " + s.stateRepoName() + ", so nothing was changed.", detail: check.Detail}
	}
	u, err := staterepo.FindUnpushed(s.repo)
	if err != nil {
		return err
	}
	if len(u.Commits) > 0 {
		return errors.New(s.stateRepoName() + " has commits that aren't pushed yet. Run `macelium resolve` first.")
	}
	if r.Behind() {
		if err := r.FastForward(s.env()); err != nil {
			return &stopError{first: "couldn't pull " + s.stateRepoName() + ", so nothing was changed.", detail: err.Error()}
		}
		if s.useCheckout(s.repo); s.manifestFailed {
			return errors.New(s.repoDetail)
		}
	}
	return nil
}

// pushStateFiles commits files, the state repo's files by path with their
// data, alone, with no review, and pushes them, printing nothing unless it
// fails. When it fails the checkout is as it was, unless the commit could be
// neither pushed nor undone.
func (r *Run) pushStateFiles(files map[string][]byte, change string) error {
	err := r.publishStateFiles(files, change, 0, false)
	var failed *stateFilesError
	if !errors.As(err, &failed) {
		return err
	}
	var refused *staterepo.PushError
	switch {
	case failed.kept:
		return &stopError{
			first:  "Could not push to " + r.stateRepoName() + ", or undo the commit. Run `macelium resolve`.",
			detail: failed.err.Error(),
		}
	case errors.As(failed.err, &refused):
		return &stopError{first: "Could not push to " + r.stateRepoName() + ", so nothing was changed.", detail: refused.Output}
	}
	fmt.Fprint(r.Err, failed.printed)
	return &stopError{first: "nothing was changed.", detail: failed.err.Error()}
}

// stateFilesError is why publishStateFiles failed, with what it printed, and
// whether its commit was kept, unpushed, because it could not be undone.
type stateFilesError struct {
	err     error
	printed string
	kept    bool
}

func (e *stateFilesError) Error() string { return e.err.Error() }
func (e *stateFilesError) Unwrap() error { return e.err }

// publishStateFiles commits files, the state repo's files by path with their
// data, alone, with no review, and pushes them, within pushTimeout when it is
// set, undoing the commit when the push fails. The commit is unsigned with
// noSign, and otherwise as git's config says. It prints nothing: a
// *stateFilesError holds what it would have printed. When it fails the
// checkout is as it was, unless the error says the commit was kept.
func (r *Run) publishStateFiles(files map[string][]byte, change string, pushTimeout time.Duration, noSign bool) error {
	var printed strings.Builder
	quiet := r.child(&printed)
	failed := func(err error, kept bool) error {
		quiet.printStopLines()
		return &stateFilesError{err: err, printed: printed.String(), kept: kept}
	}
	rels := slices.Sorted(maps.Keys(files))
	cs, err := staterepo.Open(quiet.changeSetUI(), r.repo, rels)
	if err != nil {
		return failed(err, false)
	}
	err = cs.Edit(func(root string) ([]string, error) {
		for _, rel := range rels {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755); err != nil {
				return rels, err
			}
			if err := os.WriteFile(filepath.Join(root, rel), files[rel], 0o644); err != nil {
				return rels, err
			}
		}
		return rels, nil
	})
	if err == nil {
		err = cs.Commit(staterepo.Commit{Message: "macelium: " + change, Target: r.stateRepoName(), Resume: "run the command again", Validate: validateStateFiles, NoSign: noSign})
	}
	if err != nil {
		return failed(errors.Join(err, cs.Discard()), false)
	}
	cs.BoundPush(pushTimeout)
	r.withSpinner("Pushing to "+r.stateRepoName(), func() { err = cs.Publish(nil) })
	if err == nil {
		r.recordPushed(cs.Root)
		return nil
	}
	u, undoErr := staterepo.FindUnpushed(r.repo)
	if undoErr == nil {
		undoErr = u.Undo()
	}
	if undoErr != nil {
		return failed(errors.Join(err, undoErr), true)
	}
	return failed(err, false)
}
