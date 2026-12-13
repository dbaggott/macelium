- `resolve` and `setup` install and upgrade only what you decided. Homebrew
  runs `brew bundle` over just the decided entries, and mise installs just the
  decided versions plus any that a config written in the same run asks for. A
  run that decides nothing for Homebrew or mise shows no `brew bundle` or
  `mise install` step.
- Skipping a Homebrew item always works, even one in a loop or spread over
  several lines. Such an entry is refused when you choose to install or
  upgrade it instead, and the refusal asks you to give it a line of its own in
  the Brewfile.
- Any upgrade can now be held back, App Store apps and VS Code extensions
  included.
