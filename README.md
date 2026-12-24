> **ma·ce·li·um** | `/mækˈsiːliəm/` (*mac-SEAL-ium*)  
> *noun*  
> Continuity across your machines.

Use your machine normally; macelium picks up what changes, lets you decide what stays on this machine versus what becomes your standard, and carries it to another machine — even one you don't have yet.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="img/macelium-way-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="img/macelium-way-light.png">
  <img alt="The macelium way: use your machine normally, resolve when notified, extend the catalog" src="img/macelium-way-light.png">
</picture>

## Why macelium?

* **Change your machine normally:** Install apps, edit configs, or flip system settings as you always do. Background checks notice when your machine drifts from your state repo.
* **Keep local quirks local:** Decide whether each change becomes part of your standard setup or stays on one machine alone — ideal for a work/personal split.
* **Ready for your next machine:** Your setup evolves with you in a personal Git repo, so your next machine picks up right where your current one left off.
* **More than dotfiles:** Tracks Homebrew packages, macOS settings, global `mise` tools, and per-app preferences alongside your dotfiles — all scanned for secrets with [betterleaks](https://github.com/betterleaks/betterleaks), built into macelium, before anything is pushed.
* **Zero lock-in:** Backed by a plain Git repo, `chezmoi`, and a `Brewfile`. If you uninstall macelium, your repo still works on its own.
* **Start with the machine you have:** Finds the apps, dotfiles, and settings on your current machine, and lets you choose what to share — no blank slate required.

## Install

Set up a new machine or onboard your current one with a single command — it walks you through the rest:

**With Homebrew:**
```bash
brew install dbaggott/tap/macelium && macelium setup
```

**Without Homebrew (will install Homebrew):**
```bash
curl -fsSL https://github.com/dbaggott/macelium/releases/latest/download/install.sh | bash
```

**On Linux (dotfiles only):** the second command installs macelium without Homebrew. Your dotfiles come along from the same state repo; packages and system settings stay with your Macs. See [macelium on Linux](docs/linux.md).

## How it works

1. **Set up (once):** Run `macelium setup` on the machine you have today. It creates a personal Git state repo with almost nothing in it, then goes through what this machine has, and you choose what goes in.
2. **Change & triage (ongoing):** Use your machine normally. A background service checks on a schedule (every 4 hours by default, or on wake if your machine slept; see [The drift check's schedule](docs/resolve.md#the-drift-checks-schedule)) and alerts you when your machine drifts from your state repo. Run `macelium resolve` to resolve each change.
3. **Carry forward (another machine):** Run the install command on your next machine — or a second machine you use alongside this one. `macelium setup` finds your state repo and asks the same questions there, without bringing over what you kept local to your other machines.

`setup`, `diff` and `resolve` go through this machine and the state repo item by item. An item needs nothing when the two match, or when this machine has an exception for it: the item is **local** (this machine keeps its own version) or **ignored** (macelium does nothing with it here). For each other item, one choice says both what the state repo should have and what this machine should do, or skips the item. Your choices change nothing until you give the go-ahead, and then the state repo is pushed before this machine changes.

`diff` shows what differs and changes nothing of yours. `setup` finds or creates the state repo and connects this machine to it, then goes on as `resolve` does. A first machine, a second and a brand-new one differ only in what macelium finds on them.

## Documentation

| Guide | What it covers |
| :--- | :--- |
| [Commands](docs/commands.md) | Every command, exit statuses, how `setup` finds your state repo, what a new state repo starts with, push requirements, and changes never committed. |
| [Triage and the drift check](docs/resolve.md) | Triage in `resolve`, files of your own, what `diff` shows, and the drift check's schedule and notifications. |
| [The state repo](docs/state-repo.md) | Inside the state repo, macelium's own files, shared and local values, settings, and secret scanning and guard hooks. |
| [Configuration reference](docs/configuration.md) | `macelium.conf`, `.macelium-catalog`, `macos.sh`, `~/.config/macelium/`, app hooks, and Chezmoi and Brewfile internals. |
| [macelium on Linux](docs/linux.md) | What it manages there, how to install it, how it tells you of drift, and files that differ between macOS and Linux. |
| [Development and releasing](docs/development.md) | Go and shell tests, linting, local CI checks, `Macelium.app`, and how releases are cut. |
