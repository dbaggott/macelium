# Inside the state repo

A state repo is a standard git repository. Only `macelium.conf` is required; everything else is optional and skipped if missing (see [`example/`](../example/) for a complete setup).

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

## macelium's own files

`.macelium/README.md` and `.macelium/AGENTS.md` are macelium's guides to the state repo, for you and for coding agents. They belong to macelium, not to you: `setup`, `diff`, `resolve` and the drift check bring them up to the macelium that runs it, committing and pushing them alone, scanned for secrets, with no question, when their text changes. These commits are never signed, even if your git signs every commit, so that the drift check never waits for you to approve a signature. A remote that accepts only signed commits refuses them, so there the guides stay as they are. A release that leaves their text alone changes nothing. Edits to them are replaced. A failure to push is a warning and stops nothing, and the commit is undone; the next run tries again. A build that isn't a release, or a `.macelium/` that a newer macelium wrote, leaves them as they are, and so does a checkout with commits never pushed, newer commits not pulled, changes to `.macelium/` never committed, or anything staged.

`AGENTS.md` and `CLAUDE.md` are yours. `setup` writes them in a new state repo, and the first of those commands to write `.macelium/` in an existing one adds any of them it lacks. macelium never writes them again, so you can rewrite or delete them. `AGENTS.md` sends agents to `.macelium/AGENTS.md` first, with your own instructions below, and `CLAUDE.md` imports `AGENTS.md` for Claude Code.

`README.md` and the flow diagrams it shows are macelium's until you edit the README. `setup` writes them in a new state repo, and macelium keeps them current as it keeps `.macelium/`: a missing README is restored, and a README whose hidden hash still matches its own text is brought up to date with its diagrams. If you edit the README, or it came from an earlier macelium and has no hash, macelium leaves the README and its diagrams alone; delete the README to have macelium write the current one. In a state repo with no `.chezmoiroot`, whose own folder is chezmoi's source, macelium doesn't write them, since chezmoi would copy them to your home folder.

## Shared values and local ones

* **Shared across machines:** Values every machine shares — such as your git identity (`git_name` and `git_email`) — live in `home/.chezmoidata.toml` (populated by `macelium setup`). They are the author of macelium's commits to the state repo, and the name and email of the `~/.gitconfig` that `resolve` adds. That `.gitconfig` gets them once, when it's added, so changing them later means editing it too.
* **Local dotfile lines:** Keep work identities or machine-specific shell tweaks out of git in a `.local` file, such as `~/.gitconfig.local` or `~/.zshrc.local`. `~/.gitconfig` has one, and so does each startup file of zsh (`.zshenv`, `.zprofile`, `.zshrc`, `.zlogin`, `.zlogout`) and bash (`.bashrc`, `.bash_profile`, `.bash_login`, `.profile`, `.bash_logout`). Adding one of these files to the state repo with `resolve` makes it load its `.local` file.
* **This machine only:** Packages and settings unique to one machine live under `~/.config/macelium/` and never enter the state repo: `Brewfile.local` adds packages, `macos.local.sh` gives settings this machine's own values, and `ignored` lists what macelium ignores on this machine (see [Configuration reference](configuration.md)).

## One file in two places

Some apps read the same settings from a different folder on each OS. VS Code's are in `~/Library/Application Support/Code/User/` on a Mac and in `~/.config/Code/User/` on Linux. To keep one copy, keep the file at its Linux place on every machine, and on Macs put a link to it at the other place. macelium leaves everything in `~/Library` off Linux, so the link reaches only Macs.

Set it up once, on a Mac where `macelium diff` finds no changes. Finish these steps before you run `resolve`, which would otherwise offer to replace the link with a regular file:

```bash
app=~/"Library/Application Support/Code/User/settings.json"
shared=~/.config/Code/User/settings.json
mkdir -p "$(dirname "$shared")"
mv "$app" "$shared"
ln -s "$shared" "$app"
chezmoi add --template-symlinks "$shared" "$app"
```

If the state repo already has the file at its Linux place, get it onto this Mac first: if you marked it for Linux only, run `macelium config catalog os ~/.config/Code/User/settings.json both`, then run `macelium resolve`. Copy anything you want to keep from the Mac's own file into it, and use `rm "$app"` in place of the `mv`.

Then commit and push the state repo, and run `macelium resolve` on your other machines. On another Mac, choose **Update this Mac from `macelium-state`** for the `~/Library` file, which puts the link there. Its own file is saved first: `macelium history local` lists the copy.

From then on, an edit on any machine shows as a change to the file in `~/.config`. This needs an app that saves through a link, as VS Code does. If an app replaces the link with a file of its own, `diff` lists the `~/Library` path, and updating it from `macelium-state` puts the link back.

## Settings in the state repo

`macelium config set <setting> <value> --state-repo` writes a setting to `macelium.conf`, then commits and pushes it, so a machine set up from the state repo takes it. `macelium config unset <setting> --state-repo` removes it from there. A machine's own value, set with `macelium config set <setting> <value>`, overrides the state repo's on that machine. `macelium config` shows each setting's current value, and its value on this machine, in the state repo and by default. The first setting written to `macelium.conf` raises its contract to 2, so a machine with an older macelium asks to upgrade.

## Secret scanning and guard hooks

* **Every write is scanned:** macelium scans with [betterleaks](https://github.com/betterleaks/betterleaks), which it has built in, before every commit and push, blocking the operation if a secret is found. Move real secrets to a `.local` file, such as `~/.zshrc.local` or `~/.gitconfig.local`, or add false positives to `.gitleaksignore`, a fingerprint a line as gitleaks writes them (`file:rule:line`), or mark the line with a `betterleaks:allow` or `gitleaks:allow` comment. The scan reads the `.gitleaksignore` the commit holds, and the review shows a change to it.
* **Manual commits are scanned too:** `setup` installs `pre-commit` and `pre-push` guard hooks in your local clone (preserving existing hooks as `.local` so they run first), which run `macelium` to scan. `macelium diff` reports a hook that is missing or changed, and `resolve` reinstalls it, asking first if you edited or replaced it. With `core.hooksPath` set in your global or system git config, macelium installs no hooks.
* **Never commit secrets:** Even in a private repo, secrets propagate to every machine and backup. Resolve secrets at runtime via a password manager or macOS Keychain — never inside a `chezmoi` template, where non-interactive background checks will hang or fail.
