package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/forge"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// setup finds the state repo, on this Mac first, and sets this Mac up from
// it, which runs what resolve runs. When there is none, it first creates one
// with almost nothing in it, scanned for secrets and pushed through a state
// repo change set. Each step is skipped when what it leaves is already there,
// so running it again goes on from where it stopped.
//
// Its prompts read the terminal, and fail at end-of-file, even after a
// partly typed reply, so a run whose terminal has gone away stops at a
// question and takes no at an offer, rather than guess.

const signInNeeds = "needs a personal access token or a registered SSH key, since account passwords are refused over HTTPS; git asks for what it needs"

var (
	gitURLRe = regexp.MustCompile(`^(https|ssh)://([^/@]+@)?([^/@:]+)(:[0-9]+)?/(.*)$`)
	scpURLRe = regexp.MustCompile(`^([^/@:]+@)?([^/@:]+):(.*)$`)
)

// parseGitURL takes a git URL: https://, ssh:// or scp form,
// [user@]host:path, and returns its host, and its path without its leading
// /, trailing / or .git. A user name or a port is no part of either.
func parseGitURL(u string) (host, path string, ok bool) {
	if m := gitURLRe.FindStringSubmatch(u); m != nil {
		host, path = m[3], m[5]
	} else if m := scpURLRe.FindStringSubmatch(u); m != nil && !strings.Contains(u, "://") {
		host, path = m[2], m[3]
	} else {
		return "", "", false
	}
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	path = strings.TrimSuffix(path, ".git")
	return host, path, path != "" && !strings.ContainsAny(path, " \t\n\r\v\f")
}

// stateRepo is the state repo setup works with: its host, the forge there,
// nil for plain git, its path there, the URL to clone, and how to name it.
type stateRepo struct {
	host     string
	forge    forge.Forge
	repoPath string
	url      string
	name     string
}

// parseStateRepo takes <owner>/<repo>, on the default forge, or a git URL.
func parseStateRepo(arg string) (stateRepo, bool) {
	var r stateRepo
	if f := forge.Default(); f.ValidPath(arg) {
		r.forge, r.host, r.repoPath = f, f.Host(), strings.TrimSuffix(arg, ".git")
		r.url = f.CloneURL(r.repoPath)
	} else if host, path, ok := parseGitURL(arg); ok {
		r.forge, r.host, r.repoPath, r.url = forge.ForHost(host), host, path, arg
	} else {
		return r, false
	}
	r.name = r.url
	if r.forge != nil {
		r.name = r.repoPath
		return r, r.forge.ValidPath(r.repoPath)
	}
	return r, true
}

// NamesStateRepo reports whether setup takes arg as its state repo.
func NamesStateRepo(arg string) bool {
	_, ok := parseStateRepo(arg)
	return ok
}

// names reports whether a git remote URL names the state repo: on a forge,
// as the forge compares paths; elsewhere, the same host and path exactly.
func (r stateRepo) names(remote string) bool {
	host, path, ok := parseGitURL(remote)
	if !ok {
		return false
	}
	if r.forge != nil {
		return forge.ForHost(host) == r.forge && r.forge.SameRepo(path, r.repoPath)
	}
	return host == r.host && path == r.repoPath
}

// setup is the state the setup flow shares.
type setup struct {
	*Session
	stateRepo
	path, pathState string
	// unpushed is a state repo checkout on this Mac that was never pushed,
	// which the new one is pushed from rather than asking its path; declined
	// says a clone found on this Mac was turned down, so it is not offered
	// again.
	unpushed string
	declined bool
	// replacing is the checkout this Mac is set up from, once the operator
	// asks for a different state repo.
	replacing          string
	login              string
	signedIn, toldSign bool
	wentOn             bool
	found              string
	public             bool
}

// dirname returns the directory part of a path, as dirname(1) does.
func dirname(p string) string {
	trimmed := strings.TrimRight(p, "/")
	if trimmed == "" {
		return "/"
	}
	return filepath.Dir(trimmed)
}

// codeDirs are the directories under the home directory that people keep
// code in, in the order setup looks in them.
var codeDirs = []string{"Developer", "git", "src", "code", "Projects"}

// reposDir returns the directory state repos go in by default, each in a
// directory of its name, so that moving to one of another name finds its
// path free.
func (s *Session) reposDir() string {
	return filepath.Join(s.dataHome(), "macelium")
}

// defaultPath returns where the state repo goes when no path is given.
func (u *setup) defaultPath() string {
	return filepath.Join(u.reposDir(), u.repoPath[strings.LastIndex(u.repoPath, "/")+1:])
}

// readPathState sets pathState to what the path holds: empty, when it is
// missing or an empty directory; named, a repo whose remote names the state
// repo; unpushed, a repo with macelium.conf and no remote, as a run that
// stopped before the push leaves it; else other. A repo counts only at its top level.
func (u *setup) readPathState() {
	u.pathState = "other"
	if !paths.Exists(u.path) || paths.EmptyDir(u.path) {
		u.pathState = "empty"
		return
	}
	if !paths.IsDir(u.path) {
		return
	}
	if _, ok := gitTopLevel(u.path); !ok {
		return
	}
	remote := originOf(u.path)
	if remote != "" {
		if u.names(remote) {
			u.pathState = "named"
		}
	} else if paths.IsFile(filepath.Join(u.path, "macelium.conf")) {
		u.pathState = "unpushed"
	}
}

// gitTopLevel returns the directory, with its symlinks resolved, when it is
// the top level of a git work tree.
func gitTopLevel(dir string) (string, bool) {
	top, status := run.Output("git", "-C", dir, "rev-parse", "--show-toplevel")
	abs, err := filepath.Abs(dir)
	if err == nil {
		abs, err = filepath.EvalSymlinks(abs)
	}
	return abs, status == 0 && err == nil && top == abs
}

// originOf returns the URL of a repo's origin, or "" when it has none.
func originOf(repo string) string {
	remote, _ := run.Output("git", "-C", repo, "config", "--get", "remote.origin.url")
	return remote
}

// stateClone is a state repo checkout on this Mac, its origin's URL, or ""
// when it has none, and whether git has ever read or pushed origin's
// branches, which a new state repo whose push did not happen has not.
type stateClone struct {
	path, origin string
	pushed       bool
}

// String names the checkout and where it was cloned from.
func (c stateClone) String() string {
	if !c.pushed {
		return c.path + " (not pushed yet)"
	}
	return c.path + " (" + c.origin + ")"
}

// macOS asks before a terminal app reads inside these, and no state repo
// is cloned as one of them.
var askingHomeDirs = map[string]bool{
	"Desktop": true, "Documents": true, "Downloads": true, "Library": true,
	"Movies": true, "Music": true, "Pictures": true,
}

// findClones returns the state repo checkouts on this Mac: the top level of
// a git work tree with macelium.conf there, in the work tree of the current
// directory first, then each directory directly in reposDir, in a code
// directory and in the home directory, each once.
func (s *Session) findClones() []stateClone {
	var clones []stateClone
	seen := map[string]bool{}
	add := func(dir string) {
		if !paths.IsFile(filepath.Join(dir, "macelium.conf")) {
			return
		}
		top, ok := gitTopLevel(dir)
		if !ok || seen[top] {
			return
		}
		seen[top] = true
		clones = append(clones, stateClone{path: top, origin: originOf(top), pushed: knowsOrigin(top)})
	}
	if wd, err := os.Getwd(); err == nil {
		if top, status := run.Output("git", "-C", wd, "rev-parse", "--show-toplevel"); status == 0 {
			add(top)
		}
	}
	dirs := []string{s.reposDir()}
	for _, dir := range codeDirs {
		dirs = append(dirs, filepath.Join(s.home, dir))
	}
	for _, dir := range append(dirs, s.home) {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if dir == s.home && askingHomeDirs[e.Name()] {
				continue
			}
			add(filepath.Join(dir, e.Name()))
		}
	}
	return clones
}

// knowsOrigin reports whether the repo has an origin whose branches git has
// ever read or pushed.
func knowsOrigin(repo string) bool {
	refs, _ := run.Output("git", "-C", repo, "for-each-ref", "--count=1", "refs/remotes/origin")
	return refs != "" && originOf(repo) != ""
}

// ask asks a question with its default, which may be empty, and returns
// the reply, or the default when the reply is empty. A blank line sets it
// apart from what is above. At end-of-file, it says the run stopped. Unlike
// askValue, it never takes the default at end-of-file, and an empty default
// allows an empty reply.
func (s *Session) ask(question, def string) (string, bool) {
	term.WriteTTY("\n")
	answer, ok := s.prompt(ui.Prompt(question, def))
	if !ok {
		term.WriteTTY("\n")
		s.stopUnanswered()
		return "", false
	}
	if answer == "" {
		answer = def
	}
	return answer, true
}

// choose asks a question with a menu of choices, def the index of the one
// highlighted at first, or term.NoDefault, and returns the index of the one
// chosen. With no answer, it says the run stopped.
func (s *Session) choose(question string, def int, choices ...string) (int, bool) {
	menu := term.Menu{Question: question, Default: def, Choices: make([]term.Choice, len(choices))}
	for i, c := range choices {
		menu.Choices[i] = term.Choice{Label: c}
	}
	return s.pickOrStop(menu)
}

// confirm asks a question answered Yes or No, def's answer highlighted at
// first. It returns 0 for yes, 1 for no, and 2 with no answer.
func (s *Session) confirm(question string, def bool) int {
	d := 1
	if def {
		d = 0
	}
	return s.confirmAs(question, "Yes", "No", d)
}

// confirmAs is confirm with its two answers labelled yes and no, which
// keep y and n, and def the index of the one highlighted at first, or
// term.NoDefault.
func (s *Session) confirmAs(question, yes, no string, def int) int {
	i, ok := s.pick(yesNo(question, yes, no, def))
	if !ok {
		return 2
	}
	return i
}

// yesNo is a yes-or-no question's menu, its answers labelled yes and no.
func yesNo(question, yes, no string, def int) term.Menu {
	return term.Menu{Question: question, Default: def, Choices: []term.Choice{{Label: yes, Key: 'y'}, {Label: no, Key: 'n'}}}
}

// askYes asks a yes-or-no question, as confirm does. With no answer, it
// says the run stopped.
func (s *Session) askYes(question string, def bool) (yes, ok bool) {
	return s.askYesShowing(question, def, nil)
}

// askYesShowing is askYes, offering too, unless whole is nil, to show the
// whole diff, which runs whole and asks again.
func (s *Session) askYesShowing(question string, def bool, whole func()) (yes, ok bool) {
	menu := yesNo(question, "Yes", "No", 1)
	if def {
		menu.Default = 0
	}
	answers := menu.Choices
	if whole != nil {
		menu.Choices = append(slices.Clone(answers), wholeDiffChoice)
	}
	i, ok := s.pickOrStop(menu)
	if ok && i == len(answers) {
		whole()
		return s.askYesShowing(question, def, nil)
	}
	return ok && i == 0, ok
}

// askPath sets path to the answer to where the state repo goes,
// defaultPath offered, with a leading ~ expanded and a relative path made
// absolute. A missing directory to hold it is created on a yes, and a no
// asks again; the default's is left for the clone or git init to create.
func (u *setup) askPath(question string) bool {
	for {
		answer, ok := u.ask(question, u.defaultPath())
		if !ok {
			return false
		}
		path := answer
		if path == "~" || strings.HasPrefix(path, "~/") {
			path = u.home + path[1:]
		}
		if !strings.HasPrefix(path, "/") {
			wd, _ := os.Getwd()
			path = wd + "/" + path
		}
		u.path = path
		parent := dirname(path)
		if paths.IsDir(parent) || path == u.defaultPath() {
			return true
		}
		yes, ok := u.askYes("The path "+parent+" does not exist, should I create it?", true)
		if !ok {
			return false
		}
		if !yes {
			continue
		}
		if os.MkdirAll(parent, 0o755) == nil {
			return true
		}
		u.printError("could not create " + parent)
	}
}

// tellSignIn prints the line saying how a host other than GitHub signs in,
// once a run.
func (u *setup) tellSignIn(host string) {
	if u.toldSign {
		return
	}
	u.ui().Note(host + " sign-in: " + signInNeeds)
	u.toldSign = true
}

// terminal is where a forge's commands that talk to the operator write.
func (u *setup) terminal() forge.Terminal { return forge.Terminal{Out: u.Out, Err: u.Err} }

// signIn signs in to the forge, unless this run has, has git use it, and
// says who it is signed in as. another signs in to an account whatever the
// forge's CLI is signed in to, its caller having said so.
func (u *setup) signIn(another bool) bool {
	if u.signedIn && !another {
		return true
	}
	if !another && !u.forge.SignedIn() {
		u.ui().Step("Signing in to GitHub")
	}
	if err := u.forge.SignIn(u.terminal(), another); err != nil {
		u.printError(err.Error())
		return false
	}
	login, err := u.forge.Login()
	if err != nil {
		u.printError(err.Error())
		return false
	}
	u.login = login
	u.ui().Done("Signed in to GitHub as " + u.login)
	u.signedIn = true
	return true
}

// runStdout runs a command whose errors go to the terminal, and returns its
// output without trailing newlines and its exit status.
func runStdout(name string, args ...string) (string, int) {
	cmd := run.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return strings.TrimRight(string(out), "\n"), run.Status(err)
}

// findRepo finds the state repo, setting found to refs, empty (a repo with
// no refs) or missing, and public when git reads it without a sign-in. On a
// forge it reads anonymously, then, unless anonymous, signs in and asks the
// forge; elsewhere it reads with git, and a repo git can't read stops the
// run.
func (u *setup) findRepo(anonymous bool) bool {
	u.found, u.public = "missing", false
	if u.forge != nil {
		// Once this run has signed in, the forge decides.
		if !u.signedIn {
			if refs, ok := u.forge.ReadRefs(u.repoPath, true); ok {
				u.public, u.found = true, "refs"
				if refs == "" {
					u.found = "empty"
				}
				return true
			}
		}
		if anonymous {
			return true
		}
		if !u.signIn(false) {
			u.printStopped("looking for " + u.name + " needs a GitHub sign-in")
			return false
		}
		// Only the forge's not-found means there is no repo; any other
		// failure, such as the network's, stops rather than offer to create
		// one.
		repo, err := u.forge.Lookup(u.repoPath)
		var failure *forge.Failure
		switch {
		case errors.Is(err, forge.ErrNotFound):
			return true
		case errors.As(err, &failure):
			fmt.Fprintln(u.Err, failure.Output)
			u.printStopped(err.Error())
			return false
		case err != nil:
			u.printStopped(err.Error())
			return false
		}
		u.found = "refs"
		if repo.Empty {
			u.found = "empty"
		}
		u.public = repo.Visibility == "PUBLIC"
		return true
	}
	u.tellSignIn(u.host)
	refs, status := runStdout("git", "ls-remote", u.url)
	if status != 0 {
		u.printStopped("git can't read " + u.url + ". " + u.host + " sign-in: " + signInNeeds)
		return false
	}
	u.found = "refs"
	if refs == "" {
		u.found = "empty"
	}
	return true
}

// cloneAndBootstrap clones the state repo to the path, unless it already
// holds the clone, and sets this Mac up from it. A clone of an empty repo
// first becomes a new state repo.
func (u *setup) cloneAndBootstrap(cloned bool) int {
	if cloned {
		u.ui().Done("Clone: " + u.path + " is already a clone of " + u.name)
	} else {
		u.ui().Step("Cloning " + u.name + " to " + u.path)
		if os.MkdirAll(dirname(u.path), 0o755) != nil || u.interactive("git", "clone", u.url, u.path) != 0 {
			u.printStopped("git clone " + u.url + " failed")
			return 1
		}
	}
	if !knowsOrigin(u.path) {
		if !u.findRepo(false) {
			return 1
		}
		if u.found == "empty" {
			u.unpushed = u.path
			return u.createStateRepo(false)
		}
		u.printStopped(u.path+" was made while "+u.name+" was empty, and has none of its commits",
			"Move it somewhere else or delete it, then run macelium setup again, which clones "+u.name+" afresh.")
		return 1
	}
	return u.setUpFromPath()
}

// setUpFromPath sets this Mac up from the checkout at the path.
func (u *setup) setUpFromPath() int {
	u.ui().Step("Setting up this Mac from " + u.path)
	return bootstrapCheckout(u.Session, u.path)
}

// cloneAskedPath is the guided form's clone: it offers the clone at
// clonePath when there is one, unless it is the one being replaced or a
// clone found on this Mac was turned down, else asks the path, then clones
// and bootstraps.
func (u *setup) cloneAskedPath() int {
	if !u.declined {
		u.path = u.clonePath()
		u.readPathState()
		if top, _ := gitTopLevel(u.path); u.pathState == "named" && top != u.replacing {
			yes, ok := u.askYes("It is already cloned at "+u.path+". Set up this Mac from that clone?", true)
			if !ok {
				return 1
			}
			if yes {
				return u.cloneAndBootstrap(true)
			}
		}
	}
	if !u.askPath("Where do you want to clone the state repo?") {
		return 1
	}
	u.readPathState()
	switch u.pathState {
	case "empty":
		return u.cloneAndBootstrap(false)
	case "named":
		return u.cloneAndBootstrap(true)
	}
	u.printError(u.path + " holds something other than a clone of " + u.name + ": run macelium setup again and answer another path")
	return 1
}

// createOnForge creates the state repo on its forge, then checks that the
// forge takes a push of the branch, and adds it as the path's origin. A
// private repo the forge refuses is offered as a public one, no by default.
// A repo born blocked fails with a *blockedError, having pushed nothing.
func (u *setup) createOnForge(branch string) error {
	visibility := map[bool]string{false: "private", true: "public"}
	u.ui().Step("Creating " + u.repoPath + " on GitHub, " + visibility[u.public])
	if err := u.forge.Create(u.terminal(), u.repoPath, u.public); err != nil {
		if u.public || u.confirm("GitHub did not create a private repo, for the reason above. Create a public one? Not recommended: it reveals your Mac's configuration.", false) != 0 {
			return err
		}
		u.ui().Step("Creating " + u.repoPath + " on GitHub, public")
		if err := u.forge.Create(u.terminal(), u.repoPath, true); err != nil {
			return err
		}
	}
	if blocked := pushBlocked(u.url, branch); blocked != nil {
		return blocked
	}
	if u.interactive("git", "-C", u.path, "remote", "add", "origin", u.url) != 0 {
		return errors.New("git remote add origin " + u.url + " failed")
	}
	return nil
}

// createStateRepo, for a GitHub repo to create (create) or a repo with no
// refs, asks the path, unless a checkout never pushed was found, writes a new
// state repo's files there, commits and publishes them, and sets this Mac up
// from it, each step skipped when the path shows it done.
func (u *setup) createStateRepo(create bool) int {
	if u.forge != nil && !u.signIn(false) {
		u.printStopped("pushing to " + u.name + " needs a GitHub sign-in")
		return 1
	}
	// A checkout found never pushed is the path, unless its remote names
	// another repo, when the path is asked, as with none found.
	u.path = u.unpushed
	if u.path != "" {
		u.readPathState()
		if u.pathState == "other" {
			u.println(u.path + "'s remote names another repo than " + u.name + ", so it is not the new state repo.")
			u.path = ""
		}
	}
	if u.path == "" {
		if !u.askPath("Where do you want to keep the new state repo?") {
			return 1
		}
		u.readPathState()
	}
	write := u.pathState == "empty" || u.pathState == "named" && emptyClone(u.path)
	if !write && (u.pathState == "other" || !paths.IsFile(filepath.Join(u.path, "macelium.conf"))) {
		u.printError(u.path + " holds something other than a new state repo for " + u.name + ": run macelium setup again and answer another path")
		return 1
	}
	if create && u.pathState == "named" {
		u.printStopped(u.path + "'s remote names " + u.name + ", which GitHub does not have: run git -C " + u.path + " remote remove origin, then macelium setup again, to create it")
		return 1
	}
	if create {
		choice, ok := u.choose("Who can read the new repo?", 0, "Only you (private)", "Anyone (public), not recommended: it reveals your Mac's configuration")
		if !ok {
			return 1
		}
		u.public = choice != 0
	} else if blocked := pushBlocked(u.url, branchAt(u.path)); blocked != nil {
		u.stopBlocked(blocked, "Nothing was pushed. Fix the repo, then run macelium setup again.")
		return 1
	}

	if !create && u.public {
		u.ui().Warn(u.name + " is public: anyone can read it, and it reveals your Mac's configuration.")
	}

	var author *staterepo.Author
	if write {
		var ok bool
		if author, ok = u.askAuthor(); !ok {
			return 1
		}
		if err := u.writeStarter(u.path, *author); err != nil {
			u.printStopped("writing "+u.path+" failed: "+err.Error(), "Remove what it holds, then run macelium setup again.")
			return 1
		}
	} else {
		u.ui().Done(u.path + " already holds the new state repo")
	}
	if status, ok := u.commitAndPublish(create, author); !ok {
		return status
	}

	if create {
		u.ui().Done("Created " + u.name + ".")
	} else {
		u.ui().Done(u.name + " is ready.")
	}
	u.println("\nNext, choose what goes in it. Nothing on this Mac changes until you say go ahead,")
	u.println("and everything is scanned for secrets before it's committed.")
	return u.setUpFromPath()
}

// emptyClone reports whether the git repo at path has no commit and no file,
// as a clone of an empty repo has none.
func emptyClone(path string) bool {
	entries, err := os.ReadDir(path)
	return err == nil && len(entries) == 1 && !hasCommit(path)
}

// hasCommit reports whether the branch of the git repo at path has a commit.
func hasCommit(path string) bool {
	_, status := run.Capture(nil, "git", "-C", path, "rev-parse", "-q", "--verify", "HEAD")
	return status == 0
}

// visibility returns the state repo's, as staterepo.Review has it.
func (u *setup) visibility() string {
	switch {
	case u.forge == nil:
		return ""
	case u.public:
		return "PUBLIC"
	}
	return "PRIVATE"
}

// commitAndPublish commits the new state repo at the path through a change
// set, reviewed when it holds more than setup writes there, then pushes it,
// creating it on its forge first (create). author is who setup just wrote it
// for, or nil. On a no at the review it ends the run with status 0, and on any
// other stop with 1.
func (u *setup) commitAndPublish(create bool, author *staterepo.Author) (int, bool) {
	var review *staterepo.Review
	if !onlyStarter(u.path) {
		review = &staterepo.Review{Target: u.name, Visibility: u.visibility()}
	}
	c, err := u.commitNew(u.path, u.name, author, review)
	switch {
	case errors.Is(err, staterepo.ErrDeclined):
		u.println("Nothing was committed or pushed. Change the files in " + u.path + " as you need to.")
		u.println("Run macelium setup again to go on: it finds " + u.path + ", and reviews and scans it again before it commits and pushes.")
		return 0, false
	case errors.Is(err, staterepo.ErrNoAnswer):
		return 1, false
	case errors.Is(err, staterepo.ErrFound):
		u.printStopped("gitleaks found what look like secrets in " + u.path + ", so nothing was committed or pushed")
		return 1, false
	case err != nil:
		u.printStopped(err.Error() + ", so nothing was committed or pushed")
		return 1, false
	}

	var before func() error
	if create {
		before = func() error { return u.createOnForge(c.Branch) }
	} else if u.pathState != "named" && u.interactive("git", "-C", u.path, "remote", "add", "origin", u.url) != 0 {
		u.printStopped("git remote add origin " + u.url + " failed")
		return 1, false
	}
	var blocked *blockedError
	switch err := c.Publish(before); {
	case errors.As(err, &blocked):
		u.stopBlocked(blocked, "The repo was created but nothing was pushed. Fix the repo, then run macelium setup again.")
		return 1, false
	case errors.Is(err, staterepo.ErrFound):
		u.printStopped("gitleaks found what look like secrets in the commits to push, so nothing was pushed")
		return 1, false
	case err != nil:
		u.printStopped(err.Error())
		return 1, false
	}
	return 0, true
}

// goOnFromFound goes on from what findRepo found. then is what to do with a
// repo found missing: "new" creates it, and anything else stops.
func (u *setup) goOnFromFound(then string) int {
	switch u.found {
	case "refs":
		return u.cloneAskedPath()
	case "empty":
		return u.createStateRepo(false)
	}
	if then == "new" {
		return u.createStateRepo(true)
	}
	u.printStopped("found no repo " + u.name + " to read")
	return 1
}

// askRepo asks for the state repo until a reply names one, saying invalid
// of a reply that names none, then finds it and goes on from what it found.
func (u *setup) askRepo(question, invalid string) int {
	if question == "" {
		question = "Your state repo, as <owner>/<repo> on GitHub or a git URL"
	}
	if invalid == "" {
		invalid = "that is neither <owner>/<repo> nor a git URL"
	}
	for {
		answer, ok := u.ask(question, "")
		if !ok {
			return 1
		}
		if r, ok := parseStateRepo(answer); ok {
			u.stateRepo = r
			break
		}
		u.printError(invalid)
	}
	if !u.findRepo(false) {
		return 1
	}
	return u.goOnFromFound("")
}

// guided, with no argument, sets this Mac up from a state repo already on
// it, or else asks where the state repo is, finds it, and clones it, or
// creates it when there is none.
func (u *setup) guided() int {
	term.WriteTTY("\n\nWelcome to Macelium!  You will now be guided through the setup.\n")
	if status, done := u.fromThisMac(); done {
		return status
	}
	choice, ok := u.choose("What source control provider do you use?", 0, "GitHub", "Another git provider")
	if !ok {
		return 1
	}
	if choice == 1 {
		u.tellSignIn("Git host")
		return u.askRepo("The state repo's git URL", "that is not a git URL")
	}

	u.forge = forge.Default()
	signedIn := u.forge.SignedIn()
	if signedIn {
		var err error
		u.login, err = u.forge.Login()
		signedIn = err == nil
	}
	if signedIn {
		if !u.confirmSignedIn() {
			return 1
		}
	} else {
		if status := u.askUsername(); status != 0 || u.wentOn {
			return status
		}
	}

	u.stateRepo, _ = parseStateRepo(u.login + "/macelium-state")
	if !u.findRepo(false) {
		return 1
	}
	switch u.found {
	case "refs":
		u.ui().Done("Found " + u.url + ".")
	case "empty":
		u.ui().Done("Found " + u.url + ", with nothing in it yet.")
	default:
		choice, ok := u.choose("No macelium-state repo found for "+u.login+". Is this your first time, or is your repo named something else?", 0,
			"First time: create "+u.login+"/macelium-state", "Something else: give its name or URL")
		if !ok {
			return 1
		}
		if choice == 0 {
			return u.goOnFromFound("new")
		}
		return u.askRepo("", "")
	}
	return u.goOnFromFound("")
}

// fromThisMac looks on this Mac for its state repo before asking where it
// is. When chezmoi's config names a checkout, which refuseForeignChezmoi
// has taken as macelium's, it offers to set this Mac up again from there;
// otherwise it offers the clones findClones finds. A checkout never
// pushed that is chosen sets unpushed, for the rest of the flow to push. It
// reports done when it set this Mac up or the run stopped, and otherwise
// the guided flow goes on, past any clone on this Mac.
func (u *setup) fromThisMac() (int, bool) {
	if u.chezmoiConfigFile() != "" {
		if checkout, err := chezmoiCheckout(); err == nil {
			current, origin := checkout, originOf(checkout)
			if origin != "" {
				current += " (" + origin + ")"
			}
			choice, ok := u.choose("This Mac is already set up from "+current+".", 0,
				"Set it up again from there", "Use a different state repo")
			if !ok {
				return 1, true
			}
			if choice == 1 {
				u.replacing = checkout
				return 0, false
			}
			u.path = checkout
			return u.setUpFromPath(), true
		}
	}

	clones := u.findClones()
	var clone stateClone
	switch len(clones) {
	case 0:
		return 0, false
	case 1:
		clone = clones[0]
		if clone.pushed {
			yes, ok := u.askYes("Found your state repo at "+clone.String()+". Set up this Mac from it?", true)
			if !ok {
				return 1, true
			}
			if !yes {
				u.declined = true
				return 0, false
			}
		}
	default:
		choices := make([]string, len(clones), len(clones)+1)
		for i, c := range clones {
			choices[i] = c.String()
		}
		choice, ok := u.choose("Found these state repos on this Mac. Which one do you want to set up this Mac from?", term.NoDefault,
			append(choices, "None of these")...)
		if !ok {
			return 1, true
		}
		if choice == len(clones) {
			u.declined = true
			return 0, false
		}
		clone = clones[choice]
	}

	if !clone.pushed {
		u.ui().Note("Found a state repo not pushed yet at " + clone.path + ".")
		u.unpushed = clone.path
		return 0, false
	}
	u.path = clone.path
	return u.setUpFromPath(), true
}

// confirmSignedIn, with gh signed in already, says as whom, and asks
// whether to go on as that account or sign in to another, then signs in.
func (u *setup) confirmSignedIn() bool {
	choice, ok := u.choose("gh is signed in to GitHub as "+u.login+". Continue as "+u.login+"?", 0, "Yes", "No, sign in to another account")
	if !ok {
		return false
	}
	if choice == 1 {
		u.ui().Step("Signing in to GitHub")
	}
	return u.signIn(choice == 1)
}

// askUsername, with gh signed out, asks the GitHub username. With none, it
// has the user create an account first; with one, it looks for its
// macelium-state without signing in, and on finding it, goes on from
// there, setting wentOn. Otherwise it signs in, and when the account is not
// the one named, asks whether to sign in as it or go on.
func (u *setup) askUsername() int {
	var user string
	for {
		answer, ok := u.ask("GitHub username (empty if you do not have an account yet)", "")
		if !ok {
			return 1
		}
		user = answer
		if user == "" || u.forge.ValidUsername(user) {
			break
		}
		u.printError("that is not a GitHub username")
	}
	if user == "" {
		u.ui().Note("You'll need a GitHub account. Opening " + u.forge.SignUpURL() + " in your browser.")
		_ = exec.Command("open", u.forge.SignUpURL()).Run()
		if _, ok := u.ask("Create the account there, then come back and press Enter to sign in", ""); !ok {
			return 1
		}
	} else {
		u.stateRepo, _ = parseStateRepo(user + "/macelium-state")
		u.findRepo(true)
		if u.found != "missing" {
			u.wentOn = true
			return u.foundWithoutSignIn()
		}
		u.ui().Note("No public " + user + "/macelium-state found; signing in to look for a private one.")
	}
	if !u.signIn(false) {
		u.printStopped("finding your state repo needs a GitHub sign-in")
		return 1
	}
	if user == "" || u.forge.SameLogin(u.login, user) {
		return 0
	}
	choice, ok := u.choose("gh is signed in as "+u.login+", not "+user+".", 0, "Sign in as "+user, "Continue as "+u.login)
	if !ok {
		return 1
	}
	if choice != 0 {
		return 0
	}
	u.ui().Step("Signing in to GitHub as " + user)
	u.println("    (" + u.login + " stays signed in too; gh auth switch moves between them)")
	if !u.signIn(true) {
		return 1
	}
	if !u.forge.SameLogin(u.login, user) {
		u.printStopped("signed in as " + u.login + ", not " + user)
		return 1
	}
	return 0
}

// foundWithoutSignIn takes the state repo findRepo found without a
// sign-in: it confirms it, then goes on from it, or asks for another repo.
func (u *setup) foundWithoutSignIn() int {
	question := "Found " + u.url + ". Set up this Mac from it?"
	if u.found != "refs" {
		question = "Found " + u.url + ", with nothing in it yet. Use it as your state repo?"
	}
	yes, ok := u.askYes(question, true)
	if !ok {
		return 1
	}
	if yes {
		return u.goOnFromFound("")
	}
	return u.askRepo("", "")
}

// clonePath returns where the state repo's clone is when no path is given:
// the first clone of it findClones finds, past the one being replaced, else
// defaultPath.
func (u *setup) clonePath() string {
	for _, c := range u.findClones() {
		if c.pushed && c.path != u.replacing && u.names(c.origin) {
			return c.path
		}
	}
	return u.defaultPath()
}

// Setup takes the state repo, as <owner>/<repo> on GitHub or a git URL, and
// the path, or neither, for the guided form. The repo is one
// NamesStateRepo takes.
func (s *Session) Setup(args []string) int { return s.endHistory(s.setUp(args)) }

func (s *Session) setUp(args []string) int {
	u := &setup{Session: s}
	if len(args) > 0 {
		u.stateRepo, _ = parseStateRepo(args[0])
	}
	if !s.requireTerminal() {
		return 1
	}
	term.Banner(s.Out, s.Version)
	// The formula depends on gitleaks and chezmoi. setup checks first, so it
	// never stops partway for want of either.
	if !run.Lookable("gitleaks") {
		s.printError("needs gitleaks to scan the state repo for secrets: brew install gitleaks")
		return 1
	}
	if !run.Lookable("chezmoi") {
		s.printError("needs chezmoi to manage your dotfiles: brew install chezmoi")
		return 1
	}
	if !s.requireIgnored() {
		return 1
	}
	if status, stop := s.setupSelfUpgrade(args); stop {
		return status
	}
	if !s.refuseForeignChezmoi() {
		return 1
	}
	if len(args) == 0 {
		return u.guided()
	}

	if len(args) > 1 && args[1] != "" {
		u.path = args[1]
	} else {
		u.path = u.clonePath()
	}
	s.ui().Note("Path: " + u.path)
	// The path is checked before the network, so a wrong one changes
	// nothing. Empty, or missing, it is cloned to; a clone of the state repo
	// is used as it is.
	u.readPathState()
	cloned := false
	switch u.pathState {
	case "empty":
	case "named":
		cloned = true
	default:
		s.printError(u.path + " holds something other than a clone of " + u.name + ": name another path, as the second argument")
		return 1
	}

	// A GitHub repo is probed over HTTPS, whatever form names it, since that
	// is what an anonymous read and gh's sign-in both use.
	if u.forge == nil {
		if !cloned {
			u.tellSignIn(u.host)
		}
	} else if _, ok := u.forge.ReadRefs(u.repoPath, false); ok {
		s.ui().Done("git can read " + u.name)
	} else if !u.signIn(false) {
		s.printStopped("git can't read " + u.name + " without a GitHub sign-in")
		return 1
	}
	return u.cloneAndBootstrap(cloned)
}
