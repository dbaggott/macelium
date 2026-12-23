- `install.sh` now also installs macelium on Linux (x86_64 and arm64), for your
  dotfiles alone. This is an early version. It needs `git`, and neither root nor
  Homebrew. It installs in `~/.local`, with the chezmoi macelium runs, and
  leaves a chezmoi of your own alone. `setup`, `diff` and `resolve` offer to
  upgrade it, as on a Mac.
