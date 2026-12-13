# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, sandbox, out and status
# diff against the contract 1 fixture, a copy of example/ as it stood at
# 2b3b488, before the checks moved onto components.

# Makes the state repo a copy of the fixture.
contract1_state() {
  cp -R "$root/tests/fixtures/contract1-example" "$sandbox/state"
  make_state
}

# The keys of scheduled-check's line, in order, after its timestamp, compared
# with those a 2b3b488 build printed for the same fixture: a new check's key
# goes only after the last of them, and before tended= and notified=.
test_scheduled_check_on_contract1_keeps_the_log_lines_keys() {
  contract1_state
  run_due_check
  assert_status 2
  local keys want
  keys=$(head -n 1 "$out" | tr ' ' '\n' | tail -n +2 | cut -d = -f 1 | paste -sd ' ' -)
  want=$(sed 's/ notified$/ guard outdated tended notified/' "$root/tests/fixtures/contract1-notify-keys")
  [[ $want == *" hooks guard outdated tended notified" && $keys == "$want" ]] || fail "keys: $keys"
}

test_diff_on_contract1_lists_its_drift() {
  contract1_state
  run diff
  assert_status 2
  assert_contains "$out" "com.example.macelium-example greeting: (not set) → hello"
  assert_contains "$out" "run example (not run on this machine yet)"
  assert_contains "$out" "2 macOS settings differ · 1 job to run."
}
