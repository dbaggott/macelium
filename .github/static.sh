#!/usr/bin/env bash
# The checks that run none of macelium, on macOS or Linux:
#   - gitleaks over the commits in a range (default origin/main..HEAD)
#   - .tool-versions' Go pin against go.mod's major.minor
#   - the release scripts' tests, .github/test-release-scripts.sh
#   - the changelog rules, .github/changelog-check.sh: under GitHub Actions
#     with no arguments, so it takes a pull request's base and author from the
#     run; elsewhere against origin/main, for the commits since
#   - shellcheck over every shell script in the repo
#   - golangci-lint and gofmt over the Go, its test build's included, as macOS
#     and as Linux compile it
# Needs gitleaks, shellcheck, go, golangci-lint and jq on PATH (exits 2 naming
# any that is missing).
# Runs every check and exits 1 if any failed.
#
# Usage: .github/static.sh [<git log range>]
set -euo pipefail

range=${1:-origin/main..HEAD}

missing=()
for tool in gitleaks shellcheck go golangci-lint jq; do
  command -v "$tool" >/dev/null || missing+=("$tool")
done
if ((${#missing[@]})); then
  echo "not on PATH: ${missing[*]}" >&2
  exit 2
fi

cd "$(git rev-parse --show-toplevel)"
failed=()

echo "== gitleaks ($range)"
gitleaks git --no-banner --redact --verbose --log-opts="$range" . || failed+=(gitleaks)

# Takes a file, and succeeds when it is a shell script: by its extension, or
# by its shebang.
is_shell_script() {
  case "$1" in
    *.sh | *.bash) return 0 ;;
  esac
  grep -Eq '^#!.*[/ ](ba|da|k)?sh([[:space:]]|$)' <<<"$(head -n 1 "$1")"
}

echo "== go version pin"
gomod_go=$(sed -nE 's/^go ([0-9]+\.[0-9]+).*/\1/p' go.mod)
pinned_go=$(sed -nE 's/^golang (.*)/\1/p' .tool-versions)
if [[ -n $gomod_go && $pinned_go == "$gomod_go" ]]; then
  echo "ok: go $gomod_go"
else
  echo ".tool-versions pins go \"$pinned_go\", go.mod needs go $gomod_go" >&2
  failed+=("go version pin")
fi

echo "== release scripts"
.github/test-release-scripts.sh || failed+=("release scripts")

echo "== changelog"
if [[ ${GITHUB_ACTIONS:-} == true ]]; then
  .github/changelog-check.sh || failed+=(changelog)
else
  .github/changelog-check.sh origin/main || failed+=(changelog)
fi

echo "== shellcheck"
while IFS= read -r -d '' f; do
  if [[ ! -f $f ]] || ! is_shell_script "$f"; then continue; fi
  if shellcheck "$f"; then
    echo "ok: $f"
  else
    failed+=("shellcheck $f")
  fi
done < <(git ls-files -z --cached --others --exclude-standard)

echo "== lint"
make --no-print-directory lint || failed+=(lint)

if ((${#failed[@]})); then
  echo
  echo "failed:"
  printf '  %s\n' "${failed[@]}"
  exit 1
fi
echo
echo "all static checks passed"
