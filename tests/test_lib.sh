# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets sandbox and out
# tests/lib.sh's own helpers.

test_lib_run_tty_fails_at_once_when_the_command_exits_before_the_awaited_text() {
  SECONDS=0
  if (run_tty --after 'never shown' y -- bash -c 'echo started') 2>"$sandbox/message"; then
    fail "run_tty did not fail"
  fi
  ((SECONDS < 5)) || fail "run_tty took ${SECONDS}s"
  assert_contains "$sandbox/message" "the command exited before the terminal showed what the answers wait for"
}

test_lib_run_tty_counts_text_written_just_before_the_exit() {
  run_tty --after started y -- bash -c 'echo started'
  assert_status 0
  assert_contains "$out" "started"
}

test_lib_wait_for_text_looks_once_more_after_the_exit() {
  echo 1 >"$sandbox/pid"
  # The process writes the text, then exits, between the look at the file and
  # the check that it is running.
  # shellcheck disable=SC2329 # wait_for_text calls it
  kill() {
    echo started >"$sandbox/shown"
    return 1
  }
  wait_for_text "$sandbox/shown" started "$sandbox/pid" || fail "wait_for_text returned $?"
}
