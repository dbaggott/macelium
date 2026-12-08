#!/bin/bash
# Runs every test_* function in tests/test_*.sh, each in a subshell of its own
# with a fresh sandbox (tests/lib.sh), several at once, and exits 1 if any
# failed. Each test's output is printed whole, above its result, in the order
# the tests are found, once it and every test before it have ended.
#
# --shard=<k>/<n> runs the kth of n shares of those tests, dealt out in turn,
# so a file's slow tests are spread over the shares.
#
# Usage: tests/run.sh [--shard=<k>/<n>] [<name pattern>]
set -uo pipefail

shard=1 shards=1
if [[ ${1:-} == --shard=* ]]; then
  if [[ ! $1 =~ ^--shard=([1-9][0-9]*)/([1-9][0-9]*)$ ]] || ((BASH_REMATCH[1] > BASH_REMATCH[2])); then
    echo "tests/run.sh: $1 is not --shard=<k>/<n>, with k from 1 to n" >&2
    exit 2
  fi
  shard=${BASH_REMATCH[1]} shards=${BASH_REMATCH[2]}
  shift
fi
if (($# > 1)) || [[ ${1:-} == -* ]]; then
  echo "usage: tests/run.sh [--shard=<k>/<n>] [<name pattern>]" >&2
  exit 2
fi

tests_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# The tests run macelium and its test build as this checkout builds them.
make -C "$tests_dir/.." --no-print-directory build harness >/dev/null || exit
pattern=${1:-}
# More than the cores: the tests spend most of their time asleep, waiting on
# a terminal's answers or a step's ticks.
jobs=$(($(sysctl -n hw.ncpu) * 3 / 2))
((jobs >= 8)) || jobs=8
passed=0 failed=()

results=$(mktemp -d)
trap 'rm -rf "$results"' EXIT

# Takes lib.sh, the directory for results, and the test's place in the run,
# its file and its name. Runs the test, keeping its output in
# <results>/<place>, then its exit status in <results>/<place>.status.
run_test() {
  # xargs's bash starts without this script's options.
  set -uo pipefail
  (
    # shellcheck source=/dev/null
    source "$1"
    # shellcheck source=/dev/null
    source "$4"
    setup_sandbox
    "$5"
  ) >"$2/$3" 2>&1 </dev/null
  echo $? >"$2/$3.status.part" && mv "$2/$3.status.part" "$2/$3.status"
}

files=() names=() found=0
for file in "$tests_dir"/test_*.sh; do
  for name in $(bash -c 'source "$1"; declare -F' _ "$file" | awk '$3 ~ /^test_/ { print $3 }'); do
    [[ -z $pattern || $name == *$pattern* ]] || continue
    ((found++ % shards == shard - 1)) || continue
    files+=("$file") names+=("$name")
  done
done

for i in ${names[@]+"${!names[@]}"}; do
  printf '%s\0%s\0%s\0' "$i" "${files[i]}" "${names[i]}"
done | xargs -0 -n 3 -P "$jobs" "$BASH" -c "$(declare -f run_test); run_test \"\$@\"" _ "$tests_dir/lib.sh" "$results" &
runner=$!

for i in ${names[@]+"${!names[@]}"}; do
  name=${names[i]}
  # Once xargs has ended, a test with no status is one it never started.
  while [[ ! -e $results/$i.status ]] && kill -0 "$runner" 2>/dev/null; do
    sleep 0.1
  done
  if [[ -e $results/$i.status ]]; then
    cat "$results/$i"
    status=$(<"$results/$i.status")
  else
    echo "  never ran"
    status=
  fi
  if [[ $status == 0 ]]; then
    echo "ok: $name"
    ((passed++))
  else
    echo "FAILED: $name"
    failed+=("$name")
  fi
done

echo
echo "$passed passed, ${#failed[@]} failed"
((${#failed[@]} == 0))
