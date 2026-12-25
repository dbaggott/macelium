- When a scheduled check fails, its line in `drift.log` holds the whole error,
  still on one line, rather than the error's first and last lines, which for a
  state repo that can't be fetched left out the cause.
- `macelium setup` no longer explains signing in over HTTPS for a state repo at
  an SSH URL. When it asks for the URL, the explanation comes after the answer,
  for an HTTPS URL alone.
- On Linux, the drift message is listed with the shell it is for, as "drift
  message in zsh", so two shells' no longer read as a repeat.
