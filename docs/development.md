# Development and releasing

## Development

macelium builds on macOS and Linux with the Go version pinned in [`.tool-versions`](../.tool-versions). With mise activated in your shell, it switches Go automatically when you enter the checkout; in a shell where it isn't (agent shells and scripts don't run mise's prompt hook), prefix `go` and `make` with `mise exec --`.

| Command | What it runs |
| :--- | :--- |
| `make gotest` | The Go tests: `go test -race -cover -tags harness ./...`. Some run the real `chezmoi`, so it must be on `PATH`. |
| `make shelltest` | Builds `macelium` and the test build (`make harness`), then runs every shell test in `tests/`; some use the real `chezmoi` and `mise`. |
| `make test` | `gotest`, then `shelltest`. |
| `tests/run.sh [<name pattern>]` | Only the shell tests whose name contains the pattern, such as `tests/run.sh diff`; builds first if needed. |
| `tests/run.sh --shard=<k>/<n>` | One share of the shell tests, as CI splits them into two jobs. |
| `make lint` | `golangci-lint` with and without the `harness` build tag, then checks `gofmt`; `make fmt` fixes formatting. |
| `make notifier` | Builds `Macelium.app`. `.github/verify-notifier.sh notifier/.build/Macelium.app` checks its signature, architectures and notification status. |
| `.github/check.sh [<range>]` | Every check CI runs locally except the end-to-end jobs: static checks (`.github/static.sh`: gitleaks over `<range>`, Go version pin, release-script tests, changelog check, shellcheck, lint), Go tests, `Macelium.app` build and checks, and shell tests. It needs `gitleaks`, `shellcheck`, `golangci-lint` and `jq` on `PATH`, and exits 2 naming any that is missing. |

`e2e-bootstrap` and `e2e-install` run only in CI, since they run `install.sh` and `setup` against this machine. `e2e-install-linux` runs in a container, so it runs anywhere with Docker: `goreleaser release --snapshot --clean` builds the release into `dist/`, and `.github/e2e-install-linux.sh dist ubuntu:24.04` installs it, then has a dotfile drift and resolves it. The test build, `tests/.build/macelium-harness`, runs as on another OS with `MACELIUM_HARNESS_PLATFORM` set to `linux` or `darwin`. `make build` builds `./macelium` and `make clean` removes build output.

### The chezmoi for Linux

A Linux release holds the chezmoi it was tested with, whose version and checksums are in [`.github/chezmoi.sha256`](../.github/chezmoi.sha256). `.github/fetch-chezmoi.sh <amd64|arm64> <folder>` downloads and checks it, for the release and for CI's Go tests on Linux. The weekly CI run tests chezmoi's latest release instead, and fails when it breaks the tests. To move to a newer one, replace the file's lines with those of that release's checksums file, and add a changelog fragment.

## Releasing

A PR that changes what users get adds a changelog fragment ([`changelog.d/README.md`](../changelog.d/README.md)). After it merges to `main` and CI passes on its code, on the PR itself or else on `main`, the `release-pr` workflow takes the next `VERSION`, folds the fragments into [`CHANGELOG.md`](../CHANGELOG.md), and opens a release PR that merges itself once its checks pass. That merge is the release: CI tags `v<VERSION>`, GoReleaser builds the binaries and publishes the GitHub Release, its notes the version's `CHANGELOG.md` section, and the workflow updates the Homebrew tap formula. If another PR merges first, that release PR is closed and the run the second merge starts releases both.

If a release doesn't go out, its fragments stay on `main` and the next merge releases them; `gh workflow run release-pr.yml` releases them now, and the comment at the top of [`.github/workflows/release.yml`](../.github/workflows/release.yml) says how to finish a release that failed partway.
