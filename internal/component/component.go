// Package component is the model every kind of state macelium manages is
// built on: a component runs named checks, reports what differs as drift
// items, and restores the items chosen to be restored. The ordered registry
// of built-in components is internal/app's.
package component

import (
	"errors"
	"io"
	"strings"

	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
)

// Kind is what sort of difference a drift item is.
type Kind string

const (
	// Unlisted is on this Mac but declared nowhere.
	Unlisted Kind = "unlisted"
	// Missing is declared but absent from this Mac.
	Missing Kind = "missing"
	// Modified is on this Mac with a value other than the declared one.
	Modified Kind = "modified"
	// Outdated is installed, with a newer release available.
	Outdated Kind = "outdated"
	// Behind is a commit the checkout lacks.
	Behind Kind = "behind"
	// Pending is work the state repo declares that has not run on this Mac.
	Pending Kind = "pending"
)

// Resolution is a way an item can be resolved.
type Resolution string

const (
	// AdoptAll takes this Mac's value into the state repo, for every Mac.
	AdoptAll Resolution = "adopt-all"
	// AdoptLocal takes this Mac's value into its local overlay, for this
	// Mac only.
	AdoptLocal Resolution = "adopt-local"
	// Restore brings this Mac in line with the declared value.
	Restore Resolution = "restore"
	// MergeBoth merges the edits this Mac and the state repo each made to
	// an item since they last agreed, on this Mac, then adopts the merge
	// into the state repo, for every Mac, as AdoptAll does.
	MergeBoth Resolution = "merge-both"
	// RestoreShared brings this Mac in line with the state repo's declared
	// value, removing the local overlay's that overrides it.
	RestoreShared Resolution = "restore-shared"
	// Ignore records the item as ignored on this Mac, for every later plan
	// and apply to leave out. An item offers it by its Ignored, not by its
	// Resolutions.
	Ignore Resolution = "ignore"
	// Skip leaves the item as it is, to show again at the next plan. Every
	// item offers it, so no item lists it.
	Skip Resolution = "skip"
)

// Noun is what an item's choices call it.
type Noun string

const (
	App       Noun = "app"
	Package   Noun = "package"
	Tap       Noun = "tap"
	Extension Noun = "extension"
	Setting   Noun = "setting"
)

// Ignored is something ignored on this Mac: the key it is recorded under,
// such as app:com.example.app, and its name as shown to the operator.
type Ignored struct{ Key, Name string }

// Item is one difference a check found.
type Item struct {
	// The component that found it.
	Component string
	Kind      Kind
	// Key names the item stably across runs, such as brew:cask:firefox.
	Key string
	// The value on this Mac, and the value declared.
	Current, Declared string
	// Source is the file or directory the declared value came from, and
	// Local whether it is this Mac's own rather than the state repo's.
	Source string
	Local  bool
	// Summary is the item on one line, as plan lists it.
	Summary string
	// Noun has an unlisted item's choices add it rather than update the
	// state repo, and a missing one's ignore or remove it. With "", they
	// are worded as any other item's.
	Noun Noun
	// Ignored is how the item is recorded when it is ignored, or zero for
	// an item that does not offer Ignore.
	Ignored Ignored
	// Resolutions are the ways the item can be resolved, besides Skip and
	// Ignore. An item with no restore, or only one that restoring a whole
	// section in apply never chooses, is undecided: plan says what to do
	// about it, and apply asks about it on its own.
	Resolutions []Resolution
	// Destructive is an item whose restore removes something from this
	// Mac, which restoring a whole section never chooses.
	Destructive bool
	// RestoreByDefault is an item asked about alone whose question
	// defaults to its restore.
	RestoreByDefault bool
	// Prompts is an item whose restore asks questions of its own, such as
	// chezmoi init's, which restoring a whole section never chooses.
	Prompts bool
	// Override is set on an item whose declared value is its local
	// overlay's, which Restore restores.
	Override *Override
	// Target is the path on this Mac of the dotfile chezmoi manages that
	// the item is for, or "" for an item that is not one.
	Target string
	// Silent is an item whose only resolution is a restore that loses and
	// moves nothing on this Mac, which apply makes on the go-ahead without
	// asking.
	Silent bool
	// Blocked is an item whose restore cannot succeed until the operator
	// does what its Summary says, which apply shows and skips without
	// asking.
	Blocked bool
	// AdoptAlone is an item that adopting a whole section for all Macs never
	// chooses, such as one whose adoption removes its declaration from the
	// state repo.
	AdoptAlone bool
	// Note is a few words apply shows after the item's name, such as that
	// the app it upgrades is running, or "".
	Note string
	// Alone is an item whose restore replaces something the operator made,
	// such as a hook they edited, which apply asks about on its own rather
	// than restoring with the rest of its section.
	Alone bool
	// Question is what apply shows above the item's choices in place of its
	// Summary and values, or "".
	Question string
	// Description says what the item is, under its Summary where apply asks
	// about it on its own, or is "".
	Description string
	// Added is set on an unlisted item that a TakerOver takes over once it is
	// listed: the item it then is. When Added has a Question, choosing to add
	// the item asks it, and its answer is carried out once the item is listed.
	Added *Item
	// Replace is the label of the item's Restore when that replaces this
	// Mac's own copy of the item's app, which its AdoptLocal then keeps, or
	// "".
	Replace string
}

// Decided reports whether restoring a whole section chooses the item: it
// has a restore, which neither removes anything nor asks questions of its
// own.
func (i Item) Decided() bool {
	return i.Offers(Restore) && !i.Destructive && !i.Prompts
}

// Override is what the state repo declares for an item its local overlay
// declares too: Shared is the value, and Source its file, or "" when the
// state repo declares none.
type Override struct {
	Shared, Source string
}

// Offers reports whether the item can be resolved by r.
func (i Item) Offers(r Resolution) bool {
	switch r {
	case Skip:
		return true
	case Ignore:
		return i.Ignored.Key != ""
	}
	for _, have := range i.Resolutions {
		if have == r {
			return true
		}
	}
	return false
}

// Result is how a check ended.
type Result string

const (
	Clean Result = "clean"
	Drift Result = "drift"
	Error Result = "error"
	// Skipped is a check of a part the state repo does not have.
	Skipped Result = "skipped"
)

// Check is one named check and what it found. On error, Detail says why: a
// line naming what failed, then whatever the failing command printed.
type Check struct {
	// Name is the check's key in plan --notify's log line.
	Name   string
	Result Result
	Detail string
	Items  []Item
	// Advisory is a check whose drift only informs: it counts toward no
	// exit status, and plan lists it after every other check.
	Advisory bool
	// FetchFailed is a check that failed because the checkout's git fetch
	// did, as it does offline.
	FetchFailed bool
}

// Fail ends the check in error, for why.
func (c *Check) Fail(why string) { c.Result, c.Detail = Error, why }

// Found ends the check with the items it found: drift with any, clean
// without.
func (c *Check) Found(items []Item) {
	c.Items = items
	c.Result = Clean
	if len(items) > 0 {
		c.Result = Drift
	}
}

// Summaries returns the summary of each item, in order.
func Summaries(items []Item) []string {
	lines := make([]string, len(items))
	for i, item := range items {
		lines[i] = item.Summary
	}
	return lines
}

// Stage is when a component checks: the checkout before this Mac, so that
// apply can bring the checkout up to date first.
type Stage int

const (
	Checkout Stage = iota
	Machine
)

// Env is what a component reads about the run: where the home directory,
// the checkout and the parts of the state repo its manifest names are.
type Env struct {
	Home string
	// Repo is the checkout, or "" with RepoDetail saying why there is none.
	Repo, RepoDetail string
	// RepoName is what the state repo is called in what macelium shows, cut
	// to fit a column, where a component's text names it (Describe), or "".
	RepoName string
	// The parts of the state repo the manifest names, each an absolute path
	// that may not exist. A missing one skips its part.
	Brewfile, Settings, Apps string
	// StateDir is where macelium keeps what it records about this Mac.
	StateDir string
	// Unattended is a run no one is watching: plan --notify's.
	Unattended bool
}

// Executor is what a component's resolutions run through: the command's
// output, its prompts and its steps.
type Executor interface {
	Out() io.Writer
	Err() io.Writer
	// UI prints to Out all but plain text.
	UI() ui.Printer
	// Warn takes warnings, a line each, which the command gives at its end.
	Warn(lines string)
	// Confirm asks a yes-or-no question on the terminal, which HasTerminal
	// says there is.
	Confirm(question string, def bool) bool
	HasTerminal() bool
	// Pick asks a menu's question on the terminal, and returns the index of
	// the choice made, or false with no answer.
	Pick(m term.Menu) (int, bool)
	// Interactive runs a command on the terminal and returns its exit
	// status.
	Interactive(name string, args ...string) int
	// LoggedStep runs a command as a step with its output in the step log,
	// records the step, and returns its exit status.
	LoggedStep(name string, argv ...string) int
	// Attempt is LoggedStep for a step the operator is asked about when it
	// fails with refusal in its output. It reports whether it did, and
	// records the step as refused then rather than failed.
	Attempt(name, refusal string, argv ...string) (status int, refused bool)
	// LoggedStepInput is LoggedStep with input on the command's stdin.
	LoggedStepInput(name, input string, argv ...string) int
	// LoggedStepOutput is LoggedStepInput for a step whose failures the
	// caller records itself, by what the output it returns names.
	LoggedStepOutput(name, input string, argv ...string) (status int, output string)
	// FailedStep says that a step failed, for why, and records it.
	FailedStep(name, why string)
	// Failed records a failure already shown.
	Failed(name, why string)
	// NotRun records a step not run because one it needs failed.
	NotRun(name string)
	// Failures returns the names of the failures recorded.
	Failures() []string
}

// Component is one kind of state macelium manages. A session has its own
// instance of each, which keeps what its last Check found.
type Component interface {
	Name() string
	Stage() Stage
	// Check runs the component's checks, replacing what any earlier run
	// found. full also runs what only the full plan shows. Components
	// check at once, each in its own goroutine.
	Check(env *Env, full bool)
	// Checks returns the checks the last Check ran, in log line order.
	Checks() []*Check
	// Warnings returns what the last Check needs the operator to know, a
	// line each, such as what it could not compare.
	Warnings() []string
	// Plan returns plan's sections for what the last Check found that the
	// item lists plan shares with apply do not show, such as the commits
	// the checkout lacks, and the warnings about them.
	Plan(env *Env) ([]Section, []string)
}

// Section is a part of plan's output: lines listed under a title, or
// nothing with no lines.
type Section struct {
	Title string
	Lines []string
}

// Indent indents each line of s two spaces.
func Indent(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return strings.Join(lines, "\n")
}

// Restorer is a component that brings this Mac in line with the state repo
// for the items chosen Restore. apply runs each restorer in registry order.
// A restore goes on past what fails, recording each failure and what it did
// not run for one, or returning an error for apply to record.
type Restorer interface {
	Restore(x Executor, env *Env, items []Item) error
}

// TakerOver is a component whose restore of some items installs over what
// this Mac already has. apply runs TakeOver with the items chosen Restore
// or RestoreShared before the component's Restore, which leaves those items
// alone, and with the Added of an item once it is listed. It returns the
// items refused, each as the question to ask about it
// now, which TakeOver takes again when Restore is chosen. A step that fails
// stops nothing.
type TakerOver interface {
	TakeOver(x Executor, items []Item) (refused []Item)
}

// AppChanger is a component that can have Homebrew take over or replace
// apps already on this Mac, which macOS's App Management can refuse.
// ChangesApps returns the path of each such app for item, restored, or added
// then taken over.
type AppChanger interface {
	ChangesApps(item Item) []string
}

// LocalAdopter is a component whose items can be adopted for this Mac
// only: written into its local overlay, with mode 0600. It returns the
// files it wrote, and the items it would not write line by line. Its error
// is a file that could not be written, which stops apply.
type LocalAdopter interface {
	AdoptLocal(x Executor, env *Env, items []Item) (written []string, refused []Refusal, err error)
}

// Merger is a component whose items edited on both sides can be resolved
// by merging the two sides' edits (MergeBoth). Merge writes each item's
// merge into the state repo through w, leaving this Mac's file for
// FinishAdopting to write once that is published, and returns those it
// merged and those it refused.
type Merger interface {
	Merge(w StateWriter, env *Env, items []Item) (merged []Item, refused []Refusal, err error)
}

// StateWriter is the change set to the state repo that an adoption for
// every Mac writes through. Each writer edits under the root it is given,
// never the checkout itself.
type StateWriter interface {
	// Edit runs an in-process writer, which returns the paths it changed,
	// relative to the root.
	Edit(write func(root string) ([]string, error)) error
	// Run runs an external writer: what it changed is every path that was
	// clean before it ran and is changed after.
	Run(write func(root string) error) error
	// Revert puts those of paths, relative to the root, that the writers
	// changed back as HEAD has them and takes them out of the change set,
	// returning them. It is for a refused item's own files, since it drops
	// every other item's edits to them too.
	Revert(paths ...string) (reverted []string, err error)
	// OnDiscard registers what undoes a writer's effect outside the root
	// when the change set is discarded, or is not pushed.
	OnDiscard(undo func() error)
}

// Adopter is a component whose items can be adopted for every Mac: written
// into the state repo through one change set, with every other adoption.
type Adopter interface {
	// Touches returns the paths, relative to the checkout, that adopting
	// items writes, which must have no uncommitted changes first.
	Touches(env *Env, items []Item) []string
	// Adopt writes items under w's root, running any command, such as an
	// editor, through x. It returns the items it would not write line by
	// line.
	Adopt(x Executor, w StateWriter, env *Env, items []Item) (refused []Refusal, err error)
}

// Overrider is a component whose local overlay can override the state
// repo's declarations. DropOverrides removes from the overlay each of
// items' declarations, with mode 0600, so the state repo's apply. It
// returns the files it wrote, and the items it would not edit line by line.
// apply drops them for the items chosen RestoreShared before restoring, and
// for those adopted for every Mac once the adoption is published.
type Overrider interface {
	DropOverrides(x Executor, env *Env, items []Item) (written []string, refused []Refusal, err error)
}

// LeftoverFinder is a component whose missing item, once its declaration is
// removed, may leave behind on this Mac something a later check would offer
// to add back, such as an app that its cask did not install. Leftovers
// returns those of items, whose removal is done, and published when it is
// for every Mac, for apply to record as ignored. It leaves out an item still
// declared. With an error it may still return some.
type LeftoverFinder interface {
	Leftovers(env *Env, items []Item) ([]Ignored, error)
}

// Unignorer is a component whose item can be added while this Mac ignores
// it, or something it needs. Unignore deletes the records that would keep
// this Mac from having items, which were added for every Mac and published.
// It returns the files it wrote.
type Unignorer interface {
	Unignore(env *Env, items []Item) (written []string, err error)
}

// IgnoredProtector is a component whose restore could change an app this Mac
// ignores. apply runs ProtectIgnored each time it has recorded something as
// ignored, so that what it installs after that leaves the app alone.
type IgnoredProtector interface {
	ProtectIgnored(env *Env) error
}

// AdoptFinisher is a component whose adopted items may need something more
// on this Mac for the next check to find them as declared, such as the tool
// that check reads them with, or a merged file. FinishAdopting does it, among
// the changes to this Mac, for items written into this Mac's overlay, or into
// the state repo and published. It records a step that fails.
type AdoptFinisher interface {
	FinishAdopting(x Executor, env *Env, items []Item)
}

// Refusal is an item a writer would not edit line by line, since its
// declaration is not one simple line: Path is the file to edit by hand,
// relative to the writer's root for an adoption for every Mac, and Why
// says what is in the way.
type Refusal struct {
	Item      Item
	Path, Why string
}

// SkipChecker is a component whose restore of some items would still change
// others not chosen Restore. CannotSkip returns a refusal for each of items,
// those not chosen Restore, that it would change: Path is the file to edit
// so it would not, relative to the checkout for a file of the state repo
// and absolute for this Mac's own, or "" when no edit can.
type SkipChecker interface {
	CannotSkip(env *Env, items []Item) []Refusal
}

// Withholder is a component whose restore could change items left undecided
// once the go-ahead is given, as when their file's edit by hand is declined.
// Withhold keeps its restore, and a state repo's script, from changing them.
type Withholder interface {
	Withhold(items []Item)
}

// Preparer is a component with something to set before any restore runs:
// upgrade is whether the restores may upgrade what is installed.
type Preparer interface {
	PrepareRestore(upgrade bool)
}

// UpgradeHolder is a component some of whose upgrades apply can hold back
// while it runs the rest. HoldBack keeps items, upgrades the component
// found, out of this run's restores, a state repo's chezmoi script that
// runs brew bundle included; CanHoldBack reports whether it can for item.
type UpgradeHolder interface {
	CanHoldBack(item Item) bool
	HoldBack(items []Item)
}

// Describer is a component that names its items in apply on a short line
// rather than by their summary: what the item is, and how it differs. ok is
// false for an item it has no such line for.
type Describer interface {
	Describe(env *Env, item Item) (name, status string, ok bool)
}

// SkipNamer is a component that names skipping an item in its own words,
// saying what skipping leaves undone.
type SkipNamer interface {
	SkipName(item Item) string
}

// RestoreNamer is a component whose restore apply names in its own words,
// such as reinstalling a hook, rather than as using the repo's version:
// choice is the item's choice, and group the go-ahead summary's heading.
type RestoreNamer interface {
	RestoreName(item Item) (choice, group string)
}

// ErrDeclined is an Updater's update that was offered and declined.
var ErrDeclined = errors.New("declined")

// Updater is a checkout-stage component that offers to bring the checkout
// up to date before this Mac is compared with it. It reports whether the
// checkout changed. Its error is ErrDeclined, or what git printed.
type Updater interface {
	Update(x Executor, env *Env) (changed bool, err error)
}

// SelfUpgrader is the component through which macelium upgrades itself,
// which apply offers before it compares this Mac with the state repo.
type SelfUpgrader interface {
	// UpdateReleases updates what is known of new releases, once a command,
	// before the checks, which read it. When that fails, it returns why, and
	// the component's checks warn that they read what was known before.
	UpdateReleases() (failed string)
	// SelfRelease returns macelium's own release, or why it could not tell.
	SelfRelease() (Release, error)
	// HoldSelfBack keeps macelium out of this run's upgrades, in its plan
	// and in its restores.
	HoldSelfBack()
	// UpgradeSelf upgrades macelium and returns the upgraded binary. On
	// failure it returns "", with why when the failure is not already shown.
	UpgradeSelf(x Executor) (binary, why string)
}

// Release is the version of macelium installed, the newer one available or
// "" when there is none, and whether it is pinned at the installed one.
type Release struct {
	Installed, Newer string
	Pinned           bool
}

// Summarizer is a component that adds a sentence to plan's summary line.
type Summarizer interface {
	Summary() string
}
