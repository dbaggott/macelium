package cli

import (
	"fmt"
	"io"
)

// commands is, for macelium ("") and each command that has them, the
// commands its help lists, in its order.
var commands = map[string][]string{
	"":        {"setup", "diff", "resolve", "config", "history", "help"},
	"history": {"local", "restore"},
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
		return "diff [--notify]"
	case "resolve":
		return "resolve"
	case "config":
		return "config [--shared] [<setting> [<value>]]"
	case "history":
		return "history <command>"
	case "history local":
		return "history local [<path>]"
	case "history restore":
		return "history restore <path> [<run>]"
	case "help":
		return "help [<command>]"
	}
	return ""
}

var helpText = map[string]string{
	"": `Continuity across your Macs: track your packages, runtimes, dotfiles, and
macOS settings in a state repo, and resolve drift between this Mac and your
standard setup.

Commands:
  setup      Find or create your state repo, and connect this Mac to it
  diff       Show how this Mac differs from your state repo
  resolve    Resolve differences between this Mac and your state repo
  config     Show or change macelium's settings, and the files it looks for
  history    See what macelium changed in your home folder, and put it back
  help       Show the help for macelium or one of its commands

Options:
  -h, --help     Show this help
  -V, --version  Print macelium's version

Run ` + "`macelium <command> --help`" + ` for a command's options.
`,
	"setup": `Find the state repo, or create it, connect this Mac to it, then do what
macelium resolve does. With no arguments it guides you. It looks on this Mac
first: when this Mac is set up from a state repo already, it offers to set it
up again from there, and otherwise it offers the clone of a state repo you run
it in, or one directly in ~/.local/share/macelium, ~/Developer, ~/git, ~/src,
~/code, ~/Projects or your home directory. Failing those, it finds the state
repo on GitHub, as <you>/macelium-state, or on another git host, and clones
it, or, when there is none, creates it.

A new state repo starts with almost nothing in it, scanned for secrets with
betterleaks and pushed. setup then starts macelium's background drift check, shows
what differs, asks what to do about it and about Homebrew upgrades, and changes
no dotfile, package or macOS setting until you confirm. If you quit during
those questions, macelium resolve goes on. Running setup again goes on from
where it stopped. It needs a terminal.

With a newer macelium available and not pinned, it first offers to upgrade
macelium, which then runs the upgraded setup. Answered Exit, it exits 0.

<owner>/<repo> or <git URL> names the state repo, and <path> where its clone
is or goes. Without <path>, it is a clone of that repo in one of the
directories above, else ~/.local/share/macelium/<repo>. $XDG_DATA_HOME, when
set, replaces ~/.local/share.

Options:
  -h, --help  Show this help
`,
	"diff": `Show how this Mac differs from the state repo, changing nothing on it but a
git fetch in the checkout and a brew update. On a terminal, with a newer
macelium available and not pinned, it first offers to upgrade macelium,
which then runs the upgraded diff. Exits 0 when nothing differs, 2 when
anything but an available upgrade does, and 1 when a check failed or the
upgrade offer was answered Exit, or not at all.

Options:
  --notify    Print one log line, without the brew update, and post a macOS
              notification saying what is wrong and what to run when the
              exit status is not 0, unless the only check that failed is the
              state repo's git fetch, as when offline. Only when a check is
              due on this Mac's schedule (macelium config schedule):
              otherwise it prints nothing and exits 0. Records when it ran,
              unless only the fetch failed. The notification comes from
              Macelium: turn those on or off in System Settings >
              Notifications. While they are off it posts nothing, and the log
              line has notified=off
  -h, --help  Show this help
`,
	"resolve": `Say what differs, ask how to resolve each difference, then carry out your
choices: update the state repo from this Mac, for all Macs, keep this Mac's
version on this Mac only, ignore it on this Mac (macelium config ignored
undoes that), or update this Mac from the state repo with chezmoi apply,
brew bundle, mise install, the macOS settings and the apps' hooks. It
removes nothing you didn't choose to remove. It needs a terminal.

Options:
  -h, --help  Show this help
`,
	"config": `Show or change macelium's settings. With no arguments, list each setting
with its value and where the value comes from, how much this Mac ignores, how
many files you added to the catalog, which is in the state repo, and where
macelium keeps things, which no setting changes.

A setting's value is this Mac's own, kept in ~/.config/macelium/config, else
the state repo's, kept in its macelium.conf for every Mac, else its default.
With <setting>, show that one; with <value> too, set it on this Mac, or with
default, remove it from this Mac's file so it takes the state repo's value or
the default. A bad line in the file is reported, and exits 1 unless a value
was set.

With --shared, <setting> and <value> set it for every Mac: macelium.conf is
committed and pushed, and a Mac that sets its own value keeps it. default
removes it from macelium.conf. The first setting written there needs every
Mac to have a macelium that reads it.

Settings:
  schedule      When the background drift check runs: every <N>h, N from 1
                to 24, or daily <H>, H from 0 to 23 in local time. Default
                every 4h. A Mac that slept through checks runs one when it
                wakes.
  history-days  How many days copies of replaced files are kept, up to
                36500. Default 180. The record of each run is kept as long,
                and at least 365 days.

macelium config ignored lists what this Mac ignores, kept in
~/.config/macelium/ignored, and the tools mise's config.local.toml disables.
On a terminal it is a checklist: what you uncheck is shown again by diff and
resolve.

The catalog is the files macelium looks for, to offer those the state repo
lacks:

  macelium config catalog                 List the files you added, and the
                                          built-in ones
  macelium config catalog add <path>      Add a file to the catalog, and stop
                                          ignoring it on this Mac
  macelium config catalog remove <path>   Remove one you added

add and remove commit and push the list of files you added, .macelium-catalog
in the state repo, and nothing else: macelium resolve is what adds the files
themselves. While the state repo has a file, it keeps syncing, whatever the
catalog says. Once you have removed a file from both, resolve offers to remove
it from each Mac that still has it.

Options:
      --shared  Set the setting for every Mac, in the state repo
  -h, --help    Show this help
`,
	"history": `See what macelium changed in your home folder, and put back what was
there before.

Commands:
  local    List what macelium changed in your home folder on this Mac
  restore  Put back a file macelium changed

Options:
  -h, --help  Show this help
`,
	"history local": `List the runs that changed files in your home folder on this Mac, newest
first: each run's name, its command, and what it changed. With <path>, list
each run that changed that file, how, who decided it, and whether a copy of
what was there is kept.

Copies are kept for the days macelium config history-days shows, and the
record of each run for as long, and at least a year.

Options:
  -h, --help  Show this help
`,
	"history restore": `Put back the copy of <path> from <run>, a name macelium history local
prints, or from the newest run that kept one and was not itself a restore.
What is there now is copied first, so a restore can be undone the same way.

It changes this Mac only, never the state repo. The next macelium resolve
shows a restored dotfile as edited on this Mac.

Options:
  -h, --help  Show this help
`,
	"help": `Show the help for macelium, or for <command>.

Options:
  -h, --help  Show this help
`,
}

// printHelp prints a command's help, or macelium's for "".
func printHelp(w io.Writer, command string) {
	fmt.Fprintf(w, "Usage: macelium %s\n\n%s", synopsis(command), helpText[command])
}
