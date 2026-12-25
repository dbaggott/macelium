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

test_lib_run_tty_gives_the_commands_status_when_script_fails_after_it() {
  printf '#!/bin/bash\n/usr/bin/script "$@"\nexit 1\n' >"$sandbox/bin/script"
  chmod +x "$sandbox/bin/script"
  run_tty -- bash -c 'echo started; exit 7'
  assert_status 7
}

test_lib_run_tty_ends_a_command_that_never_shows_the_awaited_text() {
  # shellcheck disable=SC2034 # run_tty reads it
  tty_answer_deadline=1
  # shellcheck disable=SC2016 # expanded by the inner bash
  if (run_tty --after 'never shown' y -- bash -c 'echo $$ >"$1"; echo started; read -r _; read -r _' _ "$sandbox/command") \
    2>"$sandbox/message"; then
    fail "run_tty did not fail"
  fi
  assert_contains "$sandbox/message" "the terminal did not show what the answers wait for in 1s"
  if kill -0 "$(<"$sandbox/command")" 2>/dev/null; then fail "the command still runs"; fi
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
