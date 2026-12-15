- macelium now looks for the dnbg plugins' settings file where the plugins read
  it when `XDG_CONFIG_HOME` is set: `$XDG_CONFIG_HOME/dnbg-plugins/config.json`.
  Before, it always looked in `~/.config`. Where that folder is outside your
  home folder, macelium doesn't look for the file.
