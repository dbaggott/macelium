# macelium

## Go toolchain

Run `go` and `make` through `mise exec --`, from the checkout or worktree you
are working in: `mise exec -- make test`, `mise exec -- go vet ./...`. That
picks up the Go version `mise.toml` pins. An agent's shell can instead carry
the global mise Go on `PATH` and in `GOROOT`, and a build under it fails with
`compile: version "go<pinned>" does not match go tool version "go<global>"`.
