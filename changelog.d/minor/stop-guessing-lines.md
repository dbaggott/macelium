- `macelium resolve` no longer points out lines that look like they're for the
  other system, or that load Oh My Zsh or Powerlevel10k where it isn't
  installed, and no longer offers to wrap or move them. To have lines take
  effect on one system alone, put them under a check of the system, or in a file
  such as `~/.zprofile.macos`, and override a git setting in
  `~/.gitconfig.local`: `docs/configuration.md` shows how. Files marked
  for one system, files whose names end in `.macos` or `.linux`, and lines
  already wrapped or moved work as before.
