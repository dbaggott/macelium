- When a `resolve` or `setup` is cut off while it applies changes, such as by its
  terminal closing, the next one says so once, with when it ran and what it was
  doing: "The last resolve, on Dec 26 at 10:36, was cut off while running brew
  bundle: orbstack." `diff` says so until then.
- `macelium history local` also lists the runs that changed only packages or
  settings, as `no files changed`.
