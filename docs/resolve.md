# Triage in `resolve`

`macelium-state` holds what your machines share. When one machine changes it, each of your other machines asks about the change the next time you run `resolve` there, and any machine can keep its own.

`macelium resolve` walks through each section with drift (`Files`, `Homebrew`, `macOS settings`, `mise`, `Apps`, and `Guard hooks`), and asks what you want for each item: what the state repo should say, and what this machine should do. Below, `macelium-state` stands for your state repo's name, and what a Mac shows as "this Mac" is written "this machine".

A section starts with how many of its items are already settled, then asks about each group of the rest apart, so one answer never decides another group:

```
── Homebrew ────────────────────────────────────────────────
  71 shared · 3 on this machine only · 2 ignored

On this machine, not in macelium-state (12)
  …
    Add all 12 to macelium-state  m
    Keep all 12 on this machine only  l
    Decide each  e
    Skip for now  s
```

| Group | One answer for all of it | Each item's, in `Decide each` |
| :--- | :--- | :--- |
| On this machine, not in `macelium-state` | Add, or keep on this machine only | The same, or uninstall |
| Apps you installed yourself | Add, keep on this machine only (both let Homebrew manage them), or ignore | The same |
| In `macelium-state`, not on this machine | Install, or ignore | The same, or remove from `macelium-state` |
| Different on this machine | Update this machine or update `macelium-state`. Files get only the answers that fit which side changed, below | Update this machine, update `macelium-state`, or keep on this machine only. Files have more choices, below |

* **A group of one** goes straight to the item's own question, with every choice it has.
* **Decide each** is one list: `↑` / `↓` move, a letter sets the row's answer, and `Enter` confirms them all. A letter the item can't have does nothing: an App Store app, or a formula that another package needs, can't be uninstalled, and macelium itself is always shared. Files are shown one at a time instead, with their diffs.
* **An answer that some items can't have** says how many it covers, then asks about the others one at a time. Updating `macelium-state` never includes something whose saving would remove a line there for all your machines.
* **Files that differ** are answered together by which side changed them since they were last synced. When only this machine did, update `macelium-state`, or update this machine to go back to how they were. When only `macelium-state` did, update this machine. When some changed on each side, `Update each from the side that changed` does both. A file edited on both sides, or one where that can't be told, is always asked about on its own.
* **Asked on its own:** a file `macelium-state` doesn't have, or one this machine had before macelium wrote it; a guard hook you changed; something that has drifted from what you saved for this machine only; and an app that Homebrew can't simply take over, or that matches its cask by file name alone.

When chezmoi's config is from an older config template, `resolve` offers to run `chezmoi init` before it compares anything, and runs it as soon as you accept.

Uninstalling a package and removing something from `macelium-state` are never one answer for a whole group.

After the sections, one question covers what is waiting to run on this machine, such as app hooks and chezmoi scripts, and another the Homebrew upgrades. The choices below are those of an item asked about on its own.

**Something with a value**, such as a macOS setting, a `mise` version or a package's options, shows the current value and each saved one, with the file it is saved in:

```
── Dock size ───────────────────────────────────────────────
  Current value                 64
  Saved for this machine only   48   (macos.local.sh)
  Saved in macelium-state       36   (macos.sh)

    Update this machine to 48, saved for this machine only  o
    Update this machine to 36, from macelium-state  r
    Keep on this machine only  l
    Update macelium-state to 64  m
    Skip for now  s
```

Updating this machine from `macelium-state`, or updating `macelium-state`, deletes the value saved for this machine only. A value `macelium-state` doesn't have is added to it, a `mise` tool this machine lacks is installed, and a package's choices don't name its options. When this machine lacks a setting or tool that `macelium-state` has, you can remove it from there, or ignore it on this machine. Values for this machine only are in `~/.config/macelium/` for packages and macOS settings, and, for `mise` tools, in the `mise` files chezmoi doesn't manage, such as `config.local.toml` in mise's config folder or `~/.tool-versions`. mise's config folder is the one mise reports (`~/.config/mise` unless `MISE_CONFIG_DIR` or `XDG_CONFIG_HOME` moves it). To move it, move it on every machine: set the variable in a shell profile your state repo shares, and keep the state repo's mise config in the new folder. An app's own settings need its `adopt-local` script.

A `mise` tool is asked about once, whatever versions it has. With several missing, "Decide each" installs, removes or skips each one. `mise` removes the versions, and drops a comment right above one. A version set in a file `mise` can't edit, such as `.nvmrc`, or in a variable can only be installed, ignored or skipped.

**A package, tap, app or VS Code extension:**

* **Install:** Installs what your `Brewfile` or `Brewfile.local` lists and this machine doesn't have.
* **Uninstall:** Removes a package, tap or VS Code extension that neither lists, after everything is installed. A cask that Homebrew won't install a new one beside, as `claude-code` is for `claude-code@latest`, goes first, once the new one is downloaded.
* **Add to `macelium-state`**, or **Keep on this machine only:** Lists it in your shared `Brewfile`, or in `Brewfile.local`.
* **Add to `macelium-state`, and let Homebrew manage it**, or **Let Homebrew manage it, on this machine only:** The same for an app you installed by hand. Homebrew takes it over once it's listed, leaving your copy in place. If your copy is a different version that doesn't update itself, `resolve` asks right away whether to replace it or keep it, and skipping that question leaves the app unlisted.
* **Ignore on this machine:** For something in your shared `Brewfile` that this machine doesn't have, leaves it out on this machine. Your other machines still get it. For an app you installed by hand, stops suggesting it. That is for an app Homebrew shouldn't take over: the cask is a different app of the same name, you keep a version Homebrew doesn't have, or someone else manages the app, such as your employer. What you ignore is recorded in `~/.config/macelium/ignored`, or for a `mise` tool, all its versions included, in `disable_tools` in `config.local.toml` in mise's config folder, and stays ignored when another machine adds it to `macelium-state` or removes it, until you undo it. An app you installed by hand stays ignored however you get it later, unless Homebrew installs it, and its entries are left out of what Homebrew installs, so Homebrew doesn't take it over.
* **Remove from `macelium-state`**, or **from Brewfile.local:** Deletes the line of something this machine doesn't have, for all machines or for this one. If it's an app and this machine has its own copy, the copy stays and is ignored on this machine.
* **Uninstall `iterm2@beta` and install:** Offered when your `Brewfile` lists a cask, such as `iterm2`, and this machine has the app from another one that no `Brewfile` lists. It uninstalls the old cask even if you skipped it when `resolve` asked about it. The old one is uninstalled only once the new one is downloaded, and stays if the download fails or if you add it to a `Brewfile` in the same run. If the install itself then fails, this machine has neither until you run `macelium resolve` again.
* **Replace it with Homebrew's version:** Offered when your `Brewfile` lists a cask and this machine already has a different version of the app that doesn't update itself, which Homebrew won't take over. Homebrew deletes your copy and installs its own; if the app is running, `resolve` asks you to quit it first. **Keep your copy, and ignore on this machine** leaves it as it is, and **Remove from `macelium-state`** stops listing it for all machines. When this machine has the app from the App Store or from another cask that a `Brewfile` lists, or your `Brewfile` lists an App Store app and this machine has another copy, you can only ignore or remove it. Whatever you choose, everything else still installs.

**A file** shows what changed since it was last synced, under the side that changed it, or each side's changes when both did. One with nothing to tell that from shows how the two versions differ:

* **Update this machine from `macelium-state`:** Replaces this machine's version with the state repo's. If this machine's version of a [file with a `.local` file](state-repo.md#shared-values-and-local-ones) is one macelium never wrote, its lines that look like secrets are first saved in that `.local` file, as are a git name or email that differs, in `~/.gitconfig.local`. `resolve` warns about any that can't be moved safely.
* **Update `macelium-state` from this machine:** Commits this machine's version to the state repo. Not offered for a file that is now a folder, and refused for one that holds only blank space, which chezmoi doesn't keep. For a file that isn't a chezmoi template, the screen lists the lines this machine's version adds that look like secrets, as below, or says none were found.
* **Update `macelium-state` from this machine, including those lines:** Offered in its place when those lines are found. The commit's review lists them, and their fingerprints go into `.gitleaksignore`.
* **Add to this machine**, or **Remove from this machine:** For a file this machine lacks, or one deleted from the state repo. A file that is "no longer tracked", which neither the [catalog](#files-of-your-own) nor the state repo has any more, is shown whole, and can only be removed, ignored or skipped.
* **Remove from `macelium-state`:** For a file this machine lacks, deletes it from the state repo, with any folder that leaves empty there. Other machines keep their copies, which macelium then no longer manages, unless you removed the file from the [catalog](#files-of-your-own) or it is in a chezmoi `exact_` folder, where `resolve` offers to remove it. If it was the last file the state repo had in a subfolder there, `resolve` offers to remove that whole subfolder, including files macelium never managed. Not offered for a chezmoi `create_` file, a symlink, an encrypted file, a file from a chezmoi external, or one that isn't committed in the state repo.
* **Move this machine's added lines to `~/.zshrc.local`**, or the file's own `.local` file: Offered when this machine's version only adds lines, and the state repo's loads that file.
* **Ignore on this machine:** Keeps this machine's version, or leaves the file out, whatever the state repo does with it. macelium never writes an ignored file, but chezmoi doesn't know you ignore it, so chezmoi run by hand still writes it.
* **Merge…:** Offered for a text file whose two versions each have changes the other lacks: one edited on both sides, or one already on this machine that was never synced and differs from the state repo's. It opens a merge screen. Edits that combine are applied, and are shown dim around each conflict. Each conflict comes in turn: `m` keeps this machine's lines, `r` the state repo's, `b` both, this machine's first, and `e` opens just that conflict, with git's conflict markers, in `$EDITOR`, and what you save takes its place. With no last-synced version in the state repo's git history, macelium can't tell which side made a change, so each difference is a conflict. Once nothing is left to resolve, the screen shows the result as a diff against each side. **Complete merge** (`Enter`) saves it in `macelium-state` and writes it to this machine, and `e` edits the whole result first. If the result adds lines to the state repo that look like secrets, they are listed, and completing it needs the extra step **Complete merge, including those lines**, which puts their fingerprints in `.gitleaksignore`. A result of only blank space can't be saved. `esc` goes back to the file's choices with nothing changed. A binary file, or one whose source in `macelium-state` is a template, an encrypted file or anything else but a plain file, has no merge. If either version changes after you decide and before it is applied, the file is left as it is and reported as failed, and the rest of the run goes on.

**A file `macelium-state` doesn't have** is shown whole, or as its size if it isn't text. macelium looks for the files in its catalog: [those you added](#files-of-your-own), and the settings files of common tools:

* **Shells and prompts:** zsh, bash, Readline, fish, Starship, Powerlevel10k and Atuin.
* **git and ssh:** `~/.gitconfig`, git's global ignore and attributes files, Tig, lazygit and `~/.ssh/config`.
* **Terminals:** Ghostty, kitty, Alacritty, WezTerm, tmux, Zellij, herdr and the Herdr app.
* **Editors:** Vim, nano, Helix, micro, VS Code, VSCodium, Cursor, Zed's keymap, IdeaVim and `~/.editorconfig`.
* **Coding agents:** The instructions of Claude Code (`~/.claude/CLAUDE.md`), Codex, Gemini CLI and OpenCode, the keybindings of Claude Code and Gemini CLI, and the settings of the dnbg plugins (`config.json` in `~/.config/dnbg-plugins`, and in its `reviewer`, `author` and `orchestrator` folders). A bot's private key is never offered, so on another machine that gets its `config.json`, the bot can't post until you run `/dnbg-workflow:reviewer-setup` there and name its role, such as `/dnbg-workflow:reviewer-setup author`.
* **Keyboard and windows:** AeroSpace, yabai, skhd, JankyBorders, Karabiner-Elements and espanso's `default.yml` and `base.yml`.
* **Other command-line tools:** mise, direnv, btop, lazydocker, bat, fd, ripgrep, eza, lsd, Yazi, fastfetch, Cargo, SQLite, psql, IRB and LLDB.

`macelium config catalog` lists every path. The default ones leave out files meant for credentials or for one machine's state, and whole folders. For each file it finds, `resolve` offers:

* **Add to `macelium-state`:** Commits it. `~/.gitconfig` and the startup files of zsh and bash then load their `.local` files last, such as `~/.zshrc.local`, for what belongs only on this machine. When the state repo has `git_name` and `git_email`, they replace the `[user]` name and email of the `.gitconfig` it adds, and if yours differ, your own go to `~/.gitconfig.local`, followed by any `[includeIf]` that sets another name or email for a folder. A symlink to a file, such as a `~/.zshrc` linked into a dotfiles checkout, is shown and compared as the file it leads to, and adding it adopts it: a regular file with its contents takes the link's place, and the file it led to stays as it is. A linked file the state repo already has is asked about until it is adopted the same way, by any choice but Ignore or Skip. `macelium history restore` puts the link back. A link into `/nix/store`, as home-manager makes them, is adopted the same way, and adopting any link leaves a file you can write, even when the file it led to was read-only. A folder that is a symlink, such as a `~/.config/nvim` that GNU Stow linked whole, is asked about once, before anything in it: adopting it puts a copy of everything the folder it leads to holds, hidden files included, in the link's place, and then, in the same run, asks about each file in it that differs, is new or was dropped, and each linked folder in it, in turn. Each folder keeps its mode. A symlink in it is kept by where it leads: one into the folder leads into the copy, and any other to the same place by its full path. A linked folder inside it that you adopt in the same run is copied with it. The folder it led to stays as it is. Ignoring the folder records it in `~/.config/macelium/ignored`, with everything in it, even once it is no longer a link; ignoring or skipping it leaves the link, and nothing in it is asked about or written. A catalog pattern finds the files of a linked folder named before its first `*`. `macelium history restore` puts the link back. A file that other users would get more access to, or a `.gitconfig` whose git name or email can't be kept, can't be added.
* **Add to `macelium-state`, with those lines moved to `~/.zshrc.local`**, or the file's own `.local` file: Offered when lines look like secrets and can all be moved safely. They never enter the state repo.
* **Add to `macelium-state`, including those lines:** The commit's review lists them, and defaults to no. Their fingerprints go into `.gitleaksignore`.
* **Ignore on this machine:** Stops suggesting it.

**When your state repo is used with Linux**, a new file can also be added for this machine's OS alone (**Add to `macelium-state`, for Linux only**), and one already in the state repo can be marked (**Keep for Linux only**, or **Keep for macOS only**). Machines running the other OS then leave it alone. See [Files that differ between macOS and Linux](linux.md#files-that-differ-between-macos-and-linux).

What looks like a secret is whatever [betterleaks](https://github.com/betterleaks/betterleaks) finds, a value given to a name with `PASSWORD` in it, a URL with a password, such as `https://me:secret@example.com`, and a git `extraHeader` with an `Authorization:` value. One that is only a variable or a command, such as `$(security find-generic-password …)`, isn't one.

**Skip for now** leaves any item as it is, to show again next time. Whatever goes to `macelium-state` is scanned for secrets, committed and pushed.

None of these choices take effect until you confirm the summary at the end, and any problem found before that stops the run. `setup` asks the same questions as `resolve`, and both then work in this order:

1. **The state repo:** You review one commit, and it is pushed. If you decline it or the push fails, the run stops with nothing on this machine changed. Something macelium can't write there, such as a file of only blank space, or one whose edit by hand you decline, is left undecided and comes up again on the next run, and the rest is still committed.
2. **This machine's records:** What you ignore, and what you keep on this machine only. If one can't be written, the run stops before it installs or changes anything else, and lists what it didn't run.
3. **This machine:** Every file, then chezmoi scripts, packages, tools, settings and hooks. A file is written only if it matched the state repo, you agreed to replace it, or this machine lacks it and it is new to chezmoi, and never if it was edited since. One failure doesn't stop the rest. What failed is listed at the end, with anything not run because it needed that, such as an app's `after-apply` hook when the package of the same name didn't install. The exit status is 1, and the next `resolve` asks about it again.

Before macelium replaces, edits or removes a file in your home folder, it saves a copy on this machine, in `~/.local/state/macelium/history/<date and time>/files/`, at the same path as in your home folder. That covers dotfiles and folders of them, `Brewfile.local`, `macos.local.sh`, what you ignore, `~/.config/macelium/config`, your mise config, and chezmoi's config when `resolve` regenerates it. A copy is kept only when the file then changed, and the command ends by pointing at `macelium history`, except `config set` and `config unset`, which say what the value was. `macelium history local <path>` lists a file's copies, and `macelium history restore <path>` puts one back. `macelium history` lets you look through the changes and do either. Copies are never committed, and are deleted after 180 days, or the days `macelium config get history-days` shows. A copy can hold a secret you have since taken out of the file: `macelium history forget` finds those that look like they do, and deletes the ones you choose. They take little space, since a copy is an APFS clone, which takes none until the original changes. The record of what each run changed stays as long, and at least a year. If a copy can't be saved, the file is left as it is and listed as failed. What chezmoi scripts and app hooks change isn't copied, nor is what a tool keeps about its own work, such as chezmoi's state file.

The summary names the packages known to need your password: App Store apps, and casks that use `sudo` to install, as one with a `.pkg` does, or to remove their old version. Homebrew installs and upgrades those before the rest, so you can answer early and leave the rest to run. Another package can still ask later. When a password prompt is left waiting, macelium points at it and rings the terminal's bell.

Before the summary, macelium checks that macOS lets your terminal change the apps you chose to have Homebrew take over. If not, grant it App Management, or skip those apps. One question can come after the summary: when this machine's copy of an app looks like the same version as Homebrew's, `resolve` has Homebrew take it over without asking, and if Homebrew refuses, asks then whether to replace it, ignore it or skip it. Each run's decisions and output are logged to `~/Library/Logs/macelium/resolve.log`.

To undo an Ignore, run `macelium config ignored`, which lists everything this machine ignores, uncheck what you want shown again, and run `macelium resolve`. Adding a package from this machine also stops ignoring its tap.

Use `↑` / `↓` and `Enter` (or press a choice's shortcut letter) to navigate prompts, and `Esc` to quit at any time.

If a `resolve` or `setup` is cut off while it applies changes, for example because its terminal closes, the next one says so once at the start, with what it was running and the packages that step was given. `macelium diff` says so too, until then. Nothing is undone or run again by itself: the run checks this machine as usual, and shows what still differs.

## Files of your own

macelium looks for the settings files of common tools. To have it look for another file, such as a script of your own, add it to the catalog:

```bash
macelium config catalog add ~/bin/backup.sh
macelium resolve
```

* **`add`** puts the file's path on a list in your state repo, so every machine connected to it looks for the file, and stops ignoring the file on this machine. `resolve` then offers the file as it does any other `macelium-state` doesn't have. Add files one at a time, not a folder. A file outside your home folder can't be added, nor can macelium's own files, which are never shared: the `.local` files it pairs with your shell startup files and `~/.gitconfig`, such as `~/.zshrc.local`, chezmoi's own config, everything in `~/.config/macelium/`, `~/.local/state/macelium/` and `~/Library/Logs/macelium/`, your mise `config.local.toml`, and any file in the state repo's checkout, or in any clone in `~/.local/share/macelium/`, where `setup` puts them. Share a setting of macelium's own with `macelium config set <setting> <value> --state-repo`. A `.local` file of your own can be added. If the state repo has one of macelium's own files, `diff` and `resolve` warn of it and never write it.
* **`remove`** takes a path you added off the list. A file `macelium-state` has keeps syncing. Once it's gone from there too, `resolve` says the file is no longer tracked on each machine that still has it, and offers to remove it from that machine or ignore it. Default files can't be removed from the catalog: ignore one in `resolve` instead.

Both commit and push the list alone, scanned for secrets but not shown for review. If the push fails, the commit is undone. With commits that aren't pushed yet, run `macelium resolve` first.

## What `diff` shows

`macelium diff` previews everything `resolve` will ask about — by section (`Files`, `Homebrew`, `macOS settings`, `mise`, `Apps`, and `Guard hooks`) and by the same groups, followed by what is waiting to run, available Homebrew upgrades and the line `resolve` starts with (`1 file differs · 1 Homebrew upgrade.`). Run `macelium resolve` to inspect each item and decide it. Unlike `resolve`, it compares with your state repo's files as they are, including changes you haven't committed.

* **Apps you installed by hand:** The `Homebrew` section lists each app in `/Applications` that you downloaded yourself and Homebrew has a cask for, as `app Example App (cask example-app)`. macelium never deletes one unless you choose to replace it. To match them, macelium fetches Homebrew's [public cask list](https://formulae.brew.sh/api/cask.json), at most once a day, and sends nothing about this machine. Offline, it uses its last copy, and tries again after an hour. When Homebrew adds a cask for an app macelium had already seen on this machine without one, the app is listed with a line saying so for up to 14 days.
* **Homebrew packages:** The `Homebrew` section lists each cask, tap and formula that isn't in your `Brewfile` or `Brewfile.local`, however those name it: by an alias, an old name or with its tap. A formula you installed yourself is listed even when another package needs it, and then can't be uninstalled from `resolve`. One that Homebrew installed only as a dependency never is. A line added for a package keeps the options it is installed with, such as `args:`, `link:` and `restart_service:`.
* **App Store apps and VS Code extensions:** The `Homebrew` section also lists each App Store app in `/Applications` and each VS Code extension that isn't in your `Brewfile` or `Brewfile.local`. Extensions are those of the first of `code`, `codium`, `cursor` and `code-insiders` that `brew` finds. Adding an App Store app also adds `brew "mas"`, which Homebrew installs App Store apps with, and installs it if it's missing. macelium never uninstalls an App Store app, and leaves out GarageBand, iMovie, Keynote, Numbers and Pages.
* **One app, however you got it:** An app your `Brewfile` lists as a cask or as an App Store app isn't listed again as new in another form. There are two limits. A cask that installs a `pkg` rather than an app, such as `microsoft-word`, isn't matched to the app it installs. A copy that isn't from the App Store matches a `mas` line only when their names agree. Homebrew installs those entries as usual.
* **macOS settings you changed:** Besides the settings your lists declare, `diff` shows common ones, such as the Dock's and Finder's, that this machine has at a value other than macOS's default: `Show the path bar in Finder: on (macOS default: off)`. Some, such as key repeat and the Dock's size, have no default macelium can trust, and show whenever this machine has them set: `Dock size: 36`. Those are settings that macOS was found not to set by itself, so one that is set was most likely chosen by you. In `resolve`, save each in `<repo>`, or in `macos.local.sh` for this machine only. One whose value has your home folder's path inside it, such as a `file://` URL, can't be saved in `<repo>`, and neither can Finder's "another folder" for new windows when that folder is such a URL. This needs a settings list (`macos.sh`) in the state repo, which `setup` creates. The [catalog](../internal/catalog/entries.go) started from [OpenBoot](https://github.com/openbootdotdev/openboot)'s (MIT).

## The drift check's schedule

This section describes a Mac. On Linux, the schedule is the same, and [macelium on Linux](linux.md#when-this-machine-drifts) says how the check runs and how you hear of drift.

The background Homebrew service runs on the hour and checks whenever a check is due (every 4 hours by default), finding what `macelium diff` finds. It posts a macOS notification if drift is found, and clears it once a check finds none. If your machine was asleep during a scheduled check, it runs a single catch-up check on wake.

* **Change the schedule:** Run `macelium config set schedule every 2h` (1–24 hours) or `macelium config set schedule daily 9` (0–23 in local time). Go back with `macelium config unset schedule`.
* **Keep the schedule in your state repo:** Run `macelium config set schedule every 2h --state-repo` (see [Settings in the state repo](state-repo.md#settings-in-the-state-repo)).
* **Notifications:** They come from Macelium, and each replaces the last. A check that finds nothing to tell you removes them; one that came from Script Editor stays until you dismiss it. macOS asks once whether to allow them, at the end of `macelium setup` or your next `macelium resolve`. Until then they come from Script Editor. Turn them on or off in **System Settings > Notifications > Macelium**. While they're off, macelium posts nothing, the log line in `~/Library/Logs/macelium/drift.log` has `notified=off`, and `diff`, `resolve` and `setup` tell you.
* **Your shell's settings:** The service starts with almost none of your environment, so each check first reads it as a new terminal would, by running your login shell (`$SHELL`) once with `-l -i`, and uses what it ends with: variables your profile sets, such as `XDG_CONFIG_HOME`, `MISE_CONFIG_DIR` or `HOMEBREW_*`, apply to the check as they do to `macelium diff`. Your profile runs as it does when a terminal opens, with no input, so anything it prints is ignored, and one that takes more than 10 seconds or fails leaves the check with the service's environment and a `shell_env=error` line in `~/Library/Logs/macelium/drift.log` saying why. If your profile reads a file in `~/Documents`, `~/Desktop` or `~/Downloads`, macOS may ask whether macelium can open it.
* **Test the notifications:** Run `macelium scheduled-check --now`. It checks whether or not one is due, as the service does, and leaves the schedule where it was.
* **While macelium runs:** A check that comes due while another `macelium` command runs is skipped without a notification and stays due, so the next hour's runs it.
* **Offline behavior:** If `git fetch` fails while offline, macelium logs the error to `~/Library/Logs/macelium/drift.log` without firing or clearing a notification. If nothing else failed, the check doesn't count as done, so macelium checks again at the next hour. Once fetches have failed for a day without a break, as with an expired credential or a remote that's gone, the check notifies you that it couldn't fetch the state repo, and goes back to the schedule. More than a day with the machine shut or asleep, before macelium has told you, starts that day again.

---
