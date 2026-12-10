# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, out, err and status
# macelium config, this Mac's own settings, and the schedule that gates
# diff --notify.

config_file() { echo "$HOME/.config/macelium/config"; }
last_check() { echo "$HOME/.local/state/macelium/last-check"; }

# Takes how long ago, as date -v takes it (3d, 5H), and records a check then.
checked_ago() {
  mkdir -p "$(dirname "$(last_check)")"
  date -u -v-"$1" +%Y-%m-%dT%H:%M:%SZ >"$(last_check)"
}

# Fails unless the file holds exactly the text.
assert_file() {
  [[ $(cat "$1" 2>/dev/null) == "$2" ]] || fail "$(basename "$1"): $(cat "$1" 2>&1)"
}

# The lines config prints after the settings, with no state repo.
no_repo_tail=$'This Mac:\n  ignored       0 items   (macelium config ignored)\nFixed:\n  state folder    ~/.local/state/macelium\n  history folder  ~/.local/state/macelium/history\n  settings file   ~/.config/macelium/config'

test_config_lists_the_settings_where_they_come_from_and_the_fixed_locations() {
  run config
  assert_status 0
  [[ $(cat "$out") == $'Settings:\n  schedule      every 4h  (default)\n  history-days  180       (default)\n'"$no_repo_tail" ]] || fail "config: $(cat "$out")"
  run config history-days
  assert_status 0
  [[ $(cat "$out") == "history-days  180  (default)" ]] || fail "config history-days: $(cat "$out")"
  run config schedule
  assert_status 0
  [[ $(cat "$out") == "schedule  every 4h  (default)" ]] || fail "config schedule: $(cat "$out")"
  [[ ! -e $(config_file) ]] || fail "reading wrote the file"
}

test_config_sets_and_removes_the_schedule_keeping_other_lines() {
  run config schedule every 2h
  assert_status 0
  assert_contains "$out" "schedule  every 2h  (this Mac)"
  assert_file "$(config_file)" "schedule every 2h"

  printf '# mine\n\nschedule every 2h\n# end\n' >"$(config_file)"
  run config schedule daily 9
  assert_status 0
  assert_file "$(config_file)" $'# mine\n\nschedule daily 9\n# end'
  run config schedule
  [[ $(cat "$out") == "schedule  daily 9  (this Mac)" ]] || fail "config schedule: $(cat "$out")"

  run config schedule default
  assert_status 0
  assert_contains "$out" "schedule  every 4h  (default)"
  [[ ! -e $(config_file) ]] || fail "a file of comments alone was kept: $(cat "$(config_file)")"
  run config schedule default
  assert_status 0
}

test_config_refuses_a_bad_value_and_leaves_the_file() {
  mkdir -p "$HOME/.config/macelium"
  printf 'schedule daily 9\n' >"$(config_file)"
  local value
  for value in "every 99h" "every 0h" "daily 24" "daily 9:30" "hourly" "every 4h # note"; do
    # shellcheck disable=SC2086 # the value's words are separate arguments
    run config schedule $value
    assert_status 1
    assert_contains "$err" "macelium config: '$value' is not a schedule:"
    assert_file "$(config_file)" "schedule daily 9"
  done
}

test_config_refuses_an_unknown_key_and_points_manifest_keys_to_macelium_conf() {
  run config colour blue
  assert_status 1
  assert_contains "$err" "macelium config: 'colour' is not a setting. The settings are: schedule"
  local key
  for key in contract brewfile settings; do
    run config "$key" x
    assert_status 1
    assert_contains "$err" "macelium config: $key is set for every Mac in macelium.conf in the state repo, not here"
  done
  run config brewfile
  assert_status 1
  [[ ! -e $(config_file) ]] || fail "it wrote the file"
  [[ ! -s $STUB_LOG ]] || fail "it ran something: $(cat "$STUB_LOG")"
}

test_config_reports_bad_lines_and_a_write_fixes_the_schedules() {
  mkdir -p "$HOME/.config/macelium"
  printf 'scheduel every 2h\nschedule every 99h\nschedule daily 9\nschedule every 1h\n' >"$(config_file)"
  run config
  assert_status 1
  [[ $(cat "$out") == $'Settings:\n  schedule      daily 9  (this Mac)\n  history-days  180      (default)\n'"${no_repo_tail/0 items   /0 items  }" ]] || fail "config: $(cat "$out")"
  assert_order "$err" \
    'macelium config: ~/.config/macelium/config line 1: "scheduel every 2h" is not a setting' \
    'macelium config: ~/.config/macelium/config line 2: "schedule every 99h" is not a schedule: every takes <N>h, N from 1 to 24' \
    'macelium config: ~/.config/macelium/config line 4: "schedule every 1h" repeats schedule, set on line 3'
  run config schedule
  assert_status 1

  run config schedule every 6h
  assert_status 0
  assert_file "$(config_file)" $'scheduel every 2h\nschedule every 6h'
  assert_contains "$err" 'Warning: ~/.config/macelium/config line 1: "scheduel every 2h" is not a setting'
  assert_not_contains "$err" "line 2"
}

test_diff_notify_checks_when_due_and_otherwise_prints_nothing() {
  make_state macelium.conf $'contract 1\n'
  run diff --notify
  assert_status 0
  assert_contains "$out" " notified=no"
  [[ $(cat "$(last_check)") =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ ]] || fail "last-check: $(cat "$(last_check)")"

  : >"$STUB_LOG"
  run diff --notify
  assert_status 0
  [[ ! -s $out && ! -s $err ]] || fail "a tick with no check due printed"
  # The schedule may be the state repo's, so finding the checkout is all it runs.
  [[ $(cat "$STUB_LOG") == "chezmoi source-path" ]] || fail "a tick with no check due ran more than the checkout lookup: $(cat "$STUB_LOG")"

  # every 4h less the slack.
  checked_ago 3H
  run diff --notify
  [[ ! -s $out ]] || fail "a check 3h old was due"
  checked_ago 230M
  run diff --notify
  assert_contains "$out" " notified=no"
}

test_diff_notify_catches_up_once_after_missed_checks() {
  make_state macelium.conf $'contract 1\n'
  checked_ago 3d
  run diff --notify
  assert_contains "$out" " notified=no"
  run diff --notify
  [[ ! -s $out ]] || fail "the tick after the catch-up ran a check"
}

test_diff_notify_overwrites_a_last_check_that_does_not_parse_or_is_later_than_now() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$(dirname "$(last_check)")"
  local bad
  for bad in garbage "$(date -u -v+1d +%Y-%m-%dT%H:%M:%SZ)"; do
    echo "$bad" >"$(last_check)"
    run diff --notify
    assert_contains "$out" " notified=no"
    [[ $(cat "$(last_check)") != "$bad" ]] || fail "last-check $bad was kept"
  done
}

# Runs diff --notify on the test build, which retries a failed fetch at
# once, with the state repo's remote away.
run_notify_offline() {
  mv "$sandbox/state.git" "$sandbox/away.git"
  tool=$harness run diff --notify
  mv "$sandbox/away.git" "$sandbox/state.git"
  assert_status 1
  assert_contains "$out" 'git\ fetch'
}

# Takes the check's exit status once the fetch works. Checks that a check
# whose fetch alone failed leaves last-check as it was, and the next run due.
assert_failed_fetch_is_not_recorded() {
  run_notify_offline
  [[ ! -e $(last_check) ]] || fail "a failed fetch wrote last-check"
  checked_ago 5H
  local before
  before=$(cat "$(last_check)")
  run_notify_offline
  assert_file "$(last_check)" "$before"
  run diff --notify
  assert_status "$1"
  assert_contains "$out" " behind=clean "
  [[ $(cat "$(last_check)") != "$before" ]] || fail "the check after the failed fetch was not recorded"
}

test_diff_notify_does_not_record_a_check_whose_fetch_alone_failed() {
  make_state macelium.conf $'contract 1\n'
  assert_failed_fetch_is_not_recorded 0
}

test_diff_notify_does_not_record_a_failed_fetch_with_drift() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra
  assert_failed_fetch_is_not_recorded 2
  assert_contains "$out" " brew=drift "
}

test_diff_notify_records_a_failed_fetch_with_another_failed_check() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo yes\n'
  run_notify_offline
  [[ -s $(last_check) ]] || fail "last-check was not written"
}

test_diff_notify_records_a_refused_manifest() {
  make_state macelium.conf $'contract 3\n'
  run diff --notify
  assert_status 1
  assert_contains "$out" "manifest=error"
  [[ -s $(last_check) ]] || fail "last-check was not written"
}

test_diff_notify_records_a_missing_checkout() {
  chezmoi_config "$sandbox/gone"
  run diff --notify
  assert_status 1
  assert_contains "$out" " behind=error "
  [[ -s $(last_check) ]] || fail "last-check was not written"
}

test_diff_notify_follows_the_schedule_setting() {
  make_state macelium.conf $'contract 1\n'
  run config schedule every 24h
  checked_ago 5H
  run diff --notify
  [[ ! -s $out ]] || fail "every 24h ran 5h after a check"
  run config schedule every 1h
  run diff --notify
  assert_contains "$out" " notified=no"
}

test_diff_without_notify_ignores_the_schedule() {
  make_state macelium.conf $'contract 1\n'
  run config schedule every 24h
  checked_ago 1H
  local before
  before=$(cat "$(last_check)")
  run diff
  assert_status 0
  assert_contains "$out" "No changes."
  assert_file "$(last_check)" "$before"
  rm "$(last_check)"
  run diff
  [[ ! -e $(last_check) ]] || fail "diff wrote last-check"
}

test_diff_notify_with_a_bad_config_line_applies_the_good_ones_and_logs_it() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'scheduel every 2h\nschedule every 24h\n' >"$(config_file)"
  checked_ago 5H
  run diff --notify
  assert_status 0
  [[ ! -s $out ]] || fail "a bad line reset every 24h"
  rm "$(last_check)"
  run diff --notify
  assert_status 0
  local want=' notified=no config_error=~/.config/macelium/config\ line\ 1:\ \"scheduel\ every\ 2h\"\ is\ not\ a\ setting'
  [[ $(cat "$out") == *"$want" ]] || fail "the log line does not end: $want"
}

test_diff_notify_on_a_refused_manifest_logs_a_bad_config_line_last() {
  make_state macelium.conf $'contract 3\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'schedule every 99h\n' >"$(config_file)"
  run diff --notify
  assert_status 1
  assert_contains "$out" "manifest=error notified=yes manifest_error="
  local want=' config_error=~/.config/macelium/config\ line\ 1:\ \"schedule\ every\ 99h\"\ is\ not\ a\ schedule:\ every\ takes\ \<N\>h\,\ N\ from\ 1\ to\ 24'
  [[ $(cat "$out") == *"$want" ]] || fail "the log line does not end: $want"
}

# A state repo with the real chezmoi, as mac makes it.
shared_mac() {
  # shellcheck source=/dev/null
  source "$root/tests/test_write_files.sh"
  mac
}

pushed_manifest() { git --git-dir="$sandbox/state.git" show HEAD:macelium.conf; }

test_config_shared_commits_and_pushes_macelium_conf_and_this_macs_value_wins() {
  shared_mac
  run config --shared history-days 90
  assert_status 0
  assert_contains "$out" "macelium.conf now names contract 2, which takes settings: a Mac with an older macelium asks to upgrade it."
  assert_contains "$out" "history-days  90  (state repo)"
  [[ $(pushed_manifest) == $'contract 2\nhistory-days 90' ]] || fail "pushed: $(pushed_manifest)"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%s) == "macelium: set history-days to 90 for every Mac" ]] || fail "commit: $(git --git-dir="$sandbox/state.git" log -1 --format=%s)"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "status: $(git -C "$state" status --porcelain)"
  run config history-days
  [[ $(cat "$out") == "history-days  90  (state repo)" ]] || fail "config history-days: $(cat "$out")"

  run config history-days 400
  assert_status 0
  assert_contains "$out" "history-days  400  (this Mac)"
  run config --shared history-days 30
  assert_status 0
  assert_not_contains "$out" "contract"
  assert_contains "$out" "history-days  400  (this Mac)"
  # shellcheck disable=SC2016 # the backquotes are text macelium prints
  assert_contains "$out" 'This Mac'"'"'s own value overrides it here. Run `macelium config history-days default` to take it.'
  [[ $(pushed_manifest) == $'contract 2\nhistory-days 30' ]] || fail "pushed: $(pushed_manifest)"

  run config history-days default
  assert_contains "$out" "history-days  30  (state repo)"
  run config --shared history-days default
  assert_status 0
  assert_contains "$out" "history-days  180  (default)"
  [[ $(pushed_manifest) == 'contract 2' ]] || fail "pushed: $(pushed_manifest)"
  local commits
  commits=$(git --git-dir="$sandbox/state.git" rev-list --count HEAD)
  run config --shared history-days default
  assert_status 0
  [[ $(git --git-dir="$sandbox/state.git" rev-list --count HEAD) == "$commits" ]] || fail "a reset of what is not set committed"
}

test_config_shared_sets_a_schedule_of_several_words_that_diff_notify_follows() {
  shared_mac
  run config --shared schedule every 24h
  assert_status 0
  [[ $(pushed_manifest) == $'contract 2\nschedule every 24h' ]] || fail "pushed: $(pushed_manifest)"
  checked_ago 5H
  run diff --notify
  [[ ! -s $out ]] || fail "a shared every 24h ran 5h after a check"
}

test_config_shared_refuses_a_bad_value_or_no_value_and_changes_nothing() {
  shared_mac
  local before
  before=$(git --git-dir="$sandbox/state.git" rev-parse HEAD)
  run config --shared history-days 0
  assert_status 1
  assert_contains "$err" "macelium config: '0' is not a history-days: a whole number of days, from 1 to 36500"
  run config --shared history-days
  assert_status 1
  assert_contains "$err" "macelium config: --shared takes a setting and a value: schedule, history-days"
  run config --shared ignored x
  assert_status 1
  [[ $(git --git-dir="$sandbox/state.git" rev-parse HEAD) == "$before" ]] || fail "it pushed"
}

test_config_lists_the_state_repos_settings_and_its_checkout() {
  shared_mac
  git -C "$state" commit -qam x --allow-empty
  printf 'contract 2\nschedule daily 9\n' >"$state/macelium.conf"
  run config
  assert_status 0
  assert_contains "$out" "  schedule      daily 9  (state repo)"
  assert_contains "$out" "  state repo checkout  $state"
}

test_config_says_when_the_state_repos_settings_cannot_be_read() {
  make_state macelium.conf $'contract 3\nhistory-days 400\n'
  chezmoi_config "$state"
  run config
  assert_status 1
  assert_contains "$out" "history-days  unknown  (the state repo's settings can't be read)"
  [[ $(grep -c "upgrade macelium" "$err") == 1 ]] || fail "stderr: $(cat "$err")"
  run config history-days
  assert_status 1
  assert_contains "$err" "macelium config: could not read the state repo's settings: "
}
