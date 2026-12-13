# macelium state repo

This repo holds the setup your Macs share: their Homebrew packages and apps, macOS settings, dotfiles, `mise` tools and the settings of some apps. [macelium](https://github.com/dbaggott/macelium) keeps each of them in line with it.

## Working with it

Use your Mac as you always would: install apps, edit your dotfiles, change settings. macelium checks in the background and tells you when your Mac and this repo differ. You then decide, for each difference, whether it becomes part of every Mac's setup, stays on that Mac only, or is undone.

Changes start on your Mac, not here. Don't run `chezmoi` on this repo yourself: macelium uses it underneath for your dotfiles, and works out what to write and where.

Run `macelium help` to see what macelium can do. [`.macelium/README.md`](.macelium/README.md) says more about how this repo works.

## Getting help from a coding agent

This repo carries instructions for coding agents. If you get stuck, open this repo with your agent and ask it for help: it learns how macelium works, and helps you make the change the way macelium expects.

---

macelium wrote this file when it set up the repo, and never changes it. It's yours to rewrite or delete.
