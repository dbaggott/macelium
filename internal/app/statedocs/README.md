# macelium state repo

This repo holds your standard Mac setup: Homebrew packages and apps, macOS settings, dotfiles, `mise` tools, and some app settings. [**macelium**](https://github.com/dbaggott/macelium) keeps your Mac and this repo in sync in both directions.

## The macelium way

1. User your Mac normally -- install apps, edit dotfiles, and adjust settings as you always would.
2. Resolve differences when told to do so -- macelium automatically checks for changes on your Mac and in this repo and alerts you when there are differences to resolve. You'll be walked through what to do, there's nothing to remember.
3. Customize macelium's catalog as needed -- macelium is preconfigured with commonly used tools and their associated files and will automatically manage them. If macelium is not managing a file that you want managed, you can add it to the catalog.

Macelium does the heavy lifting -- keeping track of all your changes and making sure you don't accidentally add secrets to this repo. 

### The catalog

macelium does not inventory your entire Mac. It only looks for items covered by its built-in catalog.

If there are files or folders on your Mac that you want macelium to manage, add them to your personal catalog. Your catalog accepts files, patterns (including directories), and exclusions for paths you want to leave out; when multiple entries match a file, the last match wins. Once covered by your catalog, macelium detects changes automatically and walks you through adding them.

## The macelium way for the visual

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="macelium-flow-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="macelium-flow-light.png">
  <img alt="macelium drift detection and self-guided resolve flow" src="macelium-flow-light.png">
</picture>

## Getting help from an AI agent

macelium is agent-friendly, and this repo carries instructions for coding agents. Open this repo with your agent and ask for help whenever you want advice — it learns how macelium works and guides you through changes the way macelium expects.

---
Note: macelium will keep this file up to date automatically. If you edit it to make it yours, macelium will honor that and stop updating it.
<!-- macelium:readme-hash -->
