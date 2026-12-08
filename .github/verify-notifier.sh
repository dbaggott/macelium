#!/usr/bin/env bash
# Checks a built Macelium.app: its signature, that it has both architectures,
# and that it can read whether notifications are allowed.
#
# Usage: .github/verify-notifier.sh <path to Macelium.app>
set -euo pipefail

(($# == 1)) || {
  echo "usage: $0 <path to Macelium.app>" >&2
  exit 2
}
exe=$1/Contents/MacOS/Macelium
failed=0

if codesign --verify --strict "$1"; then
  echo "ok: signature"
else
  echo "FAILED: codesign --verify --strict $1"
  failed=1
fi

archs=$(lipo -archs "$exe") || true
if [[ " $archs " == *" arm64 "* && " $archs " == *" x86_64 "* ]]; then
  echo "ok: architectures $archs"
else
  echo "FAILED: architectures '$archs'"
  failed=1
fi

status=$("$exe" status) || true
case $status in
  allowed | denied | undetermined) echo "ok: status $status" ;;
  *)
    echo "FAILED: status printed '$status'"
    failed=1
    ;;
esac

exit "$failed"
