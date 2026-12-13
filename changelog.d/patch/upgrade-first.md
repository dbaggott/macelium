- `resolve` and `diff` offer a newer macelium before anything else, so an
  upgrade that fixes a failing fetch, pull or checkout is offered before that
  failure stops the run. Going on without it, `resolve` offers it again if the
  state repo turns out to need it.
