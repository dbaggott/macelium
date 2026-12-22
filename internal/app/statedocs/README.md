# macelium state repo

This repo holds your standard machine setup: Homebrew packages and apps, macOS settings, dotfiles, `mise` tools, and some app settings. [**macelium**](https://github.com/dbaggott/macelium) keeps your machine and this repo in sync in both directions.

## The macelium way

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="macelium-way-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="macelium-way-light.png">
  <img alt="macelium drift detection and self-guided resolve flow" src="macelium-way-light.png">
</picture>

macelium handles the heavy lifting — tracking changes across machines, keeping machine-specific choices local, and scanning every commit and push for secrets with `betterleaks` before anything leaves your machine.

### The catalog

macelium does not inventory your entire machine. It only looks for items covered by its built-in catalog of commonly used tools and the entries you add to your personal catalog.

Your catalog accepts files, patterns (such as `~/.zsh/**`), and exclusions (such as `!~/.zsh/*.local.zsh`). When multiple lines match a file, the last match decides. Add or remove entries with:

```sh
macelium config catalog add <path or pattern>
macelium config catalog remove <path or pattern>
macelium resolve
```

Once covered by your catalog, macelium detects changes automatically and walks you through adopting them into this repo.

## The macelium flow for the visual

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="macelium-flow-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="macelium-flow-light.png">
  <img alt="macelium drift detection and self-guided resolve flow" src="macelium-flow-light.png">
</picture>

## Getting help from an AI agent

macelium is agent-friendly, and this repo carries instructions (`AGENTS.md`, `CLAUDE.md`, and `.macelium/AGENTS.md`) for coding agents. Open this repo with your agent and ask for help whenever you want advice — it learns how macelium works and guides you through changes the way macelium expects.

---
Note: macelium will keep this file up to date automatically. If you edit it to make it yours, macelium will honor that and stop updating it.
<!-- macelium:readme-hash -->
