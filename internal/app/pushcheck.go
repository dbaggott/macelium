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
	"github.com/dbaggott/macelium/internal/platform"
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
func (r *Run) stopBlocked(blocked *blockedError, closing string) {
	var lines []string
	for _, b := range blocked.blockers {
		lines = append(lines, "  • "+b.Reason, "    Fix: "+lowerFirst(b.Fix))
	}
	r.stopFor(blocked.Error(), append(lines, closing)...)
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
func (r *Run) reachRepo() (err error) {
	if op := staterepo.InProgress(r.repo); op != "" {
		git := "git -C " + shellQuote(r.repo) + " " + op
		fix := "Finish it with `" + git + " --continue`, or abort it with `" + git + " --abort`."
		if op == "bisect" {
			fix = "End it with `" + git + " reset`."
		}
		return &stopError{first: r.stateRepoName() + " is in the middle of a " + op, fix: fix}
	}
	r.withSpinner("Fetching the state repo", func() { err = r.reach() })
	return err
}

func (r *Run) reach() error {
	branch, onBranch := run.Output("git", "-C", r.repo, "symbolic-ref", "-q", "--short", "HEAD")
	remote := checkoutRemote(r.repo)
	url := pushURL(r.repo, remote)
	// First, since it never asks for a GitHub password, which GitHub would
	// refuse, as the fetch would.
	out, status := r.tryPush(remote, url)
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
	r.runChecks(true, component.Checkout)
	for _, c := range r.components {
		for _, check := range c.Checks() {
			if c.Stage() == component.Checkout && check.FetchFailed {
				return &stopError{"couldn't fetch " + r.stateRepoName(), check.Detail, "macelium needs a network connection to your state repo."}
			}
		}
	}
	if status != 0 {
		return refused()
	}
	if err := r.failedCheck(slices.DeleteFunc(slices.Clone(r.components), func(c component.Component) bool { return c.Stage() != component.Checkout })); err != nil {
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
		if platform.Current().SignInPerRepo {
			fix = "Run `macelium setup`."
		}
	}
	return &cannotPushError{&stopError{"git can't push to " + name, detail, fix}, url}
}

// hidePassword matches the user name and password in a URL.
var hidePassword = regexp.MustCompile(`^(https?://)[^/@]*@`)

// signInConfig returns the git config that has git use its forge's sign-in for
// url (forge.Forge's GitConfig), or none for a URL that takes no such sign-in.
func signInConfig(url string) []string {
	if f, _ := forgeOf(url); f != nil && overHTTPS(url) {
		return f.GitConfig()
	}
	return nil
}

// keepSignIn has the checkout's own git config hold signInConfig of url, which
// may be none, in place of what an earlier sign-in put there. A credential
// helper the user put there stays.
func keepSignIn(checkout, url string) error {
	f, _ := forgeOf(url)
	if f == nil || !platform.Current().SignInPerRepo {
		return nil
	}
	config := func(args ...string) (string, int) {
		return run.Capture(nil, "git", append([]string{"-C", checkout, "config", "--local"}, args...)...)
	}
	key := f.HelperKey()
	var had []string
	if out, status := config("-z", "--get-all", key); status == 0 {
		had = strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	}
	var want []string
	for i := 0; i < len(had); i++ {
		// The pair that GitConfig gives.
		if had[i] == "" && i+1 < len(had) && f.IsSignInHelper(had[i+1]) {
			i++
			continue
		}
		want = append(want, had[i])
	}
	for _, c := range signInConfig(url) {
		want = append(want, strings.TrimPrefix(c, key+"="))
	}
	if slices.Equal(had, want) {
		return nil
	}
	failed := func(out string) error {
		return &stopError{first: "couldn't set the GitHub sign-in git uses in " + checkout, detail: out}
	}
	if len(had) > 0 {
		if out, status := config("--unset-all", key); status != 0 {
			return failed(out)
		}
	}
	for _, value := range want {
		if out, status := config("--add", key, value); status != 0 {
			return failed(out)
		}
	}
	return nil
}

// reachOrSignIn is reachRepo for setup, which has the checkout use the sign-in
// there is, and the user sign in to GitHub when git can't push there. Declining
// leaves the problem.
func (r *Run) reachOrSignIn() error {
	if err := keepSignIn(r.repo, pushURL(r.repo, checkoutRemote(r.repo))); err != nil {
		return err
	}
	err := r.reachRepo()
	var refused *cannotPushError
	if !errors.As(err, &refused) || !overHTTPS(refused.url) {
		return err
	}
	f, path := forgeOf(refused.url)
	if f == nil || r.confirm("macelium needs to push to "+path+". Sign in to GitHub?", true) != 0 {
		return err
	}
	u := &setup{Run: r, stateRepo: stateRepo{forge: f, repoPath: path}}
	if !u.signIn(false) {
		return err
	}
	if err := keepSignIn(r.repo, refused.url); err != nil {
		return err
	}
	return r.reachRepo()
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
