# macelium

## Go toolchain

Run `go` and `make` through `mise exec --`, from the checkout or worktree you
are working in: `mise exec -- make test`, `mise exec -- go vet ./...`. That
picks up the Go version `.tool-versions` pins. An agent's shell can instead carry
the global mise Go on `PATH` or in `GOROOT`, and a build under it either fails
with `compile: version "go…" does not match go tool version "go…"` or quietly
builds with a different Go release.
