- macelium's own files are never shared: all of `~/.config/macelium/`, its
  state, logs and clones, the state repo's checkout, chezmoi's config, the
  `.local` files it pairs with your shell startup files and `~/.gitconfig`,
  and mise's `config.local.toml`. `diff` and `resolve` never offer one as new,
  and one the state repo already has is named in a warning and never written
  to a Mac. `macelium config catalog add ~/.config/macelium/config` is now
  refused: `macelium config set <setting> <value> --state-repo` is how a
  setting is shared. A `.local` file of your own is not one of these, and can
  be added to the catalog.
