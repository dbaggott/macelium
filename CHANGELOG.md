# Changelog

## Contract

The contract a state repo's `macelium.conf` names with `contract <n>`. A
macelium refuses a state repo written to a newer contract than its own.

- **1**: the state repo's layout, the manifest's `contract`, `brewfile`,
  `settings`, `apps` and `init_notes` declarations, the settings list's
  declarations including `touch_id_sudo`, the apps' `after-apply`, `watches`
  and `manual-steps` files, the commands
  `setup [<owner>/<repo>|<git URL>] [<path>]`, `diff [--notify]`, `resolve`
  and `--version` and their exit statuses, and the files macelium keeps on the
  machine.
- **2**: contract 1, and the manifest's settings, a `<setting> <value>`
  declaration each, for `schedule` and `history-days`.
- **3**: contract 2, and patterns and `excluded` lines in `.macelium-catalog`.
- **4**: contract 3, `macos`, `linux` and `both` lines in `.macelium-catalog`,
  and files that are for one OS by a name ending in `.macos` or `.linux`.

<!-- releases below -->

## 3.19.1 — 2026-12-31

- `diff`, `resolve` and the scheduled check notice an app that a Homebrew
  upgrade removed and, cut off partway, never put back. They took it for
  installed.

## 3.19.0 — 2026-12-31

- When a `resolve` or `setup` is cut off while it applies changes, such as by its
  terminal closing, the next one says so once, with when it ran and what it was
  doing: "The last resolve, on Dec 26 at 10:36, was cut off while running brew
  bundle: orbstack." `diff` says so until then.
- `macelium history local` also lists the runs that changed only packages or
  settings, as `no files changed`.

## 3.18.0 — 2026-12-25

- `resolve` switches between two casks of the same app, such as from
  `iterm2@beta` to `iterm2`, in one run: it downloads the new one, uninstalls
  the old one, then installs. It took two runs.

## 3.17.10 — 2026-12-25

- `macelium config catalog add` no longer says that a pattern matches no file,
  and to run `resolve`, when the files it matches are for the other OS, such as
  `~/.zsh*.macos` on Linux. It says to share them from a Mac, or from a Linux
  machine for files that are for Linux.

## 3.17.9 — 2026-12-25

- A question a program asks during a step, such as `ssh`'s in a chezmoi script for a key's passphrase or about a new host, stays on screen, and the step says it waits for your answer. The status line used to erase it, so the run looked stuck. On Linux, `ssh`'s question about a new host can still be erased.
- A Homebrew step no longer hangs forever when `git` or `ssh` has a question, as for a tap in a private repo over SSH. Homebrew doesn't let them ask, so macelium ends them, and says how to give them access before you try again.

## 3.17.8 — 2026-12-25

- The drift check no longer gets stuck waiting for you to approve a commit signature, as with 1Password: macelium's own updates to its guides in the state repo are now committed unsigned, even if your git signs every commit. The commits you make through `resolve` are still signed as your git config says.

## 3.17.7 — 2026-12-25

- When Homebrew can't list the installed casks, `resolve` no longer lets a missing cask take over an app that another cask may provide: it says the cask can't be installed yet, and goes on with the rest. Removing a cask from the state repo then still ignores this machine's App Store copy of its app.

## 3.17.6 — 2026-12-25

- Sharing a `~/.gitconfig` puts the state repo's git name and email into the shared copy however the file writes them. A name on the `[user]` line itself was left as it was, and one continued on the next line with a `\` left a stray setting behind.

## 3.17.5 — 2026-12-25

- `macelium setup` no longer shows a password or token that is in the state repo's URL, in its messages or its log. git still gets the URL as typed, and its own password prompt still names the user in it, so a token given as the user name shows there.

## 3.17.4 — 2026-12-25

- When a scheduled check fails, its line in `drift.log` holds the whole error,
  still on one line, rather than the error's first and last lines, which for a
  state repo that can't be fetched left out the cause.
- `macelium setup` no longer explains signing in over HTTPS for a state repo at
  an SSH URL. When it asks for the URL, the explanation comes after the answer,
  for an HTTPS URL alone.
- On Linux, the drift message is listed with the shell it is for, as "drift
  message in zsh", so two shells' no longer read as a repeat.

## 3.17.3 — 2026-12-25

- `macelium config catalog add` no longer tells you to run `resolve` for a file
  that is for the other OS, such as `~/.gitconfig.macos` on Linux, which
  `resolve` there never offers. It says to share the file from a Mac, or from a
  Linux machine for a file that is for Linux.

## 3.17.2 — 2026-12-25

- macelium now offers the settings files of the dnbg plugins' reviewer, author
  and orchestrator (`~/.config/dnbg-plugins/<role>/config.json`) when your state
  repo lacks them. It listed `~/.config/dnbg-plugins/config.json` four times
  instead. A bot's private key stays on its own machine: on another machine
  that gets one of these files, that bot can't post until you run
  `/dnbg-workflow:reviewer-setup` there and name its role, such as
  `/dnbg-workflow:reviewer-setup author`.

## 3.17.1 — 2026-12-25

- `resolve` no longer offers to move a line that looks like a secret out of an `if`, a loop, a function or a heredoc in a shell's startup file, which could change what the file does or stop bash from reading it. Such a line can be included or the file skipped, and `resolve` warns when taking the state repo's version would lose it. To tell, macelium has bash or zsh read the file without running it. It also now offers to move a line whose quoted value holds a lone bracket or quote, such as `export PW='a(b'`, which it used to refuse.

## 3.17.0 — 2026-12-24

- **macelium now manages your dotfiles on Linux**, from the same state repo your
  Macs use. One command installs it, with no root and no Homebrew. A check runs
  in the background, and new shells say when the machine has drifted. It leaves
  packages, system settings and app hooks to your Macs. See
  [macelium on Linux](https://github.com/dbaggott/macelium/blob/main/docs/linux.md).
  On a Mac, nothing changes.

## 3.16.0 — 2026-12-24

- `macelium history` on a terminal now lists the changes macelium made to your files, newest first. Choose one to see what restoring the file would change, then restore it or delete the saved copy. With no terminal it prints its help, as before.
- A new command, `macelium history forget`, scans the copies macelium keeps of files it changed for what look like secrets, with the secrets masked, and deletes the copies you choose. `macelium history forget <path> [<run>]` deletes a file's copies, and `--all` deletes every copy.
- `macelium history local` names the files each run changed, when it prints to a terminal.
- When `resolve` and `setup` look for secrets in a file the state repo does not have yet, they also go by its path, as the scan before a commit does. They now point out up front a password in a `NuGet.Config`, for example, that only the commit scan used to catch.

## 3.15.1 — 2026-12-23

- Choosing **Uninstall** in `resolve` for a pinned package now uninstalls it. Homebrew skips a pinned package without reporting a failure, so `resolve` said it had worked while the package was still there. macelium now unpins it first. If uninstalling it fails, or reinstalling a pinned app you dragged to the Trash does, a package that is still installed is pinned again.

## 3.15.0 — 2026-12-23

- `macelium resolve` no longer points out lines that look like they're for the
  other system, or that load Oh My Zsh or Powerlevel10k where it isn't
  installed, and no longer offers to wrap or move them. To have lines take
  effect on one system alone, put them under a check of the system, or in a file
  such as `~/.zprofile.macos`, and override a git setting in
  `~/.gitconfig.local`: `docs/configuration.md` shows how. Files marked
  for one system, files whose names end in `.macos` or `.linux`, and lines
  already wrapped or moved work as before.

## 3.14.0 — 2026-12-23

- `diff` and `resolve` notice an app that Homebrew installed and you dragged to the Trash. `resolve` offers to install it again, ignore it on this Mac, or remove it from your `Brewfile` or `Brewfile.local`, which also clears Homebrew's record of it. An app on a drive that isn't connected is not reported.

## 3.13.1 — 2026-12-23

* On Linux, macelium no longer leaves out the settings of AeroSpace, JankyBorders, Karabiner-Elements, skhd and yabai by itself. The one thing it takes to be for macOS only is `~/Library`. To leave another file off Linux, choose **Keep for macOS only** in `resolve`, or run `macelium config catalog os <path> macos`.
* `docs/state-repo.md` says how to keep one copy of a file that an app reads from a different folder on macOS and on Linux, such as VS Code's settings.

## 3.13.0 — 2026-12-23

- Say that a file or script is for macOS or Linux only, for all your machines:
  `macelium config catalog os <path> macos|linux|both`, or a choice in
  `macelium resolve` once your state repo is used with Linux. The other
  machines leave it alone, and a copy already there stays.
- Share lines for one OS: `~/.zprofile.macos` is written on Macs only and
  `~/.zprofile.linux` on Linux only, and so for every file with a `.local` one.
  The first use of these or of the marks above raises the state repo's contract
  to 4, which every machine then needs this version for.
- Lines that look like they're for the other system can be made to take effect
  there alone. In a shell's startup file, `macelium resolve` offers to wrap them
  in a check of the system, where they are. In `~/.gitconfig`, it offers to move
  them to `~/.gitconfig.macos` or `~/.gitconfig.linux`, when that can't change
  which setting wins.
- Lines already under a check of the system, and comments, are no longer pointed
  out as being for the other one in a shell's startup file, nor comments in
  `~/.gitconfig`.

## 3.12.0 — 2026-12-23

- `install.sh` now also installs macelium on Linux (x86_64 and arm64), for your
  dotfiles alone. This is an early version. It needs `git`, and neither root nor
  Homebrew. It installs in `~/.local`, with the chezmoi macelium runs, and
  leaves a chezmoi of your own alone. `setup`, `diff` and `resolve` offer to
  upgrade it, as on a Mac.

## 3.11.0 — 2026-12-23

- Before `macelium resolve` first writes a shared file to your Mac, it points
  out the lines that look like they're for Linux only, such as those naming
  Homebrew's Linux path, and those that load Oh My Zsh or Powerlevel10k where
  it isn't installed.

## 3.10.4 — 2026-12-22

- The diagrams in the README and in each state repo's README say "machine"
  where they said "Mac", as the text around them does.

## 3.10.3 — 2026-12-22

- **Capitals and small letters in file names are matched as macOS matches
  them**, for a few letters macelium got wrong: the Greek final `ς` now counts
  as the same letter as `σ` and `Σ`, and the Turkish `İ` no longer counts as an
  `i`.
- **`macelium config catalog remove` takes out the line you named**, and `add`
  replaces it, when the catalog has another that differs from it only in
  capitals.

## 3.10.2 — 2026-12-22

- macelium says "your machines" where it said "your Macs" or "all Macs", and
  "this Mac" in the lines that still said "this machine". `diff` now ends "No
  changes. This Mac matches the state repo.", which a script may match. The
  README, the guides and the files macelium writes to a state repo say
  "machine" throughout.

## 3.10.1 — 2026-12-22

- A drift notification posted before a macelium upgrade is now removed once the
  drift is resolved. Each release could remove only the notifications it posted
  itself, so older ones stayed and came back after the next upgrade. One posted
  by 3.10.0 or earlier may still stay.

## 3.10.0 — 2026-12-22

- When Homebrew adds a cask for an app you had already installed by hand, `diff` and `resolve` say so under the app for up to 14 days, so it's clear why it suddenly shows up: "You already have Example App. It was newly added to Homebrew, which is why it's listed now."

## 3.9.2 — 2026-12-22

- `resolve` can switch between two casks that conflict but don't install the
  same app, such as from `claude-code` to `claude-code@latest`. It downloads
  the new one, uninstalls the old one, then installs the new one, where the
  install used to fail and the uninstall was never run.

## 3.9.1 — 2026-12-21

- `resolve` asks about a catalog pattern's new files the way it asks about any other group: adding them, ignoring them on this Mac, deciding each, or skipping. Ignoring records each file, so the pattern still finds the files it matches later. A pattern's only new file is asked its own question, which can ignore it. Before, the only ignore offered was for everything the pattern matched, so a pattern's only new file could not be ignored alone. Patterns already ignored on a Mac stay ignored until you uncheck them in `macelium config ignored` or add the pattern again.

## 3.9.0 — 2026-12-21

- `resolve` and `setup` install and upgrade the Homebrew packages known to need
  your password before the others: App Store apps, and casks that use `sudo` to
  install, as one with a `.pkg` does, or to remove their old version. The
  summary before "Go ahead?" names them. The terminal's bell rings when a
  password prompt is left waiting.

## 3.8.4 — 2026-12-21

- `macelium config catalog` now lists the default files first, then the files you added, then what the catalog is, so the list is visible without scrolling. The explanation at the end says entries are read top to bottom and the last match wins, and shows `macelium config catalog add|remove <path or pattern>`.

## 3.8.3 — 2026-12-19

- `macelium resolve` no longer stops the whole run, losing every other decision, when it can't write one item to the state repo, such as a file of only blank space, a file whose new source name is taken or ignored by git, or an entry whose edit by hand you decline. That item is left undecided, named in the summary, and comes up again on the next run, while everything else you chose is still committed and applied.

## 3.8.2 — 2026-12-19

- When a Brewfile lists a formula with a service and this Mac doesn't have the formula, `resolve` asks about the formula alone, and `diff` reports it once. Installing the formula starts its service, and ignoring or removing it covers the service too.

## 3.8.1 — 2026-12-19

- When Homebrew takes over an app you installed by hand, it now applies what the Brewfile says about the cask: its `args:`, the Brewfile's `cask_args`, `pin:` and `postinstall:`. A cask it can't install that way, such as one listed in a loop, is refused before the go-ahead.

## 3.8.0 — 2026-12-18

- A dotfile folder that is a symlink, such as a `~/.config/nvim` that GNU Stow linked whole, can now be adopted: `resolve` asks about the folder first, then replaces the link with a real folder holding a copy of everything it led to, and asks about the files in it in the same run. Before, a new file inside one couldn't be added, a catalog pattern found nothing in it, and updating a file there left the folder with only that file. The folder can also be ignored on this Mac, with everything in it, which raises this Mac's contract to 3.

## 3.7.0 — 2026-12-18

- A dotfile linked into `/nix/store`, as home-manager makes them, can now be adopted like any other symlinked dotfile, and adopting any symlinked dotfile leaves a file you can write, even when the file it led to was read-only. If home-manager still manages that file, its note says that home-manager's next switch fails, or moves the file aside, until you remove it from your home-manager configuration.

## 3.6.0 — 2026-12-18

- `resolve` merges a dotfile edited on both sides even when the edits conflict. Its one **Merge…** choice opens a screen that applies the edits that combine, and takes each conflict in turn: keep this Mac's lines, the state repo's, both, or edit them in `$EDITOR`. It then shows the result against each side to save. A file never synced that differs from the state repo's can be merged too. **Compare the two copies** and **Merge both** are gone.
- A group's answer for some of its items names them and the rest, as in **Update ~/.ssh/config from macelium-state, then decide ~/.zshrc**. Where the names don't fit, it counts what it covers and decides the rest after. **Decide each** no longer says how many files can be merged.

## 3.5.0 — 2026-12-18

- A dotfile that is a symlink to a file, such as a `~/.zshrc` linked into a dotfiles checkout, can now be adopted: `resolve` shows and compares the file it leads to, and adding or updating it puts a regular file in place of the link. Links into `/nix/store` are still left alone.

## 3.4.3 — 2026-12-18

- Clarifies what ctrl-c stops when waiting on another process

## 3.4.2 — 2026-12-17

- improves documentation including state repo's readme

## 3.4.1 — 2026-12-17

- Updates the installed README.md for state repos to provide clear instructions

## 3.4.0 — 2026-12-17

- Adds opencode and gh configs to the built-in catalog
- Adds missing dnbg-plugin configs to the built-in catalog

## 3.3.0 — 2026-12-16

- `resolve` and `setup` pull newer state repo commits without asking and list the commits they pulled.

## 3.2.0 — 2026-12-16

- The state repo's `README.md` now explains how macelium syncs a Mac, the catalog and asking a coding agent for help, with a flow diagram at the repo's root. In a state repo with this README, macelium keeps `README.md` and its diagram up to date, restoring a deleted one, and stops once you edit the README. A README from an earlier macelium, without the hash, is left alone; delete it to get the current one.

## 3.1.0 — 2026-12-16

* When some files changed on this Mac and others in the state repo, `resolve` and `setup` offer one answer for both: `Update each from the side that changed: 1 in <repo>, 1 on this Mac`.
* Fewer answers for a whole group of things that differ. Files changed only in the state repo offer to update this Mac, and those changed only on this Mac to update either side. Ignoring them all, or keeping them all on this Mac only, is gone: `Decide each` still has both. A file edited on both sides is always asked about on its own.
* A file that only one side changed shows that change, under `Changed on this Mac` or `Changed in <repo>`, with `+` for the lines that side added. An edit made on this Mac used to show its new lines as `-`.
* An answer that covers only some of a group ends with `then ask about the other 1`, in place of `and go through the other 1`.

## 3.0.5 — 2026-12-15

`macelium resolve` and `macelium setup` clear Macelium notifications when they exit successfully.

## 3.0.4 — 2026-12-15

- `macelium resolve` colors the state repo's name in an item's heading only where the status names it. A file's path that holds the same word as the repo, as `~/.config/config/settings` does for a repo called `config`, is no longer partly colored.

## 3.0.3 — 2026-12-15

- macelium now looks for the dnbg plugins' settings file where the plugins read
  it when `XDG_CONFIG_HOME` is set: `$XDG_CONFIG_HOME/dnbg-plugins/config.json`.
  Before, it always looked in `~/.config`. Where that folder is outside your
  home folder, macelium doesn't look for the file.

## 3.0.2 — 2026-12-15

- `macelium setup` asks "Found … Set up this Mac from it?" before using the `<you>/macelium-state` it found on GitHub, and on no lets you name another repo, once you chose "Use a different state repo", turned down a state repo found on this Mac, or signed in to GitHub during setup to find a private repo. Signed in to GitHub before setup on a Mac never set up, it goes on without asking, as before.
- `macelium setup` no longer sets this Mac up from the state repo you turned down when you press Enter at "Where do you want to clone the state repo?": that path is no longer the default, and answering it asks for another.

## 3.0.1 — 2026-12-14

- `macelium history local` and `macelium history restore` find the changes written through a symlink when given the symlink's path, such as `~/.zshrc` linked to a file in a dotfiles folder, so a restore made through a symlink can be undone by the path it was made with.

## 3.0.0 — 2026-12-14

- A command that stops before it starts now exits 3, "did not start", so a script can tell it from one that ran. That covers any command stopped before reading this Mac's own files, as when they are written for a newer macelium, and a `setup`, `diff` or `resolve` that stops before connecting to the state repo, as with no state repo found, a state repo written for a newer macelium, or Exit at an upgrade offer. `resolve` and `setup` exit 3 there, where they exited 0 at Exit and 1 on a refusal, and `diff` no longer exits 0 when you choose Exit at the upgrade offer that this Mac's files need. A command that finds another macelium running when there's no terminal still exits 75. The README now lists `diff`'s exit statuses.

- The background drift check now runs with your shell profile's environment, read by running your login shell once at its start, so it judges this Mac as `macelium diff` in a terminal does when your profile sets variables such as `XDG_CONFIG_HOME`, `MISE_CONFIG_DIR` or `HOMEBREW_*`. If your login shell fails or takes more than 10 seconds, the check goes on with the service's environment and logs why in `~/Library/Logs/macelium/drift.log`.

- macelium now asks mise where its config folder is, so what this Mac ignores (`disable_tools` in `config.local.toml`) and the catalog's mise entry follow `MISE_CONFIG_DIR` or `XDG_CONFIG_HOME`. Before, macelium always used `~/.config/mise`, so with mise's config moved elsewhere, ignoring a mise tool on this Mac had no effect. If mise can't say where its folder is, macelium uses `~/.config/mise` and warns.

## 2.9.7 — 2026-12-14

- When `chezmoi status` fails for every dotfile at once, such as for a config chezmoi can't read, `resolve` reports chezmoi's error once for the files and once for the scripts, rather than once per dotfile, and lists the dotfiles and scripts it held back as not run. It no longer runs a script whose status chezmoi can't report, which could run scripts out of chezmoi's order.

## 2.9.6 — 2026-12-14

- `setup` and `resolve` now list the steps that failed, with why, when they exit 1 having changed nothing. Before, `setup` said nothing about a drift check that failed to start, and `resolve` said only "chezmoi init failed.", even when it was saving a copy of chezmoi's config that had failed.

## 2.9.5 — 2026-12-14

- When the background check can't fetch the state repo for a day, as with an expired credential or a remote that's gone, it now posts a notification saying so and goes back to its schedule. Before, it posted nothing and ran every hour. More than a day with the Mac shut or asleep, before it has told you, starts that day again.

## 2.9.4 — 2026-12-14

- In `macelium resolve`, answering No to "Edit it again?" while sharing a template or `modify_` dotfile now skips only that file. Its edit is undone, including any change the editor made to other state repo files, and it is left undecided for the next run, while everything else you chose is still committed and applied. Before, the whole run stopped and nothing was committed. The question now says what No does.

## 2.9.3 — 2026-12-14

- A `.gitconfig` that `resolve` adds to the state repo keeps a git name or email containing `"`, `\`, `#` or `;` as written, where git used to read it back as something else.

## 2.9.2 — 2026-12-14

- `macelium setup` no longer tells you to delete chezmoi's source when the state repo is in place but chezmoi or git failed to look it up; it shows the command that failed instead. `diff`, `resolve` and the scheduled check say the state repo "may have been moved or deleted" only when the checkout is really gone, and a warning chezmoi prints no longer stops macelium from finding it.

## 2.9.1 — 2026-12-14

- Choosing "Update state from this Mac" for a dotfile shares it as `resolve`
  showed it. If another program changes the file after that, the changed file
  is not committed. It is listed among the failed steps, as files changed
  during a run already are, and left for the next run, while the rest of the
  run goes on.

## 2.9.0 — 2026-12-13

- macelium also looks for the dnbg plugins' settings file
  (`~/.config/dnbg-plugins/config.json`). After upgrading, `diff` and the drift
  check's notification report it when this Mac has it and the state repo lacks
  it. `resolve` adds or ignores it.

- Your state repo now explains itself, to you and to your coding agent. A new
  state repo starts with a `README.md`, and an `AGENTS.md` and `CLAUDE.md`
  that point agents to macelium's guide for them, so an agent you ask for help
  makes changes the way macelium expects. macelium's own guides live in
  `.macelium/`, and `setup`, `diff`, `resolve` and the drift check keep them
  up to date as you upgrade, with a commit of their own when their text
  changes. An existing state repo gets them on its next run, its own
  `README.md`, `AGENTS.md` and `CLAUDE.md` only where it has none and its
  dotfiles are in a folder of their own (`.chezmoiroot`).

## 2.8.0 — 2026-12-13

- macelium also looks for the Herdr app's keys, settings and program list
  (`keys.json`, `settings.json` and `programs.json` in `~/.config/herdr-app`).
  After upgrading, `diff` and the drift check's notification report those this
  Mac has and the state repo lacks. `resolve` adds or ignores each.

## 2.7.0 — 2026-12-13

- Any Homebrew upgrade can be held back, App Store apps and VS Code
  extensions included. `resolve`'s "Decide each" checklist no longer keeps
  some rows checked as "(can't hold back)".

- `resolve` and `setup` install and upgrade only what you decided. Homebrew
  runs `brew bundle` over just the decided entries, and mise installs just the
  decided versions plus any that a config written in the same run asks for. A
  run that decides nothing for Homebrew or mise shows no `brew bundle` or
  `mise install` step.
- Skipping a Homebrew item always works, even one in a loop or spread over
  several lines. Such an entry is refused when you choose to install or
  upgrade it instead, and the refusal asks you to give it a line of its own in
  the Brewfile.

## 2.6.2 — 2026-12-13

- When `chezmoi status` failed in a way no single file reproduced, `resolve`
  and `setup` took every dotfile chezmoi could not report on as matching the
  state repo: they recorded it as synced, left a pending script unrun, and
  reported nothing. They now report each such file as failed and leave it out
  of the sync record, and run each such script as pending, as they already
  did for a file or script chezmoi failed on alone.

## 2.6.1 — 2026-12-13

- `resolve` and `diff` offer a newer macelium before they fetch, pull or act
  on the checkout they found, so an upgrade that fixes a failure there is
  offered before that failure stops the run. Going on without it, `resolve`,
  `diff` and `setup` offer it again if the state repo turns out to need it,
  and `diff` now offers it for a state repo already written to a newer
  contract. After that upgrade, `diff` runs `diff` again, rather than macelium
  with no command, and exiting at that question ends `diff` with status 1,
  not 0.

## 2.6.0 — 2026-12-13

- macelium also looks for the settings files of herdr and lazydocker. After
  upgrading, `diff` and the drift check's notification report those this Mac
  has and the state repo lacks. `resolve` adds or ignores each.

## 2.5.0 — 2026-12-12

- `resolve` now scans an edited dotfile you share from this Mac for secrets while you decide, as it already did a new one: its screen lists the lines this Mac's version adds that look like secrets, and sharing it then means including them, which the scan before committing takes without asking again. A chezmoi template, a merge of both sides' edits, and anything written after the go-ahead are still scanned only before committing.

## 2.4.0 — 2026-12-12

- The background service now runs `macelium scheduled-check`, which finds what `macelium diff` finds: it fast-forwards the state repo's checkout and runs the full comparison before notifying. `macelium scheduled-check --now` runs a check whether or not one is due, without moving the schedule, to test the notifications. Run on a terminal with no check due, it says so rather than printing nothing. `diff --notify` is gone from the help and the completion, and still runs the scheduled check, so an existing service keeps working; `brew services restart macelium` moves it to the new command. The drift log's line gains `outdated=`, a `checkout=` key in place of each check's when the state repo's checkout is missing, and the run's warnings.

## 2.3.0 — 2026-12-12

- `diff` now finds what `resolve` finds, apart from Homebrew upgrades. When the state repo's checkout is behind, `diff` fast-forwards it and shows what the new commits change. When it can't fast-forward, it warns and compares the checkout as it is. It now warns of a stale chezmoi config, and says in a line what differs before the sections as well as after them.
- `resolve` and `setup` now record which files this Mac last synced on a run with nothing to decide, and on one where every item is skipped, so a file another Mac removes from the state repo shows as dropped rather than as an ordinary difference.
- `resolve`, `setup` and `diff` now show a warning on stderr when it is raised, and again in the recap at the end of the run.

## 2.2.0 — 2026-12-12

- The catalog takes folder patterns and exclusions: `macelium config catalog add '~/.zsh/*'` for a folder's own files, `'~/.zsh/**'` for every file below it, and `'!~/.zsh/*.local.zsh'` to leave files out, the last matching line deciding; a `\` before a `*` or `\` in a name makes it plain. `add` lists what a pattern matches before saving it, and asks twice before saving one that matches more than 200 files. `resolve` asks about a pattern's new files together, and can ignore the pattern on one Mac, which covers files it matches later. The first pattern or exclusion raises the state repo to contract 3, and the first ignored pattern raises the Mac to contract 2: older macelium asks to be upgraded. Removing a catalog entry now deletes its line rather than keeping a `removed` line. `diff` warns when the state repo's `.chezmoiignore` keeps files off this Mac.

## 2.1.1 — 2026-12-12

- When `setup` finds a chezmoi setup that isn't macelium's, it now says which folders to delete to switch to macelium, and, for a state repo checkout that moved, to run `macelium setup` with its new path, rather than telling you to run chezmoi.

## 2.1.0 — 2026-12-12

- A file removed from the state repo on one Mac is now offered for removal on
  every other Mac that has it, instead of being offered back as new. `resolve`
  removes it by default when the copy here is unedited, and shows the edits
  first, with no default, when it is. macelium keeps its own record of what
  each Mac last synced, in `~/.local/state/macelium/`, and no longer reads or
  writes chezmoi's state. A file that only a `removed` catalog line names is no
  longer offered as "no longer tracked".

## 2.0.0 — 2026-12-12

- macelium's commands that fetch or change anything now run one at a time on a Mac. One started while another runs waits for it on a terminal, saying which it is waiting for. With no terminal, as in a script, it exits 75, naming the one running, where it used to run beside it. The background check skips without a notification while another command runs, and checks at the next hour.

## 1.0.0 — 2026-12-12

- macelium's own files are never shared: all of `~/.config/macelium/`, its
  state, logs and clones, the state repo's checkout, chezmoi's config, the
  `.local` files it pairs with your shell startup files and `~/.gitconfig`,
  and mise's `config.local.toml`. `diff` and `resolve` never offer one as new,
  and one the state repo already has is named in a warning and never written
  to a Mac. `macelium config catalog add ~/.config/macelium/config` is now
  refused: `macelium config set <setting> <value> --state-repo` is how a
  setting is shared. A `.local` file of your own is not one of these, and can
  be added to the catalog.

- A macelium too old to read this Mac's own files in `~/.config/macelium/`, as after a downgrade or restoring that folder from a newer macelium's backup, now stops before reading them and offers the upgrade, rather than failing on a line it doesn't know. The background check posts a notification saying an upgrade is needed. Nothing changes for a Mac on the current release.

## 0.82.1 — 2026-12-11

- A release's GitHub Release notes are now its `CHANGELOG.md` section, rather than a generated list of pull requests.

## 0.82.0

- `diff` and `resolve` offer macOS settings whose default macelium can't
  trust, whenever this Mac has them set, with no default shown:
  `Dock size: 36`. They are key repeat rate, delay until repeat, what the Fn
  key does, Dock size, auto-hide delay and speed, keeping windows when
  quitting an app, asking to keep changes when closing documents, mouse and
  trackpad speed, sidebar icon size, when scroll bars show, and the sound
  when the volume changes. Each is one macOS was found not to set by itself.

## 0.81.1

- `macelium config catalog` starts with what the catalog is and how to add to
  it, sets its lists apart with a blank line, and calls the built-in files
  `Default`, as `macelium config` calls macelium's own values.
- `macelium config` heads the column of each setting's value in use `Current`,
  in place of `In effect`.
- `resolve` draws `Ignore on this Mac` in the terminal's own color, as
  `Skip for now`, where it was in this Mac's yellow: it writes neither copy.

## 0.81.0

- `macelium config catalog`, and its `add` and `remove`, offer to upgrade
  macelium when the state repo is written to a newer contract, as `resolve`
  does, then run the same command again, where they only said to upgrade.
  `add` and `remove` make the offer too when the newer contract arrives with
  the pull. Without a terminal, they refuse as before.

## 0.80.1

- `macelium config` calls macelium's own value of a setting `Default`, in
  place of `Built in`, as `macelium help config` does.
- `macelium config` lists the catalog and what this Mac ignores under
  `What macelium tracks`, a row each, `catalog` and `ignored`, with
  `macelium config catalog|ignored` dimmed below, as the settings' commands
  are.
- `config set --state-repo` no longer says that `macelium.conf` now names
  contract 2. When this Mac's own value is in effect, it says so, and what
  `macelium config unset <setting>` would use instead, dimmed. It says
  nothing when that is the same value.

## 0.80.0

- `macelium config` takes commands: `get <setting>`, `set <setting> <value>`
  and `unset <setting>`, alongside `ignored` and `catalog`. `set` and `unset`
  change this Mac's settings file, or with `--state-repo` the state repo's
  `macelium.conf`, in place of `--shared`. `unset` replaces the value
  `default`. `macelium config <setting>` says to use `get` or `set`.
- `macelium config` lists the settings as a table: the value in effect, and
  what this Mac, the state repo, by its name, and macelium itself (`Built
  in`) set it to, with the commands that change them. Then the lists, and
  where macelium keeps things, which can't be changed.
- `set` and `unset` say what they changed, and no longer point at
  `macelium history`. The commit to the state repo is `macelium: set
  <setting> to <value>` or `macelium: remove <setting>`.
- `set` and `unset` leave `~/.config/macelium/config` alone when they would
  change none of its lines. `unset` removes a setting's bad lines, and `set`
  to the value in effect removes its repeats.
- `~/.config/macelium/config` is kept when the last setting is removed from it
  and it still has comments. It is removed only when nothing is left.

## 0.79.0

- A drift check that finds nothing removes the notification Macelium posted
  before, which it has shown to be out of date. One that came from Script
  Editor, before notifications from Macelium were allowed, stays.
  A check whose only failure is the state repo's fetch leaves it.
- The drift notification is titled `This Mac has drifted from <state repo>`,
  and says what differs on one line and ``Run `macelium resolve` `` on
  the next.

## 0.78.0

- Settings can be set for every Mac: `macelium config --shared <setting>
  <value>` writes the setting to the state repo's `macelium.conf`, and commits
  and pushes it. A Mac's own value overrides it there. The first one written
  raises `macelium.conf` to contract 2, which a Mac with an older macelium asks
  to upgrade for.
- `macelium config` shows where each setting's value comes from: `this Mac`,
  `state repo` or `default`. It also lists, as fixed, where macelium keeps
  things: the state folder, the history folder, this Mac's settings file and
  the state repo's checkout.
- A new setting, `history-days`, is how many days copies of replaced files are
  kept, 180 by default rather than 30. The record of each run is kept as long,
  and at least a year. A command that can't read the state repo's value, when
  this Mac sets none of its own, deletes no copies.

## 0.77.0

- `resolve` and `setup` settle changes in the state repo that were never
  committed before anything else, where they used to stop late: after every
  question was answered, or only once they started to commit. They show the
  diffs, then offer to commit and push them, to stash them, or to stop. A
  commit of changes made by hand has no `Macelium-Mac:` line, and is never
  offered for undoing.
- A merge, rebase, cherry-pick, revert or bisect in progress in the state
  repo stops `resolve` and `setup` before any question, saying how to finish
  or abort it, as does a folder in it that is a git repo of its own.
- A commit macelium makes now takes a file whose deletion is already staged.

## 0.76.0

- `macelium restore` is now `macelium history restore`, and the list is
  `macelium history local`. `macelium history` on its own shows the two.
- `history local` heads its columns, and says who decided a change: you, or
  macelium. Copies show as kept, none or expired.
- `history local` and `history restore` complete the paths the history has a
  record of, including files that no longer exist. For a path with no record,
  they say whether it exists and suggest the closest recorded paths.
- `history restore` says which run's copy it put back: `Restored ~/.zshrc as
  it was before resolve on 2026-12-10 07:25.` A restore no longer ends with a
  note about the copy it kept.
- A command that keeps copies ends with a pointer to `macelium history` in
  place of the folder and how long copies are kept.
- Runs are listed in the order they started, even across a time zone or
  daylight saving change.

## 0.75.0

- `macelium history` lists the runs that changed files in your home folder,
  newest first, and what each changed. `macelium history <path>` lists each
  run that changed one file, how and why, and whether a copy is kept.
- `macelium restore <path> [<run>]` puts back a saved copy, from the run you
  name or the newest one with a copy. It saves what is there first, and
  changes this Mac only.
- Each run's folder in `~/.local/state/macelium/history/` now holds a record
  of what the run changed, `run.json`. Copies are still deleted after 30 days,
  and the record after a year. A run that changed nothing it saved keeps its
  folder, for the record. Copies made before 0.75.0 have no record, so
  `history` and `restore` don't list them; they stay in that folder for their
  30 days.

## 0.74.0

- macelium scans for secrets with [betterleaks](https://github.com/betterleaks/betterleaks),
  built into macelium, in place of the gitleaks command. The formula no longer
  depends on gitleaks, and `setup` no longer needs it.
- What looks like a secret is what betterleaks's rules find, and macelium's
  own: a value given to a name with `PASSWORD` in it, a URL with a password,
  and a git `extraHeader` with an `Authorization:` value. The commit and push
  scans now look for those three too, where before only a new dotfile's check
  did. A value that is only a variable or a command is no secret to any rule.
- The guard hooks run `macelium guard-scan` in place of gitleaks, so a commit
  or push in the state repo's checkout is refused when macelium is not on
  `PATH`. Their version is 2, which `diff` reports and `resolve` reinstalls.
  Until then the old hooks still run gitleaks, and refuse a commit or push
  made by hand once gitleaks is uninstalled.
- `.gitleaksignore` keeps gitleaks's fingerprints, `file:rule:line` or
  `commit:file:rule:line`, and `betterleaks:allow` and `gitleaks:allow` mark a
  line as no secret. The scans read the `.gitleaksignore` the commit holds,
  or the pushed commit, so one that is not staged or committed no longer stops
  a commit or a push. `.gitleaks.toml` is no longer read.
- A finding's report shows its line with the secret masked, its rule, file,
  line, commit and fingerprint.

## 0.73.1

- In `resolve`'s and `setup`'s upgrade checklist, a formula you uncheck that
  Homebrew upgrades anyway, as a dependency of one you left checked or as a
  dependent of one, is now listed under **Upgrade** in the summary before
  "Go ahead?" and in the resolve log, as
  `<name> (Homebrew upgrades it with the others)`, instead of under
  **Hold back**. macelium asks `brew upgrade --dry-run` which ones these are,
  and warns when it can't. Not caught: a dependency that only a dependent
  found this way needs upgraded, and a formula upgraded for a cask or for a
  package being installed.

## 0.73.0

- `resolve` and `setup` now show the caveats of the Homebrew packages they
  install, upgrade or reinstall, such as a cask asking for a restart or a
  formula asking to be added to your `PATH`, under `Caveats for <name>:`, and
  write them into the step log. They are what `brew info` says now, read after
  the step, so a dependency Homebrew installs along the way has none shown.

## 0.72.0

- Sharing an edit to a plain file the state repo already has
  (**Update `macelium-state` from this Mac**) no longer runs `chezmoi re-add`:
  macelium writes the file into the state repo itself. With `autoCommit` or
  `autoPush` on in your chezmoi config, chezmoi committed, and could push, the
  edit before `resolve` showed it to you or scanned it for secrets. Now nothing
  is committed until you have reviewed it, and no `re-add` hook runs.
- For everyone, sharing one file in a chezmoi `exact_` folder no longer takes in
  the folder's other files, and a file that now holds only blank space is
  refused, where it used to be deleted from the state repo. A file that is now
  a folder is no longer offered for sharing.
- If anything else commits to the state repo while `resolve` writes a change,
  such as an editor or a git hook, `resolve` stops and names the commit, without
  committing anything of its own. The next `resolve` offers to push it.

## 0.71.0

- `resolve` adds `~/.gitconfig` as a plain file, not a template, and the state
  repo's `git_name` and `git_email` replace its `[user]` name and email. A
  tool's later change to it, such as `git config --global`, is then adopted like
  any other file's, with no editor. A state repo that already has
  `dot_gitconfig.tmpl` keeps it; to convert it, run
  `chezmoi chattr -- -template ~/.gitconfig`, then
  `chezmoi re-add ~/.gitconfig`, then commit and push.

## 0.70.0

- `macelium config catalog add` refuses the files macelium keeps for this Mac:
  everything in `~/.config/macelium/` except `config`, in
  `~/.local/state/macelium/` and in `~/Library/Logs/macelium/`, and
  `~/.config/mise/config.local.toml`. It also refuses a file in the state repo's
  checkout, or in any clone in `~/.local/share/macelium/`.
- The logs move into one folder: `~/Library/Logs/macelium-resolve.log`,
  `macelium-setup.log` and `macelium-drift.log` are now `resolve.log`,
  `setup.log` and `drift.log` in `~/Library/Logs/macelium/`. The old logs are
  left where they are, and can be deleted.

## 0.69.0

- Before macelium replaces, edits or removes a file in your home folder, it
  saves a copy in `~/.local/state/macelium/history`, and says so at the end. That
  covers dotfiles, this Mac's own lists, your mise config and chezmoi's config.
  A copy is kept only when the file then changed, for 30 days. A file that can't
  be copied is left as it is, and listed as failed.

## 0.68.0

- macelium also looks for the settings files of Cursor, Atuin, ripgrep, eza,
  JankyBorders, espanso, Cargo and SQLite, and the keybindings of Claude Code and
  Gemini CLI. After upgrading, `diff` and the drift check's notification report
  those this Mac has and the state repo lacks. `resolve` adds or ignores each.

## 0.67.0

- `macelium config catalog` lists the files macelium looks for, and
  `macelium config catalog add <path>` adds one of your own, such as a script.
  Your additions are in the state repo, in `.macelium-catalog`, so every Mac
  connected to it looks for them. `resolve` then adds the files themselves.
- Once you remove a file with `macelium config catalog remove <path>` and the
  state repo no longer has it either, `resolve` says it is no longer tracked, and
  offers to remove it from this Mac or ignore it. A macelium older than this one
  ignores the list.
- `macelium config` shows this Mac's settings and the state repo's catalog apart.
- `resolve` shows the size of a new file that isn't text, not its contents. In
  one that is text, it spells out control characters, so a file with Windows line
  endings shows `^M` on each line.
- A file you have no permission to read no longer stops `diff` and `resolve`.
  You can ignore or skip it.

## 0.66.0

- macelium looks for the settings files of 44 common tools, not only
  `~/.zshrc`, `~/.gitconfig` and `mise`'s config: shells, git, ssh, terminals,
  prompts, editors, agent instructions and more. After upgrading, `diff` and the
  drift check's notification report those this Mac has and the state repo
  lacks. `resolve` adds or ignores each.
- Each startup file of zsh and bash has a `.local` file, as `.zshrc` does: lines
  that look like secrets in `~/.zprofile` can be moved to `~/.zprofile.local`.
- The line that loads a `.local` file no longer makes a startup file fail, and
  stop a script that sources it under `set -e`, when there is no `.local` file.
  A `.zshrc` already in the state repo keeps its old line.

## 0.65.0

- `resolve` can remove a file this Mac lacks from the state repo. Other Macs keep
  their copies, unless it is in a chezmoi `exact_` folder.
- Deleting a folder of managed files asks about its files, not about the folder
  too.

## 0.64.0

- chezmoi names the source of each new file, so an executable one stays so on
  your other Macs. A file goes in byte for byte unless macelium changes it: it
  used to always end in one newline.
- A file of only blank space, which chezmoi doesn't keep, is no longer offered
  for the state repo, and one that git ignores is refused.

## 0.63.0

- `resolve` asks about a `mise` tool once, not once per version. With several
  versions missing, "Decide each" installs, removes or skips each one. Removing
  or ignoring one version used to delete the whole line, losing the others.
- A tool's versions can be removed from any file `mise` can edit, such as
  `~/.tool-versions`. `mise` makes the edit, and drops a comment right above what
  it removes.
- A `mise` file counts as the state repo's when chezmoi manages it, and as this
  Mac's otherwise. `~/.config/mise/config.toml` always counted as the state
  repo's.
- Ignoring a tool keeps the versions saved for this Mac only, for when you stop
  ignoring it.

## 0.62.0

- `resolve` writes every file in one step, before chezmoi scripts run and
  packages are installed. Apps' files used to come after packages.
- It writes a file only if the file matched the state repo, you agreed to
  replace it, or this Mac lacks it and it is new to chezmoi, and it hasn't been
  edited since. Anything else waits for the next `diff`.
- When `resolve` pushes a change to shared chezmoi data, it also updates the
  files built from that data, if they had no edits on this Mac.
- Lines moved to `~/.zshrc.local` or `~/.gitconfig.local` are never taken back
  out, so a script that rewrites `~/.zshrc` no longer loses them. If the file
  they came from can't be written, they are in both until the next run.
- `resolve` offers `chezmoi init` for an outdated chezmoi config before it
  compares anything, so what the new config changes is listed. With chezmoi
  2.74.2, an outdated config went unnoticed.

## 0.61.0

- When a group has one item, `resolve` goes straight to that item's own
  question, with its diff and every choice, such as "Merge both". One job or one
  upgrade has no "Decide each" either.
- Several files that differ can all be ignored at once, and several settings,
  versions or package options can all be kept on this Mac only. "Decide each"
  says how many files can be merged.
- A group's choices no longer warn that they lose edits. The file's row still
  says it was edited on both sides, and the summary still warns about edits lost
  on this Mac.
- Every screen, the summary and the log use the same words for the same choice:
  Update, Add, Remove, Install, Uninstall, Keep and Ignore. "Use
  macelium-state's version" is now "Update this Mac from macelium-state", and
  "Save in macelium-state" is now "Update macelium-state from this Mac".

## 0.60.0

- `plan` is now `diff`, and `apply` is now `resolve`. The old names are gone.
- After upgrading, run `brew services restart macelium` once on each Mac, so
  that the drift check runs `diff --notify`. If you upgrade from inside the old
  `plan` or `apply`, it ends with an unknown command error once macelium is
  upgraded: run `macelium diff` or `macelium resolve`.
- `diff` ends with the line `resolve` starts with, such as `1 file differs · 1
  Homebrew upgrade.`, in place of `Plan: 1 to change, …`, then says to run
  `macelium resolve`. When a check failed, it says what it couldn't check.
- `resolve` ends with `Changes applied.`, and logs to
  `~/Library/Logs/macelium-resolve.log`. `macelium-apply.log` is no longer
  written, and can be deleted.

## 0.59.0

- Notifications come from Macelium, with its own name and icon, instead of
  Script Editor, and each replaces the last.
- macOS asks once whether to allow them, at the end of `setup` or the next
  `apply`. Until then they come from Script Editor, as before.
- Turn them on or off in System Settings > Notifications. While they are off,
  macelium posts nothing, the drift check's log line has `notified=off`, and
  `plan`, `apply` and `setup` say so.

## 0.58.0

- `setup` with no state repo creates one with almost nothing in it, pushes it,
  then asks about everything this Mac has, as `apply` does: packages, apps you
  installed yourself, App Store apps, extensions, macOS settings and dotfiles.
  Before, it captured only packages and dotfiles, and left the rest to `apply`.
- An empty repo named as an argument, as in `macelium setup me/empty`, now works
  like a new one.
- `setup` starts the drift check once this Mac is connected, so it runs even if
  you quit during the questions. `macelium apply` goes on from there.

## 0.57.0

- `apply`, and `setup` from an existing state repo, ask about each group of a
  section apart: what only this Mac has, the apps you installed yourself, what
  only the state repo has, and what differs. Each has one answer for the whole
  group, or `Decide each`, one list where every row has its own answer.
- A section starts with how many of its items are shared, on this Mac only and
  ignored, and `plan` lists the rest under the same groups.
- App hooks and chezmoi scripts waiting to run are one question, after the
  sections.
- macelium's own package can no longer be kept on one Mac only, ignored,
  uninstalled or removed from the state repo.
- Something that has drifted from what is saved for this Mac only, a missing
  package in `Brewfile.local` included, is always asked about on its own.

## 0.56.0

- `plan` and `apply` now find a `~/.zshrc`, `~/.gitconfig` or
  `~/.config/mise/config.toml` that the state repo doesn't have. `apply` can add
  it, with the lines that look like secrets moved to `~/.zshrc.local` or
  `~/.gitconfig.local`, or ignore it.
- Any file the state repo has can be ignored too, so that this Mac keeps its
  own. It is recorded as a `file:` line in `~/.config/macelium/ignored`.
- Adding a whole file, with lines that look like secrets, is asked about again at
  the commit, which then defaults to no.
- Besides what gitleaks finds, only a password, a URL with a login, and a git
  `extraHeader` with an `Authorization:` value now look like a secret. One read
  from a command or a variable doesn't.
- Before the state repo's `.zshrc` or `.gitconfig` replaces one that macelium
  hasn't written on this Mac, lines that look like secrets, and your git name
  and email, go to its `.local` file.
- A file's choices have new words, such as "Use macelium-state's version".

## 0.55.0

- `apply`'s choices name the value they use and where it is saved, as in "Use 64,
  and save it for this Mac only". Packages get plain verbs, such as "Install this
  package" and "Uninstall this package", and the summary's headings match.
- Uninstalling something no `Brewfile` lists is now under `u` rather than `r`.
  Reinstalling what `Brewfile.local` lists is under `o`. Ignoring a setting or a
  `mise` tool this Mac lacks is under `i` rather than `l`.
- When your copy of an app is a different version from Homebrew's, skipping the
  question about it no longer adds the app to a `Brewfile`.
- A `mise` tool that only `config.local.toml` requests can be removed from it,
  rather than turned off with `disable_tools`.

## 0.54.0

- `plan` and `apply` find differences the same way for every section, by listing
  what this Mac has and what the state repo has and comparing the two lists.
- A formula you installed yourself that no `Brewfile` lists is now reported even
  when another package needs it, so some may show up as new once. While another
  package needs it, uninstalling it isn't a choice. A formula installed only as
  a dependency is never reported, orphaned or not.
- A `Brewfile` line matches the installed formula by its alias or old name too,
  and so does a line of `~/.config/macelium/ignored`.
- A new `Brewfile` or `Brewfile.local` line keeps the options `brew bundle dump`
  gives, such as `args:`, `link:` and `restart_service:`. A shared tap's
  `trusted:` names only packages the state repo lists, and those they need.
- "Ignore this package on this Mac" is no longer offered for an entry that isn't
  on a line of its own, which macelium can't leave out.
- What an app's `check` script reports can be ignored, with an
  `app-item:<app>:<key>` line in `~/.config/macelium/ignored`. The app's
  `after-apply` hook still runs, and gets the keys to leave alone, a line each,
  in `MACELIUM_IGNORED`.

## 0.53.0

- `setup` from an existing state repo now runs what `apply` runs, a section at a
  time. "Install everything" is gone, and `setup` no longer asks for your
  password up front.
- Both commit and push to the state repo before they change this Mac. If you
  decline the commit, or the push fails, nothing on this Mac changes. A commit
  that wasn't pushed is kept, and the next run offers to push or undo it.
- Both need a network connection and a state repo git can push to, and stop
  before any question at a failed fetch, a declined pull, or a section that
  can't be checked, an app's `check` script included. On a new Mac, a `check`
  whose app or tool is missing should report nothing and exit 0.
- After the go-ahead, one failed install, script or setting no longer stops
  `apply`. What failed, and what wasn't run because of it, is listed at the end.
- When what you ignore, or keep on this Mac only, can't be saved, `apply` stops
  before it installs anything. An app's `adopt-local` or `drop-local` that fails
  counts.
- A `Brewfile` entry from a tap that doesn't exist no longer keeps Homebrew from
  installing the rest.
- When gitleaks finds what looks like a secret in the commit, the choices are to
  stop or to include the lines anyway.
- Every commit macelium makes ends with a `Macelium-Mac:` line naming the Mac.

## 0.52.0

- What you ignore on a Mac stays ignored, whether another Mac adds it to the
  state repo or removes it, until you undo it. Before, an ignored app came back
  as a question once the state repo listed it, and `plan` failed once the state
  repo dropped a package or setting this Mac ignored.
- It is all recorded in `~/.config/macelium/ignored`. `Brewfile.exclude` is no
  longer read, and `unmanaged` and `unmanaged_hotkey` in `macos.local.sh` are
  errors. Move each line to `ignored` by hand: `cask "iterm2"` becomes
  `cask:iterm2`, `unmanaged com.apple.dock autohide` becomes
  `macos:com.apple.dock:autohide`, and `unmanaged_hotkey 64` becomes
  `macos:com.apple.symbolichotkeys:AppleSymbolicHotKeys:64`. An ignored package
  is left out of `Brewfile.local` too.
- `macelium config ignored` also lists, and undoes, ignored settings and the
  tools in mise's `disable_tools`.
- While a Mac has an ignored app, `apply` doesn't install a listed cask that
  Homebrew can't describe, such as one from a tap the Mac doesn't have, since it
  could take over that app. It asks whether to ignore, remove or skip the cask.
- When `ignored` can't be read, `apply` and `setup` stop before changing
  anything, and `plan` exits 1.

## 0.51.7

- When a cask can't be installed because another cask already provides its app,
  and no `Brewfile` lists that other cask, `apply` says how to switch: uninstall
  the other cask and skip the question, then run `macelium apply` again.

## 0.51.6

- When Homebrew can't list its installed casks, `apply` no longer lets a cask in
  your `Brewfile` take over an app you got from the App Store. It asks what to do
  with the cask, as it does when Homebrew can list them.

## 0.51.5

- A `plan --notify` check that failed only because `git fetch` did, as when the
  Mac wakes with no network, no longer counts as the last check, so the next
  hour's tick checks again. Nor does one that was killed partway. Before, the
  next check could be a day away.

## 0.51.4

- `restart_on_change` and `sandboxed_app` now match a setting whose domain names
  the same preferences file in another spelling: `com.example` and
  `~/Library/Preferences/com.example.plist`, or, for a `sandboxed_app`, the path
  of the file in its container. Before, `apply` restarted the wrong apps after
  writing such a setting, and `restart_on_change -g` never matched.

## 0.51.3

- When you decline to go on editing a template or `modify_` script that `apply`
  opened to send a dotfile to all your Macs, the edit is undone. Before, the
  unfinished edit was committed along with anything else you sent.
- Sending a file whose name holds `[`, `*` or `?` to all your Macs no longer
  commits or reverts changes to other files that the name matches as a pattern.

## 0.51.2

- When `apply` stops before committing a dotfile edit you chose to send to all
  your Macs, such as at a secret it found, the next `apply` offers to send it
  again. Before, it offered only to overwrite the edit with the state repo's
  version.

## 0.51.1

- `setup`'s "Set it up again from there" now offers the GitHub sign-in when the
  state repo is on GitHub and gh is signed out.

## 0.51.0

- `apply` offers to ignore only an app you installed by hand, which Homebrew
  would otherwise take over. To keep an App Store app, a VS Code extension or a
  changed macOS setting on this Mac alone, add it to `Brewfile.local` or
  `macos.local.sh`. An extension or setting you ignored before is shown again,
  and so is an App Store app ignored before 0.50.0. Leaving out what a
  `Brewfile` lists, in `Brewfile.exclude`, is unchanged.

## 0.50.0

- `plan`, `plan --notify` and `apply` notice apps in `/Applications` that you
  installed by hand and Homebrew has a cask for. `apply` offers to add each to
  `<repo>` or to `Brewfile.local`, and Homebrew then takes the app over, or to
  ignore it on this Mac. For this, macelium fetches Homebrew's public cask list
  at most once a day, and sends nothing about this Mac.
- One app is one question, whether it came from a cask, the App Store or by
  hand. An app a `Brewfile` lists or `Brewfile.exclude` names in one form is
  not offered as new in another, and an app you ignore is not suggested again
  however you get it, unless Homebrew installs it. Once a `Brewfile` lists the
  app, it is compared as usual, ignored or not.
- Homebrew no longer takes over an app that came from the App Store, and no App
  Store app is installed over another copy: `apply` and `setup` ask whether to
  ignore or remove the entry.
- Removing an App Store app's line from a `Brewfile` ignores the app on this Mac
  if it has it, as for a cask.
- In `apply`, a package, tap or extension that won't uninstall, a package that
  can't be pinned, or a `mas` that won't install no longer stops the rest. It
  ends by saying how many failed, and exits 1.

## 0.49.0

- `plan` and `apply` notice common macOS settings this Mac has changed from
  macOS's default that no settings list declares, such as "Show the path bar in
  Finder: on (macOS default: off)". `apply` adds each to the state repo or to
  `macos.local.sh`, with what it does as a comment, or ignores it on this Mac.
- A value macelium writes to a settings list has the home folder it starts with
  as `~`, so it is right on every Mac.

## 0.48.0

- When a `Brewfile` lists a cask and this Mac has a different version of the
  app, `apply` and `setup` ask whether to replace it with Homebrew's, keep your
  copy and ignore the app on this Mac, or remove it from `<repo>`. Before,
  Homebrew's refusal failed the whole `brew bundle` step every time. Casks
  whose apps update themselves are taken over as before.
- When another installed cask already provides a listed cask's app, they ask
  whether to ignore or remove the listed one, and `setup` no longer asks for
  permission to change that app.
- A replacement that fails leaves the rest of `apply` to run, and has it exit
  1.

## 0.47.0

- `plan`, `plan --notify` and `apply` notice App Store apps in `/Applications`
  and VS Code extensions that no `Brewfile` lists. `apply` offers to add each
  to `<repo>` or to `Brewfile.local`, or to ignore it on this Mac, and to
  uninstall an extension. Adding an App Store app also lists and installs
  `mas`. GarageBand, iMovie, Keynote, Numbers and Pages are left out.
- An App Store app or VS Code extension a `Brewfile` lists and this Mac lacks
  can be ignored on this Mac, or removed from the `Brewfile`.
  `Brewfile.exclude` takes `mas "x"` and `vscode "x"` lines.
- macelium runs `brew` with `/usr/local/bin` on its `PATH`, so the drift check
  finds the same editor as a terminal does.

## 0.46.0

- While it captures a Mac, `setup` lists its Homebrew packages and asks which go
  into the state repo: all of them, or those you leave checked in a checklist.
  The rest go into `~/.config/macelium/Brewfile.local`, on this Mac only. A tap
  goes with its packages. Packages `Brewfile.local` already lists stay there
  unless you check them, which moves them to the state repo.

## 0.45.0

- `apply`'s choices for a package or tap say what they do. One no `Brewfile`
  lists is added: "Add this package to `<repo>`", or "to Brewfile.local (this
  Mac only)". One a `Brewfile` lists and this Mac lacks is ignored or removed:
  "Ignore this package on this Mac", which is now `i` rather than `l`, "Remove
  this package from `<repo>`", and "Remove this package from Brewfile.local".
- `macelium config ignored` shows what this Mac ignores and stops ignoring
  what you uncheck.
- Removing a cask's line while this Mac has its app records the app as ignored
  on this Mac, in the new `~/.config/macelium/ignored`.

## 0.44.1

- `setup`'s introduction to the capture is shorter. Once the capture is pushed,
  `setup` says which of `~/.gitconfig` and `~/.zshrc` now load a `.local` file,
  and that macelium will check for drift in the background.

## 0.44.0

- `setup` ends once it has captured this Mac and pushed the new state repo. It
  connects this Mac to the repo, updates the captured files to match it,
  starts macelium's drift check, and names `macelium apply` as the next step,
  which offers the Homebrew upgrades. It leaves to `apply` a captured file that
  is a symlink, changed since, or would become readable by more users. Setting
  up from an existing state repo goes on as before.
- A captured file only you can read stays private in the state repo
  (`private_`), as does a directory it is in.
- `setup` says "setup" where it said "bootstrap", and its log is now
  `~/Library/Logs/macelium-setup.log`.
- `setup` shows `chezmoi init` and the guard hooks as one step, "Connecting
  this Mac to <repo>", and no longer ends with where the state repo is.
- The `✔` is the same green in every terminal theme, and `setup`'s "Install
  everything from <repo>" is in the state repo's blue.

## 0.43.0

- `setup`, `plan` and `apply` draw their output one way: a rule (`── … ──`)
  heads something to read or decide, `==>` is a step running now, and a green
  `✔` is something done or already so. `setup`'s statuses, `install.sh`'s,
  `setup`'s closing lists and `plan`'s list of commits to pull follow it.
- Every question is bold, after a blank line, but the git name and email,
  which are asked together.
- `setup` highlights "first time" when it finds no `macelium-state` repo.
- `setup` shows each file it offers to capture behind a gutter, in this Mac's
  color, and says who can read it only when the state repo is public.
- The review before a push lists the files it commits, then shows each under
  a heading of its own: a new file's content, and an edited file's changes.
  For a repo known not to be public, a file stops at 30 lines, and `d` shows
  the whole diff.
- `NO_COLOR` turns off every color, not only the menus' and the banner's.

## 0.42.0

- `setup` no longer changes this Mac before asking. It connects this Mac to
  the state repo (`chezmoi init`, the guard hooks), then goes into `apply`'s
  flow: on an existing state repo one question, `i` Install everything from
  the state repo, `g` Go through it section by section, or `x` Stop here,
  then the upgrades and the go-ahead. Right after a capture, finishing the
  dotfiles it captured and starting macelium's service are made without
  asking and listed in the go-ahead summary. Nothing is overwritten before
  the go-ahead.
- `setup` asks no Touch ID question of its own: Touch ID for sudo is the
  macOS settings item `apply` lists.
- After the go-ahead, `setup` keeps going past a failed step or check, runs
  each chezmoi script as a step of its own, and lists them all. A failed
  fetch, a failed apps check and a state repo this Mac can't push to no
  longer stop it.
- `setup` no longer prints the plan at its end.
- `apply` and `setup` tell a file chezmoi never wrote from one the state repo
  changed: it reads "already on this Mac, differs from <repo>", is asked
  about on its own, and can be kept as this Mac's version.
- Updating a directory from the state repo no longer also overwrites the
  files in it that were skipped.
- `setup` stops after `chezmoi init` when chezmoi's config names another
  source, as with a state repo whose config template sets no `sourceDir`.

## 0.41.1

- The help for `macelium`, `setup` and `apply` describes capturing this Mac
  and resolving differences either way. `apply --help` no longer says that
  `apply` never removes anything: it uninstalls an unlisted package when you
  choose to update this Mac from the state repo for it.
- The README is shorter, and describes `apply` by its menus' choices.

## 0.41.0

- `setup` checks for a newer macelium after its banner, and offers the
  upgrade `apply` and `plan` offer, then goes on with the same arguments.
  That menu has letters: `u`, `p` and `x`.
- `setup` scans each file with gitleaks before asking whether to capture it,
  and says what it found. It gives its advice on where to keep secrets only
  when it finds one. A file holding secrets macelium can't move safely, such
  as a key that spans lines, defaults to not being captured.
- `setup` no longer upgrades the Homebrew packages already installed. The
  plan it ends with lists the upgrades, which `apply` asks about.
- `setup` and `apply` scan a commit for secrets before its review, where
  they scanned it after, and the review says that it passed. A change staged
  by hand after the scan stops the commit.
- The name and email `setup` asks for are named as your git identity, and a
  new state repo keeps them as `git_name` and `git_email`, where it kept
  `name` and `email`. A state repo that has those goes on working.
- `setup` marks where each file it shows begins and ends, says who will be
  able to read it, and no longer recommends a public state repo.

## 0.40.0

- The drift check's notifications say what is wrong and what to run. Drift
  names what differs and points at `macelium apply`. A Mac that
  isn't set up, a state repo that has been moved or deleted, one that needs
  a newer macelium, and a check that failed each have their own, where all
  were titled `Macelium drift`.
- The drift check no longer notifies when the only check that failed is the
  state repo's `git fetch`, as when the Mac is offline, even if it found
  drift. The log line then has `notified=no`.
- `plan` and `apply` say `couldn't look up the state repo`, and why, when
  the lookup failed but the state repo may still be there, as with a syntax
  error in `chezmoi.toml`, where they said it may have been moved or deleted.
- A `macelium.conf` that exists but can't be read is reported with the read
  error, where macelium said there was no such file.

## 0.39.1

- `apply` and `plan` on a Mac with no state repo say to run `macelium setup`
  and stop, where they offered a macelium upgrade and then printed the same
  error for every check. When chezmoi's config names a checkout that can't be
  found, they say that it may have been moved or deleted, and why it wasn't
  found.

## 0.39.0

- `setup` puts the state repo in `~/.local/share/macelium/<repo>` by default
  (`$XDG_DATA_HOME/macelium/<repo>` when that is set), where it used the
  first of `~/Developer`, `~/git`, `~/src`, `~/code` and `~/Projects` the Mac
  had, else the home directory. The guided setup still asks, and creates the
  default's directories without asking. Clones in the old places are still
  found, and a Mac set up already keeps its checkout where it is.
- After `Use a different state repo`, the guided setup offers a clone of the
  repo named from any directory it looks in, where it offered only one at the
  default path, and never the one being replaced. With `gh` signed out, it
  asks `Set up this Mac from it?` first, so a no can name another repo.
- `setup` ends by saying where the state repo is, and that `chezmoi cd` opens
  a shell there.

## 0.38.0

- For a dotfile edited on both sides, `apply` and `plan` find what was last
  synced in the state repo's git history, where they needed a copy saved by
  an earlier check. A file edited before any check ran now shows each side's
  changes and can offer Merge both. Contents that were never committed,
  whose commit no branch or tag reaches any more, or that a git filter or
  line-ending conversion changes on checkout, show as `no last-synced copy`.
- Checks no longer save copies of dotfiles, and remove
  `~/.local/state/macelium/dotfile-bases/`, which held them.

## 0.37.0

- `apply` and `setup` stop before publishing to a state repo GitHub would
  refuse a direct push to: an archived repo, an account with no write
  access, or a branch whose classic protection or a ruleset requires a pull
  request, status checks, signed commits or a merge queue, locks it,
  restricts updates, or restricts creating it. `apply` checks first, before
  it pulls or asks anything, so nothing is committed or changed; `setup`
  checks before it captures into an existing empty repo, and after creating
  a new one and before pushing to it. The stop names each reason and how to
  fix it, and exits 1. A check that can't run, such as off GitHub or with
  `gh` signed out, says nothing.
- `setup` creates a new repo with `gh repo create <owner>/<repo>
  --private|--public`, then pushes the capture with git, where it ran
  `gh repo create --source <path> --push`. `gh repo view` names the repo as
  `github.com/<owner>/<repo>`.
- `publish pr` is gone, and with it contract 2: macelium publishes only by
  pushing the checkout's branch. `plan` no longer lists adoptions awaiting
  their pull requests, and `~/.local/state/macelium/pending.json` is no
  longer read. A state repo on contract 2 is read as one for a newer
  macelium, which no upgrade fixes: remove its `publish` line and set
  `contract 1` in its `macelium.conf`.
- The review before a commit says `Pushes to <repo>, branch <branch>.`, where
  it said `Publishes to <repo>, branch <branch>, by push.`

## 0.36.1

- `install.sh` taps `dbaggott/tap` before installing macelium, and when the
  clone fails it tries again every 10 seconds, four tries in all, before it
  stops. GitHub can refuse an anonymous clone of the tap for some seconds
  after a release writes the formula.

## 0.36.0

- Only a warning's `⚠` is yellow, so yellow text always means this Mac's
  side. A file edited on both sides reads `~/.zshrc   ⚠ edited on both
  sides` in its list and on its screen, an upgrade whose app is running
  `google-chrome ⚠ (running)` in the upgrades list (the checklist is
  unchanged), and the go-ahead summary names such a file
  `~/.zshrc ⚠ loses edits on this Mac` (or `in <repo>`).
- A choice's label is drawn in one color, the state repo's name included,
  its destination bold.
- A dotfile's counts are the changes of the side its status names, in that
  side's color: `this Mac +43 −78` for a file edited or deleted on this Mac,
  `<repo> +2 −1` for one changed, new or removed in the state repo, in place
  of `updating this Mac: +78 −43`. A file edited on both sides without a
  last-synced copy reads `no last-synced copy`, and a status naming both
  columns shows no counts.
- A section's choices name the items and where they land: `Update all 3
  files on this Mac from <repo>`, `Update this file in <repo> from this
  Mac`, `Update 2 files on this Mac from <repo>, and go through the other
  1`. One that covers a file edited on both sides ends `(⚠ loses edits on
  this Mac)` or `(⚠ loses edits in <repo>)`, in place of `(overwrites this
  Mac's edits to 1)`.
- Keys name the version kept: Update this Mac from `<repo>` is `r`, where
  it was `t`, which now answers nothing.
- An item this Mac's overlay overrides offers `o` Update this Mac from its
  override (was `t`, Use the value this Mac's override sets, now drawn
  yellow), `r` Update this Mac from `<repo>` (removes this Mac's override)
  (was `h`), `m` Update `<repo>` from this Mac (removes this Mac's
  override), and `l` Keep this Mac's value on this Mac only (replaces its
  override). The go-ahead summary's groups match. A section's `r` leaves
  such items out, so each is asked about on its own.
- The Homebrew upgrades' `e` reads Decide each separately, where it read
  Choose which ones.
- `plan` on a terminal asks `apply`'s question about a newer, unpinned
  macelium: upgrading hands over to the upgraded `plan`, proceeding leaves
  macelium out of the upgrades it lists, and exiting prints `Stopped before
  comparing this Mac with the state repo.` and exits 1. Off a terminal, it
  names the newer macelium as before.

## 0.35.0

- `plan` prints what differs as `apply` lists it before its questions: the
  same section rules, numbered rows, counts, both-sides marks and colors,
  drawn by the same code, with no diffs. The items `apply` installs without
  asking, such as a missing guard hook, are listed under `Installed without
  asking (N)`, and the Homebrew upgrades under `Homebrew upgrades (N)`, in
  place of the `Homebrew: upgrades available` section. The components' own
  sections are gone, the dotfiles' diff and the keep-or-remove commands for
  unlisted Homebrew entries among them; the pending pull requests' section,
  failed checks, warnings, the tally line, exit statuses and `plan --notify`
  are as they were.
- `apply` reads the dotfiles' diff once per run, where it read it twice.

## 0.34.0

- `apply`'s upgrades question offers `e`, Choose which ones: a checklist of
  the upgrades, every one checked to start with, where Space toggles the one
  under the cursor, `a` checks all, `n` none, and Enter confirms. The
  unchecked ones are held back through `HOMEBREW_BUNDLE_BREW_SKIP` and
  `HOMEBREW_BUNDLE_CASK_SKIP`, which a state repo's chezmoi script that runs
  `brew bundle` sees too. An entry of another kind, such as an npm package,
  which `brew bundle` cannot skip, stays checked, marked `(can't hold
  back)`. The go-ahead summary lists the rest under Upgrade and those under
  Hold back, and the apply log records both.
- A cask whose app is running is marked `(running)` in the upgrades list and
  the checklist.

## 0.33.0

- An app's `adopt-local` and `drop-local` run with `MACELIUM_WRITTEN`
  naming a file, to which they append the paths of the files they wrote or
  removed, a line each, absolute or starting `~/`. `apply` prints
  `Wrote <path>` for each, with `~/` expanded, and lists them under "Written
  on this Mac only", or "Kept on this Mac, as chosen" when it stops,
  including those a script listed before it failed. A line that is not such
  a path is named in a warning on stderr. Their stdout and stderr stay on
  the terminal. The example app's scripts list `color.local`.
- Adopting an item for this Mac only instead, when an adoption for all Macs
  is to move to the overlay, prints `Wrote <path>` for each file it wrote.

## 0.32.0

- Whenever a check finds a dotfile whose contents are what chezmoi last
  wrote to it, macelium keeps them as the file's base, under
  `~/.local/state/macelium/dotfile-bases/` with mode 0600, for plain-file
  sources only, and removes a base once its file is no longer a managed plain
  file. A base counts while chezmoi's recorded hash still matches it.
- A file edited on both sides with a base shows each side's changes since the
  last sync: `this Mac +A −R · <repo> +A −R` in its list line, and
  "Changed on this Mac" and "Changed in `<repo>`" diffs on its screen. `c`
  compares the two copies, as the screen did before, and `d` shows both
  diffs in full.
- When the two sides' edits don't overlap, the file offers `b` Merge both,
  which writes the merge to this Mac and adopts it into the state repo with
  the other adoptions, under "Merge both" in the go-ahead summary. Overlapping
  edits, a stale or missing base, and a template or `modify_` source keep the
  whole-file choices.

## 0.31.0

- `apply`'s choices name where a change lands first, in bold, and say the
  same thing in every section, on every item and in the go-ahead summary:
  "Update this Mac from `<repo>`" (`t`, which replaces `r`), "Update
  `<repo>` from this Mac" (`m`), "Keep this Mac's version on this Mac only"
  (`l`), "Decide each separately" (`e`) and "Skip for now" (`s`). The state
  repo is called by its name, in blue, wherever triage names it, the
  dotfile statuses included, cut to 24 characters in a list's columns.
- A dotfile's counts read `updating this Mac: +A −R`, in place of
  `repo version: +A −R`.
- A file edited on both sides is marked `⚠` in bold yellow in its section's
  list and on its own screen, a section's choice that would overwrite such
  files says how many, and the go-ahead summary names each one and whose
  edits it loses.
- A menu's letter takes its choice at once, with no Enter. Every menu's
  footer reads `↑↓ move · enter or letter to choose · esc quit`, or
  `↑↓ move · enter to choose · esc quit` when its choices have no letters.
  An Enter typed within a third of a second after an answering letter is
  dropped, so it cannot answer the next question, such as the publish
  review after `Go ahead?` or setup's next `Capture`. A Ctrl-C or Ctrl-Z
  typed then still acts, and any other key is kept for whatever reads the
  terminal next. `Go ahead?` also opens with nothing
  highlighted.
- A dotfile's diff heads each hunk with the line it starts at and its
  context, `line 34 · in "plugins": {`, in place of git's `@@` header.
- The Homebrew upgrades question is a menu, "Upgrade all N" (`u`, the
  default) or "Skip for now" (`s`), indented with its section. It lists
  each upgrade on its own line with its installed and newest versions, from
  `brew outdated --json=v2`, where brew reports them, and a tap's formula
  by its short name with its tap after it. The apply log records the
  choice made, `Homebrew upgrades (N): <choice>`.

## 0.30.0

- Every question with a fixed set of answers is an arrow-key menu: Up and
  Down move the highlight, wrapping around, a choice's letter, shown dim
  after its label, highlights it, and Enter takes the highlighted choice.
  A question with a default opens with it highlighted, and Enter takes it;
  with none, Enter waits for a choice. Ctrl-C ends macelium, as an
  interrupt does, and Ctrl-Z suspends it. Esc and Ctrl-D give no answer, as
  end-of-file does, which stops the run except at a few yes-or-no questions
  that take it as no. A menu whose choices have no letters leaves letters
  out of its hint. An answered question leaves one line, `✔ <choice>`.
  This replaces the letter keys, the numbered choices and the `[y/N]`
  questions. Keys typed ahead are kept for the questions they answer, so
  `r` then Enter answers one question. A label too wide for the terminal
  wraps onto the lines below it.
- In `apply`, a section offers `m`, to adopt this Mac's version into the
  state repo for all Macs, for every item that can be adopted without
  removing anything shared: not an overridden item, one asked about on its
  own, one missing here, or one whose adoption deletes its declaration,
  such as a macOS setting unset here or Touch ID for sudo kept off. A
  section of Homebrew packages that are installed but not in the Brewfile
  now gets the section question.
- The go-ahead's choices are "Go ahead" and "Stop, change nothing". A dotfile
  whose diff is cut short offers "Show the whole diff" as its last choice.

## 0.29.0

- The background drift check runs every 4 hours by default, rather than
  daily at 9:00. The service ticks on the hour, and `plan --notify` checks
  only when a check is due on this Mac's schedule, exiting 0 and printing
  nothing otherwise. A Mac that slept through checks runs one when it
  wakes. An existing install picks up the hourly tick the next time brew
  restarts the service: at `brew bundle`, with the Brewfile's
  `restart_service: :always` line, or with `brew services restart macelium`.
- `macelium config` shows and sets this Mac's own settings, kept in
  `~/.config/macelium/config`. Its one setting is `schedule`:
  `every <N>h`, N from 1 to 24, or `daily <H>`, H from 0 to 23.
  `macelium config schedule default` puts back `every 4h`. A bad line in
  the file is reported, and adds `config_error=` to the drift log's line
  as its last key.
- `plan --notify` writes `~/.local/state/macelium/last-check`, the time of
  the last check, and nothing else macelium keeps.

## 0.28.0

- `macelium init` and `macelium bootstrap` are gone: they were steps of
  `macelium setup`, which runs them. Its step headings read "Capturing
  this Mac into <path>" and "Setting up this Mac from <path>", and every
  message that said to run either command says to run `macelium setup`.
  The capture's commit message is "Capture this Mac with macelium setup".
- `macelium setup` opens with the banner, before its first question,
  rather than when it starts setting this Mac up.
- `macelium setup` with no arguments looks on this Mac before asking
  anything. On a Mac set up from a state repo already, it offers to set
  it up again from that checkout, or to use a different state repo. Else
  it offers the clone of a state repo it runs in, or one directly in
  `~/Developer`, `~/git`, `~/src`, `~/code`, `~/Projects` or the home
  directory, and sets this Mac up from it with no network check first;
  several are a numbered choice. A capture found there that was never
  pushed is pushed from where it is, with no question about its path.
- `macelium setup <owner>/<repo>` with no path uses a clone of that repo
  in those directories, rather than cloning a second copy to the default
  path.

## 0.27.0

- `apply` records its triage in `~/Library/Logs/macelium-apply.log`,
  between its steps' output: a header for the run, the self-upgrade offer
  and its answer, the decisions once every section is decided, the answers to
  the upgrades question, the go-ahead and the "for this Mac only instead?"
  offers, each refusal, `$EDITOR` offer and its outcome, each stop with its
  reason, and how the run ended. Items are named by their component and
  key, never by their values. Before, the log held only the steps' output.

## 0.26.0

- Touch ID for sudo can be kept off. In `apply`, its item offers keeping
  this Mac's version on this Mac only, which writes
  `unmanaged touch_id_sudo` to `~/.config/macelium/macos.local.sh` (or,
  when only that list declares `touch_id_sudo`, deletes its lines there),
  and keeping and adopting it for all Macs, which deletes every
  `touch_id_sudo` line from `macos.sh` and is offered only when this Mac's
  list does not declare it too. `unmanaged touch_id_sudo` is a new
  declaration valid only in `macos.local.sh`, so no contract changes: with
  it, `plan` neither compares nor lists Touch ID for sudo and bootstrap
  does not offer it, and with no list declaring `touch_id_sudo`, `plan`
  exits 1 naming the line.

## 0.25.0

- `macelium settings` is gone, with its `--file` option: `apply` writes
  the macOS settings that differ. Every message that said to run it,
  such as for a sandboxed app that has not run yet or needs Full Disk
  Access, says to run `macelium apply`.
- Touch ID for sudo is drift: with `touch_id_sudo` declared, a Mac with a
  finger enrolled whose sudo does not take Touch ID lists "Touch ID for
  sudo: off → on" under macOS settings. In `apply`, using the repo's
  version turns it on with no question of its own, and skipping it leaves
  it to the next plan. Writing other settings no longer offers it, and
  bootstrap asks about it once, before its steps.

## 0.24.0

- Each item's choices in `apply` are keyed by letter instead of numbered,
  and none is the default: `r` uses the repo's version, `m` keeps this
  Mac's version and puts it in the repo for all Macs, `l` keeps it on this
  Mac only, `h` uses the shared repo value over this Mac's override, and
  `s` skips it for now. With a diff cut short, `d` still shows all of it.
  Adopting for all Macs reads "Keep and adopt this Mac's version", and
  the go-ahead summary groups it under "Keep and adopt".
- A guard hook that another hook replaced, or that was edited on this Mac,
  says so ("replaced by another hook", "edited on this Mac") and what the
  hook protects against, and its question defaults to `r`, reinstalling
  it: a replacing hook keeps running as `<hook>.local`, and edits are
  discarded. Skipping says it leaves commits, or pushes, unchecked.
- A dotfile's diff opens with a legend, `- only on this Mac   + only in
  <repo>`, in place of `--- this Mac` / `+++ repo`, and shows this Mac's
  lines yellow and the repo's blue instead of red and green.
- A section's choices are `r` to use the state repo's version, naming
  it, such as "Use macelium-state's version for all 3", `e` to go through
  each, and `s` to skip, in place of `r`, `m` and `s`.
- The offer of a newer macelium reads "Upgrade macelium, then proceed",
  "Proceed without upgrading" and "Exit", and the upgraded `apply` opens
  with "Upgraded macelium to <version>."

## 0.23.0

- `apply` no longer prints the plan, which stays `plan`'s. It says in one
  line what differs, such as `3 files differ · guard hooks need installing ·
  16 Homebrew upgrades`, prints the plan's warnings and the adoptions
  awaiting their pull requests, then goes through one section per
  component with items. Each section lists its items and offers `r` to use
  the repo's version of each that has a safe one, `m` to go through each,
  or `s` to skip them all for now, in place of the one "Restore all N to
  match the repo, or go through each?" question. An item with no safe
  restore is asked about on its own unless its section is skipped. A
  failed check is reported as before, and `apply` stops before any
  section.
- The choices say which way they go: "Use the repo's version", "Keep this
  Mac's version, and put it in the repo for all Macs", "Keep this Mac's
  version on this Mac only" and "Skip for now", listed in that order. The
  go-ahead is always asked, after a summary grouped the same way, which
  marks the adoptions for all Macs as committing to the state repo.
- A dotfile's line says which side changed, from `chezmoi status`'s two
  columns (edited on this Mac, edited on both sides, changed in the repo,
  new in the repo, removed in the repo, deleted on this Mac, script to
  run), and how many lines the repo's version adds and removes. Its screen
  shows its own diff in a gutter, headed `--- this Mac` / `+++ repo`, cut
  short past 30 lines, with `d` to show it all and then the choices again.
  An app's item for a chezmoi target shows its diff too.
- A guard hook that is missing, an older version or not executable is
  reinstalled on the go-ahead without a question. One that isn't
  macelium's, or was edited, is asked about on its own. One that isn't
  macelium's while `<hook>.local` exists is listed with what to do and
  skipped, so it no longer stops `apply` before the adoption commit.
- The upgrades are a question of their own, after the sections, defaulting
  to no. Declining them still makes the other choices, with
  `HOMEBREW_BUNDLE_NO_UPGRADE` set for every `brew bundle` the run makes.

## 0.22.0

- `apply` offers a newer macelium before it compares this Mac with the
  state repo, rather than after printing a plan the upgrade then replaces.
  Once the state repo is pulled, it runs `brew update`, then asks
  `brew outdated` about `dbaggott/tap/macelium` alone, whether or not the
  Brewfile lists it. With macelium outdated, it asks whether to upgrade it
  (the default), which hands over to the upgraded `apply`; to continue with
  this version, which leaves macelium out of the plan's upgrades and out of
  every `brew bundle` the run makes (`HOMEBREW_BUNDLE_BREW_SKIP`); or to
  stop. A failed upgrade stops `apply` with an error. A pinned macelium is
  named with its newer version, and `apply` goes on without asking. A check
  that fails, such as for a macelium Homebrew did not install, is a warning.
- A state repo written to a newer contract than this macelium reads is no
  longer a dead end for `apply`: it offers only the upgrade or stopping,
  with no fetch when the local checkout's manifest is the newer one. With
  macelium pinned, or no newer macelium available, it stops with the
  refusal and says which. The upgraded `apply` asks nothing of the upgrade,
  and stops on a contract it still can't read.
- `brew update` runs once a command, for `apply` and for `plan`, not again
  when a check reruns. Interactive `plan` names a newer macelium on its
  first line, asking nothing; `plan --notify` does not.

## 0.21.1

- With `publish push`, after an adoption for all Macs is pushed, `apply`
  runs the `after-apply` of each app whose hook, `watches` list or watched
  files the adoption changed, and records the hooks as run, so the next
  `plan` no longer lists them as pending. When a hook was already pending
  before the adoption, or the adoption deleted a file, none runs, and they
  stay pending as before. A hook that fails is a warning, and the hooks show
  as pending at the next `plan`.
  With `publish pr`, the hooks show as pending once the pull request merges
  and is pulled, as before.

## 0.21.0

- `publish push|pr` in `macelium.conf`, under `contract 2`; `push`, the
  default, is as before. Under `contract 1`, `publish` is refused as a line
  that is no declaration, and a macelium that reads only contract 1 asks for
  an upgrade.
- With `publish pr`, `apply` commits the adoptions for all Macs on a new
  branch, `macelium/<short hostname>-<yyyymmdd-hhmmss>`, from the checkout's
  upstream, in a temporary worktree that it removes afterwards; both
  gitleaks gates run in that worktree, on it and with its `.gitleaksignore`.
  It pushes the branch, opens a pull request for it with `gh pr create` in
  the GitHub repo the branch is pushed to, and leaves the checkout's HEAD, index and working tree as they were. The
  review names the branch and the mode. A commit it could not push stays on
  its branch in the checkout.
- Each item it adopts is recorded in `~/.local/state/macelium/pending.json`
  with the pull request's URL. While a record stays, `plan` lists the item
  under "Adopted, awaiting <PR URL>" and does not count it as drift, and
  `apply` restores none of it, naming the other targets to `chezmoi apply`
  and leaving its entry out of `brew bundle`. `plan` and `apply` drop the
  record when `gh pr view` reports the pull request `CLOSED`, or `MERGED`
  with the checkout not behind its upstream, so a squash or rebase merge
  drops it too; the item then shows as it is. `plan --notify` reads the
  records and writes none. `macelium settings`, and bootstrap's settings
  step, leave a setting with a record as it is.
- With `publish pr`, a missing Brewfile entry that `brew bundle` can't be
  kept from, such as one spanning lines, is not adopted for all Macs:
  `apply` stops before the go-ahead and names it, since an edit on the
  pull request's branch does not change the Brewfile `brew bundle` reads.
- In `pr` mode, the local override an adoption for all Macs replaces is
  removed only when its record is dropped as `MERGED`, by `plan` or
  `apply`, and kept when the pull request is `CLOSED`; one it cannot remove
  is reported, and shows again at the next plan. No dotfile is brought in
  line with what the pull request changed: after the merge and a pull, a
  deployed file behind its new source shows as dotfile drift.
- The `gh` test stub answers `gh pr create` and `gh pr view`, and the
  `gitleaks` stub records the directory each call ran in.

## 0.20.0

- mise resolutions for a missing runtime. Adopted for all Macs, its request
  is removed from the source of `~/.config/mise/config.toml` in the state
  repo with `mise unuse --no-prune --path <source> <tool>@<request>`, in the
  adoption's commit; nothing is uninstalled, and nothing on this Mac
  changes until the push. `--path` is used rather than `unuse -g`, which
  also removes an identical request from `config.local.toml`. The runtime
  is not adopted, and `apply` says why, when the source is a template, when
  the source requests it as something other than one version, such as a
  table, which `unuse` would remove whole, or when `unuse` removes nothing. Adopted
  for this Mac only, the whole tool, every version of it, is added to
  `disable_tools` under `[settings]` in `~/.config/mise/config.local.toml`,
  created with mode 0600 when absent, with nothing else in the file
  changed.
- A runtime `config.local.toml` requests shows the local and the shared
  requests, and offers: leave it uninstalled on all Macs, as above, then,
  once the adoption is pushed, remove the local request; leave it
  uninstalled on this Mac only, adding it to `disable_tools` in place of the
  local request; install the local request; install the shared request,
  removing the local one first; and Skip. With no shared request, neither
  installing it nor all Macs is offered. A request or a `disable_tools`
  setting that is not one simple line in its table is never edited:
  `apply` offers to open `config.local.toml` in `$EDITOR` instead.
- After an adoption for all Macs is pushed, `apply` runs
  `chezmoi apply --force` on each dotfile chezmoi manages whose source the
  commit changed and whose file on this Mac matched its source before the
  adoption's writers ran, so this Mac has what was published. Any other
  dotfile the commit changed, such as one with edits the operator skipped,
  is not forced and shows as drift at the next plan. A `chezmoi apply` that
  fails is a warning, with nothing rolled back, and what it left shows at
  the next plan. No adopted item's restore runs then: a runtime adopted as
  not installed is not installed.
- A mise item's declared value is now the request as the config writes it,
  such as `22`, rather than the version it resolves to.
- Known limitation: a mise request under an alias key, such as `nodejs` for
  `node`, is not found by the name `mise ls --missing` lists. A local one is
  not treated as an override, offering Restore and Adopt for this Mac only;
  one in `config.toml` is not adopted for all Macs, and `apply` says why;
  and a shared request under an alias shows as not declared.

## 0.19.0

- `Brewfile.local` overrides the state repo's `Brewfile`. Where both
  list a package as a simple single-line entry of the same kind and name,
  the local entry outside any Ruby block, macelium leaves the state repo's
  line out of what brew reads, for the checks and for `apply`'s install, as
  it does an excluded one. Before, brew read both entries.
- A `brew` or `cask` entry with `pin: true` whose package is installed but
  not pinned (`brew list --pinned`) is drift, which `brew bundle check`
  does not report. `plan` lists it under "Homebrew: listed with pin: true
  but not pinned", counted in the `missing` check. Restore runs `brew pin`.
  Adopted for all Macs, `pin: true` is removed from the `Brewfile` entry.
  Adopted for this Mac only, it is removed from the `Brewfile.local` entry,
  or, for an entry only the `Brewfile` lists, a copy of that entry without
  `pin:` is added to `Brewfile.local`, which then overrides it. A package
  pinned with no `pin: true` in either file is not drift.
- An entry `Brewfile.local` overrides that this Mac does not meet shows its
  state on this Mac, the local entry and the shared one. It offers keeping
  this Mac's state for this Mac only, or for all Macs, which rewrites the
  `Brewfile` entry and removes the local one once the adoption is pushed,
  offered only when the local entry then differs from it in nothing else;
  restoring the local entry; restoring the shared entry, which removes the
  local one first; and Skip. For a link (`link:`), a service
  (`start_service:`, `restart_service:`) or a pin (`pin:`), keeping this
  Mac's state rewrites that option of the entry in place, keeping the rest
  of its line, such as a comment. For a package not installed, keeping that
  state for this Mac deletes the local entry and excludes the shared one in
  `Brewfile.exclude`. A difference in an option the Mac does not record,
  such as `args:`, is not drift. An entry inside a Ruby block, spanning
  lines, or with an option that is not a key and a value is not edited:
  `apply` offers to open the file in `$EDITOR` instead.
- An entry with two items, such as a link and a pin, one restored and the
  other skipped, is left out of `brew bundle`, so the skipped one is not
  restored with it: a pin chosen is restored by `brew pin`, and anything
  else chosen is not restored, with a warning naming it.

## 0.18.0

- The apps protocol. An app can report drift of its own with `check`,
  which runs read-only with a 30 second timeout and prints an item a line,
  `<key>\t<summary>`, optionally followed by `\t<current>\t<shared>\t<local>`;
  a failure, a timeout or a malformed line is a failed `hooks` check naming
  the app. Its items are triaged like any other: Adopt for all Macs runs
  `adopt <key>` from the change set's root, with `MACELIUM_REPO` naming it,
  and commits what it changed; Adopt for this Mac only runs
  `adopt-local <key>`; Restore runs the app's `after-apply`. An item whose
  `check` reports a local value offers the local-override choices, with
  `drop-local <key>` removing the override, after the push for an adoption
  for all Macs. A dotfile target an app lists in `targets` is the app's
  item: its Adopt for all Macs runs the app's `adopt`, and its Restore
  `chezmoi apply --force` on it. Older versions ignore the new files.
- The example app has a color it checks, adopts, keeps for this Mac only in
  `~/.config/macelium-example/color.local` and sets in `after-apply`, and
  lists the greeting as a target, adopted into `home/.chezmoidata.toml`.

## 0.17.0

- macOS settings resolutions. A changed setting adopted for all Macs has its
  declaration in `macos.sh` rewritten in place with this Mac's value,
  keeping what follows it on its line, such as a comment; a setting now
  unset, or a disabled hotkey turned back on, has its declaration deleted.
  Adopted for this Mac only, the value is written to `macos.local.sh`, in
  place of its declaration there, else after the last declaration of its
  domain, or, for an unset setting, an `unmanaged` (or `unmanaged_hotkey`)
  line. A value no declaration can say, such as a dict, data, a date, an
  array holding anything but strings, or a string holding a line break,
  offers only Restore and Skip. The writer edits line by line and refuses a
  declaration that spans lines or shares its line, offering to open the file
  in `$EDITOR` instead. macelium writes `macos.local.sh` with mode 0600.
- A setting `macos.local.sh` declares shows its value on this Mac, the local
  value and the shared one, and offers: keep this Mac's value for all Macs,
  which writes `macos.sh` (appending a declaration after the last one of its
  domain when only `macos.local.sh` declared it) and, once the adoption is
  pushed, removes the local declaration; keep it for this Mac only; restore
  the local value; restore the shared value, removing the local declaration
  first; and Skip. A choice that would change nothing beyond another is left
  out: with no shared value there is no restoring it, and on a Mac already
  at the shared value restoring it only removes the local declaration and
  the keep choices are not offered. When anything before the push fails,
  `macos.local.sh` is left as it was. When removing the local declaration
  after the push fails, such as for one that shares its line, `apply` names
  it in a warning and rolls nothing back, and the setting shows again at the
  next plan.
- Deliberate change to output: a macOS setting that is unset on this Mac
  now offers Adopt for all Macs and Adopt for this Mac only before Restore
  and Skip, so `test_triage_restores_only_the_dotfiles_and_settings_chosen`
  (`tests/test_triage.sh`) answers `4 3` (Skip, Restore) for its two macOS
  settings in place of `2 1`, checking the same things.

## 0.16.0

- Dotfile resolutions in `apply`. A file edited on this Mac (`MM` in
  `chezmoi status`) offers adopt choices by its source, from
  `chezmoi source-path`:
  - A plain file: Adopt for all Macs runs
    `chezmoi --source <root> re-add <file>` on the change set's working
    root, and commits the paths `re-add` changed. For `~/.zshrc` and
    `~/.gitconfig`, when the file only adds lines to a source that names its
    companion, Adopt for this Mac only moves the added lines into
    `~/.zshrc.local` or `~/.gitconfig.local`, created with mode 0600, a
    `.gitconfig` line led by its section's header, then restores the file
    with `chezmoi apply --force`. It is not offered for an added line that
    names the companion, or a `.gitconfig` line above every section.
  - A template or a `modify_` script, which `re-add` skips: Adopt for all
    Macs opens its source in `$EDITOR`, then asks chezmoi whether
    `chezmoi apply` would still change the file, offering to edit again
    while it would. A file left differing is not adopted, and the commit
    does not name it.
  - Anything else, as every other status code: Restore and Skip only.
    A ` M` file, changed in the repo rather than on this Mac, is one of
    these, since adopting it would revert the repo's change.
- A chezmoi config rendered from an older config template now offers
  Restore, which runs `chezmoi init` before `chezmoi apply`. Since
  `chezmoi init` can ask the config template's questions, restoring all
  never chooses it: `apply` asks about it on its own, defaulting to Skip,
  and plan still counts it undecided.
- Deliberate change to output: a refusal that names no file to edit, such
  as a Homebrew exclusion no simple entry matches, no longer ends in ", so
  macelium won't edit it line by line".
- Deliberate change to the tests (R4): the two triage tests that used the
  stale config as their item offering only Skip,
  `test_triage_takes_restore_all_as_the_go_ahead_when_the_rest_offer_only_skip`
  and `test_triage_asks_before_upgrading_when_every_item_offers_only_skip`,
  use the guard hooks under a `core.hooksPath` set in git's global config
  instead, with their assertions unchanged.
- `example/` gains a plain dotfile,
  `home/dot_config/macelium-example/plain`.

## 0.15.0

- `apply` triages the plan item by item, and decides before it changes
  anything. It asks "Restore all N to match the repo, or go through each?":
  `y`, or Enter, restores every item that has a restore that removes
  nothing, as `apply` did before, and with nothing else to decide that one
  keystroke is the go-ahead; `e` goes through each item; `n` makes no
  changes. Every other item is asked about on its own either way: an
  unlisted Homebrew entry, an item with no restore, and the like. Each shows
  what it is on this Mac and what the repo declares, then the choices it
  offers: Adopt for all Macs, Adopt for this Mac only, Restore this Mac,
  Skip. An item that offers only Skip is skipped without asking. After the
  last one, `apply` lists the decisions grouped by choice and asks once to go
  ahead. Then it writes this Mac's overlays, restores only the items chosen
  Restore, in the order it always has, and commits the adoptions for all
  Macs in one change set, reviewed, scanned and pushed as every write to the
  state repo is, with the message `macelium: adopt <n> changes from <short
  hostname>` and each item's key in its body. A skipped item shows again at
  the next plan.
- When macelium itself has an upgrade, `apply` asks about it first, before
  any item, since the upgraded `apply` plans and asks again. The scope
  question and the list of decisions name the upgrades, which run unless you
  answer `n`.
- Homebrew resolutions. An unlisted entry adopted for all Macs is appended to
  the `Brewfile` after the last entry of its kind, with its tap's line first
  when the `Brewfile` lacks it and `trusted: true` for a formula from a
  third-party tap; adopted for this Mac only, it is appended to
  `Brewfile.local`. Its restore, `brew uninstall` or `brew untap`, removes
  it, so restoring all never chooses it, and it defaults to Skip. A missing
  entry adopted for all Macs has its line deleted from the `Brewfile`;
  adopted for this Mac only, it is excluded in `Brewfile.exclude`, or deleted
  from `Brewfile.local` when it came from there. The writer edits line by
  line, keeping comments and grouping, and refuses an entry inside a Ruby
  block or spanning lines, offering to open the file in `$EDITOR` instead.
  macelium writes `Brewfile.local` and `Brewfile.exclude` with mode 0600.
- The review of the adoption commit shows the state repo's visibility: on
  github.com, as `gh repo view` reports it, calling out a PUBLIC repo and
  defaulting to no for it. Off GitHub, or when gh cannot say, it shows the
  visibility as unknown and defaults to no.
- A skipped missing Homebrew entry that `brew bundle` would still install,
  since a Brewfile lists it other than on a single line of its own, such as
  spanning lines, stops `apply` before the go-ahead, naming it, with no
  changes made. For such an entry adopted for all Macs, or for this Mac only
  from `Brewfile.local`, `apply` offers `$EDITOR` on its file right after the
  go-ahead, before any restore, then checks again; if it still cannot be left
  out, or the editor is declined, `apply` stops with nothing restored and the
  state repo's edits reverted. One of the state repo's `Brewfile` adopted for
  this Mac only, which no exclusion can match, stops `apply` before the
  go-ahead, as a skipped one does: no edit for this Mac alone can fix it.
- When gitleaks finds a secret in the adoptions, nothing is committed, the
  state repo's edits are reverted, and the overlay writes already made stay,
  listed. Choosing to move the secret to this Mac's local overlay offers to
  adopt each item for this Mac only instead.
- Deliberate changes to output: `brew bundle` reads `Brewfile.local` on
  stdin too (`brew bundle --file=-`), so a missing entry skipped there is
  left out, in `apply` and in `bootstrap`; the step keeps its name. A
  missing entry not chosen is left out of either Brewfile when it is a
  single-line entry of any kind. The
  shell tests' assertions of `brew bundle --file=<home>/.config/macelium/Brewfile.local`
  (`tests/test_apply.sh` and `tests/test_overlays.sh`) now check that step's
  stdin. A partial restore names its targets: `chezmoi apply --force
  <targets>`, `mise -C <home> install <tool>@<version>`, and `defaults write`
  only for the settings chosen, restarting only their apps.

## 0.14.0

- `bootstrap` installs guard hooks in the state repo's checkout: a
  `pre-commit` hook that scans what each commit takes with `gitleaks git
  --pre-commit --staged`, and a `pre-push` hook that scans the commits each
  push sends that the remote lacks. A commit or push made by hand is then
  refused when gitleaks finds a secret, as macelium's own are. The hooks
  call gitleaks themselves, and scan the tree they run in, so a push from a
  worktree reads that worktree's `.gitleaksignore`. A hook that was already
  there moves to `pre-commit.local` or `pre-push.local`, and runs first.
- A new check, `guard`, reports a hook that is missing, is not macelium's,
  or differs from what this macelium writes, and `apply` reinstalls it.
  `plan --notify`'s line gains `guard=` after `hooks=` and before
  `notified=`. When `core.hooksPath` is set in the global or system git
  config, or locally to a directory inside the work tree, macelium writes no
  hooks there, and the check reports them as undecided.
- Every Mac upgraded from an earlier release reports `guard` drift, and
  `plan --notify` notifies once, until the next `apply` installs the hooks.
  This is intended.
- Two cases stop you until you act, each naming its remedy. When a hook
  that is not macelium's must move aside and `<hook>.local` already exists,
  `apply` stops until you merge the two. A hook refuses every commit or push
  when it cannot find gitleaks on `PATH` or in either Homebrew prefix.

## 0.13.0

- Every write macelium makes to the state repo takes one path: it checks the
  checkout first, stages exactly the paths the write changed, shows the
  staged diff for review, scans what is staged with `gitleaks git
  --pre-commit --staged`, commits, then scans the commits the remote lacks
  before it pushes. `init` and `setup` take it now.
- Deliberate changes to `setup`:
  - A secret gitleaks finds stops the commit and the push, whatever you
    answer. Before, "Push ... now?" defaulted to no after a finding but took
    yes. It now offers three remedies: remove the secret, move it to this
    Mac's `~/.zshrc.local` or `~/.gitconfig.local`, or add its fingerprint to
    the repo's `.gitleaksignore`, which joins the same commit and is reviewed
    and scanned again.
  - The review comes before the scan, and shows the staged diff, where it
    pushes and the repo's visibility, in place of inviting you to inspect the
    files in another terminal. An edit made while it waits stays out of the
    commit. The scan reads what is staged, not the directory (`gitleaks dir`).
  - The review defaults to no for a public repo.
- `init` refuses to commit when gitleaks finds a secret in what it captured,
  and needs gitleaks installed.
- Commits run the state repo's own git hooks, but not hooks set for every
  repo in the global git config.

## 0.12.0

- `~/.config/macelium/macos.local.sh` is this Mac's own settings list, read
  after the state repo's. It takes every declaration the settings list takes,
  plus `unmanaged [--current-host] <domain> <key>` and `unmanaged_hotkey
  <id>`, which leave a setting neither compared nor written on this Mac and
  are refused in the state repo's list, naming the line; one that names no
  setting either list declares makes `plan` exit 1, naming it. The last
  declaration of a setting wins, in one list as across the two, so a setting
  the state repo's list declares twice is now compared and written once, as
  its last declaration has it. `restart_on_change` and `sandboxed_app` from
  both lists combine, and `touch_id_sudo` in either turns it on. `macelium
  settings` reads it too, with `--file` or without.
- `~/.config/macelium/Brewfile.exclude` lists entries of the state repo's
  Brewfile to leave out on this Mac, as `brew "x"`, `cask "x"` and `tap "x"`
  lines spelled as the Brewfile spells them. An excluded entry is neither
  reported missing nor installed, and one installed is not reported as
  unlisted. An exclusion that matches no entry whose
  statement is on one line of the Brewfile makes `plan` exit 1, naming it.
- `apply` and `bootstrap` install the state repo's Brewfile from stdin, as
  `brew bundle --file=-` rather than `brew bundle --file=<state>/Brewfile`,
  so that it goes without the excluded entries; the step and its label are as
  before, and `Brewfile.local` is still installed from its path.

## 0.11.2

- Each kind of state macelium checks is now a component, and one ordered
  registry of them drives `plan`'s sections, counts and exit status, `plan
  --notify`'s log line and the order `apply` restores in. Nothing a user sees
  changed: the commands, their output, exit statuses and the log line's keys
  are as before.

## 0.11.1

- When `brew bundle` fails because macOS refused a change to an app in
  /Applications, `apply` and `bootstrap` say to give the terminal App
  Management. When it fails because an earlier cask upgrade stopped partway
  and left the app's copy in the Caskroom, they name each copy and how to
  move it to the Trash.
- `bootstrap`'s advice to grant App Management no longer says
  "temporarily": `apply` needs it to upgrade apps too.

## 0.11.0

- macelium is a Go binary, in place of the bash script, for macOS on Apple
  silicon and Intel. Its commands, prompts, output, exit statuses, `plan
  --notify`'s log line and the files it keeps on the machine are as before,
  so a state repo written to contract 1 needs no change, but for the next
  item.
- `macelium.conf` and the settings list are read as declarations rather
  than run with bash. Quoting, comments, `\` continuations, a leading `~`
  and braces read as before; a declaration with a variable, a command
  substitution, a redirection or any other shell syntax is refused, naming
  its line, as a line that is no declaration already was.
- `plan`'s checks run at once, but for Homebrew's, which follow its update in
  turn; `plan --notify` fetches the state repo alongside them.
- The shell completions are generated by `macelium completion bash|zsh|fish`,
  and the formula installs fish's too.
- The formula installs the release's binary, and no longer depends on jq.
- The command line is parsed by cobra: `--help` or `-h` prints the help and
  exits 0 wherever it appears, a flag given twice is taken once, and `--`
  and `--flag=value` are accepted.
- A float setting compares the value the domain holds, not that value
  rounded to six decimals.

## 0.10.0

- `macelium setup [<owner>/<repo>|<git URL>] [<path>]` finds the state repo
  and sets this Mac up from it, or creates it, as `install.sh` did; with
  Homebrew already installed, `brew install dbaggott/tap/macelium &&
  macelium setup` is the whole install.
- `setup` captures a new state repo without committing it, scans its files
  with gitleaks, showing what it finds redacted, then shows the repo's path
  and asks before the push, no by default when gitleaks found anything. A
  yes commits and pushes; a no commits and pushes nothing, so a secret is
  fixed by editing its file, and running `setup` again goes on from the
  scan. The commit's author is the name and email the repo's chezmoi data
  gives. `setup` stops at once when gitleaks is not installed.
- The formula depends on gitleaks.
- `install.sh` only installs Homebrew and macelium, or upgrades macelium,
  then hands over to `macelium setup` with its arguments.

## 0.9.0

- `install.sh` upgrades a macelium already installed to the latest before
  it bootstraps, and says whether it upgraded and to which version.
- `bootstrap`'s banner shows macelium's version after its name.
- `bootstrap`'s note that FileVault is off no longer has a blank line
  between each of its lines.

## 0.8.0

- The guided `install.sh` installs the Command Line Tools for Xcode itself,
  before Homebrew, with a spinner and the time so far, in place of
  Homebrew's installer, which shows no progress while they download.
- The guided `install.sh` opens with a welcome, and asks which source control
  provider holds your environment.
- On GitHub, a `gh` already signed in is shown and confirmed, or switched,
  before anything else; with no username it opens GitHub's sign-up page
  before signing in; a sign-in as an account other than the username given
  asks whether to sign in as that username; and every sign-in says who it
  is signed in as.
- It says when it found the state repo, and when the default path already
  holds a clone of it, and offers that clone.
- It asks `Where do you want to clone the state repo?`, and offers to create
  a missing directory to hold it.
- Before `macelium init`, it says what init records.
- `bootstrap`'s FileVault warning and its message before sudo are reworded.

## 0.7.2

- The loop that keeps sudo's credentials fresh during `macelium bootstrap`
  runs off the terminal and runs `sudo -n -v`, which runs no command, in
  place of `sudo -n true`. sudo relays the terminal's input to a command it
  runs, so the loop could take input meant for a step: a likely cause of
  the terminal's answer to chezmoi's color query (`^[]11;rgb:…^[\^[[…R`)
  showing after `chezmoi init`.

## 0.7.1

- Removes duplicate messaging when there's nothing to apply.
- Internal cleanup post dotfiles -> macelium migration.

## 0.7.0

- `macelium --help`, `-h` and `macelium help [<command>]` print the commands,
  or one command's usage and options, and `macelium <command> --help` a
  command's. A command given an argument it doesn't take names it, prints
  the command's usage and exits 1, as before; the usage line starts
  `Usage:`. `macelium` with no command prints the help to stderr and exits
  1.
- The formula installs zsh and bash completions of the commands, their
  options, and the paths they take.
- `plan` and `apply` show the spinner while they fetch the state repo and
  compare the machine with it, which can take a while before the plan
  prints.
- The `brew bundle` steps of `apply` and `bootstrap` name their Brewfile:
  `brew bundle, the state repo's Brewfile` and
  `brew bundle, this machine's Brewfile.local`.
- `bootstrap`'s closing plan says the packages installed but not listed were
  on the Mac before the bootstrap only when there are some, under their
  heading, and a plan with no differences says
  `No changes. This machine matches the state repo.`

## 0.6.0

- `bootstrap`'s banner spells dnbg's name, a letter every few columns, into
  one of the mycelium's threads as it spreads, and leaves a blank line after
  macelium's name before the messages that follow.
- `install.sh` with no argument finds or creates your state repo: it asks
  whether it is on GitHub or another git host, looks for
  `<username>/macelium-state` on GitHub, first without a sign-in, and asks
  the path. With a state repo, it clones and bootstraps it. With none, or an
  empty one, it captures this Mac with `macelium init`, creates the repo on
  GitHub with `gh repo create`, private by default, or pushes to the empty
  one, and bootstraps. Run again, it picks up where it stopped. The README's
  "Install" leads with it; naming the repo still works as before.

## 0.5.0

- `macelium init` and `macelium bootstrap` refuse, exit 1, before changing
  anything, a Mac with a chezmoi setup that is not macelium's: a chezmoi
  config whose source is not in a checkout with `macelium.conf`, or no config
  and a non-empty `~/.local/share/chezmoi`. The refusal says how to switch:
  save the old source, keep any `age` or `gpg` key file, run `chezmoi purge`,
  and run the command again. A config naming a macelium checkout passes.
- `bootstrap` warns, and goes on, when FileVault is off.

## 0.4.1

- The status line's spinner is two mushrooms side by side, each growing and
  falling over onto the other's spot, where its spore sprouts the next, so it
  turns in a loop rather than growing and fading in place.

## 0.4.0

- `macelium init [--public] <path>` captures this Mac into a new state repo:
  `example/`'s layout, a Brewfile from `brew bundle dump`, your name and
  email in `home/.chezmoidata.toml`, and, each on a yes, `~/.gitconfig`,
  `~/.zshrc` and the mise config. It offers to move the lines that look like
  secrets to `~/.gitconfig.local` and `~/.zshrc.local`, and makes one
  commit, with no remote.
- The README says where values every machine shares, one machine's
  differences, and secrets go, and warns that `chezmoi init --source` on a
  worktree points macelium at the worktree.
- `example/`'s greeting is a template reading `home/.chezmoidata.toml`.

## 0.3.1

- `bootstrap`'s banner opens with a spore drifting down onto the ground line
  and sinking just below it, and the mycelium spreads from there along
  branching paths rather than as an even front. The largest mushroom has a
  rounder cap, and the banner takes a little longer to play.

## 0.3.0

- `install.sh` takes a git URL on any host, `https://`, `ssh://` or
  `user@host:path`, as well as a GitHub `<owner>/<repo>`. An existing clone
  counts whichever form names its remote. For a host other than GitHub it
  says the host needs a personal access token or a registered SSH key, and
  leaves the sign-in to git.
- With no path, `install.sh` clones to the first of `~/Developer`, `~/git`,
  `~/src`, `~/code` and `~/Projects` that exists, else the home directory,
  and prints the path.
- After bootstrapping a GitHub repo it read without a sign-in, `install.sh`
  offers `gh auth login` and `gh auth setup-git`, so you can push from the
  Mac.
- Each release attaches `install.sh`, and the README's command fetches it
  from the latest release rather than `main`.

## 0.2.5

- `bootstrap` opens with a banner: mycelium spreads under a ground line, and
  mushrooms fruit above it. It is in color unless `NO_COLOR` is set, and a
  terminal smaller than 64 columns by 15 rows skips it.
- The status line that `bootstrap` and `apply` show while a step runs leads
  with a growing mushroom in place of its `...`. The mushroom stops while sudo
  asks for a password, and never draws over the prompt.

## 0.2.4

- `apply` shows `bootstrap`'s status line while it runs `brew bundle` or
  `mise install`: the step's time so far and the download Homebrew is
  making, giving way to any sudo password prompt. The
  terminal shows only Homebrew's `Tapping`, `Installing` and `Upgrading`
  lines, and the steps' full output is in
  `~/Library/Logs/macelium-apply.log`. A long source build or cask download
  no longer looks like a hang.

## 0.2.3

- `bootstrap` no longer implies the casks won't ask for the password again.
  Homebrew discards sudo's credentials the first time it needs sudo, so each
  `brew bundle` step that installs a cask needing sudo asks once. With a
  Brewfile, `bootstrap` says so up front, and it still says when it is about
  to ask itself.

## 0.2.2

- `bootstrap` asks about Touch ID for sudo once: declining it before the
  password prompt no longer brings a second offer after the macOS settings
  are written.
- While a `bootstrap` step runs, one status line, redrawn in place, shows its
  time so far and the download Homebrew is making, with its rate, or that it
  stalled. It replaces the line each minute saying the step is still running,
  which is still what a log gets. A sudo password prompt is left on screen,
  with a line pointing at it.
- `plan` warns when `~/.config/macelium/Brewfile.local` exists and the state
  repo has no Brewfile, since macelium reads the local file only alongside
  it.
- A setting whose domain is a plist's path, such as
  `~/Library/Preferences/com.example.plist`, is compared, rather than making
  every `plan` report an error in the macOS settings.
- `bootstrap` runs a chezmoi script whose path holds a space, rather than
  splitting the path into steps that apply nothing.

## 0.2.1

- The state repo's Brewfile line for macelium is now
  `brew "dbaggott/tap/macelium", trusted: true, restart_service: :always`
  (README.md, "The Brewfile's macelium line"). With `start_service: true`,
  every `brew bundle` after the first fails, so change a line that has it.

## 0.2.0

- `apply` upgrades macelium itself first when the plan lists it, then hands
  over to the upgraded version, which prints its own plan and asks again
  (README.md, "Commands"). A failed upgrade stops `apply` before any other
  step.

## 0.1.0

- macelium, published from the `dotfiles` command it was: the state repo it
  applies is named by a manifest, and macelium runs `brew bundle`,
  `mise install`, the settings and the apps hooks itself, with no chezmoi
  script in the state repo.
- `macelium --version`.
- Released to `dbaggott/homebrew-tap` as `macelium`, whose formula's service
  runs `macelium plan --notify` daily at 09:00, logging to
  `~/Library/Logs/macelium-drift.log`.
