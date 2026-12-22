> Written by macelium {{version}}, which keeps this file up to date, so edits to it are replaced. Your own notes belong in [`../README.md`](../README.md).

# How this repo works

This is a macelium state repo: the setup every one of your machines shares, in a plain git repository. macelium keeps each machine connected to it in line with it.

## The model

- **Use your machine normally.** Install apps, edit your dotfiles, change settings, the way you always have. macelium doesn't ask you to change your setup through it.
- **The drift check tells you when there's something to decide.** A background check compares your machine with this repo every few hours, and posts a notification when they differ. `macelium diff` shows the same at any time, and changes nothing.
- **`macelium resolve` decides it.** It goes through each difference and asks what you want: make it part of every machine's setup, keep it on this machine only, bring this machine back in line with the repo, ignore it on this machine, or skip it for now. Nothing changes until you confirm, and then this repo is committed and pushed before your machine changes.
- **Shared, or this machine only.** What's in this repo goes to every machine. What belongs to one machine alone stays on it, in `~/.config/macelium/` and in `.local` files such as `~/.zshrc.local`, and never enters this repo.

Every commit macelium makes is scanned for secrets first, and the git hooks it installs in your checkout scan the commits you make yourself.

## What can be here

| Path | What it holds |
|---|---|
| `macelium.conf` | The manifest: the format this repo is written in, and settings every machine shares |
| `Brewfile` | Homebrew packages, apps, App Store apps and VS Code extensions |
| `macos.sh` | macOS settings, a declaration a line |
| `home/` | Your dotfiles, as chezmoi's source: the folder `.chezmoiroot` names, or the repo itself when there is none |
| `apps/<app>/` | An app's own hooks, checks and manual steps |
| `.macelium-catalog` | The files you added for macelium to look for |
| `.macelium/` | macelium's own files, such as this one |

## More

[macelium's README](https://github.com/dbaggott/macelium/blob/v{{version}}/README.md) covers every command and file, for the version that wrote this.
