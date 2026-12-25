- macelium now offers the settings files of the dnbg plugins' reviewer, author
  and orchestrator (`~/.config/dnbg-plugins/<role>/config.json`) when your state
  repo lacks them. It listed `~/.config/dnbg-plugins/config.json` four times
  instead. A bot's private key stays on its own machine: on another machine
  that gets one of these files, that bot can't post until you run
  `/dnbg-workflow:reviewer-setup` there and name its role, such as
  `/dnbg-workflow:reviewer-setup author`.
