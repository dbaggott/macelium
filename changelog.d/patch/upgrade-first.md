- `resolve` and `diff` offer a newer macelium before they fetch, pull or act
  on the checkout they found, so an upgrade that fixes a failure there is
  offered before that failure stops the run. Going on without it, `resolve`
  offers it again if the state repo turns out to need it. After a pull that
  needs a newer macelium, `diff` runs `diff` again once upgraded, rather than
  macelium with no command.
