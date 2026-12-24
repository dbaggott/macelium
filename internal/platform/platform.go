// Package platform owns everything that differs by the OS macelium runs on.
// Nothing else asks which OS that is, but for files split by build tag. The
// packages it configures (Use) don't import it, since it knows the components,
// which do import them.
package platform

import (
	"runtime"
	"time"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/forge"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/wording"
)

// Platform is what macelium needs of one OS.
type Platform struct {
	// OS is the OS whose dotfiles the machine is given.
	OS dotfiles.OS
	// Machine is the word for a computer that runs it, as in "this Mac".
	Machine string
	// SignInPerRepo is whether signing in to a forge sets git up for the state
	// repo alone, rather than for every repo in the user's global git config.
	SignInPerRepo bool
	// SSHIsPlainGit is whether a state repo named by an SSH URL is read and
	// pushed with git alone, even on a forge, so that it needs no sign-in to it.
	SSHIsPlainGit bool
	// Components are its built-in components, in order. The order is the
	// scheduled check's log line's, so a new component goes last; within a stage
	// it is also the order of diff's sections and of resolve's restores.
	Components []func() component.Component

	// Unmet returns why setup can't go on without something it needs of the
	// machine, but for chezmoi, or "".
	Unmet func() string
	// Chezmoi returns the command that runs chezmoi, and GetChezmoi is how to
	// install it.
	Chezmoi    func() string
	GetChezmoi string
	// SelfUpgrader returns what upgrades macelium, whose version is version, for
	// the user whose home folder is home. It is nil where a component does.
	SelfUpgrader func(home, version string) component.SelfUpgrader
	// Upgrade is the command that upgrades macelium.
	Upgrade string
	// HelpNote says which of what the commands' help describes this OS doesn't
	// have, or is "" where it has it all.
	HelpNote string
	// ConnectNote returns what setup says as it connects the machine, a line
	// each, and the warning it recaps, or nothing.
	ConnectNote func() (lines []string, warning string)
	// StartDriftCheck starts the drift check while setup connects the machine,
	// and reports whether it did.
	StartDriftCheck func(x component.Executor, env *component.Env) (bool, error)
	// StopChecks is how to stop the drift check of a machine that isn't set up,
	// as the end of a sentence that says how to set it up, or "".
	StopChecks string
	// Drift is how the scheduled check announces what it finds.
	Drift Announcer
	// ManualSteps returns what is left to do by hand once setup has run.
	ManualSteps func(env *component.Env) []string
	// Parts are the parts of the state repo that its components read, by their
	// names in the manifest, each with what parses it before a commit, or nil.
	// The others are as if the state repo had none.
	Parts map[string]func(path string) error

	// Logs is the folder of macelium's logs, from the home folder.
	Logs string
	// GuardPath is the folders the guard hooks look for macelium in after those
	// of PATH, as PATH has them.
	GuardPath string
	// AccountShell returns the login shell the system has for a user.
	AccountShell func(username string) (string, error)
	// ComputerName returns the machine's name, or "" when it has none.
	ComputerName func() string
	// OpenBrowser opens url in a browser, and reports whether there is one to
	// open it in.
	OpenBrowser func(url string) bool
	// IgnoreCase is whether two paths that differ only in letter case name one
	// file.
	IgnoreCase bool
	// OwnFiles are the files, from the home folder, that macelium writes whole in
	// other programs' folders.
	OwnFiles []string
	// CreatesStartupFiles is whether macelium creates a shell's startup file to
	// load its .local file, so that one that does only that counts as not there.
	CreatesStartupFiles bool
}

// Announcer tells the user, who isn't watching, what the scheduled check found.
type Announcer interface {
	// Announce tells of f, which a scheduled check found, or takes back what was
	// announced when nothing differs. It returns the log line's notified= value,
	// and what failed, on one line, or "".
	Announce(f Finding) (notified, failure string)
	// Update brings what was announced in line with what a run someone watched
	// found, which found works out, known being false when the run never did.
	// inLine is whether the run ended with nothing left to say. It returns a
	// warning of what failed, or "".
	Update(inLine bool, found func() (f Finding, known bool)) (warning string)
	// OffNote returns the note that the user has turned announcements off, or "".
	OffNote() string
	// Ask has the OS ask whether to allow announcements, when it never has,
	// without waiting for the answer. It returns a note to show, OffNote's when
	// they are off, or a warning that it couldn't ask.
	Ask() (note, warning string)
}

// Finding is what a run found of how the machine differs from the state repo,
// for a user who isn't watching.
type Finding struct {
	// Title and Message say it as a notification does, and Line on one line of a
	// terminal. All are "" when nothing differs.
	Title, Message, Line string
	// Unsettled is a run that couldn't tell, for a reason not worth saying yet,
	// so what was announced stands.
	Unsettled bool
	// Overdue is when the next check is overdue.
	Overdue time.Time
	// StateDir is the folder of macelium's state.
	StateDir string
}

var current *Platform

func init() { Use(runtime.GOOS) }

// For returns the platform of an OS, a GOOS.
func For(goos string) *Platform {
	if goos == "darwin" {
		return mac
	}
	return linux
}

// Use has macelium run as it does on goos, a GOOS, whatever it runs on.
func Use(goos string) {
	current = For(goos)
	wording.SetMachine(current.Machine)
	wording.SetUpgrade(current.Upgrade)
	paths.SetIgnoreCase(current.IgnoreCase)
	dotfiles.SetOS(current.OS)
	dotfiles.SetLoadersAreAbsent(current.CreatesStartupFiles)
	forge.SetSignInPerRepo(current.SignInPerRepo)
	chezmoi.SetCommand(current.Chezmoi())
	staterepo.ComputerName = current.ComputerName
}

// Current returns the platform in use.
func Current() *Platform { return current }

// guardHooks returns the constructor of the guard component whose hooks look
// for macelium in path.
func guardHooks(path string) func() component.Component {
	return func() component.Component { return guard.New(path) }
}
