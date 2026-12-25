- When the scheduled check can't fetch the state repo, its line in `drift.log`
  gives the cause, such as `Permission denied (publickey)`, rather than the end
  of git's general advice. `macelium diff` leaves that advice out too.
- `macelium setup` no longer explains signing in over HTTPS for a state repo at
  an SSH URL. When it asks for the URL, the explanation comes after the answer,
  for an HTTPS URL alone.
- On Linux, the drift message is listed with the shell it is for, as "drift
  message in zsh", so two shells' no longer read as a repeat.
