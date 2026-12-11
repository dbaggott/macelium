# macelium

## Go toolchain

Run `go` and `make` through `mise exec --`, from the checkout or worktree you
are working in: `mise exec -- make test`, `mise exec -- go vet ./...`. That
picks up the Go version `.tool-versions` pins. An agent's shell can instead carry
the global mise Go on `PATH` or in `GOROOT`, and a build under it either fails
with `compile: version "go…" does not match go tool version "go…"` or quietly
builds with a different Go release.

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
