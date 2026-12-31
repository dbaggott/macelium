# Architecture

How a run of `setup`, `diff`, `resolve` or the scheduled check is put together, in
`internal/app`. A change to how a run flows follows the principles below. A
change to a principle needs the operator's sign-off, recorded in the issue or
PR that makes it.

## A run is a list of phases

Each command is a list of phases and steps, called in order with no condition
between them. Every one gets the run, a `Run` (`internal/app/run.go`), which
holds:

- **each phase's result**, absent (nil or false) until the phase produces it;
- **the report**: the warnings, each step and how it ended, the steps not run,
  and the **stop**, why the first absent result is absent, with the lines that
  say so and the run's exit status.

`Session` keeps what is not a result of the run: the paths, the components,
the terminal and the logs.

A phase reads its input from the run and adds its result. When it has no
result to pass on (a prerequisite is missing, a check failed, the user
stopped, or the go-ahead was withheld), it leaves its result absent and
records the stop. A phase whose input is absent does nothing. A command's own
steps follow the same rule. A run that reaches Finish with a result absent
and no stop recorded panics (`unexplained`), since Finish could not say why.

## Each command's list

Every command that reads or writes this Mac's own files, `setup`, `diff` and
`resolve` among them, first passes the gate (`Session.Gate`): macelium's
lock, when the command locks, then this Mac's contract. The gate runs before
PreFlight, and the command runs only once it has passed. The scheduled check
takes the lock alone, and reports this Mac's contract in its log line.

`resolve` (`Session.Resolve`):

1. PreFlight, `resolvePreFlight`
2. Connect, `connect(existingConnection)`
3. Tend, `tend`
4. Inspect, `inspect`
5. Compare, `compare`
6. Reconcile, `reconcile`
7. Apply, `apply`
8. Finish, `finishResolve`

`setup` (`Session.Setup`):

1. PreFlight, `setup.preFlight`
2. Finding the state repo, `setup.findStateRepo`: from its arguments or by
   asking, cloning or creating it where it is missing, signing in to GitHub
   and asking the git identity as it needs to.
3. Then `setUpFrom`, which the test build stands in for (`harness.go`), and
   whose default is `setup.setUpFromCheckout`:
   1. Taking the checkout, `setup.takeCheckout`
   2. Connect, `connect(newConnection)`
   3. Tend, Inspect, Compare, Reconcile and Apply, as `resolve` runs them
   4. Finish, `setup.finish`

`diff` (`Session.Diff`):

1. PreFlight, `diffPreFlight`
2. Connect, `connect(readOnlyConnection)`
3. Tend, `tend`
4. Inspect, `inspect`
5. Compare, `compare`
6. Finish, `finishDiff`, which prints every difference, since `diff` has no
   Reconcile to show them in.

`diff` writes none of the user's setup and files. It may fetch, fast-forward
the checkout, and write macelium's own state, `.macelium/` in the state repo
among it, committed and pushed, with the user's `README.md` and its images
that Tend keeps up to date and, once, the `AGENTS.md` and `CLAUDE.md` it adds
(below). Other than in Homebrew's
upgrades, it finds what `resolve` finds.

`scheduled-check` (`Session.ScheduledCheck`), the background service's check,
which no one watches, and `diff --notify`, its hidden alias:

1. Taking the login shell's environment, `TakeLoginEnvironment`, the command's
   own step before the run is made: started with no terminal, it runs with the
   environment the user's login shell ends with, or, when that can't be read,
   with the one it was started with, and a drift log line saying why.
2. PreFlight, `scheduledPreFlight`: a check due on this Mac's schedule, or
   asked for with `--now`. It settles that the run offers no newer macelium.
3. Connect, `connect(readOnlyConnection)`
4. Tend, `tend`
5. Inspect, `inspect`
6. Compare, `compare`
7. Finish, `finishScheduledCheck`, which records when the fetches began
   failing, or that the fetch worked, prints one log line, with the
   warnings, posts a notification for what Compare found, and records the
   check. When only the fetch failed, and fetches have failed for less than
   a day, it posts nothing and leaves the check due.

It finds what `diff` finds. Its run is unattended: the command gives the
phases `unattended`, so the fetch retries, and the run is not watched, so a
phase's messages are recorded and not shown.

## The phases

| Phase | Input | Result | Asks | Changes |
|---|---|---|---|---|
| PreFlight | the command line | the checkout (`diff`, `resolve`, the scheduled check), or `ready` (`setup`) | whether to upgrade macelium, first; for a state repo written to a newer contract, only whether to upgrade it | macelium, after its question; `resolve` prunes the history's old copies; `resolve` and `setup` mark a cut-off run as told |
| Connect | the checkout | `current` | whether to commit, stash or push what was never committed or pushed, to regenerate a stale chezmoi config, to upgrade macelium to read a state repo the pull brought to a newer contract; on a read-only connection, only that upgrade, where the run offers one | the checkout, after its questions, and its pull; on a new connection, chezmoi's config, the guard hooks and the drift check; on a read-only connection, only the checkout's fast-forward |
| Tend | `current` | none | nothing | `.macelium/` in the state repo, the user's `README.md` and its images while unchanged, and on its first run the user's `AGENTS.md` and `CLAUDE.md` where missing, committed and pushed alone |
| Inspect | `current` | `checked` | nothing | nothing |
| Compare | `checked` | `differences`, with the checks that failed | nothing | nothing |
| Reconcile | `differences` | `decisions`, given the go-ahead where any is decided | a choice for each item, and the go-ahead | nothing |
| Apply | `decisions` | `applied` | an edit by hand, where a choice can't be written line by line | the state repo, pushed, then this Mac, and the sync record |
| Finish | the whole run | the exit status | whether to allow notifications | `setup`'s drift check, when it could not start before; what the scheduled check announced: on a Mac, notifications cleared when `resolve` or `setup` exits 0, on Linux, the line new shells print; the run's record |

Connect's input is the checkout, and what the command gives it: a
`newConnection` (`setup`) connects this Mac to the checkout, and may sign in
to GitHub where git can't push; an `existingConnection` (`resolve`) is this
Mac's connection to it already; a `readOnlyConnection` (`diff`) is that
connection, only read. Its steps run in this order, each deciding from what
it finds and what it was given: reach the repo (read-only, by fetching
alone); settle the changes never committed (not read-only); connect this
Mac, on a new connection (`connectThisMac`: the FileVault note, the state
repo's `init_notes`, chezmoi's config, the guard hooks, the drift check);
settle the commits never pushed (not read-only); pull (a fast-forward; on
`resolve` and `setup` list the commits pulled, and on read-only failure warn);
offer to regenerate a stale chezmoi config (read-only, warn of it). PreFlight
offers a newer macelium, once it has looked the checkout up
and found this Mac was set up, before it acts on anything else that lookup
found and before anything else that could fail for want of one. Connect
offers it again only to read a state repo the pull brought to a newer
contract, with no going on.

The history (`internal/history`) has a record of every run that applies
changes. Apply opens it before its first change, whether or not a file will
change, unless nothing was decided, and marks it as applying; each logged step
is in it while its command runs; and Finish closes it. So one still open, when
a later command holds macelium's lock, is of a run that was cut off. PreFlight
of `resolve`, `setup` and `diff` warns of it when it is the newest run marked
as applying, with the step it was in. `resolve` and `setup` then mark it as
told, so it is said once; `diff` settles nothing, and says it each time. The
scheduled check says nothing of it. The history also has records of runs that
changed a file without applying decisions, such as `config`'s, which are never
warned of.

The state repo holds two things: the user's state, which only the user's
decisions change, and macelium's own files, in `.macelium/`, which macelium
keeps equal to what the running macelium writes, as it keeps its logs and
caches. Tend is that upkeep: where `.macelium/`'s text, the version stamp
aside, differs from this macelium's, it commits `.macelium/` alone, unsigned
whatever git's config says, since a signer can wait for an approval nobody is
there to give, and pushes it, the push bounded by a timeout, and undoes the
commit when the push fails.
It skips a development build (one not built for a release), a `.macelium/`
a newer macelium wrote or that holds a link, and a checkout whose state its
commit could disturb: unpushed commits, behind its
upstream, uncommitted changes to `.macelium/`, anything staged, or no author
in the chezmoi data. Its first run in a repo, the first whose history holds no `.macelium/`, also
adds the user's
`AGENTS.md` and `CLAUDE.md` where they are missing and chezmoi's source is not
the checkout's root; macelium never writes them again. The user's `README.md`
and the two flow images it shows are kept up to date as `.macelium/` is, while
chezmoi's source is not the checkout's root: a README missing from the
checkout without an uncommitted deletion, or one whose text still matches the
hash macelium wrote into it, is replaced by this macelium's with its images,
while an edited README and its images are left alone. What it did is recorded
for the step log and the drift log line (`tended=`), and a failure is a
warning.

Compare passes on the checks that failed with what differs, and Reconcile
stops on them before any question: what differs can't be decided on a
comparison they left incomplete. `diff`'s Finish reports them.

Reconcile's result is empty when nothing differs, and holds no decided item
when every item is skipped, which needs no go-ahead. Apply writes the sync
record on every run that reaches it.

Finish prints every closing line: a stop's, "No changes made.", "Changes
applied", "Setup complete", and the recap of the warnings and the failures at
the end. It tells a run that applied its decisions from Reconcile's result:
none at all is nothing to decide, none decided is every item skipped ("No
changes made."), and anything else is changes applied. Compare's overview
line ("No changes. This machine matches the state repo.", or what differs) is
Compare's own message, shown as it compares.

## What differs by OS

One `Platform` value (`internal/platform`), chosen when macelium starts,
holds everything that differs by the OS macelium runs on: `mac.go` and
`linux.go` each give one. No code outside it asks which OS that is, but for
files split by build tag, so the lists of phases above are the same on both.
What a phase does differs only by what `Platform` gives it. On Linux the
components are the dotfiles, the state repo and its guard hooks, and the drift
check (`internal/component/driftcheck`), and the state repo's `Brewfile`, `macos.sh` and `apps/` are as if it had none, so a dotfile
an app lists is like any other. In each phase:

- **PreFlight**: Homebrew is neither needed nor looked for. The chezmoi macelium
  runs is the one beside its own binary, which it is released with, so setup's
  need of one is met. A build with none beside it needs one on `PATH`. No
  component upgrades macelium. `Platform` does (`internal/release`), with the
  same question: it downloads the latest release, checks it, puts it in a folder
  of its own in `~/.local/lib/macelium/`, and points the link
  `~/.local/bin/macelium` at it, as `install.sh` does. A failure leaves the link
  as it was. The version upgraded from stays, and older ones go. A development
  build offers no upgrade. What is written to disk names the link, never a
  version's folder.
- **Finding the state repo**: a state repo named by an SSH URL is read with git
  alone, whoever hosts it, so it needs no `gh`. A clone of it made over HTTPS is
  given that URL, where git can read it. Signing in to GitHub without `gh`
  stops, saying how to get it. Signing in to GitHub leaves the user's global git
  config as it is, and says so. Until there is a checkout, each git command
  that reads GitHub over HTTPS is given `gh`'s credential helper, and the clone,
  or the new repo, keeps it in its own config. Where `gh` isn't signed in, git
  uses the sign-in it has, and `setup` takes the helper it gave an earlier
  checkout out again.
- **Connect**: on a new connection the checkout is given that helper before it is
  first reached, and again after a sign-in. There is no FileVault note, the
  drift check waits for Apply, and the guard hooks look for macelium in
  `~/.local/bin`.
- **Inspect to Apply**: only the components above are checked, compared and
  applied, and a commit re-parses none of the parts left alone.
- **Apply**: the drift check is installed, last, so that it reads the startup
  files the run wrote: for each shell in use a part that prints the last
  check's line, and a systemd user timer where there is a user session. Both
  are silent items, installed on the go-ahead and put back when missing. A
  shared startup file that doesn't load the part is an item of its own, since
  only the state repo can change it.
- **Finish**: no question about notifications, and `setup` starts no drift
  check and lists only the step for the shell. `setup`, `diff`, `resolve` and
  the scheduled check each write what they know still differs, as one line or
  none, and when the next check is overdue, to
  `~/.local/state/macelium/drift-check`, which new shells read. After changes
  were applied, `setup` and `resolve` check this machine again for it. A run
  that stopped before it compared leaves the file alone, but for the scheduled
  check, whose line says why, and a fetch that has failed for less than a day
  leaves the line. A scheduled check that isn't due moves only the time. The log
  line says `notified=shell` where a Mac would post.

The logs are in `~/.local/state/macelium/logs/`.

On either system, a dotfile or script for the other one is left off (`osRules`,
`internal/component/dotfiles/marks.go`): what is in `~/Library`, a companion such
as `~/.zshrc.linux`, by its name, and what the user marked, in
`.macelium-catalog`. That is decided on the list of targets, before chezmoi
renders, compares, writes or runs any, and every such call is given its targets
by name. Nothing is said of a target left off, and one that
was synced before stays on the machine and in the sync record. A Mac is offered
the choice to mark a file only where the state repo is used with Linux
(`UsedWithLinux`). Lines for one OS inside a shared file are the user's to put
under a check of the OS or in a companion.

The test build runs either flow on either system: `MACELIUM_HARNESS_PLATFORM`
names the OS, as a `GOOS`.

## Design principles

1. A command is a list of phases, run in order with no conditions. Each phase
   decides from its own input whether it has anything to do, and no phase
   decides whether another runs.
2. A phase passes on a result, possibly empty, or leaves it absent and
   records why. Empty means it looked and found nothing, and the next phase
   acts on that. Absent means there is nothing to act on: a prerequisite is
   missing, a phase failed, the user stopped, or the go-ahead was withheld.
   Finish reports why. A phase whose result no other phase reads, Tend,
   never leaves anything absent: its failure is recorded, and the run goes
   on.
3. The shared phases, Connect to Apply, do not know which command runs them.
   Commands differ in their own steps, in what they give a phase (such as
   where the checkout comes from, and the command's name, which a phase's
   messages use), and in which phases their list holds.
   PreFlight and Finish are each command's own.
4. Before the go-ahead, only these change anything: each step of Connect and
   the self-upgrade, after its own question where there is one (settling,
   regenerating chezmoi's config, upgrading macelium) or as the command's
   purpose (the pull; on `setup`, connecting this Mac: chezmoi's config, the
   guard hooks and the drift check). Macelium's own state, its logs,
   the history, and `.macelium/` in the state repo, is outside
   this, as are the user's `README.md` and images Tend keeps up to date and
   the `AGENTS.md` and `CLAUDE.md` it first adds beside it. Reconcile and Apply are divided by
   the go-ahead.
5. Apply pushes the state repo first, then changes this Mac. A push that
   fails changes nothing on this Mac.
6. A phase reports its own messages to the run, warnings included, which
   records them in the run's report and, on a run someone watches, shows them
   as they are raised. Whether a run is watched is the command's, set when it
   makes the run, and no phase reads it. Finish alone sums up the run, and
   recaps the warnings on every ending that had any.
7. A command stopped by the gate (its lock or this Mac's contract), and a run
   of `setup`, `diff` or `resolve` that stops before Connect starts (PreFlight,
   or `setup`'s steps before Connect), exits 3, "did not start", whatever
   stopped it, and its lines say why. Exit 75, another macelium running with
   no terminal, stays the lock's. The scheduled check, whose status only
   launchd reads, and the own refusals of commands without phases keep
   theirs.

## Departures

Where the code does not yet follow a principle, each with the issue that
removes it:

- None.
