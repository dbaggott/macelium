- `resolve` and `diff` offer a newer macelium before they fetch, pull or act
  on the checkout they found, so an upgrade that fixes a failure there is
  offered before that failure stops the run. Going on without it, `resolve`,
  `diff` and `setup` offer it again if the state repo turns out to need it,
  and `diff` now offers it for a state repo already written to a newer
  contract. After that upgrade, `diff` runs `diff` again, rather than macelium
  with no command, and exiting at that question ends `diff` with status 1,
  not 0.
