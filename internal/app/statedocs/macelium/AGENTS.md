> Written by macelium {{version}}, which keeps this file up to date, so edits to it are replaced. The owner's own instructions belong in [`../AGENTS.md`](../AGENTS.md).

# Working in a macelium state repo

This repo is a [macelium](https://github.com/dbaggott/macelium/blob/v{{version}}/README.md) state repo: the setup the user's machines share, which macelium keeps each machine in line with. Its Homebrew packages and apps, macOS settings, dotfiles, global `mise` tools and the settings of some apps are all here.

The user decides what goes into this repo, and macelium makes the change: `macelium resolve` shows each way a machine and this repo differ, and the user chooses what to keep, for every machine or for this one only. Your job is to help them get the change made on their machine, and leave the deciding and the committing to that.

## How to help

- **Make the change on the machine, not in this repo.** Edit `~/.zshrc`, not its copy here; install a package with `brew install`; add a macOS setting the way the next section says. Then tell the user to run `macelium resolve`, which offers to add the change here for every machine, or to keep it on this machine only.
- **Never run `chezmoi add`, `chezmoi apply`, `chezmoi edit` or `chezmoi re-add`.** macelium uses chezmoi underneath, and decides what it writes and when. Running it by hand writes files past the user's decisions, and past the copies macelium saves before it replaces a file.
- **Never run `macelium resolve` or `macelium setup` yourself.** They are interactive, and they are the user's decisions. Ask the user to run them.
- **`macelium diff` is safe to run.** It shows how this machine differs from this repo, as `resolve` will ask about it, and changes nothing of the user's. It compares with this repo's files as they are, uncommitted changes included, so it is how to check an edit before the user commits it.
- **Don't commit or push unless the user asks.** `resolve` commits and pushes with the user's review, scanned for secrets. If the user has you edit a file here, `resolve` shows the uncommitted change and offers to commit it.
- **Never bypass the guard hooks**, with `--no-verify` or otherwise. The `pre-commit` and `pre-push` hooks scan for secrets. If one blocks a commit, move the secret out (below), or ask the user whether a finding is a false positive.
- **Secrets never go in this repo**, even when it is private: it reaches every machine and every backup. They go in a `.local` file, such as `~/.zshrc.local`, or in the macOS Keychain or a password manager, read at runtime. Never inside a chezmoi template, where the background check would hang or fail on it.
- **Leave `.macelium/` alone.** macelium rewrites it.

## Shared, or this machine only

What is in this repo goes to every machine. When the user wants something on one machine only, it goes on that machine, never here:

| What | For every machine | For this machine only |
|---|---|---|
| Homebrew packages and apps | `Brewfile` | `~/.config/macelium/Brewfile.local` |
| macOS settings | `macos.sh` | `~/.config/macelium/macos.local.sh` |
| Dotfile lines | the dotfile, such as `~/.zshrc` | its `.local` file, such as `~/.zshrc.local` or `~/.gitconfig.local` |
| `mise` tools | `config.toml` in mise's config folder (`~/.config/mise` by default) | `config.local.toml` in that folder |
| macelium's settings | `macelium config set <setting> <value> --state-repo` | `macelium config set <setting> <value>` |

`resolve` asks which the user wants for each difference, and moves the value for them, so the choice is usually the user's to make there, not yours to make in a file. What the user chose to ignore on a machine is in `~/.config/macelium/ignored`; `macelium config ignored` undoes it.

## Where things are

| Path | What it holds |
|---|---|
| `macelium.conf` | The manifest: which contract this repo is written in, and settings every machine shares. Don't change `contract`. |
| `Brewfile` | Homebrew formulas, casks, taps, App Store apps and VS Code extensions. |
| `macos.sh` | macOS settings, a declaration a line. |
| the folder `.chezmoiroot` names (`home/` in a repo macelium created), or the repo itself without one | The dotfiles, as chezmoi's source: `dot_zshrc` is `~/.zshrc`. `.chezmoidata.toml` there holds `git_name` and `git_email`. |
| `apps/<app>/` | An app's hooks, checks and manual steps (below). |
| `.macelium-catalog` | Files the user added for macelium to look for. Written by `macelium config catalog`; don't edit it. |
| `.gitleaksignore` | Fingerprints of secret-scan findings the user accepted. |
| `.macelium/` | macelium's own files. |

This repo's checkout is on the machine, by default in `~/.local/share/macelium/<repo>`. Each run is logged in `~/Library/Logs/macelium/`, and macelium saves a copy of each file in the home folder before it replaces it, which `macelium history` lists and restores.

## Making changes

- **A macOS setting.** `macelium diff` shows the common ones the user changed, and `resolve` offers to save them. For any other, add a `setting` line to `macos.sh`, or to `macos.local.sh` for this machine only. The [settings list's format](https://github.com/dbaggott/macelium/blob/v{{version}}/README.md#configuration-reference) says how to write one.
- **A file macelium doesn't look for yet**, such as a script of the user's own. Have the user run `macelium config catalog add <path>`, then `macelium resolve`, which offers to add it.
- **A step the user has to do by hand on a new machine**, such as signing in to an app. Add it to `apps/<app>/manual-steps`, a line each: `macelium setup` lists them when it finishes.
- **An app's own settings**, which a dotfile or a macOS setting doesn't cover. An app's folder in `apps/` can hold scripts that macelium runs:
  - `after-apply` runs after `resolve` changes the machine, and again whenever it or a file `watches` names changes. It is how an app's settings are applied, and should be safe to run more than once.
  - `check` reports how the app differs from this repo, without changing anything, so `diff` and `resolve` can list it.
  - `adopt` saves this machine's value of an item into this repo, and `adopt-local` and `drop-local` save or remove it on this machine only.
  - `targets` lists dotfiles the app's `adopt` saves itself.

  [The app folder's reference](https://github.com/dbaggott/macelium/blob/v{{version}}/README.md#configuration-reference) says what each is given and must print.

## More

[macelium's README](https://github.com/dbaggott/macelium/blob/v{{version}}/README.md), for the version that wrote this, covers every command, choice and file format. `macelium help` lists the commands, and `macelium help <command>` explains one.
