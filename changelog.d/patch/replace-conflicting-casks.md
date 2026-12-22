- `resolve` can switch between two casks that conflict but don't install the
  same app, such as from `claude-code` to `claude-code@latest`. It downloads
  the new one, uninstalls the old one, then installs the new one, where the
  install used to fail and the uninstall was never run.
