package cli

import (
	"fmt"
	"io"

	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/wording"
)

// commands is, for macelium ("") and each command that has them, the
// commands its help lists, in its order.
var commands = map[string][]string{
	"":        {"setup", "diff", "resolve", "config", "history", "help"},
	"config":  {"get", "set", "unset", "ignored", "catalog"},
	"history": {"local", "restore", "forget"},
}

// synopsis returns a command's synopsis, the arguments after `macelium`, or
// "" when there is no such command; "" names macelium itself.
func synopsis(command string) string {
	switch command {
	case "":
		return "<command> [<options>]"
	case "setup":
		return "setup [<owner>/<repo>|<git URL>] [<path>]"
	case "diff":
		return "diff"
	case "scheduled-check":
		return "scheduled-check [--now]"
	case "resolve":
		return "resolve"
	case "config":
		return "config [<command>]"
	case "config get":
		return "config get <setting>"
	case "config set":
		return "config set <setting> <value> [--state-repo]"
	case "config unset":
		return "config unset <setting> [--state-repo]"
	case "config ignored":
		return "config ignored"
	case "config catalog":
		return "config catalog [add <path>|remove <path>|os <path> macos|linux|both]"
	case "history":
		return "history [<command>]"
	case "history local":
		return "history local [<path>]"
	case "history restore":
		return "history restore <path> [<run>]"
	case "history forget":
		return "history forget [<path> [<run>]|--all] [--yes]"
	case "help":
		return "help [<command>]"
	}
	return ""
}

var helpText = map[string]wording.Phrase{
	"": `Continuity across your machines: track your packages, runtimes, dotfiles, and
macOS settings in a state repo, and resolve drift between this {machine} and your
standard setup.

Commands:
  setup      Find or create your state repo, and connect this {machine} to it
  diff       Show how this {machine} differs from your state repo
  resolve    Resolve differences between this {machine} and your state repo
  config     Show or change macelium's settings, and the files it looks for
  history    See what macelium changed in your home folder, and put it back
  help       Show the help for macelium or one of its commands

Options:
  -h, --help     Show this help
  -V, --version  Print macelium's version

One command that fetches or changes anything runs at a time: one started
while another runs waits for it on a terminal, and otherwise exits 75. A
command that stops before it starts, as for this {machine}'s files being written
for a newer macelium, exits 3.

Run ` + "`macelium <command> --help`" + ` for a command's options.
`,
	"setup": `Find the state repo, or create it, connect this {machine} to it, then do what
macelium resolve does. With no arguments it guides you. It looks on this
{machine} first: when this {machine} is set up from a state repo already, it
offers to set it up again from there, and otherwise it offers the clone of a
state repo you run it in, or one directly in ~/.local/share/macelium,
~/Developer, ~/git, ~/src, ~/code, ~/Projects or your home directory. Failing
those, it finds the state repo on GitHub, as <you>/macelium-state, or on
another git host, and clones it, or, when there is none, creates it.

A new state repo starts with almost nothing in it, scanned for secrets with
betterleaks and pushed. setup then starts macelium's background drift check, shows
what differs, asks what to do about it and about Homebrew upgrades, and changes
no dotfile, package or macOS setting until you confirm. If you quit during
those questions, macelium resolve goes on. Running setup again goes on from
where it stopped. It needs a terminal.

With a newer macelium available and not pinned, it first offers to upgrade
macelium, which then runs the upgraded setup. Answered Exit, it exits 3, as
it does whenever it stops before connecting this {machine} to the state repo.

<owner>/<repo> or <git URL> names the state repo, and <path> where its clone
is or goes. Without <path>, it is a clone of that repo in one of the
directories above, else ~/.local/share/macelium/<repo>. $XDG_DATA_HOME, when
set, replaces ~/.local/share.

Options:
  -h, --help  Show this help
`,
	"diff": `Show how this {machine} differs from the state repo, changing nothing on it but a
git fetch in the checkout and a brew update. On a terminal, with a newer
macelium available and not pinned, it first offers to upgrade macelium,
which then runs the upgraded diff. Exits 0 when nothing differs, 2 when
anything but an available upgrade does, 1 when a check failed, and 3 when it
stopped before comparing, as with no state repo found or the upgrade offer
answered Exit, or not at all. While another macelium command runs, it waits
for it on a terminal, and otherwise exits 75.

Options:
  -h, --help  Show this help
`,
	"scheduled-check": `Run the check that macelium's background service runs: when a check is due on
this {machine}'s schedule (macelium config get schedule), compare this {machine}
with the state repo as macelium diff does, without its brew update, print one
log line, and post a macOS notification saying what is wrong and what to run
when the exit status is not 0, unless the only check that failed is the state
repo's git fetch, as when offline. Records when it ran, unless only the fetch
failed. With no check due, it checks nothing and exits 0, saying so on a
terminal.

The notification comes from Macelium: turn those on or off in System
Settings > Notifications. While they are off it posts nothing, and the log
line has notified=off. A check skipped while another macelium command runs
stays due.

Options:
  --now       Check whether or not one is due, without recording it, so the
              schedule stays where it was: a way to test the notifications
  -h, --help  Show this help
`,
	"resolve": `Say what differs, ask how to resolve each difference, then carry out your
choices: update the state repo from this {machine}, for all machines, keep this
{machine}'s version on this {machine} only, ignore it on this {machine} (macelium
config ignored undoes that), or update this {machine} from the state repo with
chezmoi apply, brew bundle, mise install, the macOS settings and the apps'
hooks. It removes nothing you didn't choose to remove. It needs a terminal.

Options:
  -h, --help  Show this help
`,
	"config": `Show macelium's settings, and change them. With no command, list each
setting's current value and its value on this {machine}, in the state repo and
by default, then what the catalog adds and this {machine} ignores, and where
macelium keeps things, which nothing changes. A bad line in this {machine}'s
settings file is reported, and exits 1.

A setting's value is this {machine}'s own, kept in ~/.config/macelium/config,
else the state repo's, kept in its macelium.conf, else the default.

Commands:
  get      Show a setting, and where its value comes from
  set      Set a setting on this {machine}, or in the state repo
  unset    Remove a setting from this {machine}, or from the state repo
  ignored  List what this {machine} ignores, and stop ignoring some of it
  catalog  List the files macelium looks for, and change them

Settings:
  schedule      When the background drift check runs: every <N>h, N from 1
                to 24, or daily <H>, H from 0 to 23 in local time. Default:
                every 4h. A machine that slept through checks runs one when it
                wakes.
  history-days  How many days copies of replaced files are kept, up to
                36500. Default: 180. The record of each run is kept as
                long, and at least 365 days.

Options:
  -h, --help  Show this help
`,
	"config get": `Show <setting>'s current value, and its value on this {machine}, in the state
repo and by default. A bad line in this {machine}'s settings file is reported,
and exits 1.

Options:
  -h, --help  Show this help
`,
	"config set": `Set <setting> to <value> on this {machine}, in ~/.config/macelium/config, where
it overrides the state repo's value. A bad line in the file is reported as a
warning. macelium help config lists the settings and their values.

With --state-repo, set it in the state repo's macelium.conf, then commit and
push that. A machine set up from the state repo takes it unless it sets its
own. The first setting written there needs each of those machines to have a
macelium that reads it.

Options:
      --state-repo  Set it in the state repo's macelium.conf
  -h, --help        Show this help
`,
	"config unset": `Remove <setting> from this {machine}'s ~/.config/macelium/config, so it takes the
state repo's value, else the default.

With --state-repo, remove it from the state repo's macelium.conf, then commit
and push that.

Options:
      --state-repo  Remove it from the state repo's macelium.conf
  -h, --help        Show this help
`,
	"config ignored": `List what this {machine} ignores, kept in ~/.config/macelium/ignored, and the
tools mise's config.local.toml disables. On a terminal it is a checklist:
what you uncheck is shown again by diff and resolve.

Options:
  -h, --help  Show this help
`,
	"config catalog": `List the files macelium looks for, to offer those the state repo lacks:
the default ones, and the ones you added.

  macelium config catalog add <path>      Add a file to the catalog, and stop
                                          ignoring it on this {machine}
  macelium config catalog remove <path>   Remove one you added
  macelium config catalog os <path> macos|linux|both
                                          Say which OS a file or script is
                                          for, on every machine

They commit and push .macelium-catalog in the state repo, and nothing else:
it lists the files you added, and what you said is for one OS. macelium
resolve is what adds the files themselves. While the state repo has a file,
it keeps syncing, whatever the catalog says. Once you have removed a file
from both, resolve offers to remove it from each machine that still has it.

A file or script for one OS is left off every machine running the other. A
copy already on one stays there.

Options:
  -h, --help  Show this help
`,
	"history": `See what macelium changed in your home folder, and put back what was
there before. With no command, on a terminal, choose from the changes, newest
first, to see what restoring the file would change, then restore it or delete
the copy. Files are shown as they are, secrets included.

Commands:
  local    List what macelium changed in your home folder on this {machine}
  restore  Put back a file macelium changed
  forget   Delete copies of files macelium changed, such as those with secrets

Options:
  -h, --help  Show this help
`,
	"history local": `List the runs that applied changes, or changed files in your home folder, on
this {machine}, newest first: each run's name, its command, and which files it
changed, named on a terminal, and whether it was interrupted or failed. With
<path>, list each run that changed that file, how, who decided it, and whether
a copy of what was there is kept.

Copies are kept for the days macelium config get history-days shows, and the
record of each run for as long, and at least a year.

Options:
  -h, --help  Show this help
`,
	"history restore": `Put back the copy of <path> from <run>, a name macelium history local
prints, or from the newest run that kept one and was not itself a restore.
What is there now is copied first, so a restore can be undone the same way.

It changes this {machine} only, never the state repo. The next macelium resolve
shows a restored dotfile as edited on this {machine}.

Options:
  -h, --help  Show this help
`,
	"history forget": `Delete copies macelium keeps of files it changed. With no arguments, scan them
all for what look like secrets, list what it finds with the secrets masked, and
on a terminal choose which copies to delete. A scan can miss a secret.

With <path>, delete the copies of it, and of anything in it, from <run>, or from
every run. A folder's copy is deleted only whole. It asks first, unless given
--yes.

A deleted copy can't be restored. Your files, and the record of what each run
changed, stay as they are. A backup may still hold what was deleted, so change
any password or key that was in it.

Options:
      --all   Delete every copy
      --yes   Delete without asking
  -h, --help  Show this help
`,
	"help": `Show the help for macelium, or for <command>.

Options:
  -h, --help  Show this help
`,
}

// describesMacParts are the commands whose help describes what not every OS
// has, "" being macelium's own.
var describesMacParts = map[string]bool{
	"": true, "setup": true, "diff": true, "resolve": true, "scheduled-check": true, "config ignored": true,
}

// printHelp prints a command's help, or macelium's for "".
func printHelp(w io.Writer, command string) {
	fmt.Fprintf(w, "Usage: macelium %s\n\n", synopsis(command))
	if note := platform.Current().HelpNote; note != "" && describesMacParts[command] {
		fmt.Fprintf(w, "%s\n", note)
	}
	fmt.Fprint(w, wording.Fill(helpText[command]))
}
