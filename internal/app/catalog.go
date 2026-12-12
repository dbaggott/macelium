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

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/mise"
	"github.com/dbaggott/macelium/internal/component/repo"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/ui"
)

// catalogWord is config's command that shows the catalog, or, with addWord or
// removeWord and a path, changes the user's part of it, in the state repo.
const (
	catalogWord = "catalog"
	addWord     = "add"
	removeWord  = "remove"
)

// userList returns the user's part of the catalog, and whether this Mac has a
// state repo to hold it.
func (s *Session) userList() (list dotfiles.UserList, ok bool, err error) {
	s.findCheckout()
	switch {
	case s.repo != "":
		list, err = dotfiles.ReadList(s.repo)
		return list, true, err
	case s.missingManifest, !s.manifestFailed && s.chezmoiConfigFile() == "":
		return nil, false, nil
	}
	return nil, false, errors.New(s.repoDetail)
}

// CatalogEntries returns the paths `macelium config catalog remove` takes that
// start with typed. The shell gives a path typed with ~ as an absolute one.
func (s *Session) CatalogEntries(typed string) []string {
	list, _, _ := s.userList()
	var entries []string
	for _, entry := range list.Added() {
		if strings.HasPrefix(entry, s.tilde(typed)) || strings.HasPrefix(entry, "!"+s.tilde(strings.TrimPrefix(typed, "!"))) {
			entries = append(entries, entry)
		}
	}
	return entries
}

// configCatalog runs `macelium config catalog` with args, and returns its exit
// status. On a state repo written to a newer contract, it offers the upgrade
// that reads it, after which the upgraded macelium runs the command as typed.
func (s *Session) configCatalog(args []string) int {
	// cobra drops a `--` from args, which os.Args keeps.
	argv := os.Args[1:]
	s.upgradedFrom()
	switch {
	case len(args) == 0:
		return s.printCatalog(argv)
	case args[0] != addWord && args[0] != removeWord:
		s.printError("unknown command '" + args[0] + "': catalog takes add <path> or remove <path>")
		return 1
	case len(args) != 2:
		s.printError(args[0] + " takes one path. Put quotes around one with spaces, or a pattern.")
		return 1
	}
	s.findCheckout()
	if s.manifestFailed {
		return s.refuseManifest(argv)
	}
	if s.repo == "" {
		return s.refuseMissingCheckout()
	}
	if !s.requireIgnored() {
		return 1
	}
	change := s.addToCatalog
	if args[0] == removeWord {
		change = s.removeFromCatalog
	}
	if err := change(args[1]); err != nil {
		// The manifest refused only once the pull brought a newer one.
		if s.manifestFailed {
			return s.refuseManifest(argv)
		}
		return s.printFailure(err)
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

// printCatalog prints what the catalog is, the files the user added, then the
// default ones by app.
// argv is the command that printed it, which a self-upgrade runs again.
func (s *Session) printCatalog(argv []string) int {
	list, _, err := s.userList()
	switch {
	case err != nil && s.manifestFailed:
		return s.refuseManifest(argv)
	case err != nil:
		s.printError(err.Error())
		return 1
	}
	intro := "The catalog is what macelium looks for when it inventories your Mac in diff\nand resolve: files, patterns such as ~/.zsh/**, and exclusions such as\n!~/.zsh/*.local.zsh. Of the lines that match a file, the last decides."
	if s.repo == "" {
		s.println(intro)
	} else {
		s.println(intro + "\nAdd to it, or remove what you added, with:")
		s.println(s.ui().Paint("  macelium config catalog add|remove <path or pattern>", ui.Dim))
	}
	if added := list.Added(); len(added) > 0 {
		s.println("\nAdded by you:\n  " + strings.Join(added, "\n  "))
	}
	s.println("\nDefault:")
	var rows [][]string
	for _, a := range dotfiles.BuiltIn() {
		rows = append(rows, []string{a.Name, strings.Join(fromHome(a.Files), ", ")})
	}
	s.ui().Rows(rows)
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
	thisMac := func(shown string) string { return shown + " is for this Mac only, so it can't be added." }
	own := component.NeverShared{
		component.NewOwn(paths.MaceliumConfig(s.home), true, thisMac),
		component.NewOwn(s.stateDir(), true, thisMac),
		component.NewOwn(s.logsDir(), true, thisMac),
		component.NewOwn(mise.LocalConfig(s.home), false, thisMac),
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

func (s *Session) addToCatalog(given string) error {
	line, err := s.catalogLine(given)
	if err != nil {
		return err
	}
	if !line.Exclude && !line.IsPattern() {
		return s.addFile(line)
	}
	if !dotfiles.CanList(line.Path) {
		return errors.New(strconv.Quote(line.Shown()) + " can't be added: it has a tab, a line break, or a space at its start or end.")
	}
	list, err := s.latestList()
	if err != nil {
		return err
	}
	at := list.Index(line.Path)
	if at >= 0 && list[at].Exclude == line.Exclude {
		s.println(line.Shown() + " is already in the catalog.")
		return s.stopIgnoringPattern(line)
	}
	before := dotfiles.NewCatalog(list).Matches(s.env())
	if at >= 0 {
		list = slices.Delete(list, at, at+1)
	}
	list = append(list, line)
	after := dotfiles.NewCatalog(list).Matches(s.env())
	var files []string
	if line.Exclude {
		for _, m := range before {
			kept := slices.ContainsFunc(after, func(a dotfiles.Match) bool { return a.Rel == m.Rel })
			if !kept && paths.IsFile(filepath.Join(s.home, m.Rel)) {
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
	if !s.previewLine(line, files) {
		s.println("Nothing was changed.")
		return nil
	}
	change := "add " + line.Shown() + " to the catalog"
	if err := s.pushCatalog(list, change); err != nil {
		return err
	}
	if line.Exclude {
		s.println("Added " + line.Shown() + " to the catalog: macelium no longer looks at what it matches.")
	} else {
		s.println("Added " + line.Shown() + " to the catalog. Run `macelium resolve` to add the files " + s.stateRepoName() + " lacks.")
	}
	err = s.stopIgnoringPattern(line)
	if s.isPublic() {
		s.println(s.stateRepoName() + " is public: anyone can read this pattern.")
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
		s.println(line.Shown() + " " + what + " no file on this Mac.")
		return true
	case n <= dotfiles.WideMatches:
		s.println(fmt.Sprintf("%s %s %s on this Mac:", line.Shown(), what, plural(n, "file")))
		for _, rel := range files {
			s.println("  ~/" + rel)
		}
		return true
	case line.Exclude:
		s.println(fmt.Sprintf("%s %s %d files on this Mac.", line.Shown(), what, n))
		return true
	default:
		mistake := fmt.Sprintf("%s matches %d files on this Mac, more than %d, so it is likely a mistake. Add it anyway?", line.Shown(), n, dotfiles.WideMatches)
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
func (s *Session) addFile(line dotfiles.Line) error {
	rel := line.File()
	line = dotfiles.FileLine(rel, false)
	already := "~/" + rel + " is already in the catalog."
	if dotfiles.IsBuiltIn(rel) {
		s.println(already)
		return s.stopIgnoring(rel)
	}
	if err := s.cannotCatalog(rel); err != nil {
		return err
	}
	list, err := s.latestList()
	if err != nil {
		return err
	}
	if dotfiles.NewCatalog(list).Has(rel) {
		s.println(already)
		return s.stopIgnoring(rel)
	}
	if at := list.Index(line.Path); at >= 0 {
		list = slices.Delete(list, at, at+1)
	}
	list = append(list, line)
	if err := s.pushCatalog(list, "add ~/"+rel+" to the catalog"); err != nil {
		return err
	}
	target := filepath.Join(s.home, rel)
	next := "Run `macelium resolve` to add the file to " + s.stateRepoName() + "."
	if dotfiles.Manages(target) {
		next = s.stateRepoName() + " already has the file."
	} else if !paths.IsFile(target) {
		next = "The file isn't on this Mac."
	}
	s.println("Added ~/" + rel + " to the catalog. " + next)
	err = s.stopIgnoring(rel)
	if s.isPublic() {
		s.println(s.stateRepoName() + " is public: anyone can read this path.")
	}
	return err
}

func (s *Session) removeFromCatalog(given string) error {
	line, err := s.catalogLine(given)
	if err != nil {
		return err
	}
	shown, file := line.Shown(), !line.Exclude && !line.IsPattern()
	rel := line.File()
	if file {
		line = dotfiles.FileLine(rel, false)
		shown = s.tilde(filepath.Join(s.home, rel))
		if dotfiles.IsBuiltIn(rel) {
			return errors.New("~/" + rel + " is a default file, so it can't be removed. To ignore it on this Mac, run `macelium resolve`.")
		}
	}
	list, err := s.latestList()
	if err != nil {
		return err
	}
	at := list.Index(line.Path)
	if at < 0 || list[at].Exclude != line.Exclude {
		if by, ok := dotfiles.NewCatalog(list).Decider(rel); ok && file && !by.Exclude {
			return errors.New(shown + " is in the catalog through " + by.Shown() + ". To leave it out, run `macelium config catalog add '" + dotfiles.FileLine(rel, true).Shown() + "'`.")
		}
		return errors.New(shown + " isn't in the catalog.")
	}
	list = slices.Delete(list, at, at+1)
	if err := s.pushCatalog(list, "remove "+line.Shown()+" from the catalog"); err != nil {
		return err
	}
	removed := "Removed " + shown + " from the catalog."
	if file && dotfiles.Manages(filepath.Join(s.home, rel)) {
		removed += " " + s.stateRepoName() + " still has the file, so it keeps syncing."
	}
	s.println(removed)
	return nil
}

// pushCatalog pushes the user's part of the catalog as list, with the change it
// makes, raising the state repo's contract to dotfiles.PatternContract with it
// when the list needs that contract and the state repo is written to an
// older one.
func (s *Session) pushCatalog(list dotfiles.UserList, change string) error {
	files := map[string][]byte{dotfiles.ListFile: []byte(list.String())}
	if list.NeedsPatterns() {
		path := filepath.Join(s.repo, "macelium.conf")
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		raised, err := withContract(path, text, dotfiles.PatternContract)
		if err != nil {
			return err
		}
		if raised != string(text) {
			files["macelium.conf"] = []byte(raised)
		}
	}
	return s.pushStateFiles(files, change)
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
	want := ignored.Pattern(line.Path).Key
	keys = slices.DeleteFunc(keys, func(k string) bool { return !strings.EqualFold(k, want) })
	if len(keys) == 0 {
		return nil
	}
	s.println("Its files are no longer ignored on this Mac.")
	return ignored.Remove(s.history, s.home, keys)
}

// stopIgnoring stops ignoring the file rel on this Mac, and says so when it was
// ignored.
func (s *Session) stopIgnoring(rel string) error {
	was, err := apps.StopIgnoring(s.history, s.env(), filepath.Join(s.home, rel))
	if was && err == nil {
		s.println("It is no longer ignored on this Mac.")
	}
	return err
}

// latestList returns the user's part of the catalog once the checkout has the
// commits it lacked, as latestCheckout has it.
func (s *Session) latestList() (dotfiles.UserList, error) {
	if err := s.latestCheckout(); err != nil {
		return nil, err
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
// fails. When it fails the checkout is as it was.
func (s *Session) pushStateFiles(files map[string][]byte, change string) error {
	var printed strings.Builder
	failed := func(err error) error {
		fmt.Fprint(s.Err, printed.String())
		return &stopError{first: "nothing was changed.", detail: err.Error()}
	}
	rels := slices.Sorted(maps.Keys(files))
	cs, err := staterepo.Open(s.child(&printed).changeSetUI(), s.repo, rels)
	if err != nil {
		return failed(err)
	}
	err = cs.Edit(func(root string) ([]string, error) {
		for _, rel := range rels {
			if err := os.WriteFile(filepath.Join(root, rel), files[rel], 0o644); err != nil {
				return rels, err
			}
		}
		return rels, nil
	})
	if err == nil {
		err = cs.Commit(staterepo.Commit{Message: "macelium: " + change, Target: s.stateRepoName(), Resume: "run the command again", Validate: validateStateFiles})
	}
	if err != nil {
		return failed(errors.Join(err, cs.Discard()))
	}
	s.withSpinner("Pushing to "+s.stateRepoName(), func() { err = cs.Publish(nil) })
	if err == nil {
		s.recordPushed(cs.Root)
		return nil
	}
	u, undoErr := staterepo.FindUnpushed(s.repo)
	if undoErr == nil {
		undoErr = u.Undo()
	}
	var refused *staterepo.PushError
	switch {
	case undoErr != nil:
		return &stopError{
			first:  "Could not push to " + s.stateRepoName() + ", or undo the commit. Run `macelium resolve`.",
			detail: errors.Join(err, undoErr).Error(),
		}
	case errors.As(err, &refused):
		return &stopError{first: "Could not push to " + s.stateRepoName() + ", so nothing was changed.", detail: refused.Output}
	}
	return failed(err)
}
