> **ma·ce·li·um** | `/mækˈsiːliəm/` (*mac-SEAL-ium*)  
> *noun*  
> Stupidly simple macOS environment management.

## Why Macelium?

* **Change your Mac normally:** Make changes as you always do. Scheduled checks catch drift and guide you through updating your repo.
* **Onboard the Mac you have:** Captures your current state instead of assuming you're starting from scratch.
* **More than dotfiles:** Keep Homebrew packages, macOS settings, global `mise` tools, and per-app settings in sync alongside your dotfiles.
* **Built for multiple Macs:** Share one repo across machines while keeping machine-specific overrides out of git.
* **Zero lock-in:** Your state lives in a plain git repo backed by `chezmoi` and a `Brewfile`. If you uninstall Macelium, your repo still works on its own.

## Install

Set up a new Mac or onboard your current one with a single command—it walks you through the rest:

**Without Homebrew:**
```bash
curl -fsSL https://github.com/dbaggott/macelium/releases/latest/download/install.sh | bash
```

**With Homebrew:**
```bash
brew install dbaggott/tap/macelium && macelium setup
```

## How it works

1. **Onboard (once):** Captures your Mac's setup into a personal Git state repository, scanning for secrets via [gitleaks](https://github.com/gitleaks/gitleaks) prior to pushing.
2. **Watch & sync (ongoing):** Schedules a Homebrew service to watch for drift and notifies you when your Mac and state repo diverge, allowing you to resolve the differences. It checks every 4 hours by default, or on the schedule `macelium config schedule` sets for this Mac, and a Mac that slept through checks runs a single one when it wakes (see [The drift check's schedule](#the-drift-checks-schedule)).
3. **Set up (new Mac):** Run the install command, or `macelium setup`, on a fresh machine: it finds your state repo, cloned on this Mac already or on your git host, and configures the machine from it. Run on a Mac it set up already, it offers to set it up again from the same state repo or to move to another one.

---

## Commands

| Command | What it does |
| :--- | :--- |
| `macelium setup` | Finds your state repo and sets this Mac up from it, or captures this Mac into a new one, resuming where it left off. It looks on this Mac first, for the clone you run it in or one directly in `~/Developer`, `~/git`, `~/src`, `~/code`, `~/Projects` or your home directory, then on GitHub as `<you>/macelium-state`, or at a git URL you give. A new state repo holds your Homebrew packages, dotfiles and settings; before its first push, setup shows the staged diff for review, then scans what it commits and what it pushes for secrets. |
| `macelium plan [--notify]` | Compares your Mac against your state repo to report drift, with optional macOS notifications. With `--notify`, as the background service runs it, it checks only when one is due on this Mac's schedule. |
| `macelium apply` | Resolves drift a section at a time: updates this Mac from the state repo, updates the state repo from this Mac for all Macs, keeps this Mac's version on this Mac only, or skips it (see [Triage in `apply`](#triage-in-apply)). |
| `macelium config [<setting> [<value>]]` | Shows or sets this Mac's own settings, kept in `~/.config/macelium/config`. Its one setting is `schedule` (see [The drift check's schedule](#the-drift-checks-schedule)). |

For power users, `macelium setup [<owner>/<repo>|<git URL>] [<path>]` names the state repo, skipping the questions about where it is, and `<path>` where its clone is or goes. Without `<path>`, setup uses a clone of that repo it finds in the directories above, else clones it to the repo's name in the first of those code directories this Mac has, else in your home directory.

### The drift check's schedule

The Homebrew service runs `macelium plan --notify` on the hour, every hour, and it checks for drift only when a check is due on this Mac's schedule; otherwise it exits at once, printing nothing. The schedule is `every <N>h` (N from 1 to 24) or `daily <H>` (H from 0 to 23, local time), and `every 4h` by default. `macelium config schedule every 2h` or `macelium config schedule daily 9` sets it, `macelium config schedule default` puts it back, and `macelium config` lists it and where its value comes from. Once the service runs on the hourly tick, which an install from before 0.29.0 picks up the next time brew restarts it (`brew services restart macelium`, or `brew bundle` with the Brewfile's `restart_service: :always` line), a schedule change needs no restart. A check is due once the schedule's time has passed since the last one, however many hours went by, so a Mac that slept through several checks runs one when it wakes, not one for each. Each check that finds drift notifies, however often that is.

`plan --notify` writes only `~/.local/state/macelium/last-check`, the time of the last check, and the dotfile bases any check keeps (below), besides the remote-tracking refs its `git fetch` updates: never the state repo, an overlay file or anything else macelium keeps. Nothing else reads `last-check`, and deleting it makes the next tick run a check.

`~/.config/macelium/config` holds a `<key> <value>` line per setting, with `#` comment lines and blank lines, and is this Mac's alone; a setting for every Mac goes in the state repo's `macelium.conf`, which `macelium config` never writes. A line it can't use, such as a misspelled key, a repeated one or a bad value, is reported by `macelium config` and named in the drift log's line as `config_error=`, and every other line still applies. To give every Mac the same schedule, manage the file as a dotfile in the state repo (`chezmoi add ~/.config/macelium/config`): a change on one Mac then shows as dotfile drift, which Adopt for all Macs publishes.

### Triage in `apply`

Before it compares this Mac with the state repo, `apply` runs `brew update` and asks Homebrew whether a newer macelium is available. If one is, it asks whether to upgrade macelium first, which hands over to the upgraded `apply`, to proceed without upgrading, leaving macelium out of this run's upgrades, or to exit; a pinned macelium is only named. A state repo written to a newer contract than this macelium reads offers only the upgrade or exiting. `plan` names a newer macelium on its first line.

`apply` doesn't print the plan (`plan` does). It says in one line what differs, such as `3 files differ · guard hooks need installing · 16 Homebrew upgrades`, then goes through one section at a time: Files, Homebrew, macOS settings, mise, Apps, Guard hooks, whichever have items. Every question with a fixed set of answers is a menu: Up and Down move the highlight, wrapping around, and Enter takes the highlighted choice, or a choice's letter, shown dim after its label, takes it at once, with no Enter; the footer says so, `↑↓ move · enter or letter to choose · esc quit`. A question with a default opens with it highlighted; with none, nothing is, and Enter waits for a choice. An Enter typed within a third of a second after a letter is dropped, so a habit of pressing Enter after a letter cannot answer the next question; a Ctrl-C or Ctrl-Z typed then still acts, and any other key is kept for whatever reads the terminal next. The go-ahead (below) also opens with nothing highlighted. Ctrl-C ends macelium, as an interrupt does, and Ctrl-Z suspends it. Esc and Ctrl-D give no answer, as end-of-file does, which stops the run, except at a few yes-or-no questions that take it as no, such as "Pull them first?". An answered question leaves one line, `✔ <choice>`. Each section lists its items, then offers `t` to update this Mac from the state repo, named as it is called ("Update this Mac from macelium-state for all 3"), for every item whose restore removes nothing, `m` to update the state repo from this Mac, for all Macs ("Update macelium-state from this Mac for all 3"), for every item that can be adopted without removing anything shared (not an overridden item, one asked about on its own, one missing here, or one whose adoption deletes its declaration, such as a macOS setting unset here or Touch ID for sudo kept off), `e` to decide each item separately, or `s` to skip them all for now; `t` and `m` are offered only when some item has them. Every label names where the change lands first, in bold, and every key names it too: `t` for this Mac, `m` for macelium's state repo, whatever it is called. The state repo's name is drawn blue wherever it appears. An item that neither covers is asked about on its own unless the section is skipped. Each item's screen shows what differs, for a dotfile its diff under a legend, `- only on this Mac   + only in <repo>`, this Mac's lines yellow and the repo's blue with each hunk headed by the line it starts at and its context, such as `line 34 · in "plugins": {` (a long diff is cut short, and its last choice, `d`, shows it all, then asks again), then the choices it offers, the repo's side blue and this Mac's yellow, with no default: `t` Update this Mac from `<repo>`, `m` Update `<repo>` from this Mac, for all Macs, `l` Keep this Mac's version on this Mac only, and `s` Skip for now (an item whose value this Mac's overlay overrides also offers `h`, the shared value in the state repo). A dotfile's line in its section says which side changed, from the two columns of `chezmoi status` (edited on this Mac, edited on both sides, changed in `<repo>`, new in `<repo>`, and so on), and how many lines updating this Mac from the state repo would add and remove, `updating this Mac: +78 −43`, in blue as that choice is. In a list's columns the state repo's name is cut to 24 characters. A file edited on both sides, where either choice loses one side's edits, is marked `⚠` in bold yellow in its section's list and on its own screen, a section's choice that would overwrite such files says how many ("(overwrites this Mac's edits to 1)"), and the go-ahead summary names each one and whose edits it loses. chezmoi records only a hash of what it last wrote to a file, so whenever a check finds a dotfile whose contents still hash to that, macelium keeps a copy of them as the file's base, what both sides last agreed on, under `~/.local/state/macelium/dotfile-bases/`, at its path from the home directory, with mode 0600. That covers every write, `apply`'s or your own `chezmoi apply` or `chezmoi update`. Bases are kept only for plain-file sources, so no template, `modify_` script or encrypted file gets one, a base is removed once its file is no longer managed or its source no longer a plain file, and a base counts only while its hash is still the one chezmoi recorded. A file edited on both sides that has one shows each side's changes since then: its line in the list reads `this Mac +2 −0 · <repo> +1 −1`, each side in its color, and its screen shows two diffs against the base, "Changed on this Mac" and "Changed in `<repo>`", in place of the diff between the two copies, which `c` (Compare the two copies) shows; `d` shows both in full when either was cut short. When the two sides' edits don't overlap (`git merge-file` merges them cleanly), the screen offers `b` Merge both: the merge is written to this Mac and adopted into the state repo for all Macs, in the same commit or pull request as the other adoptions, listed under "Merge both" in the go-ahead summary. When they overlap, the screen says "Edits overlap; choose one side." and offers the whole-file choices, as it does for a file `git merge-file` cannot merge at all, such as a binary one. A section's choices never merge; each merge is chosen on its file's own screen. A guard hook that is missing, an older version or not executable is reinstalled without asking; one that another hook has replaced, or that was edited on this Mac, is asked about, and reinstalling it is the default (a replacing hook keeps running as `<hook>.local`). The upgrades are a question of their own, after the sections, listing each with its installed and newest versions where `brew outdated` reports them, such as `firefox   132.0 → 133.0`, and a tap's formula by its short name, with its tap after it. It defaults to `u`, upgrading them all; `s` skips them, which still restores what you chose, with `brew bundle` upgrading nothing. Nothing changes until you have answered every question and gone ahead at the summary of what will happen, which opens with nothing highlighted. Then `apply` writes this Mac's overlay files, restores only the items chosen to update this Mac, and commits the adoptions for all Macs in one reviewed and scanned commit, `macelium: adopt <n> changes from <host>`. Once that commit is pushed, `apply` runs `chezmoi apply --force` on each dotfile chezmoi manages whose source the commit changed and that matched its source before the adoption, so this Mac has what was published; a dotfile that already differed, such as one whose edits you skipped, is left as it is and shows as drift at the next plan, as does one whose `chezmoi apply` fails. The review names the repo's visibility, read with `gh` on github.com, and defaults to no for a public repo or one whose visibility is unknown. A skipped item shows again at the next plan.

With `publish pr` in `macelium.conf`, the adoptions for all Macs are committed on a new branch, `macelium/<host>-<yyyymmdd-hhmmss>`, in a temporary worktree, which is scanned there, pushed and opened as a pull request with `gh pr create`, leaving the checkout as it was. Until `gh pr view` reports that pull request merged, with the checkout pulled, `plan` lists what it adopts under "Adopted, awaiting <PR URL>", not as drift, and `apply` does not restore any of it; the record of it is `~/.local/state/macelium/pending.json`. A missing Brewfile entry that `brew bundle` can't be kept from, such as one spanning lines, can't be adopted for all Macs this way, since the edit would be on the branch rather than in the Brewfile `brew bundle` reads: `apply` stops before changing anything and names it. Once merged, a local override the adoption replaced is removed, so a plain `macelium plan` can edit an overlay file such as `macos.local.sh` (`plan --notify` never does), and an override it cannot remove is reported and shows again at the next plan; no dotfile is brought in line, so a deployed file behind its new source shows as dotfile drift. A pull request closed unmerged drops the record, keeping the override, and the item shows as it is.

Each `apply` run records what was decided in `~/Library/Logs/macelium-apply.log`, the file its steps' output goes to: a header with the time and the macelium version, the self-upgrade offer and its answer, the decisions once every section is decided, grouped as the go-ahead summary groups them, the choice made at the upgrades question, the go-ahead and each "for this Mac only instead?" offer, each refusal, `$EDITOR` offer and its outcome, each stop with its reason, and how the run ended: the commit or pull request an adoption published, the files written on this Mac only, a failed step, or no changes made. Items are named by their component and key, such as `brew brew:cask:firefox`, never by the values that differ, since the log is readable by any user on the Mac. A run that ends before it asks anything, such as one with no terminal or one whose checks fail, records nothing, and `plan` writes nothing to the log.

* **Homebrew** — An unlisted package or tap: Adopt for all Macs appends it to the `Brewfile` (with its tap first, and `trusted: true` for a third-party formula), Adopt for this Mac only appends it to `Brewfile.local`, and Restore uninstalls or untaps it, which restoring all never does. A missing entry: Adopt for all Macs deletes its line from the `Brewfile`, Adopt for this Mac only excludes it in `Brewfile.exclude` (or deletes it from `Brewfile.local`, when it came from there), and Restore installs it. An entry inside a Ruby block or spanning lines is never edited: `apply` offers to open the file in `$EDITOR` instead. For a missing entry you adopt that `brew bundle` can't be kept from, such as one spanning lines, that offer comes right after you go ahead, before anything is restored, and `apply` stops, restoring nothing, if the entry still can't be left out. A missing entry you skip, or adopt for this Mac only from the state repo's `Brewfile`, must be on a single line of its own; otherwise `apply` stops before changing anything and names it. An entry `Brewfile.local` lists on a single line of its own, outside any Ruby block, overrides the `Brewfile`'s entry of the same package, which brew then does not read. An entry with `pin: true` whose package is installed but not pinned is drift: Restore pins it, and adopting this Mac's state removes `pin: true` (for this Mac only, from `Brewfile.local`, copying a `Brewfile` entry there first). A package you pinned yourself, with no `pin: true`, is not drift. An overriding entry this Mac does not meet, such as its `link:`, a service or a pin, shows this Mac's state, the local entry and the shared one, and offers keeping this Mac's state for this Mac only or for all Macs (rewriting the `Brewfile` entry, then removing the local one once that is pushed; offered only when the local entry then differs from it in nothing else), restoring the local entry, restoring the shared one (removing the local entry), and Skip. An option this Mac does not record, such as `args:`, is never drift.
* **Dotfiles** — Restore runs `chezmoi apply --force` on the files chosen. A file edited on this Mac (`MM` in `chezmoi status`) can also be adopted, in a way that depends on its source. A plain file: Adopt for all Macs runs `chezmoi re-add` on it, and for `~/.zshrc` and `~/.gitconfig`, when the file only adds lines to a source that names that companion, Adopt for this Mac only moves those lines into `~/.zshrc.local` or `~/.gitconfig.local` (created with mode 0600; a `.gitconfig` line keeps its section's header), then restores the file. A template or a `modify_` script, which `re-add` skips: Adopt for all Macs opens its source in `$EDITOR`, then checks the file against the edited source and offers to edit again while it still differs. Any other change (a script to run, a file to create or remove, an external, an encrypted file) offers Restore and Skip only. A chezmoi config rendered from an older config template is restored with `chezmoi init`, which may ask the template's questions, so it is asked about on its own, defaulting to Skip, and restoring all never chooses it.
* **mise** — A missing runtime: Restore installs it. Adopt for all Macs removes its request from the source of `~/.config/mise/config.toml` in the state repo with `mise unuse --no-prune --path`, which uninstalls nothing; when that source is a template, or requests the runtime as something other than one version, such as a table, it is not adopted and `apply` says why. Adopt for this Mac only turns the whole tool off on this Mac, adding it to `disable_tools` under `[settings]` in `~/.config/mise/config.local.toml` (created with mode 0600 when absent, and otherwise changed in that one setting only). A runtime `config.local.toml` requests shows the local and the shared requests, and offers to leave it uninstalled on all Macs (as above, then removing the local request once the commit is pushed) or on this Mac only (`disable_tools`, in place of the local request), to install the local request, or to install the shared request, removing the local one; with no shared request there is neither the shared request nor all Macs to offer. A request or a `disable_tools` that is not one simple line in its table is never edited: `apply` offers `$EDITOR` instead. A request under an alias key, such as `nodejs` for `node`, is a known limitation: macelium finds requests by the name `mise ls --missing` lists, so a local one is not treated as an override (it offers Restore and Adopt for this Mac only), and one in `config.toml` is not adopted for all Macs.
* **macOS settings** — Adopt for all Macs rewrites the setting's line in `macos.sh` with this Mac's value, keeping its comment, or deletes the line when the setting is now unset or a disabled hotkey is back on. Adopt for this Mac only writes the value, or an `unmanaged` line for an unset setting, to `macos.local.sh`. Restore writes the settings chosen, and restarts only their apps. With `touch_id_sudo` declared, a Mac with a finger enrolled whose sudo does not take Touch ID lists "Touch ID for sudo: off → on": Restore adds its line to `/etc/pam.d/sudo_local` with sudo, asking nothing more, and Skip leaves it to show again at the next plan. Keeping it off for this Mac only writes `unmanaged touch_id_sudo` to `macos.local.sh`, or, when only `macos.local.sh` declares it, deletes every `touch_id_sudo` line there. Keeping it off for all Macs deletes every `touch_id_sudo` line from `macos.sh`, and is offered only when `macos.local.sh` does not declare it too. A value no declaration can say, such as a dict, offers only Restore and Skip, and a declaration spanning lines is never edited: `apply` offers `$EDITOR` instead. A setting `macos.local.sh` overrides shows this Mac's, the local and the shared values, and offers to keep this Mac's value for all Macs (writing `macos.sh`, then removing the local line once the commit is pushed) or for this Mac only, to restore the local value, or to restore the shared value, removing the local line.
* **Apps** — Pending hooks: Restore runs them. An app's own item, which its `check` reports: Adopt for all Macs runs its `adopt`, whose changes are the commit's; Adopt for this Mac only runs its `adopt-local`; Restore runs its `after-apply`. Each is offered only when the app has that script. A file the app's `targets` lists, which `chezmoi status` reports, is the app's item rather than a dotfile: Adopt for all Macs runs the app's `adopt` in place of the editor (for a file edited on this Mac), and Restore runs `chezmoi apply --force` on it. An item whose `check` line reports a local value shows this Mac's, the local and the shared values, and offers to keep this Mac's value for all Macs (`adopt`, then `drop-local` once the commit is pushed) or for this Mac only (`adopt-local`), to restore the local value (`after-apply`), or to restore the shared value (`drop-local`, then `after-apply`).
* **Repo and guard hooks** — A checkout behind its upstream is offered a pull before the plan; missing guard hooks are restored by reinstalling them. Neither offers adopt.

## Inside the state repo

A state repo is a standard git repository. Only `macelium.conf` is required; everything else is optional and skipped if missing (see [`example/`](example/) for a complete setup).

```text
macelium.conf        Manifest configuring paths and contract version
Brewfile             Homebrew formulas, casks, and services
macos.sh             Declarative macOS defaults and hotkeys
apps/<app>/          Per-app hooks, file watches, manual steps, and drift scripts
<chezmoi source>     Your dotfiles (managed via chezmoi; optional .chezmoiroot)
```

### Shared values, machine overrides, and secrets
* **Shared across Macs:** Personal values like your name and email live in `home/.chezmoidata.toml` (filled in when `macelium setup` captures your Mac) and render into templates like `dot_gitconfig.tmpl`.
* **Machine-specific overrides:** Keep work identities or machine-only shell tweaks out of the repo in `~/.gitconfig.local` and `~/.zshrc.local`. When `macelium setup` captures your Mac, it wires `[include]` and `source` hooks into your managed configs.
* **This Mac only:** Packages and settings that differ on one Mac live in its own files under `~/.config/macelium/`, which never enter the state repo: `Brewfile.local` adds packages, `Brewfile.exclude` leaves out entries of the state repo's `Brewfile`, and `macos.local.sh` overrides settings or leaves them unmanaged (see [Configuration reference](#configuration-reference)).
* **Every write is scanned:** Each commit macelium makes to the state repo is scanned with gitleaks, as is each push, and a finding stops it however you answer. Remove the secret, move it to `~/.zshrc.local` or `~/.gitconfig.local`, or, for a false positive, add its fingerprint to the repo's `.gitleaksignore`, which joins the same commit, shows in the review, and is scanned again.
* **Commits and pushes made by hand are scanned too:** `setup` installs a `pre-commit` and a `pre-push` hook in the state repo's checkout that run the same gitleaks scans on what you commit and push yourself, in the checkout or in a worktree of it. A hook that was already there is kept as `pre-commit.local` or `pre-push.local`, and runs first. `macelium plan` reports a hook that is missing or changed as `guard` drift. `apply` reinstalls a missing, older or non-executable hook without asking, asks before replacing a hook that isn't macelium's or one you edited, and skips one it can't install, saying what to do. When `core.hooksPath` is set in your global or system git config, or points inside the work tree, macelium writes no hooks: plan reports them as undecided and names the directory where they would go.
* **Never commit secrets:** Even in a private repo, secrets end up on every machine and backup. Resolve secrets on demand via a password manager or macOS Keychain—never inside a chezmoi template, as background `plan --notify` runs will block or fail on interactive prompts.

## Configuration reference

<details>
<summary><strong><code>macelium.conf</code> (Manifest)</strong></summary>

`macelium.conf` is a line-by-line manifest with `#` comments. Paths are relative to the repo root.

| Declaration | Default | Description |
| :--- | :--- | :--- |
| `contract <n>` | *Required* | Schema version, `1`, or `2` for a manifest that declares `publish`; exits early if Macelium needs an upgrade. |
| `publish push\|pr` | `push` | How `apply` publishes adoptions for all Macs: `push` pushes the checkout's branch; `pr` pushes a new branch and opens a pull request for it (see [Triage in `apply`](#triage-in-apply)). Needs `contract 2`. |
| `brewfile <path>` | `Brewfile` | Path to your Brewfile. |
| `settings <path>` | `macos.sh` | Path to your macOS settings list. |
| `apps <dir>` | `apps` | Directory containing per-app hooks and notes. |
| `init_notes <path>` | *None* | Notes printed by `setup` before `chezmoi init` prompts run. |

```sh
contract 1
init_notes init-notes.txt
```
</details>

<details>
<summary><strong><code>macos.sh</code> (Settings list)</strong></summary>

Declarative macOS settings, one per line (`\` supported for line continuation). Unknown directives abort execution before anything runs.

* `setting [--current-host] <domain> <key> <type> <value>...` — Sets a `defaults` key (`-g` for global). Types: `bool`, `int`, `float`, `string`, `array`, or `unordered-array` (compared as a set).
* `disabled_hotkey <id> <character> <key code> <modifiers>` — Disables a `com.apple.symbolichotkeys` entry while preserving its key combination.
* `restart_on_change <domain> <app>` — App to restart after modifying `<domain>` (defaults to restarting Dock, Finder, SystemUIServer, and ControlCenter).
* `sandboxed_app <domain> <app>` — Manages preferences in `~/Library/Containers/<domain>` (requires Full Disk Access; quits and reopens the app if running).
* `touch_id_sudo` — Enables Touch ID for `sudo` in `/etc/pam.d/sudo_local` when Touch ID is enrolled: `setup` asks first, and `plan` and `apply` list it under macOS settings while it is off.
</details>

<details>
<summary><strong><code>~/.config/macelium/</code> (This Mac's overlays)</strong></summary>

Files on one Mac that change what the state repo declares for it alone. They are never committed.

* `Brewfile.local` — A Brewfile of this Mac's own packages, checked and installed after the state repo's `Brewfile` (and only when the state repo has one).
* `Brewfile.exclude` — Entries of the state repo's `Brewfile` to leave out on this Mac, one `brew "x"`, `cask "x"` or `tap "x"` line each, spelled as the `Brewfile` spells them (`#` comments allowed). An excluded entry is neither reported missing nor installed, nor reported unlisted when it is installed. Only an entry whose whole statement is on its own line can be excluded; an exclusion matching none makes `plan` exit 1, naming it.
* `macos.local.sh` — This Mac's settings list, read after `macos.sh` by `plan` and `apply`. It takes every `macos.sh` declaration, and the last declaration of a setting wins; `restart_on_change` and `sandboxed_app` from both lists combine, and `touch_id_sudo` in either turns it on. Two declarations are valid only here:
  * `unmanaged [--current-host] <domain> <key>` — Neither compares nor writes the setting on this Mac. `unmanaged touch_id_sudo` does the same for Touch ID for sudo, which bootstrap then does not offer either.
  * `unmanaged_hotkey <id>` — Neither compares nor writes the disabled hotkey on this Mac.

  An `unmanaged` or `unmanaged_hotkey` naming nothing either list declares makes `plan` exit 1, naming it.

```sh
# ~/.config/macelium/macos.local.sh
setting -g KeyRepeat int 1
unmanaged com.apple.dock autohide
```
</details>

<details>
<summary><strong><code>apps/&lt;app&gt;/</code> (App hooks & manual steps)</strong></summary>

Each app folder can include the files below, each optional. The scripts run with bash: `check`, `adopt-local` and `drop-local` from the state repo's root, `adopt` from the change set's root, and `after-apply` from wherever macelium was run, so it should find its own files from its own path, as the example's do with `${BASH_SOURCE[0]}`. A macelium older than 0.18.0 ignores all but the first three.
* `after-apply` — Idempotent bash script run after `apply`, and re-run whenever the hook or any watched file changes. Failures are logged without blocking other hooks. It is also the restore of the app's own items.
* `watches` — git pathspecs (one per line, relative to repo root) whose matching files trigger `after-apply` when modified.
* `manual-steps` — Checklist items printed at the end of `macelium setup`.
* `check` — Reports the app's own drift, read-only, with nothing on stdin and 30 seconds to finish, `plan --notify`'s runs included. It exits 0 when nothing differs, or 2 having printed one item per line, `<key>\t<summary>`, or `<key>\t<summary>\t<current>\t<shared>\t<local>` to show the item's value on this Mac, in the state repo and in this Mac's own overlay, an empty field being a value the app does not have. Any other exit, a timeout, a line of neither shape, or a key printed twice is a failed `hooks` check naming the app. Its items are listed under "Apps" and counted under `hooks=`.
* `adopt <key>` — Writes this Mac's value of the item into the state repo. It runs from the root of the change set, with `MACELIUM_REPO` naming it; every file it changed is committed, so an adoption for all Macs that includes an app's item needs a checkout with no uncommitted changes. If it fails, nothing is committed.
* `adopt-local <key>` — Writes this Mac's value into files on this Mac only. It appends the path of each file it wrote, a line each, absolute or starting `~/`, to the file `MACELIUM_WRITTEN` names, and `apply` lists them with the other files it wrote on this Mac only, even when the script then fails. A macelium older than 0.33.0 sets no `MACELIUM_WRITTEN`.
* `drop-local <key>` — Removes this Mac's own value of an item whose `check` line reports one, writing files on this Mac only, and appends the paths of the files it wrote or removed to `MACELIUM_WRITTEN` as `adopt-local` does. Without it, such an item offers neither Adopt for all Macs nor Restore the shared value.
* `targets` — Dotfile targets, one per line (`~/…`, or a path from the home directory), that the app adopts for, read only when the app has an `adopt`. A target `chezmoi status` reports is the app's item, keyed by the line as written, which is the key its `adopt` gets and its `check` can report values for. A target two apps list is the first app's, by name.
</details>

<details>
<summary><strong>Under the hood (Chezmoi & Brewfile internals)</strong></summary>

* **Chezmoi `sourceDir`:** Macelium locates your state repo via `chezmoi source-path`. Your repo's config template sets `sourceDir = {{ .chezmoi.workingTree | quote }}`, making it easy to test changes against a git worktree via `chezmoi init --source <worktree>`.
* **Brewfile service line:** When `macelium setup` captures your Mac, it adds `brew "dbaggott/tap/macelium", trusted: true, restart_service: :always` to your `Brewfile`. `trusted: true` allows third-party tap execution, and `:always` avoids `brew bundle` errors when reloading an already-running background drift-check service.
</details>
