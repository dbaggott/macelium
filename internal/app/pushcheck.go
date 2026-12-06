package app

import (
	"unicode"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/forge"
	"github.com/dbaggott/macelium/internal/run"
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

// checkoutBlocked runs the push check of the checkout's branch, as apply
// pushes it, returning a *blockedError when the forge would refuse the
// push.
func (s *Session) checkoutBlocked() *blockedError {
	if s.repo == "" {
		return nil
	}
	branch, status := run.Output("git", "-C", s.repo, "symbolic-ref", "-q", "--short", "HEAD")
	if status != 0 {
		return nil
	}
	remote, _ := run.Output("git", "-C", s.repo, "config", "--get", "branch."+branch+".remote")
	if remote == "" {
		remote = "origin"
	}
	return pushBlocked(pushURL(s.repo, remote), branch)
}

// captureBranch returns the branch of the capture at path, or main, which
// the capture creates, when path is not a repo's top level yet, as an empty
// directory inside another repo is not.
func captureBranch(path string) string {
	if _, ok := gitTopLevel(path); !ok {
		return "main"
	}
	if branch, status := run.Output("git", "-C", path, "symbolic-ref", "-q", "--short", "HEAD"); status == 0 && branch != "" {
		return branch
	}
	return "main"
}
