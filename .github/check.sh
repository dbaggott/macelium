#!/usr/bin/env bash
# The checks behind CI's checks job, all but the example's bootstrap,
# runnable locally from any checkout:
#   - gitleaks over the commits in a range (default origin/main..HEAD)
#   - mise.toml's Go pin against go.mod's major.minor
#   - shellcheck over every shell script in the repo
#   - golangci-lint and gofmt over the Go, its test build's included
#   - the Go tests, then the shell tests, tests/run.sh
# Needs gitleaks, shellcheck, go and golangci-lint on PATH (exits 2 naming
# any that is missing).
# Runs every check and exits 1 if any failed.
#
# Usage: .github/check.sh [<git log range>]
set -euo pipefail

range=${1:-origin/main..HEAD}

missing=()
for tool in gitleaks shellcheck go golangci-lint; do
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
mise_go=$(sed -nE 's/^go = "([^"]*)"/\1/p' mise.toml)
if [[ -n $gomod_go && $mise_go == "$gomod_go" ]]; then
  echo "ok: go $gomod_go"
else
  echo "mise.toml pins go \"$mise_go\", go.mod needs go $gomod_go" >&2
  failed+=("go version pin")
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

echo "== go tests"
make --no-print-directory gotest || failed+=("go tests")

echo "== shell tests"
tests/run.sh || failed+=("shell tests")

if ((${#failed[@]})); then
  echo
  echo "failed:"
  printf '  %s\n' "${failed[@]}"
  exit 1
fi
echo
echo "all checks passed"
