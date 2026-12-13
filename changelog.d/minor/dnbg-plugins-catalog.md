- macelium also looks for the dnbg plugins' settings file
  (`~/.config/dnbg-plugins/config.json`). After upgrading, `diff` and the drift
  check's notification report it when this Mac has it and the state repo lacks
  it. `resolve` adds or ignores it.
