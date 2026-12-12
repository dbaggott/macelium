# macelium

## Go toolchain

Run `go` and `make` through `mise exec --`, from the checkout or worktree you
are working in: `mise exec -- make test`, `mise exec -- go vet ./...`. That
picks up the Go version `.tool-versions` pins. An agent's shell can instead carry
the global mise Go on `PATH` or in `GOROOT`, and a build under it either fails
with `compile: version "go…" does not match go tool version "go…"` or quietly
builds with a different Go release.

## A run's flow follows ARCHITECTURE.md

`ARCHITECTURE.md` lists the phases of `setup`, `diff` and `resolve` and the
principles they follow. A change to how a run flows follows its principles
and keeps its lists and departures true. Changing a principle needs the
operator's sign-off, recorded in the issue or PR that makes it: a change that
can't follow one is a question for the operator, not a principle to edit.

## Every user-facing change is a release

A PR that changes what a user gets (the binary, `Macelium.app`, `install.sh`,
the Homebrew formula `release.yml` writes) adds a changelog fragment,
`changelog.d/<level>/<slug>.md`, saying what changed for the user
(`changelog.d/README.md`). It never edits the version or adds a version
section to `CHANGELOG.md`: after it merges, the release-pr workflow takes the
next version, folds the fragments in, and opens a release PR that merges
itself, which releases it. A PR that changes only tests, CI or contributor docs
adds none, and one that changes a shipping path with no visible effect carries
a `No-changelog: <reason>` commit trailer instead.

The level is the semver bump: `major` for a change that breaks an existing
command, flag, config or output a script could rely on; `minor` for a new
feature; `patch` for a fix.

## Every configuration format change bumps a contract

A configuration file whose format macelium defines belongs to one of two
contracts, by where it lives:

- the **state repo's**, declared by `contract` in `macelium.conf`:
  `macelium.conf`, `.macelium-catalog`, `macos.sh`, and each app folder's
  `watches` and `manual-steps`;
- the **Mac contract**, declared by `~/.config/macelium/contract`, contract 1
  when there is none: `ignored`, `config` and `macos.local.sh` in that folder.

A change to one of those formats bumps its side's contract (`app.KnownContract`
or `machine.KnownContract`), keeps reading every
older contract, and adds a fixture of the new contract under
`tests/fixtures/`, read by a test. The contract is raised by the first write
that needs the new format, never by an upgrade alone, and nothing macelium
does lowers it. A format both sides share, such as the settings grammar of
`macos.sh` and `macos.local.sh`, bumps both.

Two classes are outside the rule:

- **Another tool's format**: `Brewfile`, `Brewfile.local`, mise's config files
  including `config.local.toml`, and chezmoi's config and sources. Their own
  tools version them.
- **macelium's state and caches**, everything under `~/.local/state/macelium/`.
  They record what macelium did, not what it should do, so a reader treats
  one it can't parse as absent, rebuilding or skipping it, and never acts on a
  misreading.
