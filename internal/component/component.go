// Package component is the model every kind of state macelium manages is
// built on: a component runs named checks, reports what differs as drift
// items, and restores the items chosen to be restored. The ordered registry
// of built-in components is internal/app's.
package component

import (
	"io"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/history"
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

// The values shown of an item that has none, on this Mac and where it would be
// declared.
const (
	NotSet      = "not set"
	NotDeclared = "not declared"
)

// Noun is what an item is, which the words of its choices follow. A package's
// options, such as its pin, are the package's.
type Noun string

const (
	App       Noun = "app"
	Package   Noun = "package"
	Tap       Noun = "tap"
	Extension Noun = "extension"
	Setting   Noun = "setting"
	Tool      Noun = "tool"
	File      Noun = "file"
)

// Ignored is something ignored on this Mac: the key it is recorded under,
// such as app:com.example.app, and its name as shown to the operator.
type Ignored struct{ Key, Name string }

// Item is one difference a check found: an item that is not reconciled, or a
// job, with what a screen shows of it, or a commit the checkout lacks.
type Item struct {
	// Compared is both sides of the item, and what its outcomes can be, or
	// nil for a job or a commit.
	Compared *Compared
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
	// Summary is the item on one line, as diff lists it, and Title its name
	// over its question, in place of the Summary, or "".
	Summary, Title string
	Noun           Noun
	// Destructive is a file whose restore removes it from this Mac, which
	// restoring a whole section never chooses.
	Destructive bool
	// RestoreByDefault is an item asked about alone whose question
	// defaults to its restore.
	RestoreByDefault bool
	// Prompts is an item whose restore asks questions of its own, such as
	// chezmoi init's, which restoring a whole section never chooses.
	Prompts bool
	// InsteadOf is set on an item whose declared value is the one saved for
	// this Mac only, in place of the state repo's.
	InsteadOf *SharedValue
	// Behind are this Mac's other values of such an item, in other files, which
	// following the state repo deletes too.
	Behind []SavedValue
	// Version is the version of an item that is one version of a tool, and
	// Several is set on a tool with several requested.
	Version string
	Several *Versions
	// Target is the path on this Mac of the dotfile chezmoi manages that
	// the item is for, or "" for an item that is not one.
	Target string
	// LocalFile is the file that holds this Mac's own lines of the Target, such
	// as ~/.zshrc.local, or "".
	LocalFile string
	// Scan is how the scan for secrets of what sharing the item adds to the
	// state repo went. Secrets are the lines it found, each up to its value,
	// and SecretsMove whether sharing can move them to its LocalFile.
	Scan        Scan
	Secrets     []string
	SecretsMove bool
	// OnlyFor is the one OS, by name, that resolve offers to mark a file or
	// script for, for every machine: the other OS for one the state repo has,
	// and this one for a file it lacks. It is "" for no offer.
	OnlyFor string
	// Tie is the lines of the state repo's version of a file that resolve
	// offers to make take effect on the other OS alone, or nil.
	Tie *LineTie
	// Silent is an item whose only resolution is a restore that loses and
	// moves nothing on this Mac, which resolve makes on the go-ahead without
	// asking.
	Silent bool
	// Blocked is an item whose restore cannot succeed until the operator
	// does what its Summary says, which resolve shows and skips without
	// asking.
	Blocked bool
	// AdoptAlone is an item that adopting a whole section for all Macs never
	// chooses, such as one whose adoption removes its declaration from the
	// state repo.
	AdoptAlone bool
	// Note is a few words resolve shows after the item's name, such as that
	// the app it upgrades is running, or "".
	Note string
	// Alone is an item whose restore replaces something the operator made,
	// such as a hook they edited, which resolve asks about on its own rather
	// than restoring with the rest of its section.
	Alone bool
	// Question is what resolve shows above the item's choices in place of its
	// Summary and values, or "".
	Question string
	// Description says what the item is, under its Summary where resolve asks
	// about it on its own, or is "".
	Description string
	// News says what lately changed outside this Mac and the state repo to
	// make the item differ, under it wherever it is listed or asked about, or
	// is "".
	News string
	// Replace is the choice to replace this Mac's own copy of the item's app,
	// when Homebrew can't take it over, or "". An unlisted item asks
	// AddedQuestion about it once adding the item is chosen; any other's
	// Question does.
	Replace, AddedQuestion string
	// Pattern is the catalog pattern, as shown, that took in a file the state
	// repo lacks, or "". resolve asks about a pattern's files together.
	Pattern string
	// FollowLabel and SkipLabel are the item's own words for giving this Mac
	// the declared version and for skipping it, or "".
	FollowLabel, SkipLabel string
	// ShareLabel is the item's own words for saving this Mac's version in the
	// state repo, or "".
	ShareLabel string
	// LinkedFolder is a symlink to a folder, which resolve asks about before
	// anything under it, and In is the Target of the innermost such item that
	// this item's Target is under, or "" (MarkIn).
	LinkedFolder bool
	In           string
}

// LineTie is Count lines of a shared file that can take effect on the OS named
// alone: in the file MovedTo, as shown, or where they are, in a check of the OS,
// when that is "".
type LineTie struct {
	Count       int
	OS, MovedTo string
}

// MarkIn returns items with each whose Target is under a linked folder's
// (Item.LinkedFolder) marked In the innermost one.
func MarkIn(items []Item) []Item {
	out := slices.Clone(items)
	for i, item := range out {
		if item.Target == "" {
			continue
		}
		for _, f := range items {
			if f.LinkedFolder && strings.HasPrefix(item.Target, f.Target+"/") && len(f.Target) > len(out[i].In) {
				out[i].In = f.Target
			}
		}
	}
	return out
}

// Under returns those of items under the linked folder (Item.LinkedFolder),
// all the way down, in their order.
func Under(items []Item, folder Item) []Item {
	return slices.DeleteFunc(slices.Clone(items), func(item Item) bool {
		return item.In == "" || !strings.HasPrefix(item.Target, folder.Target+"/")
	})
}

// Scan is how the scan for secrets of what sharing an item adds went.
type Scan int

const (
	// NotScanned is an item whose additions are scanned only before they
	// are committed.
	NotScanned Scan = iota
	Scanned
	// ScanFailed is an item whose scan failed, which the scan before
	// committing makes again.
	ScanFailed
)

// SharedValue is what the state repo declares for an item this Mac
// declares too: Shared is the value, and Source its file, or "" when the
// state repo declares none. Installed is a tool's value this Mac has already.
type SharedValue struct {
	Shared, Source string
	Installed      bool
}

// SavedValue is a value, and the file it is saved in.
type SavedValue struct{ Value, Source string }

// Versions are those requested of a tool with several, as lists: the Missing
// ones, and the Installed. Items are the missing ones, each to be decided on
// its own, or none when their requests can't be edited.
type Versions struct {
	Missing, Installed string
	Items              []Item
}

// And returns a comma-separated list with its last comma an "and".
func And(list string) string {
	if i := strings.LastIndex(list, ", "); i >= 0 {
		return list[:i] + " and " + list[i+2:]
	}
	return list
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
	// Name is the check's key in the scheduled check's log line.
	Name   string
	Result Result
	Detail string
	Items  []Item
	// Compared is every item the check compared, reconciled ones included, and
	// Jobs what it found to run.
	Compared []Compared
	Jobs     []Job
	// Advisory is a check whose drift only informs: it counts toward no
	// exit status, and diff lists it after every other check.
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

// Shown is what a screen shows of the compared item, or the job, with an ID.
type Shown struct {
	ID   string
	Item Item
}

// Compare ends the check with what comparing the two sides found, keeping
// every item and job, and as its Items those unreconciled, as shown orders
// them.
func (c *Check) Compare(mac, repo Inventory, jobs []Job, shown []Shown) {
	c.Keep(Compare(mac, repo), jobs, shown)
}

// Keep is Compare for items already compared, which a component with several
// checks splits between them.
func (c *Check) Keep(compared []Compared, jobs []Job, shown []Shown) {
	c.Compared, c.Jobs = compared, jobs
	byID := map[string]*Compared{}
	for i, item := range compared {
		byID[item.ID] = &compared[i]
	}
	isJob := map[string]bool{}
	for _, job := range jobs {
		isJob[job.ID] = true
	}
	var items []Item
	for _, s := range shown {
		if isJob[s.ID] {
			items = append(items, s.Item)
		} else if item, ok := byID[s.ID]; ok && !item.Reconciled {
			s.Item.Compared = item
			items = append(items, s.Item)
		}
	}
	c.Found(items)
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
// resolve can bring the checkout up to date first.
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
	// that may not exist, or "" for one the platform doesn't read. A missing one
	// skips its part.
	Brewfile, Settings, Apps string
	// StateDir is where macelium keeps what it records about this Mac.
	StateDir string
	// Unwritten are the files, by path, that this run had something to write to
	// and did not, and the scripts its push made pending that failed. It has the
	// home directory when chezmoi could not say which those are.
	Unwritten map[string]bool
	// Unattended is a run no one is watching: the scheduled check's.
	Unattended bool
	// NeverShared is macelium's own files, which no Mac shares.
	NeverShared NeverShared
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
	// LoggedStepInput is LoggedStep with input on the command's stdin.
	LoggedStepInput(name, input string, argv ...string) int
	// LoggedStepOutput is LoggedStep, with stdin on the command's stdin unless
	// it is nil, for a step whose failures the caller records itself, by what
	// the output it returns names.
	LoggedStepOutput(name string, stdin io.Reader, argv ...string) (status int, output string)
	// FailedStep says that a step failed, for why, and records it.
	FailedStep(name, why string)
	// Failed records a failure already shown.
	Failed(name, why string)
	// NotRun records a step not run because one it needs failed.
	NotRun(name string)
	// Failures returns the names of the failures recorded.
	Failures() []string
	// History is the run's record, which saves what is at a path before a
	// resolution changes or removes it.
	History() *history.Record
}

// Component is one kind of state macelium manages. A session has its own
// instance of each, which keeps what its last Check found.
type Component interface {
	Name() string
	Stage() Stage
	// Check runs the component's checks, replacing what any earlier run
	// found. full also runs what only the full diff shows. Components
	// check at once, each in its own goroutine.
	Check(env *Env, full bool)
	// Checks returns the checks the last Check ran, in log line order.
	Checks() []*Check
	// Warnings returns what the last Check needs the operator to know, a
	// line each, such as what it could not compare.
	Warnings() []string
	// Diff returns diff's sections for what the last Check found that the
	// item lists diff shares with resolve do not show, such as the commits
	// the checkout lacks, and the warnings about them.
	Diff(env *Env) ([]Section, []string)
}

// Section is a part of diff's output: lines listed under a title, or
// nothing with no lines.
type Section struct {
	Title string
	Lines []string
}

// Tilde returns path with the home directory home as ~.
func Tilde(home, path string) string {
	if rest, ok := strings.CutPrefix(path, home+"/"); ok && home != "" {
		return "~/" + rest
	}
	return path
}

// Indent indents each line of s two spaces.
func Indent(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = "  " + lines[i]
	}
	return strings.Join(lines, "\n")
}

// Restorer is a component that changes this Mac: it carries out decisions that
// have this Mac follow the state repo, removing an item the repo does not have
// (Decision.Removes), or go back to its recorded version, and runs jobs and
// the upgrades decided to run. It changes nothing those decisions do not
// call for, but for macelium's own files on this Mac. resolve runs each
// restorer in registry order, after writing this Mac's files. A restore goes
// on past what fails, recording each failure and what it did not run for one,
// or returning an error for resolve to record.
type Restorer interface {
	Restore(x Executor, env *Env, decisions []Decision) error
}

// TakerOver is a component whose restore of some items installs over what
// this Mac already has. resolve runs TakeOver with the items to restore before
// the component's Restore, which skips those items, and with an app
// installed by hand once it is listed. It returns the items installed, and
// those refused, each as the question to ask about it now, which TakeOver
// takes again when replacing the app is chosen. A step that fails stops
// nothing.
type TakerOver interface {
	TakeOver(x Executor, env *Env, items []Item) (installed, refused []Item)
}

// AppChanger is a component that can have Homebrew take over or replace
// apps already on this Mac, which macOS's App Management can refuse.
// ChangesApps returns the path of each such app for item, restored, or added
// then taken over.
type AppChanger interface {
	ChangesApps(item Item) []string
}

// PasswordAsker is a component whose restore of some items asks for the
// user's password. AsksPassword returns the items of decisions known to, which
// Restore installs before the rest.
type PasswordAsker interface {
	AsksPassword(decisions []Decision) []Item
}

// Recorder is a component with records on this Mac of what may differ from
// the state repo. Record brings them in line with decisions, whose state repo
// changes are published: MacFollow leaves no exception, MacLocal one with what
// this Mac has now, and MacIgnore an ignored one. It writes this Mac's files
// with mode 0600, and returns those it wrote, and the items it would not edit
// line by line. Its error is a file that could not be written, which stops
// resolve.
type Recorder interface {
	Record(x Executor, env *Env, decisions []Decision) (written []string, refused []Refusal, err error)
}

// StateWriter is the change set to the state repo that an adoption for
// every Mac writes through. Each writer edits under the root it is given,
// never the checkout itself.
type StateWriter interface {
	// Edit runs an in-process writer, which returns the paths it changed,
	// relative to the root.
	Edit(write func(root string) ([]string, error)) error
	// Run runs an external writer: what it changed is every path that was
	// clean before it ran and is changed after. undo puts back every path it
	// changed as it was before, taking a path that was clean out of the change
	// set, and returns them.
	Run(write func(root string) error) (undo func() (undone []string, err error), err error)
	// Revert puts those of paths, relative to the root, that the writers
	// changed back as HEAD has them and takes them out of the change set,
	// returning them. It is for a refused item's own files, since it drops
	// every other item's edits to them too.
	Revert(paths ...string) (reverted []string, err error)
	// OnDiscard registers what undoes a writer's effect outside the root
	// when the change set is discarded, or is not pushed.
	OnDiscard(undo func() error)
	// Accept records that the operator chose to include the lines numbered of
	// the file at path, relative to the root, which look like secrets. The
	// review lists them as shown has them.
	Accept(path string, numbers []int, shown []string)
}

// Adopter is a component whose items can be adopted for every Mac: written
// into the state repo through one change set, with every other adoption.
type Adopter interface {
	// Touches returns the paths, relative to the checkout, that adopting
	// items writes, which must have no uncommitted changes first.
	Touches(env *Env, decisions []Decision) []string
	// Adopt writes under w's root this Mac's version of each item decided
	// RepoMacVersion, and deletes the declaration of each decided RepoRemove,
	// running any command, such as an editor, through x. It returns the items
	// it would not write line by line.
	Adopt(x Executor, w StateWriter, env *Env, decisions []Decision) (refused []Refusal, err error)
}

// IgnoredProtector is a component whose restore could change an app this Mac
// ignores. resolve runs ProtectIgnored each time it has recorded something as
// ignored, so that what it installs after that skips the app.
type IgnoredProtector interface {
	ProtectIgnored(env *Env) error
}

// AdoptFinisher is a component whose adopted items may need something more
// on this Mac for the next check to find them as declared, such as the tool
// that check reads them with. FinishAdopting does it, among
// the changes to this Mac, for decisions written into this Mac's records,
// or into the state repo and published. It records a step that fails.
type AdoptFinisher interface {
	FinishAdopting(x Executor, env *Env, decisions []Decision)
}

// Refusal is an item a writer would not edit line by line, since its
// declaration is not one simple line: Path is the file to edit by hand,
// relative to the writer's root for an adoption for every Mac, and Why
// says what is in the way. With Left set, it is instead an item that goes on
// to no later step, and Left is how it ended. Either way the writer has
// written nothing of the item, or undone what it wrote, since the run may
// leave it out and commit the rest.
type Refusal struct {
	Item      Item
	Path, Why string
	Left      Leaving
}

// Leaving is how an item a writer left out of what it wrote ended.
type Leaving int

const (
	// NotLeft is a refusal to edit by hand.
	NotLeft Leaving = iota
	// LeftFailed is an item whose step failed, for its refusal's Why.
	LeftFailed
	// LeftSkipped is an item whose writes were undone when the operator
	// declined to finish them, left undecided for its refusal's Why.
	LeftSkipped
)

// RestoreChecker is a component that can't carry out some decisions on
// their own, without changing what was not decided. CannotRestore returns a
// refusal for each of decisions, those that restore an item, run an upgrade
// or take over an app (Decision.TakesOver), that it can't: Path is the file to edit so it could, relative to
// the checkout for a file of the state repo and absolute for this Mac's own,
// or "" when no edit can.
type RestoreChecker interface {
	CannotRestore(env *Env, decisions []Decision) []Refusal
}

// Withholder is a component whose restore could change items left undecided
// once the go-ahead is given, as when their file's edit by hand is declined.
// Withhold keeps its restore, and a state repo's script, from changing them.
type Withholder interface {
	Withhold(items []Item)
}

// Preparer is a component with something to set before any restore runs,
// a state repo's chezmoi scripts included: upgrades are its upgrades, each
// decided to run or held back.
type Preparer interface {
	PrepareRestore(upgrades []Decision)
}

// UpgradeHolder is a component some of whose upgrades resolve can hold back
// while it runs the rest. UpgradedAnyway returns those of held that running
// the upgrades of upgrading makes anyway, or an error when it can't tell.
type UpgradeHolder interface {
	UpgradedAnyway(upgrading, held []Item) ([]Item, error)
}

// Describer is a component that names its items in resolve on a short line
// rather than by their summary: what the item is, and how it differs. ok is
// false for an item it has no such line for.
type Describer interface {
	Describe(env *Env, item Item) (name, status string, ok bool)
}

// Updater is a checkout-stage component that brings the checkout up to date
// before this Mac is compared with it. It returns the summaries of commits
// pulled, or the error that prevented the update.
type Updater interface {
	Update(env *Env) (pulled []string, err error)
}

// SelfUpgrader is what macelium upgrades itself through, a component or the
// platform's own, which resolve offers before it compares this Mac with the
// state repo.
type SelfUpgrader interface {
	// UpdateReleases updates what is known of new releases, once a command,
	// before the checks, which read it. When that fails, it returns why, and
	// the component's checks warn that they read what was known before.
	UpdateReleases() (failed string)
	// SelfRelease returns macelium's own release, or why it could not tell.
	SelfRelease() (Release, error)
	// HoldSelfBack keeps macelium out of this run's upgrades, in its diff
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

// Summarizer is a component that adds a sentence to the line saying what
// differs.
type Summarizer interface {
	Summary() string
}
