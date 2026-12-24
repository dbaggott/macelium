# macelium on Linux

On Linux, macelium manages your dotfiles and nothing else, from the same state repo your Macs use. You can also start on Linux, with a new one.

It leaves these alone:

* packages, from the `Brewfile` or a distribution's package manager, and mise's tools (its config file still syncs, as a dotfile)
* `macos.sh`, and GNOME's, KDE's and other desktop settings
* the hooks and manual steps in `apps/`
* everything in `~/Library`

They stay in the state repo for your Macs. The other guides describe both systems: what they say of Homebrew, packages, macOS settings and app hooks is for Macs.

## Install

You need `git`, `curl`, and x86_64 or arm64. You need neither root nor Homebrew:

```bash
curl -fsSL https://github.com/dbaggott/macelium/releases/latest/download/install.sh | bash
```

It installs macelium for your user alone, in `~/.local/lib/macelium/`, together with the `chezmoi` it uses, and links it at `~/.local/bin/macelium`. A `chezmoi` of your own is left as it is. If it says so, add `~/.local/bin` to your `PATH`. Then it runs `macelium setup`.

For a state repo on GitHub, `setup` signs you in with [`gh`](https://cli.github.com), which you install yourself. Without `gh`, use the repo's SSH URL and a key that can push to it:

```bash
macelium setup git@github.com:<you>/macelium-state.git
```

`setup`, `diff` and `resolve` offer to upgrade macelium when there is a newer one.

## When this machine drifts

There are no desktop notifications. When a check finds a difference, each new zsh, bash or fish shell prints one line saying so, until `macelium resolve` or `macelium diff` finds nothing left:

```
macelium: this machine has drifted from macelium-state. 1 file differs. Run `macelium resolve`.
```

`setup` and `resolve` install what this needs once you give the go-ahead:

* **The line:** a line in your shell's `.local` file, such as `~/.bashrc.local`, which stays on this machine. If a startup file doesn't load its `.local` file, macelium adds the line that does. When that file is in the state repo, `resolve` asks first.
* **The checks:** a systemd user timer, which starts one whenever the [schedule](resolve.md#the-drift-checks-schedule) has one due. macelium asks systemd to keep the timer running while you're logged out (lingering). Where it can't, or there is no systemd, a new shell starts a check once one is overdue.

The checks log to `~/.local/state/macelium/logs/drift.log`. They run without your terminal's `ssh-agent`, so with an SSH URL they can't use a key that needs its passphrase typed.

## Files that differ between macOS and Linux

* **A file for one OS only:** Run `macelium config catalog os <path> macos` (or `linux`), or choose **Keep for macOS only** (or **Linux**) in `macelium resolve`. macelium leaves the file off the other OS. chezmoi run by hand doesn't know of this, or of `~/Library`, and writes every file.
* **A few lines for one OS:** Put them under a check of the OS, or in a file such as `~/.zprofile.macos` (see [Lines for one OS](configuration.md)).
* **The same file in two places**, such as VS Code's settings: See [One file in two places](state-repo.md#one-file-in-two-places).

macelium doesn't look for what only works on one OS. Before you update a Linux machine from a state repo made on a Mac, check these files:

* **`~/.ssh/config`:** If it has `UseKeychain`, Linux's `ssh` refuses the whole file, so every SSH connection fails, `git`'s included. In the state repo, put this line above it, which changes nothing on a Mac:

  ```
  IgnoreUnknown UseKeychain
  ```
* **`~/.gitconfig`:** A credential helper such as `osxkeychain` or `/opt/homebrew/bin/gh` doesn't exist on Linux. Override it there in `~/.gitconfig.local` (see [Lines for one OS](configuration.md)).
* **Your shell's startup files:** Look for `/opt/homebrew` and `/Applications`.
