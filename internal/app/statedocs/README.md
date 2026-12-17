# macelium state repo

This repo holds your standard Mac setup: Homebrew packages and apps, macOS settings, dotfiles, `mise` tools, and some app settings. [**macelium**](https://github.com/dbaggott/macelium) keeps your Mac and this repo in sync in both directions.

## The macelium way

1. **Use your Mac normally** — install apps, edit dotfiles, and adjust settings as you always would.
2. **Resolve differences when notified** — macelium checks for drift on a schedule (every 4 hours by default, or on wake if your Mac slept) and alerts you when your Mac and this repo differ. Run `macelium resolve` and it walks you through each choice, so there's nothing to memorize.
3. **Customize the catalog as needed** — macelium ships with a built-in catalog of common tools and config files. If there are other files or folders you want tracked, add them with `macelium config catalog add <path or pattern>`.

macelium handles the heavy lifting — tracking changes across machines, keeping machine-specific choices local, and scanning every commit and push for secrets with `betterleaks` before anything leaves your Mac.

### The catalog

macelium does not inventory your entire Mac. It only looks for items covered by its built-in catalog and the entries you add to your personal catalog (`.macelium-catalog`).

Your catalog accepts files, patterns (such as `~/.zsh/**`), and exclusions (such as `!~/.zsh/*.local.zsh`). When multiple lines match a file, the last match decides. Add or remove entries with:

```sh
macelium config catalog add <path or pattern>
macelium config catalog remove <path or pattern>
macelium resolve
```

Once covered by your catalog, macelium detects changes automatically and walks you through adopting them into this repo.

## For the visual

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
