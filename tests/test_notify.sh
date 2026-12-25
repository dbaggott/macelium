# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets sandbox, out, harness and state
# shellcheck disable=SC2016 # the messages' backticks are literal
# The notification scheduled-check posts for each thing it can find.

# Takes the notification's title and message. Checks that the last run
# posted it, and no other. The stub logs a message's lines as lines of its own.
assert_notified() {
  local posted
  posted=$(sed -n '/^osascript /,$p' "$STUB_LOG")
  [[ $posted == *" end run $1 $2" && $(grep -c '^osascript ' "$STUB_LOG") -eq 1 ]] || fail "posted: $posted"
  assert_contains "$out" " notified=yes"
}

assert_not_notified() {
  assert_not_contains "$STUB_LOG" "osascript"
  assert_contains "$out" " notified=no"
}

# Runs scheduled-check on the test build, which retries a failed fetch at
# once, with the state repo's remote gone.
run_notify_with_the_fetch_failing() {
  rm -rf "$sandbox/state.git"
  tool=$harness run_due_check
  assert_contains "$out" " behind=error "
  assert_contains "$out" 'behind_error=\`git\ fetch\`'
}

# GitLab's refusal over SSH, which has a warning above it and a frame around it.
test_the_log_line_of_a_failed_fetch_holds_its_cause() {
  make_state macelium.conf $'contract 1\n'
  git -C "$state" remote set-url origin git@git.example.org:me/state
  cat >"$sandbox/bin/ssh" <<'EOF'
#!/bin/bash
printf '%s\r\n' "Warning: Permanently added 'git.example.org' (ED25519) to the list of known hosts." >&2
printf 'remote: %s\n' "" "=====" "" "ERROR: The project could not be found." "" "=====" "" >&2
exit 255
EOF
  chmod +x "$sandbox/bin/ssh"
  unset GIT_SSH GIT_SSH_COMMAND
  tool=$harness run_due_check
  assert_contains "$out" " behind=error "
  assert_contains "$out" 'ERROR:\ The\ project\ could\ not\ be\ found.'
  [[ $(grep -c "behind_error=" "$out") == 1 ]] || fail "not one line: $(cat "$out")"
}

fetch_failing_since() { echo "$HOME/.local/state/macelium/fetch-failing-since"; }

# Takes how long ago fetches began failing and, optionally, how long ago the
# last attempt failed, an hour by default, as date -v takes them (25H).
# Records them.
fetches_failing_for() {
  mkdir -p "$(dirname "$(fetch_failing_since)")"
  {
    date -u -v-"$1" +%Y-%m-%dT%H:%M:%SZ
    date -u -v-"${2:-1H}" +%Y-%m-%dT%H:%M:%SZ
  } >"$(fetch_failing_since)"
}

# Prints when the record says fetches began failing.
failing_since() { head -1 "$(fetch_failing_since)"; }

# Checks that the run left the check due and recorded when fetches began
# failing.
assert_fetch_failure_silenced() {
  assert_not_notified
  [[ ! -e $HOME/.local/state/macelium/last-check ]] || fail "a fetch failing under a day wrote last-check"
  local stamp='[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z'
  [[ $(cat "$(fetch_failing_since)") =~ ^$stamp$'\n'$stamp$ ]] ||
    fail "fetch-failing-since: $(cat "$(fetch_failing_since)" 2>&1)"
}

# Takes an RFC 3339 UTC time. Prints it in local time, as a message shows it.
shown() {
  LC_ALL=C date -r "$(TZ=UTC date -j -f %Y-%m-%dT%H:%M:%SZ "$1" +%s)" '+%H:%M on %b %-d'
}

# Takes the time fetches began failing as the message shows it. Checks that
# the run posted that the fetch has failed since then, and recorded the check.
assert_fetch_failure_notified() {
  assert_notified "Macelium check failed" "Couldn't fetch the state repo since $1. Run \`macelium diff\` to see why."
  [[ -s $HOME/.local/state/macelium/last-check ]] || fail "last-check was not written"
}

test_notify_before_setup_says_to_run_setup_or_stop_the_checks() {
  # chezmoi with no config names its default source, which does not exist.
  export STUB_SOURCE_PATH=$HOME/.local/share/chezmoi
  run_due_check
  assert_status 1
  assert_notified "Macelium isn't set up" 'No state repo on this Mac. Run `macelium setup`, or `brew services stop macelium` to stop these checks.'
}

test_notify_with_the_checkout_gone_says_to_run_setup() {
  chezmoi_config "$sandbox/gone"
  run_due_check
  assert_status 1
  assert_notified "Macelium can't find its state repo" 'It may have been moved or deleted. Run `macelium setup` to see how to fix it.'
}

test_notify_when_chezmoi_cannot_name_the_checkout_points_at_diff() {
  make_state macelium.conf $'contract 1\n'
  # chezmoi source-path fails, as on a config chezmoi can't parse.
  chezmoi_config
  run_due_check
  assert_status 1
  assert_notified "Macelium check failed" 'Couldn'\''t look up the state repo. Run `macelium diff` to see why.'
}

test_notify_when_git_fails_in_a_source_that_exists_points_at_diff() {
  mkdir "$sandbox/no-git"
  chezmoi_config "$sandbox/no-git"
  run_due_check
  assert_status 1
  assert_notified "Macelium check failed" 'Couldn'\''t look up the state repo. Run `macelium diff` to see why.'
}

test_notify_with_the_chezmoiroot_directory_missing_points_at_diff() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n'
  chezmoi_config "$state/home"
  run_due_check
  assert_status 1
  assert_notified "Macelium check failed" 'Couldn'\''t look up the state repo. Run `macelium diff` to see why.'
}

test_notify_on_a_source_with_no_manifest_says_to_run_setup_or_stop_the_checks() {
  other_source
  chezmoi_config "$other"
  run_due_check
  assert_status 1
  assert_contains "$out" "manifest=error notified=yes manifest_error=no\\ macelium.conf\\ in\\ $other"
  assert_notified "Macelium isn't set up" 'This Mac'\''s chezmoi source has no macelium.conf. Run `macelium setup`, or `brew services stop macelium` to stop these checks.'
}

test_notify_on_a_newer_contract_says_to_upgrade() {
  make_state macelium.conf $'contract 5\n'
  run_due_check
  assert_status 1
  assert_notified "Macelium needs an upgrade" 'The state repo needs a newer macelium. Run `macelium resolve` to upgrade.'
}

test_notify_on_a_manifest_error_points_at_diff() {
  make_state macelium.conf $'contract 1\nbrewfiel Brewfile\n'
  run_due_check
  assert_status 1
  assert_notified "Macelium check failed" 'The state repo'\''s macelium.conf has an error. Run `macelium diff` to see it.'
}

test_notify_posts_nothing_when_only_the_fetch_failed() {
  make_state macelium.conf $'contract 1\n'
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_fetch_failure_silenced
}

test_notify_posts_nothing_when_only_the_fetch_failed_with_drift() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra
  fetches_failing_for 23H
  local since
  since=$(failing_since)
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_contains "$out" " brew=drift "
  assert_fetch_failure_silenced
  [[ $(failing_since) == "$since" ]] || fail "the failures' start changed: $(failing_since)"
}

test_notify_posts_nothing_and_rewrites_a_fetch_record_that_does_not_parse() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$(dirname "$(fetch_failing_since)")"
  echo "not a time" >"$(fetch_failing_since)"
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_fetch_failure_silenced
}

test_notify_starts_the_count_again_after_a_day_with_no_attempt() {
  make_state macelium.conf $'contract 1\n'
  fetches_failing_for 63H 62H
  local since
  since=$(failing_since)
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_fetch_failure_silenced
  [[ $(failing_since) != "$since" ]] || fail "the count did not start again"
}

test_notify_keeps_counting_across_a_gap_once_it_has_notified() {
  make_state macelium.conf $'contract 1\n'
  # The last attempt notified, a day ago: the schedule, not a shut Mac,
  # made the gap.
  fetches_failing_for 50H 25H
  local since
  since=$(failing_since)
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_fetch_failure_notified "$(shown "$since")"
  [[ $(failing_since) == "$since" ]] || fail "the failures' start changed: $(failing_since)"
}

test_notify_reads_a_fetch_record_later_than_now_as_absent() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$(dirname "$(fetch_failing_since)")"
  {
    date -u -v-25H +%Y-%m-%dT%H:%M:%SZ
    date -u -v+1d +%Y-%m-%dT%H:%M:%SZ
  } >"$(fetch_failing_since)"
  local since
  since=$(failing_since)
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_fetch_failure_silenced
  [[ $(failing_since) != "$since" ]] || fail "the record later than now was kept"
}

test_notify_says_the_fetch_failed_once_it_has_failed_for_a_day() {
  make_state macelium.conf $'contract 1\n'
  fetches_failing_for 25H
  local since
  since=$(failing_since)
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_fetch_failure_notified "$(shown "$since")"
  [[ $(failing_since) == "$since" ]] || fail "the failures' start changed: $(failing_since)"
}

test_notify_says_the_fetch_failed_for_a_day_whatever_drifted() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra
  fetches_failing_for 25H
  local since
  since=$(failing_since)
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_contains "$out" " brew=drift "
  assert_fetch_failure_notified "$(shown "$since")"
}

test_notify_removes_the_fetch_record_once_the_fetch_works() {
  make_state macelium.conf $'contract 1\n'
  fetches_failing_for 25H
  run_due_check
  assert_status 0
  assert_contains "$out" " behind=clean "
  [[ ! -e $(fetch_failing_since) ]] || fail "fetch-failing-since was kept"
}

test_notify_names_the_state_repo_too_when_the_fetch_and_another_check_failed() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo yes\n'
  run_notify_with_the_fetch_failing
  assert_status 1
  assert_notified "Macelium check failed" 'Couldn'\''t check State repo, macOS settings. Run `macelium diff`, or see ~/Library/Logs/macelium/drift.log.'
}

test_notify_on_a_branch_with_no_upstream_names_the_state_repo() {
  make_state macelium.conf $'contract 1\n'
  git -C "$state" branch -q --unset-upstream
  run_due_check
  assert_status 1
  assert_contains "$out" " behind=error "
  assert_notified "Macelium check failed" 'Couldn'\''t check State repo. Run `macelium diff`, or see ~/Library/Logs/macelium/drift.log.'
}

test_notify_names_each_component_that_failed_once_whatever_drifted() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' macos.sh $'touch_id_sudo yes\n'
  printf '#!/bin/bash\necho "stub brew failure" >&2\nexit 1\n' >"$sandbox/bin/brew"
  export STUB_CHEZMOI_STATUS=$' M .zshrc\n'
  run_due_check
  assert_status 1
  assert_contains "$out" " chezmoi=drift brew=error missing=error "
  assert_notified "Macelium check failed" 'Couldn'\''t check Homebrew, macOS settings. Run `macelium diff`, or see ~/Library/Logs/macelium/drift.log.'
}

test_notify_on_drift_says_what_differs_and_to_run_resolve() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.app greeting string hello\n'
  export STUB_CHEZMOI_STATUS=$' M .a\n M .b\n M .c\n'
  run_due_check
  assert_status 2
  assert_notified "This Mac has drifted from state" $'3 files differ · 1 macOS setting differs.\nRun `macelium resolve`'
}

# As diff does, the check fast-forwards a checkout that is behind, so only
# one it can't fast-forward, with a commit never pushed, stays behind.
test_notify_on_a_checkout_that_is_behind_says_by_how_much() {
  make_state macelium.conf $'contract 1\n'
  local upstream
  upstream=$(git -C "$state" rev-parse --abbrev-ref '@{upstream}')
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m one
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m two
  git -C "$state" push -q --no-verify 2>/dev/null
  git -C "$state" reset -q --hard HEAD~2
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m mine
  run_due_check
  assert_status 2
  assert_notified "This Mac has drifted from state" "Behind $upstream by 2 commits."$'\nRun `macelium resolve`'
}

test_notify_fast_forwards_a_checkout_that_is_behind_and_notifies_nothing() {
  make_state macelium.conf $'contract 1\n'
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m one
  git -C "$state" push -q --no-verify 2>/dev/null
  git -C "$state" reset -q --hard HEAD~1
  run_due_check
  assert_status 0
  assert_not_notified
  [[ $(git -C "$state" rev-parse HEAD) == $(git --git-dir="$sandbox/state.git" rev-parse HEAD) ]] || fail "the checkout was not fast-forwarded"
}
