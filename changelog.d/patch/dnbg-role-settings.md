- macelium now offers the settings files of the dnbg plugins' reviewer, author
  and orchestrator (`~/.config/dnbg-plugins/<role>/config.json`) when your state
  repo lacks them. It listed `~/.config/dnbg-plugins/config.json` four times
  instead. A bot's private key stays on its own machine, so on each other Mac
  that gets these files, run `/dnbg-workflow:reviewer-setup` to connect it.
