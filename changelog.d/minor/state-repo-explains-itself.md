- Your state repo now explains itself, to you and to your coding agent. A new
  state repo starts with a `README.md`, and an `AGENTS.md` and `CLAUDE.md`
  that point agents to macelium's guide for them, so an agent you ask for help
  makes changes the way macelium expects. macelium's own guides live in
  `.macelium/`, and `setup`, `diff`, `resolve` and the drift check keep them
  up to date as you upgrade, with a commit of their own when their text
  changes. An existing state repo gets them on its next run, its own
  `README.md`, `AGENTS.md` and `CLAUDE.md` only where it has none and its
  dotfiles are in a folder of their own (`.chezmoiroot`).
