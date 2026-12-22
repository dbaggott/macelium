- `resolve` can switch between two casks that Homebrew won't install side by
  side, such as from `claude-code` to `claude-code@latest`. It downloads the
  new one, uninstalls the old one, then installs the new one, where the install
  used to fail and the uninstall was never run.
