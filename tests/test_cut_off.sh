# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# shellcheck disable=SC2016 # a $ in quotes is a script's
# What the next run says of one that was cut off while it applied changes, and
# how macelium history local lists it.

# hold_lock and the like, without the tests of the file they are in.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_lock.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

# A state repo that lists two packages, one with an upgrade.
upgrade_due() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  export STUB_BREW_OUTDATED='Formula hello'
}

# Takes the start of a brew command line. Has brew kill macelium when it is
# run with it, until spare_macelium.
kill_macelium_on() {
  mv "$sandbox/bin/brew" "$sandbox/bin/brew-stub"
  printf '#!/bin/bash\nif [[ "$*" == "%s"* ]]; then kill -9 $PPID; exit 137; fi\nexec "$(dirname "$0")/brew-stub" "$@"\n' "$1" >"$sandbox/bin/brew"
  chmod +x "$sandbox/bin/brew"
}
spare_macelium() { mv "$sandbox/bin/brew-stub" "$sandbox/bin/brew"; }

# Runs the command given, macelium's upgrade of hello, and has it killed.
cut_off() {
  run_tty --after "Upgrade it" u y -- "$@"
  spare_macelium
  assert_status 137
}

# Takes what a run was doing, as an extended regular expression, and the run's
# command, resolve when not given.
cut_off_line() {
  echo "The last ${2:-resolve}, on [A-Z][a-z]{2} [0-9]{1,2} at [0-9]{2}:[0-9]{2}, was cut off while $1\\."
}

assert_says_cut_off() {
  grep -qE "$(cut_off_line "$@")" "$err" || fail "doesn't say: $(cut_off_line "$@")"
}

# Takes a file name part, whether the run was applying, and whether it ended.
# Writes the record of a resolve that started then.
record_of() {
  local folder=$HOME/.local/state/macelium/history/$1
  mkdir -p "$folder"
  jq -n --argjson applying "$2" --argjson ended "$3" \
    '{command: "resolve", version: "1.0.0", started: "2026-12-08T09:12:05Z", repo: {}, entries: []}
      + (if $applying then {applying: "2026-12-08T09:12:35Z"} else {} end) + (if $ended then {ended: "2026-12-08T09:13:05Z"} else {} end)' >"$folder/run.json"
}

test_cut_off_during_brew_bundle_is_told_by_diff_until_a_resolve_tells_it_once() {
  upgrade_due
  kill_macelium_on "bundle --file=-"
  cut_off "$tool" resolve
  run history local
  assert_contains "$out" "resolve  no files changed   interrupted"
  unset STUB_BREW_OUTDATED
  run diff
  assert_status 0
  assert_says_cut_off "running brew bundle: hello"
  run diff
  assert_says_cut_off "running brew bundle: hello"
  run_tty -- "$tool" resolve
  assert_status 0
  assert_says_cut_off "running brew bundle: hello"
  run_tty -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "cut off"
  run diff
  assert_not_contains "$err" "cut off"
  # Told, it is still a run that was interrupted.
  run history local
  assert_contains "$out" "resolve  no files changed   interrupted"
}

test_cut_off_between_logged_steps_says_it_was_applying_changes() {
  upgrade_due
  export STUB_BREW_BUNDLE_OUTPUT='Upgrading hello'
  kill_macelium_on "info --formula hello"
  cut_off "$tool" resolve
  run diff
  assert_says_cut_off "applying changes"
}

test_cut_off_setup_is_told_by_the_next_resolve() {
  upgrade_due
  kill_macelium_on "bundle --file=-"
  cut_off "$harness" __bootstrap "$state"
  unset STUB_BREW_OUTDATED
  run_tty -- "$tool" resolve
  assert_says_cut_off "running brew bundle: hello" "[a-z_]*(setup|bootstrap)[^,]*"
}

test_cut_off_is_told_once_by_setup() {
  make_state macelium.conf $'contract 1\n'
  record_of 2026-12-08-091205 true false
  chezmoi_config "$state"
  run_tty '' -- "$tool" setup
  assert_status 0
  assert_says_cut_off "applying changes"
  run diff
  assert_status 0
  assert_not_contains "$err" "cut off"
}

test_cut_off_says_nothing_after_a_run_that_ended() {
  upgrade_due
  # Declined at the go-ahead, failed, then finished.
  run_tty --after "Upgrade it" u n -- "$tool" resolve
  assert_status 0
  run diff
  assert_not_contains "$err" "cut off"
  export STUB_BREW_BUNDLE_FAILS=1
  run_tty --after "Upgrade it" u y -- "$tool" resolve
  assert_status 1
  run diff
  assert_not_contains "$err" "cut off"
  run history local
  assert_contains "$out" "resolve  no files changed   failed"
  unset STUB_BREW_BUNDLE_FAILS
  run_tty --after "Upgrade it" u y -- "$tool" resolve
  assert_status 0
  run diff
  assert_not_contains "$err" "cut off"
}

test_cut_off_says_nothing_after_a_run_that_stopped_with_a_reason() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}' STUB_BREW_UNLISTED=extra
  printf '#!/bin/bash\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  [[ $(jq -r '[(.applying != null | tostring), .status.state] | join(" ")' "$HOME"/.local/state/macelium/history/*/run.json) == "true stopped" ]] ||
    fail "the record: $(cat "$HOME"/.local/state/macelium/history/*/run.json)"
  run diff
  assert_not_contains "$err" "cut off"
}

test_cut_off_ignores_the_open_record_of_a_run_that_was_not_applying() {
  make_state macelium.conf $'contract 1\n'
  record_of 2026-12-08-091205 false false
  run diff
  assert_status 0
  assert_not_contains "$err" "cut off"
}

test_cut_off_is_not_said_of_a_resolve_still_running() {
  make_state macelium.conf $'contract 1\n'
  record_of 2026-12-08-091205 true false
  hold_lock resolve
  run diff
  assert_status 75
  assert_not_contains "$err" "cut off"
  # One that waits for it finds that it ended.
  # shellcheck disable=SC2329 # once_waiting calls it
  end_it() { record_of 2026-12-08-091205 true true && release_lock; }
  once_waiting end_it
  run_tty -- "$tool" diff
  assert_status 0
  assert_not_contains "$out" "cut off"
}

test_cut_off_a_resolve_with_nothing_to_apply_leaves_no_record() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  run_tty -- "$tool" resolve
  assert_status 0
  [[ ! -e $HOME/.local/state/macelium/history ]] || fail "it left $(ls "$HOME/.local/state/macelium/history")"
}

test_cut_off_a_malformed_record_stops_nothing() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$HOME/.local/state/macelium/history/2026-12-08-091205"
  echo '{"applying": tr' >"$HOME/.local/state/macelium/history/2026-12-08-091205/run.json"
  run diff
  assert_status 0
  run_tty -- "$tool" resolve
  assert_status 0
  chezmoi_config "$state"
  run_tty '' -- "$tool" setup
  assert_status 0
}
