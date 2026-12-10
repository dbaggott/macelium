package app

import (
	"cmp"
	"errors"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/forge"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/staterepo"
)

// forgeOf returns the forge a git URL is on, nil for none, and the repo's
// path there.
func forgeOf(url string) (forge.Forge, string) {
	host, path, ok := parseGitURL(url)
	if !ok {
		return nil, ""
	}
	return forge.ForHost(host), path
}

// pushBlocked runs the push check of the repo at a git URL, for a direct
// push to branch, returning a *blockedError when its forge would refuse
// the push. It returns nil when the URL is on no forge or the check can't
// run, which says nothing, since a repo that blocks macelium's pushes is
// the exception.
func pushBlocked(url, branch string) *blockedError {
	f, path := forgeOf(url)
	if f == nil {
		return nil
	}
	blockers, err := f.PushBlockers(path, branch)
	if err != nil || len(blockers) == 0 {
		return nil
	}
	return &blockedError{f.Host() + "/" + path, branch, blockers}
}

// blockedError is a repo, as its forge names it, whose forge would refuse
// macelium's push to branch, for the blockers' reasons.
type blockedError struct {
	where, branch string
	blockers      []forge.Blocker
}

func (e *blockedError) Error() string {
	return e.where + " won't accept macelium's pushes to " + e.branch
}

// stopBlocked says the run stopped because the repo won't take macelium's
// pushes: a bullet per blocker, with its fix, then closing, which says what
// was changed and how to go on.
func (s *Session) stopBlocked(blocked *blockedError, closing string) {
	var lines []string
	for _, b := range blocked.blockers {
		lines = append(lines, "  • "+b.Reason, "    Fix: "+lowerFirst(b.Fix))
	}
	s.printStopped(blocked.Error(), append(lines, closing)...)
}

// lowerFirst returns s with its first letter in lower case, to follow a
// label.
func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// reachRepo fetches the checkout's upstream, and checks that git, then its
// forge, would take a push of the checkout's branch. Its error is the
// problem to stop for. A checkout in the middle of a git operation, such as
// a rebase, which detaches HEAD, is one too.
func (s *Session) reachRepo() (err error) {
	if op := staterepo.InProgress(s.repo); op != "" {
		return &stopError{
			first: s.stateRepoName() + " is in the middle of a " + op,
			fix:   "Finish it with `git -C " + s.repo + " " + op + " --continue`, or abort it with `git -C " + s.repo + " " + op + " --abort`.",
		}
	}
	s.withSpinner("Fetching the state repo", func() { err = s.reach() })
	return err
}

func (s *Session) reach() error {
	branch, onBranch := run.Output("git", "-C", s.repo, "symbolic-ref", "-q", "--short", "HEAD")
	remote, _ := run.Output("git", "-C", s.repo, "config", "--get", "branch."+branch+".remote")
	if remote == "" {
		remote = "origin"
	}
	url := pushURL(s.repo, remote)
	// First, since it never asks for a GitHub password, which GitHub would
	// refuse, as the fetch would.
	out, status := s.tryPush(remote, url)
	// What the forge says is in the way, such as an archived repo, comes before
	// git's sign-in, which git blames for it.
	refused := func() error {
		if onBranch == 0 {
			if blocked := pushBlocked(url, branch); blocked != nil {
				return blocked
			}
		}
		if status != 0 {
			return cannotPush(url, out)
		}
		return nil
	}
	if status != 0 && signInFailed.MatchString(out) {
		return refused()
	}
	s.runChecks(true, component.Checkout)
	for _, c := range s.components {
		for _, check := range c.Checks() {
			if c.Stage() == component.Checkout && check.FetchFailed {
				return &stopError{"couldn't fetch " + s.stateRepoName(), check.Detail, "macelium needs a network connection to your state repo."}
			}
		}
	}
	if status != 0 {
		return refused()
	}
	if err := s.failedCheck(slices.DeleteFunc(slices.Clone(s.components), func(c component.Component) bool { return c.Stage() != component.Checkout })); err != nil {
		return err
	}
	return refused()
}

// signInFailed is what git prints for a remote that refused this Mac, rather
// than one it could not reach.
var signInFailed = regexp.MustCompile(`could not read (Username|Password)|Authentication failed|Permission denied|Permission to .* denied|Repository not found|returned error: 40[13]`)

// tryPush has git try a push of the checkout to a branch no one uses, which
// creates nothing, so that where the branch is does not matter, and returns
// what git printed and its exit status.
func (s *Session) tryPush(remote, url string) (string, int) {
	cmd := run.Command("git", "-C", s.repo, "push", "--dry-run", "--no-verify", remote, "HEAD:refs/heads/macelium-push-check")
	if f, _ := forgeOf(url); f != nil {
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), run.Status(err)
}

// cannotPushError is a state repo at url that git can't push to.
type cannotPushError struct {
	*stopError
	url string
}

func (e *cannotPushError) Unwrap() error { return e.stopError }

// overHTTPS reports whether git signs in to url as gh sets it up to.
func overHTTPS(url string) bool { return strings.HasPrefix(url, "https://") }

func cannotPush(url, detail string) error {
	host, path, _ := parseGitURL(url)
	name := hidePassword.ReplaceAllString(url, "$1")
	if f, _ := forgeOf(url); f != nil {
		name = path
	}
	fix := "Check the SSH key or password git uses for " + cmp.Or(host, name) + "."
	if f, _ := forgeOf(url); f != nil && overHTTPS(url) {
		fix = "Run `gh auth login` and `gh auth setup-git`."
	}
	return &cannotPushError{&stopError{"git can't push to " + name, detail, fix}, url}
}

// hidePassword matches the user name and password in a URL.
var hidePassword = regexp.MustCompile(`^(https?://)[^/@]*@`)

// reachOrSignIn is reachRepo for setup, which has the user sign in to GitHub
// when git can't push there. Declining leaves the problem.
func (s *Session) reachOrSignIn() error {
	err := s.reachRepo()
	var refused *cannotPushError
	if !errors.As(err, &refused) || !overHTTPS(refused.url) {
		return err
	}
	f, path := forgeOf(refused.url)
	if f == nil || s.confirm("macelium needs to push to "+path+". Sign in to GitHub?", true) != 0 {
		return err
	}
	u := &setup{Session: s, stateRepo: stateRepo{forge: f}}
	if !u.signIn(false) {
		return err
	}
	return s.reachRepo()
}

// branchAt returns the branch of the repo at path, or main, which setup
// creates, when path is not a repo's top level yet, as an empty directory
// inside another repo is not.
func branchAt(path string) string {
	if _, ok := gitTopLevel(path); !ok {
		return "main"
	}
	if branch, status := run.Output("git", "-C", path, "symbolic-ref", "-q", "--short", "HEAD"); status == 0 && branch != "" {
		return branch
	}
	return "main"
}
