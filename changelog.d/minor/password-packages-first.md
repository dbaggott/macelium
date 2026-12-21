- `resolve` and `setup` install and upgrade the Homebrew packages known to need
  your password before the others: App Store apps, and casks that use `sudo` to
  install, as one with a `.pkg` does, or to remove their old version. The
  summary before "Go ahead?" names them. The terminal's bell rings when a
  password prompt is left waiting.
