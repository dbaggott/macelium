# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# macelium's lock, which a run that fetches or writes holds from its start to
# its end: a command that finds it held waits while someone can stop it, and
# otherwise exits or stops. A stand-in, the test build's __hold-lock, holds it.

# Takes the command the stand-in holds the lock as. Starts it, setting holder
# to its process ID, once it holds the lock; it holds it until
# release_lock.
hold_lock() {
  rm -f "$sandbox/release"
  "$harness" __hold-lock "$1" "$sandbox/release" >"$sandbox/holder.out" 2>&1 &
  holder=$!
  local tries=100
  until grep -q '^held$' "$sandbox/holder.out"; do
    kill -0 "$holder" 2>/dev/null || fail "the stand-in ended: $(cat "$sandbox/holder.out")"
    ((--tries > 0)) || fail "the stand-in took no lock in 10s"
    sleep 0.1
  done
}

# Has the stand-in end normally.
release_lock() { touch "$sandbox/release"; }

# Takes the stand-in's command. The line a command waiting for it shows,
# as an extended regular expression.
waiting_line() {
  echo "Waiting for macelium $1 \\(process $holder, started [0-9]{2}:[0-9]{2}\\) to finish\\. Press Ctrl-C to stop waiting\\."
}

# Takes the command to run once a command on the terminal is waiting for the
# lock. Runs it in the background, as soon as run_tty's terminal shows the
# wait.
once_waiting() {
  rm -f "$sandbox/typescript"
  {
    wait_for_text "$sandbox/typescript" "Press Ctrl-C to stop waiting." "$sandbox/no-pid" && "$@"
  } &
}

# What every file under the home folder and the state repo holds.
files_now() {
  (cd "$sandbox" && find home state -print0 | sort -z | xargs -0 ls -ld | awk '{ print $1, $NF }')
  find "$sandbox/home" "$sandbox/state" -type f -not -path '*/.git/*' -print0 | sort -z | xargs -0 cat
}

test_lock_held_has_a_command_on_a_terminal_wait_and_ctrl_c_stop_it_having_read_and_changed_nothing() {
  make_state macelium.conf $'contract 1\n'
  hold_lock resolve
  : >"$STUB_LOG"
  local before
  before=$(files_now)
  # tests/run.sh starts each test with SIGINT ignored, as a shell's
  # background jobs are, where a terminal's macelium has it as the default.
  # shellcheck disable=SC2016 # perl's variable
  run_tty --after "Press Ctrl-C to stop waiting." $'\x03' -- perl -e '$SIG{INT} = "DEFAULT"; exec @ARGV' "$tool" diff
  ((status != 0)) || fail "diff went on after Ctrl-C"
  grep -qE "^$(waiting_line resolve)$" "$out" || fail "no waiting line: $(cat "$out")"
  assert_not_contains "$out" "No changes"
  [[ ! -s $STUB_LOG ]] || fail "diff ran: $(cat "$STUB_LOG")"
  [[ $(files_now) == "$before" ]] || fail "files changed: $(diff <(printf '%s\n' "$before") <(files_now))"
  kill -0 "$holder" || fail "the stand-in ended"
  release_lock
}

test_lock_held_has_a_command_with_no_terminal_exit_75_and_the_scheduled_check_stay_due() {
  make_state macelium.conf $'contract 1\n'
  hold_lock resolve
  : >"$STUB_LOG"
  run diff
  assert_status 75
  grep -qE "^macelium diff: macelium resolve \\(process $holder, started [0-9]{2}:[0-9]{2}\\) is running: run this again once it has finished$" "$err" ||
    fail "err: $(cat "$err")"
  [[ ! -s $out ]] || fail "printed: $(cat "$out")"

  run_due_check
  assert_status 75
  assert_contains "$err" "macelium scheduled-check: macelium resolve (process $holder,"
  [[ ! -s $out ]] || fail "printed a log line: $(cat "$out")"
  [[ ! -s $STUB_LOG ]] || fail "ran a check or posted: $(cat "$STUB_LOG")"
  [[ ! -e $HOME/.local/state/macelium/last-check ]] || fail "recorded a check"

  release_lock
  wait "$holder" 2>/dev/null
  # The next tick, with the check still due.
  run scheduled-check
  assert_status 0
  assert_contains "$out" " notified=no"
  [[ -s $HOME/.local/state/macelium/last-check ]] || fail "recorded no check"
}

test_lock_held_has_a_command_its_holder_started_stop_at_once() {
  make_state macelium.conf $'contract 1\n'
  hold_lock resolve
  export MACELIUM_LOCK_HOLDER=$holder
  run_tty -- "$tool" diff
  assert_status 3
  grep -qE "^macelium diff: macelium resolve \\(process $holder, started [0-9]{2}:[0-9]{2}\\) started this command, and is already running macelium$" "$out" ||
    fail "out: $(cat "$out")"
  assert_not_contains "$out" "Waiting for"
  release_lock
}

test_lock_held_by_a_run_killed_has_a_waiting_command_go_on_at_once() {
  make_state macelium.conf $'contract 1\n'
  hold_lock resolve
  once_waiting kill -9 "$holder"
  local started=$SECONDS
  run_tty -- "$tool" diff
  assert_status 0
  wait "$holder" 2>/dev/null
  (($? == 137)) || fail "the stand-in was not killed"
  # The stand-in, alive, would have held the lock for a minute.
  ((SECONDS - started < 20)) || fail "diff took $((SECONDS - started))s"
  grep -qE "^$(waiting_line resolve)$" "$out" || fail "no waiting line: $(cat "$out")"
  assert_order "$out" "Press Ctrl-C to stop waiting." "No changes. This machine matches the state repo."
}

test_lock_held_by_a_run_that_ends_has_a_waiting_resolve_go_on_to_its_end() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_OUTDATED='Formula hello'
  hold_lock "config set"
  once_waiting release_lock
  run_tty --after "Upgrade it" u y -- "$tool" resolve
  assert_status 0
  wait "$holder" || fail "the stand-in did not end normally"
  grep -qE "^$(waiting_line "config set")$" "$out" || fail "no waiting line: $(cat "$out")"
  assert_order "$out" "Press Ctrl-C to stop waiting." "Changes applied."
  assert_contains "$STUB_LOG" "brew bundle --file=-"
}

# The upgraded macelium is run with no terminal, so a lock still held, or
# the variable naming the run as its own holder, would stop it at once.
test_lock_is_taken_again_by_the_self_upgrades_run() {
  make_outdated_self
  # shellcheck disable=SC2016 # expanded when the upgraded macelium runs
  printf '#!/bin/bash\necho "upgraded macelium $*" >>"$STUB_LOG"\nexec "$STUB_MACELIUM" "$@" </dev/null\n' \
    >"$STUB_BREW_PREFIX/bin/macelium"
  run_tty '' -- "$tool" diff
  assert_status 0
  assert_contains "$STUB_LOG" "upgraded macelium diff"
  assert_order "$out" "Upgrade macelium, then proceed" "Upgraded macelium to $version." "No changes. This machine matches the state repo."
  assert_not_contains "$out" "is running"
  assert_not_contains "$out" "already running"
  [[ $(head -1 "$HOME/.local/state/macelium/lock") == diff ]] || fail "lock: $(cat "$HOME/.local/state/macelium/lock")"
}
