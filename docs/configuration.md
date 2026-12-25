# Configuration reference

<details>
<summary><strong><code>macelium.conf</code> (Manifest)</strong></summary>

`macelium.conf` is a line-by-line manifest with `#` comments. Paths are relative to the repo root.

| Declaration | Default | Description |
| :--- | :--- | :--- |
| `contract <n>` | *Required* | Schema version, `1` to `4`; exits early if macelium needs an upgrade. macelium raises it when it first writes something that needs a newer one. |
| `brewfile <path>` | `Brewfile` | Path to your Brewfile. |
| `settings <path>` | `macos.sh` | Path to your macOS settings list. |
| `apps <dir>` | `apps` | Directory containing per-app hooks and notes. |
| `init_notes <path>` | *None* | Notes printed by `setup` before `chezmoi init` prompts run. |
| `<setting> <value>` | *None* | From contract 2, a setting, such as `history-days 90`, as `macelium config set --state-repo` writes it. A machine's own value overrides it. |

```sh
contract 1
init_notes init-notes.txt
```
</details>

<details>
<summary><strong><code>.macelium-catalog</code> (Files you added to the catalog)</strong></summary>

Written by `macelium config catalog` and `macelium resolve`: don't edit it by hand. It is always at the repo's root, and chezmoi never copies it to a machine. Each line is a word, then a path from your home folder:

| Line | From contract | Description |
| :--- | :--- | :--- |
| `added ~/<path>` | `1` | A file to look for. From contract 3, it can be a pattern, such as `~/.zsh/**`. |
| `excluded ~/<path>` | `3` | A file or pattern to leave out. Of the lines that match a file, the last one wins. |
| `macos ~/<path>`<br>`linux ~/<path>` | `4` | A file or script in your state repo that is for one OS. It is left off machines running the other. It names one path, never a pattern, and can name one that also has an `added` line. |
| `both ~/<path>` | `4` | A file for both, as every file without a mark is, other than those in `~/Library`. Only macelium 3.13 writes this line: marking a file for both now removes its line. |

A `removed ~/<path>` line, from an older macelium, means only that the path isn't in the catalog.

A line macelium can't read makes `diff` exit 1, and stops `resolve`, `setup` and `macelium config catalog`.
</details>

<details>
<summary><strong><code>&lt;file&gt;.macos</code> and <code>&lt;file&gt;.linux</code> (Lines for one OS)</strong></summary>

From contract 4, each file with a `.local` file, such as `~/.zprofile` or `~/.gitconfig`, can have one for each OS beside it: `~/.zprofile.macos` and `~/.zprofile.linux`. They are shared like any other file, but each is only written on machines running the OS it is named for. The shared file loads them before its `.local` file, which overrides them:

```sh
[ ! -r ~/.zprofile.macos ] || . ~/.zprofile.macos
[ ! -r ~/.zprofile.linux ] || . ~/.zprofile.linux
[ ! -r ~/.zprofile.local ] || . ~/.zprofile.local
```

`~/.gitconfig` loads each with an `[include]` section.

To share a file for one OS, create it on a machine running that OS, run `macelium config catalog add '~/.zprofile.macos'` with its name, then `macelium resolve`, and share it together with the change to the file that loads it. A machine never offers to add a file named for the other OS. There, `catalog add` saves the line, a pattern that matches only such files included, and says which machine to share them from.

A git setting that only suits Macs, such as `helper = osxkeychain`, needs no such file. Override it on your Linux machine, in `~/.gitconfig.local`, where the empty line clears the shared one:

```ini
[credential]
	helper =
	helper = cache
```

macelium doesn't look for lines that only work on one OS, or move them for you. Before contract 4, a file with such a name is an ordinary one.

In a shell's startup file, lines for one OS can also stay where they are, under a check of the OS, which needs no contract:

```sh
if [ "$(uname)" = Darwin ]; then
  eval "$(/opt/homebrew/bin/brew shellenv)"
fi
```
</details>

<details>
<summary><strong><code>macos.sh</code> (Settings list)</strong></summary>

Declarative macOS settings, one per line (`\` supported for line continuation). Unknown directives abort execution before anything runs.

* `setting [--current-host] <domain> <key> <type> <value>...` — Sets a `defaults` key (`-g` for global). Types: `bool`, `int`, `float`, `string`, `array`, or `unordered-array` (compared as a set). A leading, unquoted `~` in a value is each machine's own home folder, and is how macelium writes one.
* `disabled_hotkey <id> <character> <key code> <modifiers>` — Disables a `com.apple.symbolichotkeys` entry while preserving its key combination.
* `restart_on_change <domain> <app>` — App to restart after modifying `<domain>` (defaults to restarting Dock, Finder, SystemUIServer, and ControlCenter).
* `sandboxed_app <domain> <app>` — Manages preferences in `~/Library/Containers/<domain>` (requires Full Disk Access; quits and reopens the app if running).
* `touch_id_sudo` — Enables Touch ID for `sudo` in `/etc/pam.d/sudo_local` when Touch ID is enrolled: `diff`, `resolve` and `setup` list it under macOS settings while it is off.
</details>

<details>
<summary><strong><code>~/.config/macelium/</code> (This machine's own files)</strong></summary>

Files on one machine that change what the state repo declares for it alone. They are never committed.

* `Brewfile.local` — A Brewfile of this machine's own packages, checked and installed after the state repo's `Brewfile` (and only when the state repo has one).
* `ignored` — What macelium ignores on this machine, whatever the state repo, `Brewfile.local` or `macos.local.sh` lists: a line each, its key, a tab, and a name, which a line you write by hand can leave out. `resolve` writes it, and `macelium config ignored` lists it, with the tools in `disable_tools` of mise's `config.local.toml`, and removes what you uncheck. The keys:
  * `brew:wget`, `cask:iterm2`, `tap:me/tap`, `mas:Xcode`, `vscode:me.extension` — A `Brewfile` entry, by its word and name. It is neither reported nor installed, upgraded or removed. Only an entry on a line of its own can be left out; while the `Brewfile` lists it in another form, such as a loop, `diff` exits 1, naming it.
  * `macos:com.apple.dock:autohide` — A macOS setting, by its domain and key. `macos:currentHost:<domain>:<key>` is a `--current-host` one, `macos:com.apple.symbolichotkeys:AppleSymbolicHotKeys:64` the hotkey `64`, and `macos:touch_id_sudo` Touch ID for `sudo`. It is neither compared nor written.
  * `file:.zshrc` — A dotfile, by its path from your home folder. It is neither compared nor written by macelium, though chezmoi run by hand still writes it.
  * `app:com.example.app` — A copy of an app that Homebrew doesn't manage, by its bundle ID. Its cask and App Store entries are left out too. It has no effect while an installed cask provides the app. Once the app is gone, it still covers an entry that its bundle ID or name matches.
  * `app-item:example:color` — What the `check` script of the state repo's app `example` reports under the key `color`. It is not reported. The app's `after-apply` hook still runs, with the app's ignored keys in `MACELIUM_IGNORED`, and should not touch them; macelium doesn't enforce it.

  While this machine has an ignored app, a listed cask that Homebrew can't describe, such as one from a tap this machine doesn't have, can't be installed from `resolve`, since it could take over that app. `brew info --cask <cask>` says why.

  A state repo script or app hook that runs `brew bundle` itself can still install an ignored VS Code extension, since Homebrew can't be told to skip one.

  A line macelium can't read makes `diff` exit 1, and stops `resolve` and `setup` before they change anything.
* `macos.local.sh` — This machine's settings list, read after `macos.sh` by `diff` and `resolve`. It takes every `macos.sh` declaration, and the last declaration of a setting wins; `restart_on_change` and `sandboxed_app` from both lists combine, and `touch_id_sudo` in either turns it on.

```sh
# ~/.config/macelium/macos.local.sh
setting -g KeyRepeat int 1
```
</details>

<details>
<summary><strong><code>apps/&lt;app&gt;/</code> (App hooks & manual steps)</strong></summary>

Each app folder can include the files below, each optional. The scripts run with bash: `check`, `adopt-local` and `drop-local` from the state repo's root, `adopt` from the change set's root, and `after-apply` from wherever macelium was run, so it should find its own files from its own path, as the example's do with `${BASH_SOURCE[0]}`. A macelium older than 0.18.0 ignores all but the first three.
* `after-apply` — Idempotent bash script run after `resolve`, and re-run whenever the hook or any watched file changes. Failures are logged without blocking other hooks. It is also the restore of the app's own items. `MACELIUM_IGNORED` has the keys of the app's items that this machine ignores, a line each, or is empty: don't touch those, as the example's does.
* `watches` — git pathspecs (one per line, relative to repo root) whose matching files trigger `after-apply` when modified.
* `manual-steps` — Checklist items printed at the end of `macelium setup`.
* `check` — Reports the app's own drift, read-only, with nothing on stdin and 30 seconds to finish, the background checks included. It exits 0 when nothing differs, or 2 having printed one item per line, `<key>\t<summary>`, or `<key>\t<summary>\t<current>\t<shared>\t<local>` to show the item's value on this machine, in the state repo and saved for this machine only, an empty field being a value the app does not have. Any other exit, a timeout, a line of neither shape, or a key printed twice is a failed `hooks` check naming the app, which stops `resolve` and `setup`. So when its app, or a tool it needs, is missing, as on a new machine, `check` should report nothing and exit 0. Its items are listed under "Apps" and counted under `hooks=`.
* `adopt <key>` — Writes this machine's value of the item into the state repo. It runs from the root of the change set, with `MACELIUM_REPO` naming it; every file it changed is committed, so an adoption for all machines that includes an app's item needs a checkout with no uncommitted changes. If it fails, nothing is committed.
* `adopt-local <key>` — Writes this machine's value into files on this machine only. It appends the path of each file it wrote, a line each, absolute or starting `~/`, to the file `MACELIUM_WRITTEN` names, and `resolve` lists them with the other files it wrote on this machine only, even when the script then fails. A macelium older than 0.33.0 sets no `MACELIUM_WRITTEN`.
* `drop-local <key>` — Removes this machine's own value of an item whose `check` line reports one, writing files on this machine only, and appends the paths of the files it wrote or removed to `MACELIUM_WRITTEN` as `adopt-local` does. Without it, such an item can neither update the state repo from this machine nor update this machine from the state repo.
* `targets` — Dotfile targets, one per line (`~/…`, or a path from the home directory), that the app adopts for, read only when the app has an `adopt`. A target `chezmoi status` reports is the app's item, keyed by the line as written, which is the key its `adopt` gets and its `check` can report values for. A target two apps list is the first app's, by name.
</details>

<details>
<summary><strong>Under the hood (Chezmoi & Brewfile internals)</strong></summary>

* **Chezmoi `sourceDir`:** macelium locates your state repo via `chezmoi source-path`. Your repo's config template sets `sourceDir = {{ .chezmoi.workingTree | quote }}`, so chezmoi's source is the checkout `setup` connected this machine to. `setup` stops if the template doesn't set it and chezmoi's config names another source.
* **Brewfile service line:** A new state repo's `Brewfile` has `brew "dbaggott/tap/macelium", trusted: true, restart_service: :always`. `trusted: true` allows third-party tap execution, and `:always` avoids `brew bundle` errors when reloading an already-running background drift-check service.
</details>
