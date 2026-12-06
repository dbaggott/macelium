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

// pushBlockers runs the push check of the repo at a git URL, for a direct
// push to branch: where the repo is, as its forge names it, and why the
// forge would refuse the push. It returns none when the URL is on no forge
// or the check can't run, which says nothing, since a repo that blocks
// macelium's pushes is the exception.
func pushBlockers(url, branch string) (string, []forge.Blocker) {
	f, path := forgeOf(url)
	if f == nil {
		return "", nil
	}
	blockers, err := f.PushBlockers(path, branch)
	if err != nil {
		return "", nil
	}
	return f.Host() + "/" + path, blockers
}

// blockedError is a repo whose forge would refuse macelium's push to
// branch, for the blockers' reasons.
type blockedError struct {
	where, branch string
	blockers      []forge.Blocker
}

func (e *blockedError) Error() string {
	return e.where + " won't accept macelium's pushes to " + e.branch
}

// stopBlocked says the run stopped because the repo at where won't take
// macelium's pushes to branch: a bullet per blocker, with its fix, then
// closing, which says what was changed and how to go on.
func (s *Session) stopBlocked(where, branch string, blockers []forge.Blocker, closing string) {
	var lines []string
	for _, b := range blockers {
		lines = append(lines, "  • "+b.Reason, "    Fix: "+lowerFirst(b.Fix))
	}
	s.printStopped((&blockedError{where, branch, blockers}).Error(), append(lines, closing)...)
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
	branch, status := run.Output("git", "-C", s.repo, "symbolic-ref", "-q", "--short", "HEAD")
	if s.repo == "" || status != 0 {
		return nil
	}
	remote, _ := run.Output("git", "-C", s.repo, "config", "--get", "branch."+branch+".remote")
	if remote == "" {
		remote = "origin"
	}
	where, blockers := pushBlockers(pushURL(s.repo, remote), branch)
	if len(blockers) == 0 {
		return nil
	}
	return &blockedError{where, branch, blockers}
}

// captureBranch returns the branch of the capture at path, or main, which
// the capture creates, when it has none yet.
func captureBranch(path string) string {
	if branch, status := run.Output("git", "-C", path, "symbolic-ref", "-q", "--short", "HEAD"); status == 0 && branch != "" {
		return branch
	}
	return "main"
}
