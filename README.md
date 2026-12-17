> **ma·ce·li·um** | `/mækˈsiːliəm/` (*mac-SEAL-ium*)  
> *noun*  
> Continuity across your Macs.

Use your Mac normally; macelium picks up what changes, lets you decide what stays on this machine versus what becomes your standard, and carries it to another Mac — even one you don't have yet.

## Why macelium?

* **Start with the Mac you have:** Finds the apps, dotfiles, and settings on your current machine, and lets you choose what to share — no blank slate required.
* **Change your Mac normally:** Install apps, edit configs, or flip system settings as you always do. Background checks notice when your Mac drifts from your state repo.
* **Keep local quirks local:** Decide whether each change becomes part of your standard setup or stays on one machine alone — ideal for a work/personal split.
* **Ready for your next Mac:** Your setup evolves with you in a personal Git repo, so your next machine picks up right where your current one left off.
* **More than dotfiles:** Tracks Homebrew packages, macOS settings, global `mise` tools, and per-app preferences alongside your dotfiles — all scanned for secrets with [betterleaks](https://github.com/betterleaks/betterleaks), built into macelium, before anything is pushed.
* **Zero lock-in:** Backed by a plain Git repo, `chezmoi`, and a `Brewfile`. If you uninstall macelium, your repo still works on its own.

## Install

Set up a new Mac or onboard your current one with a single command — it walks you through the rest:

**Without Homebrew:**
```bash
curl -fsSL https://github.com/dbaggott/macelium/releases/latest/download/install.sh | bash
```

**With Homebrew:**
```bash
brew install dbaggott/tap/macelium && macelium setup
```

## How it works

1. **Set up (once):** Run `macelium setup` on the Mac you have today. It creates a personal Git state repo with almost nothing in it, then goes through what this Mac has, and you choose what goes in.
2. **Change & triage (ongoing):** Use your Mac normally. A background service checks on a schedule (every 4 hours by default, or on wake if your Mac slept; see [The drift check's schedule](#the-drift-checks-schedule)) and alerts you when your machine drifts from your state repo. Run `macelium resolve` to resolve each change.
3. **Carry forward (another Mac):** Run the install command on your next Mac — or a second Mac you use alongside this one. `macelium setup` finds your state repo and asks the same questions there, without bringing over what you kept local to your other Macs.

`setup`, `diff` and `resolve` go through this Mac and the state repo item by item. An item needs nothing when the two match, or when this Mac has an exception for it: the item is **local** (this Mac keeps its own version) or **ignored** (macelium does nothing with it here). For each other item, one choice says both what the state repo should have and what this Mac should do, or skips the item. Your choices change nothing until you give the go-ahead, and then the state repo is pushed before this Mac changes.

`diff` shows what differs and changes nothing of yours. `setup` finds or creates the state repo and connects this Mac to it, then goes on as `resolve` does. A first Mac, a second and a brand-new one differ only in what macelium finds on them.

---

## Commands

| Command | What it does |
| :--- | :--- |
| `macelium setup` | Finds your state repo or creates one, connects this Mac to it, then does what `resolve` does. Pass `<owner>/<repo>` or a git URL to skip the questions about where the state repo is, and a `<path>` after it for where its clone is or goes. |
| `macelium diff` | Shows how this Mac differs from your state repo without changing anything of yours. |
| `macelium resolve` | Walks through drift one section at a time, one group at a time, so you can update this Mac, adopt changes into the state repo for all Macs, keep something on this Mac only, ignore it, or skip it (see [Triage in `resolve`](#triage-in-resolve)). |
| `macelium config [get\|set\|unset] …` | Shows macelium's settings (`schedule` and `history-days`) in a table: the current value, and its value on this Mac, in the state repo and by default. Then what the catalog adds and this Mac ignores, and where macelium keeps things. `macelium config set <setting> <value>` sets one on this Mac, in `~/.config/macelium/config`, and `macelium config unset <setting>` removes it from there. With `--state-repo`, either changes your state repo's `macelium.conf` instead (see [Settings in the state repo](#settings-in-the-state-repo)). `macelium config get <setting>` shows one. `macelium config ignored` shows what this Mac ignores, and undoes it. |
| `macelium config catalog [add <path>\|remove <path>]` | Lists the files macelium looks for: those you added, and the default ones. `add` and `remove` change your part of that list, in the state repo (see [Files of your own](#files-of-your-own)). |
| `macelium history local [<path>]` | Lists the runs that changed files in your home folder on this Mac, newest first, and what each changed. With a path, lists each run that changed that file, who decided it, and whether a copy of it is kept. |
| `macelium history restore <path> [<run>]` | Puts back a saved copy of a file, from the run you name or the newest one with a copy that wasn't itself a restore. It saves what is there first, so a restore can be undone too. It changes this Mac only. |

**One at a time:** The commands that fetch or change anything (`setup`, `diff`, `resolve`, `config set`, `config unset`, `config ignored`, `config catalog add` and `remove`, and `history restore`) run one at a time on a Mac. One started while another runs waits for it on a terminal, saying which it is waiting for (`Waiting for macelium resolve (process 4182, started 10:02) to finish. Press Ctrl-C to stop.`). With no terminal, as in a script, it exits 75 instead, naming the one running. A macelium that the running one started, as from a hook, stops at once. A run that crashes or is killed holds nothing back.

**Exit statuses:** `diff` exits 0 when this Mac matches the state repo, 2 when something differs, and 1 when a check failed or the run stopped once it had started comparing. Any command exits 3, "did not start", when it stops before reading or writing this Mac's own files, as when they are written for a newer macelium. `setup`, `diff` and `resolve` also exit 3 when they stop before connecting to the state repo, whether macelium refused, as with no state repo found, or you chose Exit, as at an upgrade offer. A command that finds another macelium running when there's no terminal exits 75.

> **Tip:** Your local state repo clone is in `~/.local/share/macelium/<repo>` by default.

### How `setup` finds your state repo

When run without arguments, `macelium setup` looks for an existing state repo in this order:
1. The state repo this Mac is already set up from, if any.
2. The clone you run it in, or one directly inside `~/.local/share/macelium`, `~/Developer`, `~/git`, `~/src`, `~/code`, `~/Projects`, or `~`.
3. A remote repository named `<you>/macelium-state` on GitHub (or another git host you specify).
4. If none exists, it creates one, or uses an empty repo you have.

### What a new state repo starts with

`setup` asks who can read the repo, and for your git name and email. It then commits and pushes `macelium.conf`, a `Brewfile` that lists only macelium, an empty `macos.sh`, the chezmoi files that hold your name and email, and a `README.md` with its flow diagrams, `AGENTS.md` and `CLAUDE.md` that say what the repo is, to you and to a coding agent you open it with (see [macelium's own files](#maceliums-own-files)). That commit is scanned for secrets, but not shown for review, since it holds nothing else of yours but this Mac's name.

Next it connects this Mac, starts the drift check, and asks about your packages, apps, extensions, settings and dotfiles as `resolve` does (see [Triage in `resolve`](#triage-in-resolve)). If you quit partway, run `macelium resolve` to go on. If `setup` stops before the push, run it again: it finds the new repo on this Mac and pushes it, showing it for review first if you have changed it.

### State repo push requirements

`setup` and `resolve` need a network connection, and a state repo this Mac can push to. To set up from a repo you can only read, fork or copy it first.

macelium pushes commits directly to your state repo's branch rather than opening pull requests. Both commands check first that git can push, with a dry run that creates nothing: `resolve` as it fetches, and `setup` before it connects this Mac, offering to sign in to GitHub if that is what's missing. On GitHub, they also check that the repo isn't archived, or protected by rules requiring pull requests, status checks, or signed commits, as `setup` does before it uses an existing empty repo, or right after creating a new one. If a check fails, macelium stops and says how to fix it.

If a push still fails, your commit is kept. The next `resolve` or `setup` offers to push it, on top of any newer commits, or to undo it. Only commits macelium made of its own changes can be undone, and each ends with a `Macelium-Mac:` line naming the Mac it came from. The commit of changes you made by hand has no such line (see [Changes never committed](#changes-never-committed)).

### Changes never committed

`resolve` and `setup` work from what is committed in your state repo's checkout, so this Mac never picks up something your other Macs can't see. If you have changed files there and not committed them, they show those changes first, before any other question, with the diff of each file, staged or not, and each new file:

```
macelium-state has changes that were never committed (2 files)

  <the files, then their diffs>

    Commit and push them, and go on
    Stash them, and go on
    Stop here
```

* **Commit and push them** commits every change, deletions included, as `Commit changes made by hand`, and pushes it, on top of any newer commits. The screen is the review, so they aren't shown again unless they change first. They are scanned for secrets as every commit is. If they conflict with newer commits, nothing is committed, your files and what you staged are as they were, and you can stash them or stop. With other commits never pushed, you are asked about them all together, and stopping there takes this commit back too.
* **Stash them** puts them aside with `git stash`, new files included. To get them back, run `git -C <checkout> stash pop --index`. If git refuses that because the run changed the same lines of a staged file, run it without `--index`: the stash is kept until it applies.
* **Stop here** changes nothing.

When the files are as last committed and only what you staged differs, there is nothing to commit, so only Stash and Stop are offered.

A merge, rebase, cherry-pick, revert or bisect you have not finished stops the run before any question, as does a folder in the checkout that is a git repo of its own, which git can neither commit nor stash. Finish, abort or move it first.

To try an edit, such as to your `Brewfile`, before committing it, run `macelium diff`, which compares this Mac with the files as they are.

### Triage in `resolve`

`macelium-state` holds what your Macs share. When one Mac changes it, each of your other Macs asks about the change the next time you run `resolve` there, and any Mac can keep its own.

`macelium resolve` walks through each section with drift (`Files`, `Homebrew`, `macOS settings`, `mise`, `Apps`, and `Guard hooks`), and asks what you want for each item: what the state repo should say, and what this Mac should do. Below, `macelium-state` stands for your state repo's name.

A section starts with how many of its items are already settled, then asks about each group of the rest apart, so one answer never decides another group:

```
── Homebrew ────────────────────────────────────────────────
  71 shared · 3 on this Mac only · 2 ignored

On this Mac, not in macelium-state (12)
  …
    Add all 12 to macelium-state  m
    Keep all 12 on this Mac only  l
    Decide each  e
    Skip for now  s
```

| Group | One answer for all of it | Each item's, in `Decide each` |
| :--- | :--- | :--- |
| On this Mac, not in `macelium-state` | Add, or keep on this Mac only | The same, or uninstall |
| Apps you installed yourself | Add, keep on this Mac only (both let Homebrew manage them), or ignore | The same |
| In `macelium-state`, not on this Mac | Install, or ignore | The same, or remove from `macelium-state` |
| Different on this Mac | Update this Mac or update `macelium-state`. Files get only the answers that fit which side changed, below | Update this Mac, update `macelium-state`, or keep on this Mac only. Files have more choices, below |

* **A group of one** goes straight to the item's own question, with every choice it has.
* **Decide each** is one list: `↑` / `↓` move, a letter sets the row's answer, and `Enter` confirms them all. A letter the item can't have does nothing: an App Store app, or a formula that another package needs, can't be uninstalled, and macelium itself is always shared. Files are shown one at a time instead, with their diffs, and `Decide each` says how many can be merged.
* **An answer that some items can't have** says how many it covers, then asks about the others one at a time. Updating `macelium-state` never includes something whose saving would remove a line there for all your Macs.
* **Files that differ** are answered together by which side changed them since they were last synced. When only this Mac did, update `macelium-state`, or update this Mac to go back to how they were. When only `macelium-state` did, update this Mac. When some changed on each side, `Update each from the side that changed` does both. A file edited on both sides, or one where that can't be told, is always asked about on its own.
* **Asked on its own:** a file `macelium-state` doesn't have, or one this Mac had before macelium wrote it; a guard hook you changed; something that has drifted from what you saved for this Mac only; and an app that Homebrew can't simply take over, or that matches its cask by file name alone.

When chezmoi's config is from an older config template, `resolve` offers to run `chezmoi init` before it compares anything, and runs it as soon as you accept.

Uninstalling a package and removing something from `macelium-state` are never one answer for a whole group.

After the sections, one question covers what is waiting to run on this Mac, such as app hooks and chezmoi scripts, and another the Homebrew upgrades. The choices below are those of an item asked about on its own.

**Something with a value**, such as a macOS setting, a `mise` version or a package's options, shows the current value and each saved one, with the file it is saved in:

```
── Dock size ───────────────────────────────────────────────
  Current value             64
  Saved for this Mac only   48   (macos.local.sh)
  Saved in macelium-state   36   (macos.sh)

    Update this Mac to 48, saved for this Mac only  o
    Update this Mac to 36, from macelium-state  r
    Keep on this Mac only  l
    Update macelium-state to 64  m
    Skip for now  s
```

Updating this Mac from `macelium-state`, or updating `macelium-state`, deletes the value saved for this Mac only. A value `macelium-state` doesn't have is added to it, a `mise` tool this Mac lacks is installed, and a package's choices don't name its options. When this Mac lacks a setting or tool that `macelium-state` has, you can remove it from there, or ignore it on this Mac. Values for this Mac only are in `~/.config/macelium/` for packages and macOS settings, and, for `mise` tools, in the `mise` files chezmoi doesn't manage, such as `config.local.toml` in mise's config folder or `~/.tool-versions`. mise's config folder is the one mise reports (`~/.config/mise` unless `MISE_CONFIG_DIR` or `XDG_CONFIG_HOME` moves it). To move it, move it on every Mac: set the variable in a shell profile your state repo shares, and keep the state repo's mise config in the new folder. An app's own settings need its `adopt-local` script.

A `mise` tool is asked about once, whatever versions it has. With several missing, "Decide each" installs, removes or skips each one. `mise` removes the versions, and drops a comment right above one. A version set in a file `mise` can't edit, such as `.nvmrc`, or in a variable can only be installed, ignored or skipped.

**A package, tap, app or VS Code extension:**

* **Install:** Installs what your `Brewfile` or `Brewfile.local` lists and this Mac doesn't have.
* **Uninstall:** Removes a package, tap or VS Code extension that neither lists.
* **Add to `macelium-state`**, or **Keep on this Mac only:** Lists it in your shared `Brewfile`, or in `Brewfile.local`.
* **Add to `macelium-state`, and let Homebrew manage it**, or **Let Homebrew manage it, on this Mac only:** The same for an app you installed by hand. Homebrew takes it over once it's listed, leaving your copy in place. If your copy is a different version that doesn't update itself, `resolve` asks right away whether to replace it or keep it, and skipping that question leaves the app unlisted.
* **Ignore on this Mac:** For something in your shared `Brewfile` that this Mac doesn't have, leaves it out on this Mac. Your other Macs still get it. For an app you installed by hand, stops suggesting it. That is for an app Homebrew shouldn't take over: the cask is a different app of the same name, you keep a version Homebrew doesn't have, or someone else manages the app, such as your employer. What you ignore is recorded in `~/.config/macelium/ignored`, or for a `mise` tool, all its versions included, in `disable_tools` in `config.local.toml` in mise's config folder, and stays ignored when another Mac adds it to `macelium-state` or removes it, until you undo it. An app you installed by hand stays ignored however you get it later, unless Homebrew installs it, and its entries are left out of what Homebrew installs, so Homebrew doesn't take it over.
* **Remove from `macelium-state`**, or **from Brewfile.local:** Deletes the line of something this Mac doesn't have, for all Macs or for this one. If it's an app and this Mac has its own copy, the copy stays and is ignored on this Mac.
* **Replace it with Homebrew's version:** Offered when your `Brewfile` lists a cask and this Mac already has a different version of the app that doesn't update itself, which Homebrew won't take over. Homebrew deletes your copy and installs its own; if the app is running, `resolve` asks you to quit it first. **Keep your copy, and ignore on this Mac** leaves it as it is, and **Remove from `macelium-state`** stops listing it for all Macs. When this Mac has the app from another cask, as `iterm2@beta` is for `iterm2`, or from the App Store, or your `Brewfile` lists an App Store app and this Mac has another copy, you can only ignore or remove it. To switch from a cask no `Brewfile` lists to the listed one, uninstall the old one and skip the question, then run `macelium resolve` again. Whatever you choose, everything else still installs.

**A file** shows what changed since it was last synced, under the side that changed it, or each side's changes when both did. One with nothing to tell that from shows how the two versions differ:

* **Update this Mac from `macelium-state`:** Replaces this Mac's version with the state repo's. If this Mac's version of a [file with a `.local` file](#shared-values-and-local-ones) is one macelium never wrote, its lines that look like secrets are first saved in that `.local` file, as are a git name or email that differs, in `~/.gitconfig.local`. `resolve` warns about any that can't be moved safely.
* **Update `macelium-state` from this Mac:** Commits this Mac's version to the state repo. Not offered for a file that is now a folder, and refused for one that holds only blank space, which chezmoi doesn't keep. For a file that isn't a chezmoi template, the screen lists the lines this Mac's version adds that look like secrets, as below, or says none were found.
* **Update `macelium-state` from this Mac, including those lines:** Offered in its place when those lines are found. The commit's review lists them, and their fingerprints go into `.gitleaksignore`.
* **Add to this Mac**, or **Remove from this Mac:** For a file this Mac lacks, or one deleted from the state repo. A file that is "no longer tracked", which neither the [catalog](#files-of-your-own) nor the state repo has any more, is shown whole, and can only be removed, ignored or skipped.
* **Remove from `macelium-state`:** For a file this Mac lacks, deletes it from the state repo, with any folder that leaves empty there. Other Macs keep their copies, which macelium then no longer manages, unless you removed the file from the [catalog](#files-of-your-own) or it is in a chezmoi `exact_` folder, where `resolve` offers to remove it. If it was the last file the state repo had in a subfolder there, `resolve` offers to remove that whole subfolder, including files macelium never managed. Not offered for a chezmoi `create_` file, a symlink, an encrypted file, a file from a chezmoi external, or one that isn't committed in the state repo.
* **Move this Mac's added lines to `~/.zshrc.local`**, or the file's own `.local` file: Offered when this Mac's version only adds lines, and the state repo's loads that file.
* **Ignore on this Mac:** Keeps this Mac's version, or leaves the file out, whatever the state repo does with it. macelium never writes an ignored file, but chezmoi doesn't know you ignore it, so chezmoi run by hand still writes it.
* **Merge both, and save the result in `macelium-state`:** Offered for a file edited on both sides when the edits don't overlap and its last-synced version is in the state repo's git history.

**A file `macelium-state` doesn't have** is shown whole, or as its size if it isn't text. macelium looks for the files in its catalog: [those you added](#files-of-your-own), and the settings files of common tools:

* **Shells and prompts:** zsh, bash, Readline, fish, Starship, Powerlevel10k and Atuin.
* **git and ssh:** `~/.gitconfig`, git's global ignore and attributes files, Tig, lazygit and `~/.ssh/config`.
* **Terminals:** Ghostty, kitty, Alacritty, WezTerm, tmux, Zellij, herdr and the Herdr app.
* **Editors:** Vim, nano, Helix, micro, VS Code, VSCodium, Cursor, Zed's keymap, IdeaVim and `~/.editorconfig`.
* **Coding agents:** The instructions of Claude Code (`~/.claude/CLAUDE.md`), Codex, Gemini CLI and OpenCode, the keybindings of Claude Code and Gemini CLI, and the settings of the dnbg plugins (`~/.config/dnbg-plugins/config.json`).
* **Keyboard and windows:** AeroSpace, yabai, skhd, JankyBorders, Karabiner-Elements and espanso's `default.yml` and `base.yml`.
* **Other command-line tools:** mise, direnv, btop, lazydocker, bat, fd, ripgrep, eza, lsd, Yazi, fastfetch, Cargo, SQLite, psql, IRB and LLDB.

`macelium config catalog` lists every path. The default ones leave out files meant for credentials or for one Mac's state, and whole folders. For each file it finds, `resolve` offers:

* **Add to `macelium-state`:** Commits it. `~/.gitconfig` and the startup files of zsh and bash then load their `.local` files last, such as `~/.zshrc.local`, for what belongs only on this Mac. When the state repo has `git_name` and `git_email`, they replace the `[user]` name and email of the `.gitconfig` it adds, and if yours differ, your own go to `~/.gitconfig.local`, followed by any `[includeIf]` that sets another name or email for a folder. A symlink, a file that other users would get more access to, or a `.gitconfig` whose git name or email can't be kept, can't be added.
* **Add to `macelium-state`, with those lines moved to `~/.zshrc.local`**, or the file's own `.local` file: Offered when lines look like secrets and can all be moved safely. They never enter the state repo.
* **Add to `macelium-state`, including those lines:** The commit's review lists them, and defaults to no. Their fingerprints go into `.gitleaksignore`.
* **Ignore on this Mac:** Stops suggesting it.

What looks like a secret is whatever [betterleaks](https://github.com/betterleaks/betterleaks) finds, a value given to a name with `PASSWORD` in it, a URL with a password, such as `https://me:secret@example.com`, and a git `extraHeader` with an `Authorization:` value. One that is only a variable or a command, such as `$(security find-generic-password …)`, isn't one.

**Skip for now** leaves any item as it is, to show again next time. Whatever goes to `macelium-state` is scanned for secrets, committed and pushed.

None of these choices take effect until you confirm the summary at the end, and any problem found before that stops the run. `setup` asks the same questions as `resolve`, and both then work in this order:

1. **The state repo:** You review one commit, and it is pushed. If you decline it, decline an edit it needs, or the push fails, the run stops with nothing on this Mac changed.
2. **This Mac's records:** What you ignore, and what you keep on this Mac only. If one can't be written, the run stops before it installs or changes anything else, and lists what it didn't run.
3. **This Mac:** Every file, then chezmoi scripts, packages, tools, settings and hooks. A file is written only if it matched the state repo, you agreed to replace it, or this Mac lacks it and it is new to chezmoi, and never if it was edited since. One failure doesn't stop the rest. What failed is listed at the end, with anything not run because it needed that, such as an app's `after-apply` hook when the package of the same name didn't install. The exit status is 1, and the next `resolve` asks about it again.

Before macelium replaces, edits or removes a file in your home folder, it saves a copy on this Mac, in `~/.local/state/macelium/history/<date and time>/files/`, at the same path as in your home folder. That covers dotfiles and folders of them, `Brewfile.local`, `macos.local.sh`, what you ignore, `~/.config/macelium/config`, your mise config, and chezmoi's config when `resolve` regenerates it. A copy is kept only when the file then changed, and the command ends by pointing at `macelium history`, except `config set` and `config unset`, which say what the value was. `macelium history local <path>` lists a file's copies, and `macelium history restore <path>` puts one back. Copies are never committed, and are deleted after 180 days, or the days `macelium config get history-days` shows. They take little space, since a copy is an APFS clone, which takes none until the original changes. The record of what each run changed stays as long, and at least a year. If a copy can't be saved, the file is left as it is and listed as failed. What chezmoi scripts and app hooks change isn't copied, nor is what a tool keeps about its own work, such as chezmoi's state file.

Before the summary, macelium checks that macOS lets your terminal change the apps you chose to have Homebrew take over. If not, grant it App Management, or skip those apps. One question can come after the summary: when this Mac's copy of an app looks like the same version as Homebrew's, `resolve` has Homebrew take it over without asking, and if Homebrew refuses, asks then whether to replace it, ignore it or skip it. Each run's decisions and output are logged to `~/Library/Logs/macelium/resolve.log`.

To undo an Ignore, run `macelium config ignored`, which lists everything this Mac ignores, uncheck what you want shown again, and run `macelium resolve`. Adding a package from this Mac also stops ignoring its tap.

Use `↑` / `↓` and `Enter` (or press a choice's shortcut letter) to navigate prompts, and `Esc` to quit at any time.

### Files of your own

macelium looks for the settings files of common tools. To have it look for another file, such as a script of your own, add it to the catalog:

```bash
macelium config catalog add ~/bin/backup.sh
macelium resolve
```

* **`add`** puts the file's path on a list in your state repo, so every Mac connected to it looks for the file, and stops ignoring the file on this Mac. `resolve` then offers the file as it does any other `macelium-state` doesn't have. Add files one at a time, not a folder. A file outside your home folder can't be added, nor can macelium's own files, which are never shared: the `.local` files it pairs with your shell startup files and `~/.gitconfig`, such as `~/.zshrc.local`, chezmoi's own config, everything in `~/.config/macelium/`, `~/.local/state/macelium/` and `~/Library/Logs/macelium/`, your mise `config.local.toml`, and any file in the state repo's checkout, or in any clone in `~/.local/share/macelium/`, where `setup` puts them. Share a setting of macelium's own with `macelium config set <setting> <value> --state-repo`. A `.local` file of your own can be added. If the state repo has one of macelium's own files, `diff` and `resolve` warn of it and never write it.
* **`remove`** takes a path you added off the list. A file `macelium-state` has keeps syncing. Once it's gone from there too, `resolve` says the file is no longer tracked on each Mac that still has it, and offers to remove it from that Mac or ignore it. Default files can't be removed from the catalog: ignore one in `resolve` instead.

Both commit and push the list alone, scanned for secrets but not shown for review. If the push fails, the commit is undone. With commits that aren't pushed yet, run `macelium resolve` first.

### What `diff` shows

`macelium diff` previews everything `resolve` will ask about — by section (`Files`, `Homebrew`, `macOS settings`, `mise`, `Apps`, and `Guard hooks`) and by the same groups, followed by what is waiting to run, available Homebrew upgrades and the line `resolve` starts with (`1 file differs · 1 Homebrew upgrade.`). Run `macelium resolve` to inspect each item and decide it. Unlike `resolve`, it compares with your state repo's files as they are, including changes you haven't committed.

* **Apps you installed by hand:** The `Homebrew` section lists each app in `/Applications` that you downloaded yourself and Homebrew has a cask for, as `app Example App (cask example-app)`. macelium never deletes one unless you choose to replace it. To match them, macelium fetches Homebrew's [public cask list](https://formulae.brew.sh/api/cask.json), at most once a day, and sends nothing about this Mac. Offline, it uses its last copy, and tries again after an hour.
* **Homebrew packages:** The `Homebrew` section lists each cask, tap and formula that isn't in your `Brewfile` or `Brewfile.local`, however those name it: by an alias, an old name or with its tap. A formula you installed yourself is listed even when another package needs it, and then can't be uninstalled from `resolve`. One that Homebrew installed only as a dependency never is. A line added for a package keeps the options it is installed with, such as `args:`, `link:` and `restart_service:`.
* **App Store apps and VS Code extensions:** The `Homebrew` section also lists each App Store app in `/Applications` and each VS Code extension that isn't in your `Brewfile` or `Brewfile.local`. Extensions are those of the first of `code`, `codium`, `cursor` and `code-insiders` that `brew` finds. Adding an App Store app also adds `brew "mas"`, which Homebrew installs App Store apps with, and installs it if it's missing. macelium never uninstalls an App Store app, and leaves out GarageBand, iMovie, Keynote, Numbers and Pages.
* **One app, however you got it:** An app your `Brewfile` lists as a cask or as an App Store app isn't listed again as new in another form. There are two limits. A cask that installs a `pkg` rather than an app, such as `microsoft-word`, isn't matched to the app it installs. A copy that isn't from the App Store matches a `mas` line only when their names agree. Homebrew installs those entries as usual.
* **macOS settings you changed:** Besides the settings your lists declare, `diff` shows common ones, such as the Dock's and Finder's, that this Mac has at a value other than macOS's default: `Show the path bar in Finder: on (macOS default: off)`. Some, such as key repeat and the Dock's size, have no default macelium can trust, and show whenever this Mac has them set: `Dock size: 36`. Those are settings that macOS was found not to set by itself, so one that is set was most likely chosen by you. In `resolve`, save each in `<repo>`, or in `macos.local.sh` for this Mac only. One whose value has your home folder's path inside it, such as a `file://` URL, can't be saved in `<repo>`, and neither can Finder's "another folder" for new windows when that folder is such a URL. This needs a settings list (`macos.sh`) in the state repo, which `setup` creates. The [catalog](internal/catalog/entries.go) started from [OpenBoot](https://github.com/openbootdotdev/openboot)'s (MIT).

### The drift check's schedule

The background Homebrew service runs on the hour and checks whenever a check is due (every 4 hours by default), finding what `macelium diff` finds. It posts a macOS notification if drift is found, and clears it once a check finds none. If your Mac was asleep during a scheduled check, it runs a single catch-up check on wake.

* **Change the schedule:** Run `macelium config set schedule every 2h` (1–24 hours) or `macelium config set schedule daily 9` (0–23 in local time). Go back with `macelium config unset schedule`.
* **Keep the schedule in your state repo:** Run `macelium config set schedule every 2h --state-repo` (see [Settings in the state repo](#settings-in-the-state-repo)).
* **Notifications:** They come from Macelium, and each replaces the last. A check that finds nothing to tell you removes them; one that came from Script Editor stays until you dismiss it. macOS asks once whether to allow them, at the end of `macelium setup` or your next `macelium resolve`. Until then they come from Script Editor. Turn them on or off in **System Settings > Notifications > Macelium**. While they're off, macelium posts nothing, the log line in `~/Library/Logs/macelium/drift.log` has `notified=off`, and `diff`, `resolve` and `setup` tell you.
* **Your shell's settings:** The service starts with almost none of your environment, so each check first reads it as a new terminal would, by running your login shell (`$SHELL`) once with `-l -i`, and uses what it ends with: variables your profile sets, such as `XDG_CONFIG_HOME`, `MISE_CONFIG_DIR` or `HOMEBREW_*`, apply to the check as they do to `macelium diff`. Your profile runs as it does when a terminal opens, with no input, so anything it prints is ignored, and one that takes more than 10 seconds or fails leaves the check with the service's environment and a `shell_env=error` line in `~/Library/Logs/macelium/drift.log` saying why. If your profile reads a file in `~/Documents`, `~/Desktop` or `~/Downloads`, macOS may ask whether macelium can open it.
* **Test the notifications:** Run `macelium scheduled-check --now`. It checks whether or not one is due, as the service does, and leaves the schedule where it was.
* **While macelium runs:** A check that comes due while another `macelium` command runs is skipped without a notification and stays due, so the next hour's runs it.
* **Offline behavior:** If `git fetch` fails while offline, macelium logs the error to `~/Library/Logs/macelium/drift.log` without firing or clearing a notification. If nothing else failed, the check doesn't count as done, so macelium checks again at the next hour. Once fetches have failed for a day without a break, as with an expired credential or a remote that's gone, the check notifies you that it couldn't fetch the state repo, and goes back to the schedule. More than a day with the Mac shut or asleep, before macelium has told you, starts that day again.

---

## Inside the state repo

A state repo is a standard git repository. Only `macelium.conf` is required; everything else is optional and skipped if missing (see [`example/`](example/) for a complete setup).

```text
macelium.conf        Manifest configuring paths and contract version
Brewfile             Homebrew formulas, casks, and services
macos.sh             Declarative macOS defaults and hotkeys
.macelium-catalog    The files you added to the catalog
apps/<app>/          Per-app hooks, file watches, manual steps, and drift scripts
<chezmoi source>     Your dotfiles (managed via chezmoi; optional .chezmoiroot)
README.md            What the repo is, for you (kept current until you edit it)
macelium-flow-*.png  README.md's flow diagrams (kept current with it)
AGENTS.md, CLAUDE.md Instructions for coding agents (yours to change)
.macelium/           macelium's guides to the repo, for people and for agents
```

### macelium's own files

`.macelium/README.md` and `.macelium/AGENTS.md` are macelium's guides to the state repo, for you and for coding agents. They belong to macelium, not to you: `setup`, `diff`, `resolve` and the drift check bring them up to the macelium that runs it, committing and pushing them alone, scanned for secrets, with no question, when their text changes. A release that leaves their text alone changes nothing. Edits to them are replaced. A failure to push is a warning and stops nothing, and the commit is undone; the next run tries again. A build that isn't a release, or a `.macelium/` that a newer macelium wrote, leaves them as they are, and so does a checkout with commits never pushed, newer commits not pulled, changes to `.macelium/` never committed, or anything staged.

`AGENTS.md` and `CLAUDE.md` are yours. `setup` writes them in a new state repo, and the first of those commands to write `.macelium/` in an existing one adds any of them it lacks. macelium never writes them again, so you can rewrite or delete them. `AGENTS.md` sends agents to `.macelium/AGENTS.md` first, with your own instructions below, and `CLAUDE.md` imports `AGENTS.md` for Claude Code.

`README.md` and the flow diagrams it shows are macelium's until you edit the README. `setup` writes them in a new state repo, and macelium keeps them current as it keeps `.macelium/`: a missing README is restored, and a README whose hidden hash still matches its own text is brought up to date with its diagrams. If you edit the README, or it came from an earlier macelium and has no hash, macelium leaves the README and its diagrams alone; delete the README to have macelium write the current one. In a state repo with no `.chezmoiroot`, whose own folder is chezmoi's source, macelium doesn't write them, since chezmoi would copy them to your home folder.

### Shared values and local ones

* **Shared across Macs:** Values every Mac shares — such as your git identity (`git_name` and `git_email`) — live in `home/.chezmoidata.toml` (populated by `macelium setup`). They are the author of macelium's commits to the state repo, and the name and email of the `~/.gitconfig` that `resolve` adds. That `.gitconfig` gets them once, when it's added, so changing them later means editing it too.
* **Local dotfile lines:** Keep work identities or machine-specific shell tweaks out of git in a `.local` file, such as `~/.gitconfig.local` or `~/.zshrc.local`. `~/.gitconfig` has one, and so does each startup file of zsh (`.zshenv`, `.zprofile`, `.zshrc`, `.zlogin`, `.zlogout`) and bash (`.bashrc`, `.bash_profile`, `.bash_login`, `.profile`, `.bash_logout`). Adding one of these files to the state repo with `resolve` makes it load its `.local` file.
* **This Mac only:** Packages and settings unique to one machine live under `~/.config/macelium/` and never enter the state repo: `Brewfile.local` adds packages, `macos.local.sh` gives settings this Mac's own values, and `ignored` lists what macelium ignores on this Mac (see [Configuration reference](#configuration-reference)).

### Settings in the state repo

`macelium config set <setting> <value> --state-repo` writes a setting to `macelium.conf`, then commits and pushes it, so a Mac set up from the state repo takes it. `macelium config unset <setting> --state-repo` removes it from there. A Mac's own value, set with `macelium config set <setting> <value>`, overrides the state repo's on that Mac. `macelium config` shows each setting's current value, and its value on this Mac, in the state repo and by default. The first setting written to `macelium.conf` raises its contract to 2, so a Mac with an older macelium asks to upgrade.

### Secret scanning and guard hooks

* **Every write is scanned:** macelium scans with [betterleaks](https://github.com/betterleaks/betterleaks), which it has built in, before every commit and push, blocking the operation if a secret is found. Move real secrets to a `.local` file, such as `~/.zshrc.local` or `~/.gitconfig.local`, or add false positives to `.gitleaksignore`, a fingerprint a line as gitleaks writes them (`file:rule:line`), or mark the line with a `betterleaks:allow` or `gitleaks:allow` comment. The scan reads the `.gitleaksignore` the commit holds, and the review shows a change to it.
* **Manual commits are scanned too:** `setup` installs `pre-commit` and `pre-push` guard hooks in your local clone (preserving existing hooks as `.local` so they run first), which run `macelium` to scan. `macelium diff` reports a hook that is missing or changed, and `resolve` reinstalls it, asking first if you edited or replaced it. With `core.hooksPath` set in your global or system git config, macelium installs no hooks.
* **Never commit secrets:** Even in a private repo, secrets propagate to every machine and backup. Resolve secrets at runtime via a password manager or macOS Keychain — never inside a `chezmoi` template, where non-interactive background checks will hang or fail.

## Configuration reference

<details>
<summary><strong><code>macelium.conf</code> (Manifest)</strong></summary>

`macelium.conf` is a line-by-line manifest with `#` comments. Paths are relative to the repo root.

| Declaration | Default | Description |
| :--- | :--- | :--- |
| `contract <n>` | *Required* | Schema version, `1` or `2`; exits early if macelium needs an upgrade. |
| `brewfile <path>` | `Brewfile` | Path to your Brewfile. |
| `settings <path>` | `macos.sh` | Path to your macOS settings list. |
| `apps <dir>` | `apps` | Directory containing per-app hooks and notes. |
| `init_notes <path>` | *None* | Notes printed by `setup` before `chezmoi init` prompts run. |
| `<setting> <value>` | *None* | From contract 2, a setting, such as `history-days 90`, as `macelium config set --state-repo` writes it. A Mac's own value overrides it. |

```sh
contract 1
init_notes init-notes.txt
```
</details>

<details>
<summary><strong><code>.macelium-catalog</code> (Files you added to the catalog)</strong></summary>

Written by `macelium config catalog add` and `remove`: don't edit it by hand. It is always at the repo's root, and chezmoi never copies it to a Mac. It has a line per path, `added ~/bin/backup.sh` or `removed ~/.config/old/config`. A removed path stays in it, so that your other Macs can tell their copies are left over.

A line macelium can't read makes `diff` exit 1, and stops `resolve`, `setup` and `macelium config catalog`.
</details>

<details>
<summary><strong><code>macos.sh</code> (Settings list)</strong></summary>

Declarative macOS settings, one per line (`\` supported for line continuation). Unknown directives abort execution before anything runs.

* `setting [--current-host] <domain> <key> <type> <value>...` — Sets a `defaults` key (`-g` for global). Types: `bool`, `int`, `float`, `string`, `array`, or `unordered-array` (compared as a set). A leading, unquoted `~` in a value is each Mac's own home folder, and is how macelium writes one.
* `disabled_hotkey <id> <character> <key code> <modifiers>` — Disables a `com.apple.symbolichotkeys` entry while preserving its key combination.
* `restart_on_change <domain> <app>` — App to restart after modifying `<domain>` (defaults to restarting Dock, Finder, SystemUIServer, and ControlCenter).
* `sandboxed_app <domain> <app>` — Manages preferences in `~/Library/Containers/<domain>` (requires Full Disk Access; quits and reopens the app if running).
* `touch_id_sudo` — Enables Touch ID for `sudo` in `/etc/pam.d/sudo_local` when Touch ID is enrolled: `diff`, `resolve` and `setup` list it under macOS settings while it is off.
</details>

<details>
<summary><strong><code>~/.config/macelium/</code> (This Mac's own files)</strong></summary>

Files on one Mac that change what the state repo declares for it alone. They are never committed.

* `Brewfile.local` — A Brewfile of this Mac's own packages, checked and installed after the state repo's `Brewfile` (and only when the state repo has one).
* `ignored` — What macelium ignores on this Mac, whatever the state repo, `Brewfile.local` or `macos.local.sh` lists: a line each, its key, a tab, and a name, which a line you write by hand can leave out. `resolve` writes it, and `macelium config ignored` lists it, with the tools in `disable_tools` of mise's `config.local.toml`, and removes what you uncheck. The keys:
  * `brew:wget`, `cask:iterm2`, `tap:me/tap`, `mas:Xcode`, `vscode:me.extension` — A `Brewfile` entry, by its word and name. It is neither reported nor installed, upgraded or removed. Only an entry on a line of its own can be left out; while the `Brewfile` lists it in another form, such as a loop, `diff` exits 1, naming it.
  * `macos:com.apple.dock:autohide` — A macOS setting, by its domain and key. `macos:currentHost:<domain>:<key>` is a `--current-host` one, `macos:com.apple.symbolichotkeys:AppleSymbolicHotKeys:64` the hotkey `64`, and `macos:touch_id_sudo` Touch ID for `sudo`. It is neither compared nor written.
  * `file:.zshrc` — A dotfile, by its path from your home folder. It is neither compared nor written by macelium, though chezmoi run by hand still writes it.
  * `app:com.example.app` — A copy of an app that Homebrew doesn't manage, by its bundle ID. Its cask and App Store entries are left out too. It has no effect while an installed cask provides the app. Once the app is gone, it still covers an entry that its bundle ID or name matches.
  * `app-item:example:color` — What the `check` script of the state repo's app `example` reports under the key `color`. It is not reported. The app's `after-apply` hook still runs, with the app's ignored keys in `MACELIUM_IGNORED`, and should not touch them; macelium doesn't enforce it.

  While this Mac has an ignored app, a listed cask that Homebrew can't describe, such as one from a tap this Mac doesn't have, can't be installed from `resolve`, since it could take over that app. `brew info --cask <cask>` says why.

  A state repo script or app hook that runs `brew bundle` itself can still install an ignored VS Code extension, since Homebrew can't be told to skip one.

  A line macelium can't read makes `diff` exit 1, and stops `resolve` and `setup` before they change anything.
* `macos.local.sh` — This Mac's settings list, read after `macos.sh` by `diff` and `resolve`. It takes every `macos.sh` declaration, and the last declaration of a setting wins; `restart_on_change` and `sandboxed_app` from both lists combine, and `touch_id_sudo` in either turns it on.

```sh
# ~/.config/macelium/macos.local.sh
setting -g KeyRepeat int 1
```
</details>

<details>
<summary><strong><code>apps/&lt;app&gt;/</code> (App hooks & manual steps)</strong></summary>

Each app folder can include the files below, each optional. The scripts run with bash: `check`, `adopt-local` and `drop-local` from the state repo's root, `adopt` from the change set's root, and `after-apply` from wherever macelium was run, so it should find its own files from its own path, as the example's do with `${BASH_SOURCE[0]}`. A macelium older than 0.18.0 ignores all but the first three.
* `after-apply` — Idempotent bash script run after `resolve`, and re-run whenever the hook or any watched file changes. Failures are logged without blocking other hooks. It is also the restore of the app's own items. `MACELIUM_IGNORED` has the keys of the app's items that this Mac ignores, a line each, or is empty: don't touch those, as the example's does.
* `watches` — git pathspecs (one per line, relative to repo root) whose matching files trigger `after-apply` when modified.
* `manual-steps` — Checklist items printed at the end of `macelium setup`.
* `check` — Reports the app's own drift, read-only, with nothing on stdin and 30 seconds to finish, the background checks included. It exits 0 when nothing differs, or 2 having printed one item per line, `<key>\t<summary>`, or `<key>\t<summary>\t<current>\t<shared>\t<local>` to show the item's value on this Mac, in the state repo and saved for this Mac only, an empty field being a value the app does not have. Any other exit, a timeout, a line of neither shape, or a key printed twice is a failed `hooks` check naming the app, which stops `resolve` and `setup`. So when its app, or a tool it needs, is missing, as on a new Mac, `check` should report nothing and exit 0. Its items are listed under "Apps" and counted under `hooks=`.
* `adopt <key>` — Writes this Mac's value of the item into the state repo. It runs from the root of the change set, with `MACELIUM_REPO` naming it; every file it changed is committed, so an adoption for all Macs that includes an app's item needs a checkout with no uncommitted changes. If it fails, nothing is committed.
* `adopt-local <key>` — Writes this Mac's value into files on this Mac only. It appends the path of each file it wrote, a line each, absolute or starting `~/`, to the file `MACELIUM_WRITTEN` names, and `resolve` lists them with the other files it wrote on this Mac only, even when the script then fails. A macelium older than 0.33.0 sets no `MACELIUM_WRITTEN`.
* `drop-local <key>` — Removes this Mac's own value of an item whose `check` line reports one, writing files on this Mac only, and appends the paths of the files it wrote or removed to `MACELIUM_WRITTEN` as `adopt-local` does. Without it, such an item can neither update the state repo from this Mac nor update this Mac from the state repo.
* `targets` — Dotfile targets, one per line (`~/…`, or a path from the home directory), that the app adopts for, read only when the app has an `adopt`. A target `chezmoi status` reports is the app's item, keyed by the line as written, which is the key its `adopt` gets and its `check` can report values for. A target two apps list is the first app's, by name.
</details>

<details>
<summary><strong>Under the hood (Chezmoi & Brewfile internals)</strong></summary>

* **Chezmoi `sourceDir`:** macelium locates your state repo via `chezmoi source-path`. Your repo's config template sets `sourceDir = {{ .chezmoi.workingTree | quote }}`, so chezmoi's source is the checkout `setup` connected this Mac to. `setup` stops if the template doesn't set it and chezmoi's config names another source.
* **Brewfile service line:** A new state repo's `Brewfile` has `brew "dbaggott/tap/macelium", trusted: true, restart_service: :always`. `trusted: true` allows third-party tap execution, and `:always` avoids `brew bundle` errors when reloading an already-running background drift-check service.
</details>

<details>
<summary>Development & Releasing</summary>

### Development

macelium builds on macOS with the Go version pinned in [`.tool-versions`](.tool-versions). With mise activated in your shell, it switches Go automatically when you enter the checkout; in a shell where it isn't (agent shells and scripts don't run mise's prompt hook), prefix `go` and `make` with `mise exec --`.

| Command | What it runs |
| :--- | :--- |
| `make gotest` | The Go tests: `go test -race -cover -tags harness ./...`. Some run the real `chezmoi`, so it must be on `PATH`. |
| `make shelltest` | Builds `macelium` and the test build (`make harness`), then runs every shell test in `tests/`; some use the real `chezmoi` and `mise`. |
| `make test` | `gotest`, then `shelltest`. |
| `tests/run.sh [<name pattern>]` | Only the shell tests whose name contains the pattern, such as `tests/run.sh diff`; builds first if needed. |
| `tests/run.sh --shard=<k>/<n>` | One share of the shell tests, as CI splits them into two jobs. |
| `make lint` | `golangci-lint` with and without the `harness` build tag, then checks `gofmt`; `make fmt` fixes formatting. |
| `make notifier` | Builds `Macelium.app`. `.github/verify-notifier.sh notifier/.build/Macelium.app` checks its signature, architectures and notification status. |
| `.github/check.sh [<range>]` | Every check CI runs locally except the end-to-end jobs: static checks (`.github/static.sh`: gitleaks over `<range>`, Go version pin, release-script tests, changelog check, shellcheck, lint), Go tests, `Macelium.app` build and checks, and shell tests. It needs `gitleaks`, `shellcheck`, `golangci-lint` and `jq` on `PATH`, and exits 2 naming any that is missing. |

`e2e-bootstrap` and `e2e-install` run only in CI, since they run `install.sh` and `setup` against this Mac. `make build` builds `./macelium` and `make clean` removes build output.

### Releasing

A PR that changes what users get adds a changelog fragment ([`changelog.d/README.md`](changelog.d/README.md)). After it merges to `main` and CI passes on its code, on the PR itself or else on `main`, the `release-pr` workflow takes the next `VERSION`, folds the fragments into [`CHANGELOG.md`](CHANGELOG.md), and opens a release PR that merges itself once its checks pass. That merge is the release: CI tags `v<VERSION>`, GoReleaser builds the macOS binaries and publishes the GitHub Release, its notes the version's `CHANGELOG.md` section, and the workflow updates the Homebrew tap formula. If another PR merges first, that release PR is closed and the run the second merge starts releases both.

If a release doesn't go out, its fragments stay on `main` and the next merge releases them; `gh workflow run release-pr.yml` releases them now, and the comment at the top of [`.github/workflows/release.yml`](.github/workflows/release.yml) says how to finish a release that failed partway.

</details>
