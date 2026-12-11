package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/mise"
	"github.com/dbaggott/macelium/internal/component/repo"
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
	for _, rel := range list.Added() {
		if entry := "~/" + rel; strings.HasPrefix(entry, s.tilde(typed)) {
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
		s.printError(args[0] + " takes one path. Put quotes around one with spaces.")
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
	intro := "The catalog is what macelium looks for when it inventories your Mac in diff\nand resolve."
	if s.repo == "" {
		s.println(intro)
	} else {
		s.println(intro + " Add to it, or remove what you added, with:")
		s.println(s.ui().Paint("  macelium config catalog add|remove <path>", ui.Dim))
	}
	if added := list.Added(); len(added) > 0 {
		s.println("\nAdded by you:\n  " + strings.Join(fromHome(added), "\n  "))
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

// catalogRefusal is a path the catalog can't take, or, with why nil, one it
// takes although it is in a refused folder.
type catalogRefusal struct {
	path   string
	folder bool
	// why returns the refusal of the path shown.
	why func(shown string) string
}

// covers reports whether r is about target, both as comparablePath gives
// them.
func (r catalogRefusal) covers(target string) bool {
	return target == r.path || r.folder && strings.HasPrefix(target, r.path+"/")
}

// comparablePath returns path in lower case, since the Mac's volume ignores
// case, with the symlinks in it resolved, as git resolves the checkout's.
// Without whole, its last element is not resolved: a file that is a symlink,
// as chezmoi can make a dotfile, is compared by its own path.
func comparablePath(path string, whole bool) string {
	dir, rest := path, ""
	if !whole {
		dir, rest = filepath.Dir(path), filepath.Base(path)
	}
	for {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return strings.ToLower(filepath.Join(real, rest))
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return strings.ToLower(filepath.Join(dir, rest))
		}
		dir, rest = parent, filepath.Join(filepath.Base(dir), rest)
	}
}

// catalogRefusals returns the paths the catalog can't take: macelium's own
// folders, whole, and the files it writes in other tools' folders.
func (s *Session) catalogRefusals() []catalogRefusal {
	thisMac := func(shown string) string { return shown + " is for this Mac only, so it can't be added." }
	refusals := []catalogRefusal{
		{path: paths.MaceliumConfig(s.home), folder: true, why: thisMac},
		// What syncing the schedule takes.
		{path: s.configFile()},
		{path: s.stateDir(), folder: true, why: thisMac},
		{path: s.logsDir(), folder: true, why: thisMac},
		{path: mise.LocalConfig(s.home), why: thisMac},
		{path: s.reposDir(), folder: true, why: func(shown string) string {
			return shown + " is in a state repo's clone, so it can't be added."
		}},
		{path: s.chezmoiConfigDir(), folder: true, why: func(shown string) string {
			return "chezmoi can't manage its own config, " + shown + "."
		}},
	}
	for _, local := range dotfiles.LocalFiles() {
		refusals = append(refusals, catalogRefusal{path: filepath.Join(s.home, strings.TrimPrefix(local, "~/")), why: thisMac})
	}
	if s.repo != "" {
		refusals = append(refusals, catalogRefusal{path: s.repo, folder: true, why: func(shown string) string {
			return shown + " is in " + s.stateRepoName() + "'s checkout, so it can't be added."
		}})
	}
	for i := range refusals {
		refusals[i].path = comparablePath(refusals[i].path, refusals[i].folder)
	}
	return refusals
}

// refusedFromCatalog returns why the catalog can't take target, from the most
// specific refusal about it, or "".
func (s *Session) refusedFromCatalog(target string) string {
	var match *catalogRefusal
	compared := comparablePath(target, false)
	for _, r := range s.catalogRefusals() {
		if r.covers(compared) && (match == nil || len(r.path) > len(match.path)) {
			match = &r
		}
	}
	if match == nil || match.why == nil {
		return ""
	}
	return match.why(s.tilde(target))
}

// cannotCatalog returns why the file rel can't be added to the catalog, or nil.
func (s *Session) cannotCatalog(rel string) error {
	target := filepath.Join(s.home, rel)
	shown := s.tilde(target)
	refused := s.refusedFromCatalog(target)
	switch {
	case paths.IsDir(target):
		return errors.New(shown + " is a folder. Add the files in it one at a time.")
	case refused != "":
		return errors.New(refused)
	case !dotfiles.CanList(rel):
		return errors.New(strconv.Quote(shown) + " can't be added: its path has a tab, a line break, or a space at its start or end.")
	}
	return nil
}

func (s *Session) addToCatalog(given string) error {
	rel, err := s.pathFromHome(given)
	if err != nil {
		return err
	}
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
	if list[rel] {
		s.println(already)
		return s.stopIgnoring(rel)
	}
	list[rel] = true
	if err := s.pushStateFile(dotfiles.ListFile, []byte(list.String()), "add ~/"+rel+" to the catalog"); err != nil {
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
	rel, err := s.pathFromHome(given)
	if err != nil {
		return err
	}
	if dotfiles.IsBuiltIn(rel) {
		return errors.New("~/" + rel + " is a default file, so it can't be removed. To ignore it on this Mac, run `macelium resolve`.")
	}
	list, err := s.latestList()
	if err != nil {
		return err
	}
	if !list[rel] {
		return errors.New(s.tilde(filepath.Join(s.home, rel)) + " isn't in the catalog.")
	}
	list[rel] = false
	if err := s.pushStateFile(dotfiles.ListFile, []byte(list.String()), "remove ~/"+rel+" from the catalog"); err != nil {
		return err
	}
	removed := "Removed ~/" + rel + " from the catalog."
	if dotfiles.Manages(filepath.Join(s.home, rel)) {
		removed += " " + s.stateRepoName() + " still has the file, so it keeps syncing."
	}
	s.println(removed)
	return nil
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

// pushStateFile commits data as the state repo's file rel, alone, with no
// review, and pushes it, printing nothing unless it fails. When it fails the
// checkout is as it was.
func (s *Session) pushStateFile(rel string, data []byte, change string) error {
	var printed strings.Builder
	failed := func(err error) error {
		fmt.Fprint(s.Err, printed.String())
		return &stopError{first: "nothing was changed.", detail: err.Error()}
	}
	cs, err := staterepo.Open(s.child(&printed).changeSetUI(), s.repo, []string{rel})
	if err != nil {
		return failed(err)
	}
	err = cs.Edit(func(root string) ([]string, error) {
		return []string{rel}, os.WriteFile(filepath.Join(root, rel), data, 0o644)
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
