// Package forge is every call macelium makes to a forge, the service that
// hosts the state repo, such as GitHub: its sign-in, its repos and what it
// knows about them, and the facts that differ from forge to forge, such as
// how repo paths compare. Nothing outside it runs a forge's CLI or decides
// anything by a forge's host name. A host with no forge is plain git, which
// macelium reads and pushes with git alone.
package forge

import (
	"errors"
	"io"
)

// Forge is one forge macelium knows.
type Forge interface {
	// Host is the forge's host name, such as github.com.
	Host() string
	// ValidPath reports whether path names a repo on the forge, such as
	// <owner>/<repo>.
	ValidPath(path string) bool
	// SameRepo reports whether two repo paths name the same repo.
	SameRepo(a, b string) bool
	// CloneURL returns the HTTPS URL of the repo at path.
	CloneURL(path string) string
	// ValidUsername reports whether s can be an account's name.
	ValidUsername(s string) bool
	// SameLogin reports whether two account names name the same account.
	SameLogin(a, b string) bool
	// SignUpURL is the page that creates an account.
	SignUpURL() string

	// HasCLI reports whether the forge's CLI, which signs in, is on PATH.
	HasCLI() bool
	// SignedIn reports whether the forge's CLI is signed in.
	SignedIn() bool
	// Login returns the account the forge's CLI is signed in as.
	Login() (string, error)
	// SignIn signs in, unless signed in already, and has git use the
	// sign-in, or, signing in per repo (SetSignInPerRepo), leaves the user's
	// global git config as it is, for GitConfig to give git instead. another signs in to an account whatever the CLI is signed in
	// to, adding it to those signed in and making it the active one.
	SignIn(t Terminal, another bool) error

	// GitConfig returns the git config that has git use the sign-in for the
	// forge's HTTPS URLs and no other credential helper, each <key>=<value>, in
	// order, for one command or one repo. It returns none unless signing in per
	// repo, or when the forge's CLI is not signed in, leaving git the sign-in it
	// has.
	GitConfig() []string
	// HelperKey is the key of GitConfig's entries.
	HelperKey() string
	// IsSignInHelper reports whether a value of HelperKey is the helper that
	// GitConfig gives, wherever the forge's CLI was then.
	IsSignInHelper(value string) bool

	// ReadRefs reads the refs of the repo at path over its HTTPS URL, with
	// no prompt for a credential, and anonymously with no credential helper
	// either, so a sign-in made before this run can't make a private repo
	// read as public.
	ReadRefs(path string, anonymous bool) (refs string, ok bool)
	// Lookup returns what the forge says of the repo at path, ErrNotFound
	// when it has none, or a *Failure.
	Lookup(path string) (Repo, error)
	// Create creates the repo at path, empty, pushing nothing.
	Create(t Terminal, path string, public bool) error
	// PushBlockers returns why the forge would refuse a direct push to
	// branch of the repo at path, none when it would take it. An error says
	// the check could not run.
	PushBlockers(path, branch string) ([]Blocker, error)

	// Account returns the signed-in account's name and an email for it, for
	// a commit's author, either "" when the account has none.
	Account() (name, email string, err error)
}

var signInPerRepo bool

// SetSignInPerRepo sets whether signing in to a forge leaves the user's global
// git config as it is.
func SetSignInPerRepo(perRepo bool) { signInPerRepo = perRepo }

// Repo is what a forge says of a repo: whether it has no refs, and its
// visibility, PUBLIC, PRIVATE or INTERNAL.
type Repo struct {
	Empty      bool
	Visibility string
}

// Blocker is a reason the forge would refuse a direct push, and how to fix
// it, each a sentence.
type Blocker struct{ Reason, Fix string }

// Terminal is where a forge command that talks to the operator writes.
type Terminal struct{ Out, Err io.Writer }

// ErrNotFound is a repo the forge does not have.
var ErrNotFound = errors.New("not found")

// Failure is a forge command that failed: the command, as it is named to
// the operator, and what it printed.
type Failure struct{ Command, Output string }

func (f *Failure) Error() string { return f.Command + " failed" }

// ForHost returns the forge at host, or nil when macelium knows none there.
func ForHost(host string) Forge {
	if isGitHub(host) {
		return gitHub
	}
	return nil
}

// Default is the forge a bare <owner>/<repo> names: GitHub.
func Default() Forge { return gitHub }
