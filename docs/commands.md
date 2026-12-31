# Commands

| Command | What it does |
| :--- | :--- |
| `macelium setup` | Finds your state repo or creates one, connects this machine to it, then does what `resolve` does. Pass `<owner>/<repo>` or a git URL to skip the questions about where the state repo is, and a `<path>` after it for where its clone is or goes. |
| `macelium diff` | Shows how this machine differs from your state repo without changing anything of yours. |
| `macelium resolve` | Walks through drift one section at a time, one group at a time, so you can update this machine, adopt changes into the state repo for all machines, keep something on this machine only, ignore it, or skip it (see [Triage in `resolve`](resolve.md#triage-in-resolve)). |
| `macelium config [get\|set\|unset] …` | Shows macelium's settings (`schedule` and `history-days`) in a table: the current value, and its value on this machine, in the state repo and by default. Then what the catalog adds and this machine ignores, and where macelium keeps things. `macelium config set <setting> <value>` sets one on this machine, in `~/.config/macelium/config`, and `macelium config unset <setting>` removes it from there. With `--state-repo`, either changes your state repo's `macelium.conf` instead (see [Settings in the state repo](state-repo.md#settings-in-the-state-repo)). `macelium config get <setting>` shows one. `macelium config ignored` shows what this machine ignores, and undoes it. |
| `macelium config catalog [add <path>\|remove <path>\|os <path> macos\|linux\|both]` | Lists the files macelium looks for: the default ones, and those you added. `add` and `remove` change your part of that list, in the state repo (see [Files of your own](resolve.md#files-of-your-own)). `os` says which OS a file or script in the state repo is for, on every machine. |
| `macelium history` | On a terminal, lists the changes macelium made to files in your home folder on this machine, newest first. Choose one to see what restoring the file would change in it as it is now, then restore it, or delete the copy. Files are shown as they are, secrets included. With no terminal, prints its help. |
| `macelium history local [<path>]` | Lists the runs that applied changes, or changed files in your home folder, on this machine, newest first, and which files each changed, naming them when printed to a terminal. A run that only changed packages or settings says `no files changed`, and one that was cut off says `interrupted`. With a path, lists each run that changed that file, who decided it, and whether a copy of it is kept. |
| `macelium history restore <path> [<run>]` | Puts back a saved copy of a file, from the run you name or the newest one with a copy that wasn't itself a restore. It saves what is there first, so a restore can be undone too. It changes this machine only. |
| `macelium history forget [<path> [<run>]\|--all] [--yes]` | Deletes saved copies, for good. With no path, scans them all for what look like secrets, lists what it finds with the secrets masked, and on a terminal asks which copies to delete. A scan can miss a secret, so with a path it deletes the copies of that file or folder, and of anything in it, from the run you name or from every run, and with `--all` every copy. It asks first, unless given `--yes`. A folder's copy is deleted only whole. Your files and the record of what each run changed stay as they are. |

**On Linux:** The commands are the same, for dotfiles alone. New shells print a line when the machine has drifted (see [macelium on Linux](linux.md)).

**One at a time:** The commands that fetch or change anything (`setup`, `diff`, `resolve`, `config set`, `config unset`, `config ignored`, `config catalog add`, `remove` and `os`, `history` on a terminal, `history restore` and `history forget`) run one at a time on a machine. One started while another runs waits for it on a terminal, saying which it is waiting for. With no terminal, as in a script, it exits 75 instead, naming the one running. A macelium that the running one started, as from a hook, stops at once. A run that crashes or is killed holds nothing back.

**Exit statuses:** `diff` exits 0 when this machine matches the state repo, 2 when something differs, and 1 when a check failed or the run stopped once it had started comparing. Any command exits 3, "did not start", when it stops before reading or writing this machine's own files, as when they are written for a newer macelium. `setup`, `diff` and `resolve` also exit 3 when they stop before connecting to the state repo, whether macelium refused, as with no state repo found, or you chose Exit, as at an upgrade offer. A command that finds another macelium running when there's no terminal exits 75.

> **Tip:** Your local state repo clone is in `~/.local/share/macelium/<repo>` by default.

## How `setup` finds your state repo

When run without arguments, `macelium setup` looks for an existing state repo in this order:
1. The state repo this machine is already set up from, if any.
2. The clone you run it in, or one directly inside `~/.local/share/macelium`, `~/Developer`, `~/git`, `~/src`, `~/code`, `~/Projects`, or `~`.
3. A remote repository named `<you>/macelium-state` on GitHub (or another git host you specify).
4. If none exists, it creates one, or uses an empty repo you have.

## What a new state repo starts with

`setup` asks who can read the repo, and for your git name and email. It then commits and pushes `macelium.conf`, a `Brewfile` that lists only macelium, an empty `macos.sh`, the chezmoi files that hold your name and email, and a `README.md` with its flow diagrams, `AGENTS.md` and `CLAUDE.md` that say what the repo is, to you and to a coding agent you open it with (see [macelium's own files](state-repo.md#maceliums-own-files)). That commit is scanned for secrets, but not shown for review, since it holds nothing else of yours but this machine's name.

Next it connects this machine, starts the drift check, and asks about your packages, apps, extensions, settings and dotfiles as `resolve` does (see [Triage in `resolve`](resolve.md#triage-in-resolve)). If you quit partway, run `macelium resolve` to go on. If `setup` stops before the push, run it again: it finds the new repo on this machine and pushes it, showing it for review first if you have changed it.

## State repo push requirements

`setup` and `resolve` need a network connection, and a state repo this machine can push to. To set up from a repo you can only read, fork or copy it first.

macelium pushes commits directly to your state repo's branch rather than opening pull requests. Both commands check first that git can push, with a dry run that creates nothing: `resolve` as it fetches, and `setup` before it connects this machine, offering to sign in to GitHub if that is what's missing. On GitHub, they also check that the repo isn't archived, or protected by rules requiring pull requests, status checks, or signed commits, as `setup` does before it uses an existing empty repo, or right after creating a new one. If a check fails, macelium stops and says how to fix it.

If a push still fails, your commit is kept. The next `resolve` or `setup` offers to push it, on top of any newer commits, or to undo it. Only commits macelium made of its own changes can be undone, and each ends with a `Macelium-Mac:` line naming the machine it came from. The commit of changes you made by hand has no such line (see [Changes never committed](#changes-never-committed)).

## Changes never committed

`resolve` and `setup` work from what is committed in your state repo's checkout, so this machine never picks up something your other machines can't see. If you have changed files there and not committed them, they show those changes first, before any other question, with the diff of each file, staged or not, and each new file:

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

To try an edit, such as to your `Brewfile`, before committing it, run `macelium diff`, which compares this machine with the files as they are.
