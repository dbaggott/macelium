> **ma·ce·li·um** | `/mækˈsiːliəm/` (*mac-SEAL-ium*)  
> *noun*  
> Stupidly simple macOS environment management.

## Why Macelium?

* **Change your Mac normally:** Install apps, tweak System Settings, and edit dotfiles as you always do. Background checks alert you to drift and guide you through capturing it into your repo—no need to remember what you changed.
* **Onboard the Mac you have:** Captures your current state instead of assuming you're starting from scratch.
* **More than dotfiles:** Keep Homebrew packages, macOS settings, and per-app setup in sync alongside your dotfiles.
* **Zero lock-in:** Your state lives in a plain Git repo backed by `chezmoi` and a `Brewfile`. If you uninstall Macelium, your repo still works on its own.

## Install

Set up a new Mac or onboard your current one with a single command—it walks you through the rest:

**Without Homebrew:**
```bash
curl -fsSL https://github.com | bash
```

**With Homebrew:**
```bash
brew install dbaggott/tap/macelium && macelium setup
```

*(Already a Macelium user? Either command above handles that too!)*

## How it works

Macelium keeps your dotfiles, Homebrew packages, macOS settings, and (optionally) `mise` in sync:

1. **Onboard (once):** Capture your current Mac into a Git repo, automatically scanned for secrets with [gitleaks](https://github.com) before anything is pushed.
2. **Watch & sync (ongoing):** A scheduled Homebrew service checks for drift and notifies you when your Mac and repo diverge, guiding you to bring them back in line.
3. **Replicate (new Mac):** Run the install command on a fresh machine to configure it from your repo.


---

## Commands

| Command | What it does |
| :--- | :--- |
| `macelium setup [<owner>/<repo>\|<git URL>] [<path>]` | Locates or creates a state repository to set up or capture your Mac, handling secret scans and resuming where it left off. |
| `macelium init [--public] <path>` | Initializes a new state repository with your current Homebrew apps, dotfiles, and settings. |
| `macelium bootstrap [<checkout>]` | Configures a Mac using an existing state repository. |
| `macelium plan [--notify]` | Compares your Mac against your state repo to report drift, with optional macOS notifications. |
| `macelium apply` | Applies updates to packages, settings, dotfiles, and app hooks to resolve drift. |
| `macelium settings [--file <path>]` | Applies macOS settings that deviate from your configured list. |

## Inside the state repo

A state repo is a standard git repository. Only `macelium.conf` is required; everything else is optional and skipped if missing (see [`example/`](example/) for a complete setup).

```text
macelium.conf        Manifest configuring paths and contract version
Brewfile             Homebrew formulas, casks, and services
macos.sh             Declarative macOS defaults and hotkeys
apps/<app>/          Per-app post-apply hooks, file watches, and manual steps
<chezmoi source>     Your dotfiles (managed via chezmoi; optional .chezmoiroot)
```

### Shared values, machine overrides, and secrets
* **Shared across Macs:** Personal values like your name and email live in `home/.chezmoidata.toml` (populated by `macelium init`) and render into templates like `dot_gitconfig.tmpl`.
* **Machine-specific overrides:** Keep work emails or machine-only shell tweaks out of the repo in `~/.gitconfig.local` and `~/.zshrc.local`. `macelium init` automatically wires `[include]` and `source` hooks into your managed configs.
* **Never commit secrets:** Even in a private repo, secrets end up on every machine and backup. Resolve secrets on demand via a password manager or macOS Keychain—never inside a chezmoi template, as background `plan --notify` runs will block or fail on interactive prompts.

## Configuration reference

<details>
<summary><strong><code>macelium.conf</code> (Manifest)</strong></summary>

`macelium.conf` is a line-by-line manifest with `#` comments. Paths are relative to the repo root.

| Declaration | Default | Description |
| :--- | :--- | :--- |
| `contract <n>` | *Required* | Schema version; exits early if Macelium needs an upgrade. |
| `brewfile <path>` | `Brewfile` | Path to your Brewfile. |
| `settings <path>` | `macos.sh` | Path to your macOS settings list. |
| `apps <dir>` | `apps` | Directory containing per-app hooks and notes. |
| `init_notes <path>` | *None* | Notes printed by `bootstrap` before `chezmoi init` prompts run. |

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
* `touch_id_sudo` — Offers to enable Touch ID for `sudo` in `/etc/pam.d/sudo_local` when Touch ID is enrolled.
</details>

<details>
<summary><strong><code>apps/&lt;app&gt;/</code> (App hooks & manual steps)</strong></summary>

Each app folder can include:
* `after-apply` — Idempotent bash script run after `apply`, and re-run whenever the hook or any watched file changes. Failures are logged without blocking other hooks.
* `watches` — Git pathspecs (one per line, relative to repo root) whose matching files trigger `after-apply` when modified.
* `manual-steps` — Checklist items printed at the end of `macelium bootstrap`.
</details>

<details>
<summary><strong>Under the hood (Chezmoi & Brewfile internals)</strong></summary>

* **Chezmoi `sourceDir`:** Macelium locates your state repo via `chezmoi source-path`. Your repo's config template sets `sourceDir = {{ .chezmoi.workingTree | quote }}`, making it easy to test changes against a git worktree via `chezmoi init --source <worktree>`.
* **Brewfile service line:** `macelium init` adds `brew "dbaggott/tap/macelium", trusted: true, restart_service: :always` to your `Brewfile`. `trusted: true` allows third-party tap execution, and `:always` avoids `brew bundle` errors when reloading an already-running background drift-check service.
</details>
