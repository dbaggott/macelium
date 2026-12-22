- **Capitals and small letters in file names are matched as macOS matches
  them**, for a few letters macelium got wrong: the Greek final `ς` now counts
  as the same letter as `σ` and `Σ`, and the Turkish `İ` no longer counts as an
  `i`.
- **`macelium config catalog remove` takes out the line you named**, and `add`
  replaces it, when the catalog has another that differs from it only in
  capitals.
