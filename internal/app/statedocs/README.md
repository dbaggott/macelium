# macelium state repo

This repo holds your standard Mac setup: Homebrew packages and apps, macOS settings, dotfiles, `mise` tools, and some app settings. [**macelium**](https://github.com/dbaggott/macelium) keeps your Mac and this repo in sync in both directions.

## The macelium way

Use your Mac as usual — changes can flow in either direction:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="macelium-flow-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="macelium-flow-light.png">
  <img alt="macelium drift detection and self-guided resolve flow" src="macelium-flow-light.png">
</picture>

Install apps, edit dotfiles, and adjust settings as you always would. A scheduled background process checks for differences between your Mac and this repo and notifies you when they drift. From there, the self-guided resolve flow walks you through deciding whether each difference updates your standard setup in this repo, updates this Mac from the repo, or stays on this Mac only.

## The catalog

macelium does not inventory your entire Mac. It only looks for items covered by its built-in catalog.

If there are files or folders on your Mac that you want macelium to manage, add them to your personal catalog. Your catalog accepts files, patterns (including directories), and exclusions for paths you want to leave out; when multiple entries match a file, the last match wins. Once covered by your catalog, macelium detects changes automatically and walks you through adding them.

## Getting help from a coding agent

macelium is agent-friendly, and this repo carries instructions for coding agents. Open this repo with your agent and ask for help whenever you want advice — it learns how macelium works and guides you through changes the way macelium expects.

---
Note: macelium will keep this file up to date automatically. If you edit it to make it yours, macelium will honor that and stop updating it.
<!-- macelium:readme-hash -->
