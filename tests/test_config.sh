# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, out, err and status
# macelium config, this Mac's own settings, and the schedule that gates
# scheduled-check.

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

# The header of what config get prints for each setting, with no state repo
# and with one named state.
schedule_header='Setting    Current    This machine   State repo   Default'
days_header='Setting        Current   This machine   State repo   Default'
days_header_state='Setting        Current   This machine   state   Default'

test_config_lists_the_settings_in_each_place_the_lists_and_the_locations() {
  run config
  assert_status 0
  local want
  IFS= read -r -d '' want <<'TEXT'
Settings         Current    This machine   State repo   Default
  schedule       every 4h   –              –            every 4h
  history-days   180        –              –            180

  Set on this machine   macelium config set <setting> <value>
  Remove a value        macelium config unset <setting>

What macelium tracks
  ignored   0 on this machine

  Show or change   macelium config ignored

Where macelium keeps things (built in, can't be changed)
  State folder     ~/.local/state/macelium
  History folder   ~/.local/state/macelium/history
  Settings file    ~/.config/macelium/config
TEXT
  [[ $(cat "$out") == "${want%$'\n'}" ]] || fail "config: $(cat "$out")"
  run config get history-days
  assert_status 0
  [[ $(cat "$out") == "$days_header"$'\nhistory-days   180       –              –            180' ]] || fail "config get history-days: $(cat "$out")"
  run config get schedule
  assert_status 0
  [[ $(cat "$out") == "$schedule_header"$'\nschedule   every 4h   –              –            every 4h' ]] || fail "config get schedule: $(cat "$out")"
  [[ ! -e $(config_file) ]] || fail "reading wrote the file"
}

test_config_sets_and_unsets_the_schedule_keeping_other_lines() {
  run config set schedule every 2h
  assert_status 0
  [[ $(cat "$out") == "Set schedule on this machine to every 2h."$'\n\n'"$schedule_header"$'\nschedule   every 2h   every 2h       –            every 4h' ]] || fail "set: $(cat "$out")"
  assert_not_contains "$out" "macelium history"
  assert_file "$(config_file)" "schedule every 2h"

  printf '# mine\n\nschedule every 2h\n# end\n' >"$(config_file)"
  run config set schedule daily 9
  assert_status 0
  assert_contains "$out" "Changed schedule on this machine from every 2h to daily 9."
  assert_file "$(config_file)" $'# mine\n\nschedule daily 9\n# end'
  run config set schedule daily 9
  assert_status 0
  assert_contains "$out" "schedule is already daily 9 on this machine."

  run config unset schedule
  assert_status 0
  assert_contains "$out" "Removed schedule from this machine (was daily 9)."
  assert_contains "$out" "$schedule_header"$'\nschedule   every 4h   –              –            every 4h'
  assert_file "$(config_file)" $'# mine\n\n# end'
  run config unset schedule
  assert_status 0
  assert_contains "$out" "schedule isn't set on this machine."
  assert_file "$(config_file)" $'# mine\n\n# end'
  printf 'schedule every 2h\n' >"$(config_file)"
  run config unset schedule
  assert_status 0
  [[ ! -e $(config_file) ]] || fail "an empty settings file was kept: $(cat "$(config_file)")"
}

test_config_refuses_a_bad_value_and_leaves_the_file() {
  mkdir -p "$HOME/.config/macelium"
  printf 'schedule daily 9\n' >"$(config_file)"
  local value
  for value in "every 99h" "every 0h" "daily 24" "daily 9:30" "hourly" "every 4h # note" "default"; do
    # shellcheck disable=SC2086 # the value's words are separate arguments
    run config set schedule $value
    assert_status 1
    assert_contains "$err" "macelium config set: '$value' is not a schedule:"
    assert_file "$(config_file)" "schedule daily 9"
  done
}

# shellcheck disable=SC2016 # the backquotes are text macelium prints
test_config_refuses_unknown_settings_and_commands_and_missing_arguments() {
  run config set colour blue
  assert_status 1
  assert_contains "$err" "macelium config set: 'colour' is not a setting. The settings are: schedule, history-days"
  local key
  for key in contract brewfile settings; do
    run config set "$key" x
    assert_status 1
    assert_contains "$err" "macelium config set: $key is declared in the state repo's macelium.conf, not set with config"
  done
  run config get brewfile
  assert_status 1
  run config schedule
  assert_status 1
  assert_contains "$err" 'macelium config: '"'"'schedule'"'"' is a setting: run `macelium config get schedule` to see it, or `macelium config set schedule <value>` to change it'
  run config frobnicate
  assert_status 1
  assert_contains "$err" "macelium config: unknown command 'frobnicate'"
  run config set schedule
  assert_status 1
  assert_contains "$err" "macelium config set: no value given for schedule. Run \`macelium config unset schedule\` to remove it"
  run config set schedule ''
  assert_status 1
  assert_contains "$err" "macelium config set: no value given for schedule."
  run config set shedule
  assert_status 1
  assert_contains "$err" "macelium config set: 'shedule' is not a setting."
  run config unset
  assert_status 1
  assert_contains "$err" "macelium config unset: no setting given. The settings are: schedule, history-days"
  run config unset schedule every
  assert_status 1
  assert_contains "$err" "macelium config unset: unexpected argument 'every'"
  [[ ! -e $(config_file) ]] || fail "it wrote the file"
  [[ ! -s $STUB_LOG ]] || fail "it ran something: $(cat "$STUB_LOG")"
}

test_config_reports_bad_lines_and_a_write_fixes_the_schedules() {
  mkdir -p "$HOME/.config/macelium"
  printf 'scheduel every 2h\nschedule every 99h\nschedule daily 9\nschedule every 1h\n' >"$(config_file)"
  run config
  assert_status 1
  assert_contains "$out" "  schedule       daily 9   daily 9        –            every 4h"
  assert_order "$err" \
    'macelium config: ~/.config/macelium/config line 1: "scheduel every 2h" is not a setting' \
    'macelium config: ~/.config/macelium/config line 2: "schedule every 99h" is not a schedule: every takes <N>h, N from 1 to 24' \
    'macelium config: ~/.config/macelium/config line 4: "schedule every 1h" repeats schedule, set on line 3'
  run config get schedule
  assert_status 1

  run config set schedule every 6h
  assert_status 0
  assert_file "$(config_file)" $'scheduel every 2h\nschedule every 6h'
  assert_contains "$err" 'Warning: ~/.config/macelium/config line 1: "scheduel every 2h" is not a setting'
  assert_not_contains "$err" "line 2"
}

test_config_set_to_the_value_in_effect_removes_its_repeats() {
  mkdir -p "$HOME/.config/macelium"
  printf 'schedule daily 9\nschedule every 1h\n' >"$(config_file)"
  run config set schedule daily 9
  assert_status 0
  assert_contains "$out" "schedule is already daily 9 on this machine. Rewrote its lines in ~/.config/macelium/config."
  assert_file "$(config_file)" "schedule daily 9"
  assert_not_contains "$err" "repeats"
}

test_config_unset_removes_a_setting_whose_only_line_is_bad() {
  mkdir -p "$HOME/.config/macelium"
  printf '# mine\nschedule every 99h\n' >"$(config_file)"
  run config unset schedule
  assert_status 0
  assert_contains "$out" "Removed schedule's bad lines from this machine."
  assert_file "$(config_file)" "# mine"
  assert_not_contains "$err" "every 99h"
}

test_scheduled_check_checks_when_due_and_otherwise_prints_nothing() {
  make_state macelium.conf $'contract 1\n'
  run scheduled-check
  assert_status 0
  assert_contains "$out" " notified=no"
  [[ $(cat "$(last_check)") =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ ]] || fail "last-check: $(cat "$(last_check)")"

  : >"$STUB_LOG"
  run scheduled-check
  assert_status 0
  [[ ! -s $out && ! -s $err ]] || fail "a tick with no check due printed"
  # The schedule may be the state repo's, so finding the checkout is all it runs.
  [[ $(cat "$STUB_LOG") == "chezmoi source-path" ]] || fail "a tick with no check due ran more than the checkout lookup: $(cat "$STUB_LOG")"

  # every 4h less the slack.
  checked_ago 3H
  run scheduled-check
  [[ ! -s $out ]] || fail "a check 3h old was due"
  checked_ago 230M
  run scheduled-check
  assert_contains "$out" " notified=no"
}

# shellcheck disable=SC2016 # the backticks quote a command
test_scheduled_check_on_a_terminal_with_no_check_due_says_so() {
  make_state macelium.conf $'contract 1\n'
  checked_ago 1H
  local before
  before=$(cat "$(last_check)")
  run_tty -- "$tool" scheduled-check
  assert_status 0
  assert_contains "$out" "No check is due: the last ran at "
  assert_contains "$out" 'Run `macelium scheduled-check --now` to check now, or `macelium diff` to see how this machine differs.'
  assert_not_contains "$out" "notified="
  assert_file "$(last_check)" "$before"
}

test_scheduled_check_now_checks_with_none_due_and_leaves_the_schedule() {
  make_state macelium.conf $'contract 1\n'
  checked_ago 1H
  local before
  before=$(cat "$(last_check)")
  run scheduled-check --now
  assert_status 0
  assert_contains "$out" " behind=clean "
  assert_contains "$out" " notified=no"
  assert_file "$(last_check)" "$before"
}

test_diff_notify_still_runs_the_scheduled_check() {
  make_state macelium.conf $'contract 1\n'
  run diff --notify
  assert_status 0
  assert_contains "$out" " notified=no"
  [[ -s $(last_check) ]] || fail "last-check was not written"
}

# The service sends stdout to its log: a phase's message, shown as it is
# raised on a run someone watches, stays out of it, and the warnings go in
# the line.
test_scheduled_check_prints_one_line_with_its_warnings() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra
  # A commit never pushed, behind the upstream, so the checkout can't be
  # fast-forwarded and the run warns.
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m one
  git -C "$state" push -q --no-verify 2>/dev/null
  git -C "$state" reset -q --hard HEAD~1
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m mine
  run scheduled-check
  assert_status 2
  [[ $(wc -l <"$out") -eq 1 ]] || fail "stdout is not one line: $(cat "$out")"
  assert_contains "$out" " brew=drift "
  assert_contains "$out" " warnings="
  assert_contains "$out" "could not bring"
}

test_scheduled_check_catches_up_once_after_missed_checks() {
  make_state macelium.conf $'contract 1\n'
  checked_ago 3d
  run scheduled-check
  assert_contains "$out" " notified=no"
  run scheduled-check
  [[ ! -s $out ]] || fail "the tick after the catch-up ran a check"
}

test_scheduled_check_overwrites_a_last_check_that_does_not_parse_or_is_later_than_now() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$(dirname "$(last_check)")"
  local bad
  for bad in garbage "$(date -u -v+1d +%Y-%m-%dT%H:%M:%SZ)"; do
    echo "$bad" >"$(last_check)"
    run scheduled-check
    assert_contains "$out" " notified=no"
    [[ $(cat "$(last_check)") != "$bad" ]] || fail "last-check $bad was kept"
  done
}

# Runs scheduled-check on the test build, which retries a failed fetch at
# once, with the state repo's remote away.
run_notify_offline() {
  mv "$sandbox/state.git" "$sandbox/away.git"
  tool=$harness run scheduled-check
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
  run scheduled-check
  assert_status "$1"
  assert_contains "$out" " behind=clean "
  [[ $(cat "$(last_check)") != "$before" ]] || fail "the check after the failed fetch was not recorded"
}

test_scheduled_check_does_not_record_a_check_whose_fetch_alone_failed() {
  make_state macelium.conf $'contract 1\n'
  assert_failed_fetch_is_not_recorded 0
}

test_scheduled_check_does_not_record_a_failed_fetch_with_drift() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra
  assert_failed_fetch_is_not_recorded 2
  assert_contains "$out" " brew=drift "
}

test_scheduled_check_records_a_failed_fetch_with_another_failed_check() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo yes\n'
  run_notify_offline
  [[ -s $(last_check) ]] || fail "last-check was not written"
}

test_scheduled_check_records_a_refused_manifest() {
  make_state macelium.conf $'contract 4\n'
  run scheduled-check
  assert_status 1
  assert_contains "$out" "manifest=error"
  [[ -s $(last_check) ]] || fail "last-check was not written"
}

test_scheduled_check_records_a_missing_checkout() {
  chezmoi_config "$sandbox/gone"
  run scheduled-check
  assert_status 1
  assert_contains "$out" " checkout=error notified=yes checkout_error="
  [[ -s $(last_check) ]] || fail "last-check was not written"
}

test_scheduled_check_follows_the_schedule_setting() {
  make_state macelium.conf $'contract 1\n'
  run config set schedule every 24h
  checked_ago 5H
  run scheduled-check
  [[ ! -s $out ]] || fail "every 24h ran 5h after a check"
  run config set schedule every 1h
  run scheduled-check
  assert_contains "$out" " notified=no"
}

test_diff_ignores_the_schedule() {
  make_state macelium.conf $'contract 1\n'
  run config set schedule every 24h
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

test_scheduled_check_with_a_bad_config_line_applies_the_good_ones_and_logs_it() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'scheduel every 2h\nschedule every 24h\n' >"$(config_file)"
  checked_ago 5H
  run scheduled-check
  assert_status 0
  [[ ! -s $out ]] || fail "a bad line reset every 24h"
  rm "$(last_check)"
  run scheduled-check
  assert_status 0
  local want=' notified=no config_error=~/.config/macelium/config\ line\ 1:\ \"scheduel\ every\ 2h\"\ is\ not\ a\ setting'
  [[ $(cat "$out") == *"$want" ]] || fail "the log line does not end: $want"
}

test_scheduled_check_on_a_refused_manifest_logs_a_bad_config_line_last() {
  make_state macelium.conf $'contract 4\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'schedule every 99h\n' >"$(config_file)"
  run scheduled-check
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

# shellcheck disable=SC2016 # the backquotes are text macelium prints
test_config_set_state_repo_says_what_unsetting_this_macs_value_would_use() {
  shared_mac
  run config set history-days 90
  run config set history-days 90 --state-repo
  assert_status 0
  assert_not_contains "$out" "is in effect"
  run config unset history-days --state-repo
  assert_status 0
  assert_contains "$out" 'This machine'"'"'s 90 is in effect. To use the default 180, run `macelium config unset history-days`.'
  run config set history-days 180
  run config set history-days 30 --state-repo
  assert_status 0
  assert_contains "$out" 'This machine'"'"'s 180 is in effect. To use state'"'"'s 30, run `macelium config unset history-days`.'
  run config unset history-days --state-repo
  assert_status 0
  assert_not_contains "$out" "is in effect"
}

# shellcheck disable=SC2016 # the backquotes are text macelium prints
test_config_set_state_repo_commits_and_pushes_macelium_conf_and_this_macs_value_wins() {
  shared_mac
  run config set history-days 90 --state-repo
  assert_status 0
  assert_contains "$out" "Set history-days in state to 90."
  assert_not_contains "$out" "contract"
  assert_contains "$out" "$days_header_state"$'\nhistory-days   90        –              90      180'
  [[ $(pushed_manifest) == $'contract 2\nhistory-days 90' ]] || fail "pushed: $(pushed_manifest)"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%s) == "macelium: set history-days to 90" ]] || fail "commit: $(git --git-dir="$sandbox/state.git" log -1 --format=%s)"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "status: $(git -C "$state" status --porcelain)"
  run config get history-days
  [[ $(cat "$out") == "$days_header_state"$'\nhistory-days   90        –              90      180' ]] || fail "config get history-days: $(cat "$out")"

  run config set history-days 400
  assert_status 0
  assert_contains "$out" "$days_header_state"$'\nhistory-days   400       400        90      180'
  run config set --state-repo history-days 30
  assert_status 0
  assert_contains "$out" "Changed history-days in state from 90 to 30."
  assert_not_contains "$out" "contract"
  assert_contains "$out" "$days_header_state"$'\nhistory-days   400       400        30      180'
  assert_contains "$out" 'This machine'"'"'s 400 is in effect. To use state'"'"'s 30, run `macelium config unset history-days`.'
  [[ $(pushed_manifest) == $'contract 2\nhistory-days 30' ]] || fail "pushed: $(pushed_manifest)"

  run config unset history-days
  assert_contains "$out" "$days_header_state"$'\nhistory-days   30        –              30      180'
  run config unset history-days --state-repo
  assert_status 0
  assert_contains "$out" "Removed history-days from state (was 30)."
  assert_contains "$out" "$days_header_state"$'\nhistory-days   180       –              –       180'
  [[ $(pushed_manifest) == 'contract 2' ]] || fail "pushed: $(pushed_manifest)"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%s) == "macelium: remove history-days" ]] || fail "commit: $(git --git-dir="$sandbox/state.git" log -1 --format=%s)"
  local commits
  commits=$(git --git-dir="$sandbox/state.git" rev-list --count HEAD)
  run config unset history-days --state-repo
  assert_status 0
  assert_contains "$out" "history-days isn't set in state."
  [[ $(git --git-dir="$sandbox/state.git" rev-list --count HEAD) == "$commits" ]] || fail "an unset of what is not set committed"
}

test_config_set_state_repo_sets_a_schedule_of_several_words_that_the_scheduled_check_follows() {
  shared_mac
  run config set --state-repo schedule every 24h
  assert_status 0
  [[ $(pushed_manifest) == $'contract 2\nschedule every 24h' ]] || fail "pushed: $(pushed_manifest)"
  checked_ago 5H
  run scheduled-check
  [[ ! -s $out ]] || fail "a schedule every 24h in the state repo ran 5h after a check"
}

test_config_set_state_repo_refuses_a_bad_value_and_changes_nothing() {
  shared_mac
  local before
  before=$(git --git-dir="$sandbox/state.git" rev-parse HEAD)
  run config set --state-repo history-days 0
  assert_status 1
  assert_contains "$err" "macelium config set: '0' is not a history-days: a whole number of days, from 1 to 36500"
  run config set --state-repo history-days
  assert_status 1
  run config set --state-repo ignored x
  assert_status 1
  [[ $(git --git-dir="$sandbox/state.git" rev-parse HEAD) == "$before" ]] || fail "it pushed"
}

test_config_lists_the_state_repos_settings_and_its_checkout() {
  shared_mac
  git -C "$state" commit -qam x --allow-empty
  printf 'contract 2\nschedule daily 9\n' >"$state/macelium.conf"
  run config
  assert_status 0
  assert_contains "$out" "  schedule       daily 9   –              daily 9   every 4h"
  assert_contains "$out" "  Set in state          macelium config set <setting> <value> --state-repo"
  assert_contains "$out" "  State repo checkout   $state"
}

test_config_says_when_the_state_repos_settings_cannot_be_read() {
  make_state macelium.conf $'contract 4\nhistory-days 400\n'
  chezmoi_config "$state"
  run config
  assert_status 1
  assert_contains "$out" "  history-days   unknown   –              unknown"
  [[ $(grep -c "upgrade macelium" "$err") == 1 ]] || fail "stderr: $(cat "$err")"
  run config get history-days
  assert_status 1
  assert_contains "$err" "macelium config get: could not read the state repo's settings: "
}
