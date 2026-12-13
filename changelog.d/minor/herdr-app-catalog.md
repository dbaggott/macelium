- macelium also looks for the Herdr app's keys, settings and program list
  (`keys.json`, `settings.json` and `programs.json` in `~/.config/herdr-app`).
  After upgrading, `diff` and the drift check's notification report those this
  Mac has and the state repo lacks. `resolve` adds or ignores each.
