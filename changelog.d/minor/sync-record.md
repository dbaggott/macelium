- A file removed from the state repo on one Mac is now offered for removal on
  every other Mac that has it, instead of being offered back as new. `resolve`
  removes it by default when the copy here is unedited, and shows the edits
  first, with no default, when it is. macelium keeps its own record of what
  each Mac last synced, in `~/.local/state/macelium/`, and no longer reads or
  writes chezmoi's state. A file that only a `removed` catalog line names is no
  longer offered as "no longer tracked".
