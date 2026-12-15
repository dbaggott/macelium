# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets sandbox, out, harness, tool and state
# Macelium.app, which posts the notifications: scheduled-check posting through
# it, setup and resolve asking macOS to allow it, and the line saying it is off.

asking="macOS is asking whether to allow notifications from Macelium. Click Allow to hear about drift."
off="Notifications from Macelium are off. Turn them on in System Settings > Notifications."

# Takes what the app's status prints. Installs the test build in a keg with a
# stand-in for the app, run through a symlink as Homebrew links it.
install_keg() {
  export STUB_NOTIFIER_STATUS=$1
  keg=$sandbox/Cellar/macelium/1
  mkdir -p "$keg/bin" "$keg/Macelium.app/Contents/MacOS"
  cp "$harness" "$keg/bin/macelium"
  cp "$root/tests/stubs/macelium-notifier" "$keg/Macelium.app/Contents/MacOS/Macelium"
  ln -sf "$keg/bin/macelium" "$sandbox/bin/macelium"
  tool=$sandbox/bin/macelium
}

# Runs scheduled-check on a manifest error, which it notifies about.
notify_of_an_error() {
  make_state macelium.conf $'contract 1\nbrewfiel Brewfile\n'
  run_due_check
  assert_status 1
  assert_not_contains "$STUB_LOG" "open "
  assert_not_contains "$STUB_LOG" "notifier request"
}

posted="notifier post Macelium check failed The state repo's macelium.conf has an error. Run \`macelium diff\` to see it."

test_notifier_allowed_posts_through_the_app() {
  install_keg allowed
  notify_of_an_error
  assert_contains "$STUB_LOG" "$posted"
  assert_not_contains "$STUB_LOG" "osascript"
  assert_contains "$out" " notified=yes"
  assert_not_contains "$out" "notify_error="
}

test_notifier_denied_posts_nothing() {
  install_keg denied
  notify_of_an_error
  assert_not_contains "$STUB_LOG" "notifier post"
  assert_not_contains "$STUB_LOG" "osascript"
  assert_contains "$out" " notified=off"
  assert_not_contains "$out" "notify_error="
  assert_not_contains "$out" "$off"
}

test_notifier_undetermined_posts_through_osascript() {
  install_keg undetermined
  notify_of_an_error
  assert_not_contains "$STUB_LOG" "notifier post"
  assert_contains "$STUB_LOG" "osascript"
  assert_contains "$out" " notified=yes"
  assert_not_contains "$out" "notify_error="
}

test_notifier_failing_posts_through_osascript_and_logs_why() {
  install_keg allowed
  local command
  for command in status post; do
    : >"$STUB_LOG"
    rm -rf "$sandbox/state" "$sandbox/state.git"
    export STUB_NOTIFIER_FAILS=$command
    notify_of_an_error
    assert_contains "$STUB_LOG" "osascript"
    assert_contains "$out" " notified=yes"
    assert_contains "$out" " notify_error=\\\`Macelium.app\\ $command\\\`\\ exited\\ 1:\\ stub\\ notifier\\ failure"
  done
}

test_notifier_printing_no_known_status_posts_through_osascript_and_logs_it() {
  install_keg nonsense
  notify_of_an_error
  assert_contains "$STUB_LOG" "osascript"
  assert_contains "$out" " notified=yes"
  assert_contains "$out" " notify_error=\\\`Macelium.app\\ status\\\`\\ printed:\\ nonsense"
}

test_notifier_and_osascript_failing_logs_both() {
  install_keg allowed
  export STUB_NOTIFIER_FAILS=post
  printf '#!/bin/bash\necho "stub osascript failure" >&2\nexit 1\n' >"$sandbox/bin/osascript"
  notify_of_an_error
  assert_contains "$out" " notified=failed"
  assert_contains "$out" "stub\\ notifier\\ failure\;\\ \\\`osascript\\\`\\ exited\\ 1:\\ stub\\ osascript\\ failure"
}

test_notifier_clears_when_the_check_finds_nothing() {
  install_keg allowed
  make_state macelium.conf $'contract 1\n'
  run_due_check
  assert_status 0
  assert_contains "$out" " notified=no"
  assert_not_contains "$out" "notify_error="
  [[ $(grep '^notifier ' "$STUB_LOG") == "notifier clear" ]] || fail "ran: $(grep '^notifier ' "$STUB_LOG")"
}

test_notifier_failing_to_clear_logs_why() {
  install_keg allowed
  export STUB_NOTIFIER_FAILS=clear
  make_state macelium.conf $'contract 1\n'
  run_due_check
  assert_status 0
  assert_contains "$out" " notified=no notify_error=\\\`Macelium.app\\ clear\\\`\\ exited\\ 1:\\ stub\\ notifier\\ failure"
}

test_notifier_does_not_clear_when_only_the_fetch_failed() {
  install_keg allowed
  make_state macelium.conf $'contract 1\n'
  rm -rf "$sandbox/state.git"
  run_due_check
  assert_contains "$out" " behind=error "
  assert_contains "$out" " notified=no"
  assert_not_contains "$STUB_LOG" "notifier"
}

test_resolve_does_not_clear_after_a_failed_run() {
  install_keg allowed
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_BUNDLE_FAILS=1 STUB_BREW_MISSING='Formula hello'
  run_tty r r y -- "$tool" resolve
  assert_status 1
  assert_not_contains "$STUB_LOG" "notifier clear"
}

test_resolve_and_setup_warn_when_clearing_fails() {
  install_keg allowed
  export STUB_NOTIFIER_FAILS=clear
  after_each_command assert_clear_failed
}

test_resolve_and_setup_clear_notifications_on_success() {
  install_keg allowed
  after_each_command assert_cleared
}

# Takes a function, and runs it after a resolve, then after a setup, of a
# state repo this Mac matches, with the log of calls cleared before each.
after_each_command() {
  make_state macelium.conf $'contract 1\n'
  : >"$STUB_LOG"
  run_tty -- "$tool" resolve
  "$1"
  : >"$STUB_LOG"
  run_tty -- "$tool" __bootstrap "$state"
  "$1"
}

assert_cleared() {
  assert_status 0
  assert_contains "$STUB_LOG" "notifier clear"
}

assert_clear_failed() {
  assert_status 0
  assert_contains "$out" "Couldn't clear notifications: \`Macelium.app clear\` exited 1: stub notifier failure"
}

assert_asked() {
  assert_status 0
  [[ $(grep -cF "$asking" "$out") == 1 ]] || fail "does not say once that macOS is asking"
  # With no -W, open does not wait for the app to exit.
  [[ $(grep '^open ' "$STUB_LOG") == "open $keg/Macelium.app --args request" ]] || fail "opened: $(grep '^open ' "$STUB_LOG")"
}

assert_not_asked() {
  assert_status 0
  assert_not_contains "$out" "$asking"
  assert_not_contains "$STUB_LOG" "open "
}

assert_said_off_once() {
  assert_not_asked
  [[ $(grep -cF "$off" "$out") == 1 ]] || fail "does not say once that notifications are off"
}

assert_silent() {
  assert_not_asked
  assert_not_contains "$out" "$off"
}

assert_warned() {
  assert_status 0
  assert_contains "$out" "Couldn't ask macOS to allow notifications: \`open\` exited 1: stub open failure"
  assert_not_contains "$out" "$asking"
}

test_resolve_and_setup_ask_for_permission_when_undetermined() {
  install_keg undetermined
  after_each_command assert_asked
}

test_resolve_and_setup_say_once_when_notifications_are_off() {
  install_keg denied
  after_each_command assert_said_off_once
}

test_resolve_and_setup_say_nothing_when_allowed() {
  install_keg allowed
  after_each_command assert_silent
}

test_resolve_and_setup_say_nothing_when_status_fails() {
  install_keg undetermined
  export STUB_NOTIFIER_FAILS=status
  after_each_command assert_silent
}

test_resolve_and_setup_warn_when_they_cannot_ask() {
  install_keg undetermined
  printf '#!/bin/bash\necho "stub open failure" >&2\nexit 1\n' >"$sandbox/bin/open"
  after_each_command assert_warned
}

test_resolve_that_fails_does_not_ask() {
  install_keg undetermined
  make_state macelium.conf $'contract 1\nbrewfiel Brewfile\n'
  run_tty -- "$tool" resolve
  assert_status 3
  assert_not_contains "$STUB_LOG" "notifier"
}

test_diff_says_when_notifications_are_off_and_never_asks() {
  install_keg denied
  make_state macelium.conf $'contract 1\n'
  run diff
  assert_said_off_once
  export STUB_CHEZMOI_STATUS=$' M .zshrc\n'
  run diff
  assert_status 2
  assert_order "$out" "$off" "1 file differs." "Run \`macelium resolve\` to resolve differences"
  export STUB_NOTIFIER_STATUS=undetermined
  unset STUB_CHEZMOI_STATUS
  run diff
  assert_silent
}
