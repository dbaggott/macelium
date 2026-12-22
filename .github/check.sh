#!/usr/bin/env bash
# CI's checks, all but the end-to-end jobs, runnable locally from any
# checkout: .github/static.sh, which names the tools it needs, the Go tests on this
# system, Macelium.app's build and checks, then the shell tests, tests/run.sh.
# Runs every check and exits 1 if any failed, or 2 if a tool is missing.
#
# Usage: .github/check.sh [<git log range>]
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
failed=()

status=0
.github/static.sh "$@" || status=$?
case $status in
  0) ;;
  2) exit 2 ;;
  *) failed+=("static checks") ;;
esac

echo "== go tests"
make --no-print-directory gotest || failed+=("go tests")

echo "== Macelium.app"
# Under its own identifier: running the app registers it with Launch Services.
{ make --no-print-directory notifier NOTIFIER_ID=dev.dnbg.macelium.check && .github/verify-notifier.sh notifier/.build/Macelium.app; } || failed+=(Macelium.app)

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
