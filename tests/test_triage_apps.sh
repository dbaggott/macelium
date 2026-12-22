# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, tool, harness, sandbox, state, out and err
# The apps protocol: an app's check reports items of its own, its adopt,
# adopt-local and drop-local scripts resolve them, and chezmoi's item for a
# target its targets file lists becomes the app's.

export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

# Takes the state repo's files beyond its manifest, as make_state does.
apps_state() {
  make_state macelium.conf $'contract 1\n' "$@"
}

test_triage_apps_diff_reports_each_item_a_check_prints_under_hooks() {
  apps_state apps/one/check $'printf \'first\\tthe first differs\\nsecond\\tthe second differs\\n\'\nexit 2\n'
  run diff
  assert_status 2
  assert_order "$out" "Apps" "  one: the first differs" "  one: the second differs" "2 app items differ."
  run_due_check
  assert_status 2
  assert_contains "$out" " hooks=drift "
}

test_triage_apps_a_check_that_exits_1_is_a_check_error_naming_the_app() {
  apps_state apps/one/check $'echo broken >&2\nexit 1\n'
  run diff
  assert_status 1
  assert_contains "$err" "Check 'hooks' failed: \`apps/one/check\` exited 1:"
  assert_contains "$err" "broken"
}

test_triage_apps_a_check_past_its_timeout_is_a_check_error_naming_the_app() {
  apps_state apps/one/check $'sleep 10\nexit 0\n'
  out=$sandbox/out err=$sandbox/err
  SECONDS=0
  MACELIUM_HARNESS_APP_CHECK_TIMEOUT=1s "$harness" diff >"$out" 2>"$err" </dev/null
  # shellcheck disable=SC2034 # assert_status reads it
  status=$?
  assert_status 1
  assert_contains "$err" "Check 'hooks' failed: apps/one/check ran past its 1s timeout"
  ((SECONDS < 8)) || fail "diff took ${SECONDS}s"
}

test_triage_apps_a_check_line_of_neither_shape_is_a_check_error() {
  apps_state apps/one/check $'printf \'only-a-key\\n\'\nexit 2\n'
  run diff
  assert_status 1
  assert_contains "$err" "apps/one/check printed a line that is neither"
}

test_triage_apps_a_key_printed_twice_is_a_check_error() {
  apps_state apps/one/check $'printf \'k\\ta\\nk\\tb\\n\'\nexit 2\n'
  run diff
  assert_status 1
  assert_contains "$err" 'apps/one/check printed the key "k" twice'
}

test_triage_apps_a_clean_check_reports_nothing() {
  apps_state apps/one/check $'exit 0\n'
  run diff
  assert_status 0
}

# An app whose check reports one item with a key and a summary only, and
# whose adopt writes config/one, recording where it ran.
adopting_app() {
  apps_state apps/one/check $'printf \'thing\\tthe thing differs\\n\'\nexit 2\n' \
    apps/one/adopt $'echo "adopt $1 in $PWD with $MACELIUM_REPO" >>"$STUB_LOG"\necho mine >config/one\n' \
    apps/one/adopt-local $'echo "adopt-local $1 in $PWD" >>"$STUB_LOG"\n' \
    config/one $'shared\n'
}

test_triage_apps_adopts_for_all_macs_with_adopt_in_one_commit_of_what_it_changed() {
  adopting_app
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  # A two-field line shows its summary only, as before values were added.
  assert_order "$out" "Different on this machine (1)" "  one: the thing differs" "✔ Update state from this machine"
  assert_not_contains "$out" "→"
  assert_contains "$STUB_LOG" "adopt thing in $state with $state"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  local files
  files=$(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)
  [[ $files == config/one ]] || fail "the commit holds: $files"
  git --git-dir="$sandbox/state.git" show --format=%B -s HEAD >"$sandbox/message"
  assert_contains "$sandbox/message" "app:one:thing"
}

# Two apps with hooks, each watching a file of its own. One's check reports
# when ~/one differs from config/one, and its adopt copies it there.
watching_apps() {
  apps_state apps/one/check $'[[ $(cat "$HOME/one") == $(cat config/one) ]] && exit 0\nprintf \'thing\\tthe thing differs\\n\'\nexit 2\n' \
    apps/one/adopt $'cp "$HOME/one" config/one\n' \
    apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n' \
    apps/one/watches $'config/one\n' \
    apps/two/after-apply $'echo "hook two ran" >>"$STUB_LOG"\n' \
    apps/two/watches $'config/two\n' \
    config/one $'shared\n' config/two $'two\n'
  echo shared >"$HOME/one"
}

test_triage_apps_runs_the_hooks_watching_what_an_adoption_for_all_macs_changed_after_the_push() {
  watching_apps
  export_author
  run_tty r y -- "$tool" resolve
  assert_status 0
  echo mine >"$HOME/one"
  : >"$STUB_LOG"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Pushing" "==> Apps hooks" "Changes applied"
  assert_contains "$STUB_LOG" "hook one ran"
  assert_not_contains "$STUB_LOG" "hook two ran"
  run diff
  assert_status 0
}

test_triage_apps_runs_no_hook_and_leaves_them_pending_when_an_adoption_deletes_a_file() {
  watching_apps
  export_author
  run_tty r y -- "$tool" resolve
  assert_status 0
  # One's adopt also deletes what two watches.
  echo 'rm config/two' >>"$state/apps/one/adopt"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -qam "adopt deletes"
  git -C "$state" push -q
  run_tty r y -- "$tool" resolve
  assert_status 0
  echo mine >"$HOME/one"
  : >"$STUB_LOG"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ -z $(git --git-dir="$sandbox/state.git" show HEAD:config/two 2>/dev/null) ]] || fail "config/two was not deleted"
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_not_contains "$STUB_LOG" "hook two ran"
  run diff
  assert_status 2
  assert_contains "$out" "run one, two (a hook, or a file one watches, changed since they last ran)"
}

test_triage_apps_leaves_hooks_pending_before_an_adoption_pending_after_it() {
  watching_apps
  export_author
  echo mine >"$HOME/one"
  run_tty m s y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "  one: the thing differs" "── To run on this machine (1)" "  run one, two (not run on this machine yet)" "Run it  r" "✔ Skip for now"
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_not_contains "$STUB_LOG" "hook two ran"
  run diff
  assert_status 2
  assert_contains "$out" "run one, two (not run on this machine yet)"
}

test_triage_apps_adopts_for_this_mac_only_with_adopt_local_and_commits_nothing() {
  adopting_app
  local before
  before=$(remote_commits)
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "adopt-local thing in $state"
  assert_not_contains "$STUB_LOG" "adopt thing"
  [[ $(remote_commits) == "$before" ]] || fail "the remote has $(remote_commits) commits, expected $before"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
  # An adopt-local that prints nothing lists nothing.
  assert_not_contains "$out" "Wrote "
  assert_not_contains "$out" "Written on this machine only"
}

# An app whose check reports one item and whose adopt-local runs body.
local_app() {
  apps_state apps/one/check $'printf \'thing\\tthe thing differs\\n\'\nexit 2\n' \
    apps/one/adopt-local "$1"
}

test_triage_apps_lists_the_files_adopt_local_lists_as_written_on_this_mac_only() {
  local_app $'echo "~/.config/one.local" >>"$MACELIUM_WRITTEN"\necho /tmp/one-elsewhere >>"$MACELIUM_WRITTEN"\n'
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "one: adopt-local thing" "Wrote $HOME/.config/one.local" "Wrote /tmp/one-elsewhere" \
    "Written on this machine only: $HOME/.config/one.local, /tmp/one-elsewhere"
}

test_triage_apps_leaves_the_stdout_of_adopt_local_on_the_terminal_and_lists_none_of_it() {
  local_app $'echo "kept the thing"\necho "~/.config/one-said"\necho /tmp/one-said\necho "~/.config/one.local" >>"$MACELIUM_WRITTEN"\n'
  run_tty l y -- "$tool" resolve
  assert_status 0
  # shellcheck disable=SC2088 # the line as the script printed it
  assert_order "$out" "one: adopt-local thing" "kept the thing" "~/.config/one-said" "/tmp/one-said" \
    "Wrote $HOME/.config/one.local" "Written on this machine only: $HOME/.config/one.local"
  assert_not_contains "$out" "Wrote $HOME/.config/one-said"
  assert_not_contains "$out" "Wrote /tmp/one-said"
}

test_triage_apps_stops_at_an_adopt_local_that_fails_and_still_lists_what_it_listed() {
  local_app $'echo "~/.config/one.local" >>"$MACELIUM_WRITTEN"\nexit 3\n'
  run_tty l y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "stopped: couldn't save what this machine keeps for itself" "exited 3" "── Not run (1)"
  assert_order "$out" "Wrote $HOME/.config/one.local" "Written on this machine only: $HOME/.config/one.local"
}

test_triage_apps_leaves_the_output_of_adopt_on_the_terminal_and_gives_it_no_list() {
  apps_state apps/one/check $'printf \'thing\\tthe thing differs\\n\'\nexit 2\n' \
    apps/one/adopt $'echo "~/.config/one-adopted"\necho "adopted the thing"\necho "MACELIUM_WRITTEN=${MACELIUM_WRITTEN-unset}"\necho mine >config/one\n' \
    config/one $'shared\n'
  export_author
  # Not even one from the environment macelium runs in.
  export MACELIUM_WRITTEN=$sandbox/elsewhere
  run_tty m y y -- "$tool" resolve
  assert_status 0
  # shellcheck disable=SC2088 # the line as the script printed it
  assert_order "$out" "one: adopt thing" "~/.config/one-adopted" "adopted the thing" "MACELIUM_WRITTEN=unset"
  assert_not_contains "$out" "Wrote "
}

# The check edits the file, as an edit made while resolve runs would, after
# the changes never committed are settled.
test_triage_apps_refuses_to_adopt_for_all_macs_over_an_uncommitted_change() {
  apps_state apps/one/check $'echo edited >config/one\nprintf \'thing\\tthe thing differs\\n\'\nexit 2\n' \
    apps/one/adopt $'echo "adopt $1 in $PWD with $MACELIUM_REPO" >>"$STUB_LOG"\necho mine >config/one\n' \
    config/one $'shared\n'
  export_author
  run_tty m -- "$tool" resolve
  assert_status 1
  assert_order "$out" "stopped: config/one has uncommitted changes" "Commit or discard them in $state."
  assert_not_contains "$out" "Go ahead?"
  assert_not_contains "$STUB_LOG" "adopt thing"
}

test_triage_apps_stops_with_no_commit_when_adopt_fails() {
  apps_state apps/one/check $'printf \'thing\\tthe thing differs\\n\'\nexit 2\n' \
    apps/one/adopt $'echo half >config/one\nexit 3\n' \
    config/one $'shared\n'
  export_author
  local before
  before=$(remote_commits)
  run_tty m y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "exited 3"
  [[ $(remote_commits) == "$before" ]] || fail "the remote has $(remote_commits) commits, expected $before"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout kept the failed adopt's edit"
}

# An app that lists a template's target, edited here since it was synced, whose
# adopt records its call.
target_app() {
  apps_state .chezmoiroot $'home\n' home/dot_config/app/greeting.tmpl $'{{ .greeting }}\n' \
    apps/one/targets $'~/.config/app/greeting\n' \
    apps/one/adopt $'echo "adopt $1" >>"$STUB_LOG"\necho adopted >>config\n' \
    config $'shared\n'
  mkdir -p "$HOME/.config/app"
  echo mine >"$HOME/.config/app/greeting"
  synced .config/app/greeting $'rendered from the source\n'
  export STUB_CHEZMOI_STATUS=$'MM .config/app/greeting\n' STUB_CHEZMOI_SOURCES=$'.config/app/greeting\tdot_config/app/greeting.tmpl'
}

test_triage_apps_a_target_an_app_lists_is_one_item_the_apps() {
  target_app
  run diff
  assert_status 2
  assert_contains "$out" "  one: MM .config/app/greeting"
  assert_not_contains "$out" "Files"
  assert_contains "$out" "1 app item differs."
}

test_triage_apps_adopts_a_listed_target_for_all_macs_with_the_apps_adopt() {
  target_app
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Different on this machine (1)" "  one: MM .config/app/greeting" \
    "Update state from this machine  m" "Skip for now  s"
  assert_contains "$STUB_LOG" "adopt ~/.config/app/greeting"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "chezmoi add"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == config ]] ||
    fail "the commit holds: $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)"
}

test_triage_apps_a_target_listed_by_an_app_with_no_adopt_stays_a_dotfile() {
  target_app
  rm "$state/apps/one/adopt"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -am "no adopt"
  git -C "$state" push -q
  run diff
  assert_status 2
  assert_order "$out" "── Files ─" "1.   ~/.config/app/greeting   edited on this machine"
  assert_not_contains "$out" "  one: MM"
}

test_triage_apps_restores_a_listed_target_with_chezmoi_apply_on_it() {
  target_app
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "chezmoi apply --force --recursive=false $HOME/.config/app/greeting"
  assert_not_contains "$STUB_LOG" "adopt"
}

test_triage_apps_using_the_repos_version_in_each_section_with_a_listed_target_names_each_target() {
  target_app
  export STUB_CHEZMOI_STATUS=$'MM .config/app/greeting\nMM .other\n'
  run_tty r r y -- "$tool" resolve
  assert_status 0
  [[ $(grep '^chezmoi apply' "$STUB_LOG") == "chezmoi apply --force --recursive=false $HOME/.other $HOME/.config/app/greeting --keep-going" ]] ||
    fail "applied: $(grep '^chezmoi apply' "$STUB_LOG")"
}

test_example_app_has_the_protocols_scripts_and_the_contract1_fixture_does_not() {
  local name
  for name in check adopt adopt-local drop-local targets after-apply; do
    [[ -f $root/example/apps/example/$name ]] || fail "example/apps/example/$name is missing"
  done
  for name in check adopt adopt-local drop-local targets; do
    [[ ! -e $root/tests/fixtures/contract1-example/apps/example/$name ]] || fail "the contract 1 fixture has $name"
  done
}

# A state repo holding the example app and the greeting it reads, with the
# hooks run, then this Mac's color at red, the local value green and the
# shared one blue.
example_replaced() {
  mkdir -p "$sandbox/state"
  cp -R "$root/example/apps" "$root/example/home" "$root/example/.chezmoiroot" "$sandbox/state/"
  printf 'contract 1\n' >"$sandbox/state/macelium.conf"
  make_state
  mkdir -p "$HOME/.config/macelium-example"
  echo hello >"$HOME/.config/macelium-example/greeting"
  run_tty r r y -- "$tool" resolve
  [[ $(cat "$(live_color)") == blue ]] || fail "after the hooks ran, the color is $(cat "$(live_color)")"
  echo red >"$(live_color)"
  echo green >"$(local_color)"
}

live_color() {
  echo "$HOME/Library/Application Support/macelium-example/color"
}

local_color() {
  echo "$HOME/.config/macelium-example/color.local"
}

test_example_app_reports_no_item_once_its_hooks_ran() {
  mkdir -p "$sandbox/state"
  cp -R "$root/example/apps" "$root/example/home" "$root/example/.chezmoiroot" "$sandbox/state/"
  printf 'contract 1\n' >"$sandbox/state/macelium.conf"
  make_state
  mkdir -p "$HOME/.config/macelium-example"
  echo hello >"$HOME/.config/macelium-example/greeting"
  run_tty r r y -- "$tool" resolve
  assert_status 0
  run diff
  assert_status 0
  [[ ! -e $(local_color) ]] || fail "the hooks wrote color.local"
}

test_example_app_shows_the_three_values_and_the_five_choices_of_a_replaced_color() {
  example_replaced
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "1.   example: the color is red, not green" "1 of 1 · Apps" "  Current value                 red" "  Saved for this machine only   green" \
    "  Saved in state                blue   (apps/example)" "Update this machine to green, saved for this machine only  o" "Update this machine to blue, from state  r" \
    "Keep on this machine only  l" "Update state to red  m" "Skip for now  s"
}

test_example_app_keeps_a_replaced_color_on_this_mac_only_with_adopt_local() {
  example_replaced
  local before
  before=$(remote_commits)
  run_tty l y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_color)") == red ]] || fail "color.local: $(cat "$(local_color)")"
  [[ $(stat -f %Lp "$(local_color)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_color)")"
  assert_order "$out" "example: adopt-local color" "Wrote $(local_color)" "Written on this machine only: $(local_color)"
  [[ $(remote_commits) == "$before" ]] || fail "the remote has $(remote_commits) commits, expected $before"
  run diff
  assert_status 0
}

test_example_app_keeps_a_replaced_color_on_all_macs_and_drops_the_local_value_after_the_push() {
  example_replaced
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == apps/example/color ]] ||
    fail "the commit holds: $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:apps/example/color) == red ]] || fail "the shared color is not red"
  [[ ! -e $(local_color) ]] || fail "color.local stays"
  assert_order "$out" "Commit this and push it" "Removing this machine's own values: apps" "example: drop-local color" \
    "Wrote $(local_color)" "Written on this machine only: $(local_color)"
  [[ $(cat "$(live_color)") == red ]] || fail "the color is $(cat "$(live_color)")"
}

test_example_app_keeps_the_local_value_when_the_push_fails() {
  example_replaced
  export_author
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "but not pushed"
  assert_not_contains "$out" "drop-local"
  [[ $(cat "$(local_color)") == green ]] || fail "color.local: $(cat "$(local_color)")"
}

test_example_app_restores_a_replaced_colors_local_value_with_after_apply() {
  example_replaced
  run_tty o y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(live_color)") == green ]] || fail "the color is $(cat "$(live_color)")"
  [[ $(cat "$(local_color)") == green ]] || fail "color.local: $(cat "$(local_color)")"
}

test_example_app_restores_a_replaced_colors_shared_value_with_drop_local_then_after_apply() {
  example_replaced
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "example: drop-local color" "Wrote $(local_color)" "==> Apps hooks" \
    "Written on this machine only: $(local_color)"
  [[ $(cat "$(live_color)") == blue ]] || fail "the color is $(cat "$(live_color)")"
  [[ ! -e $(local_color) ]] || fail "color.local stays"
  run diff
  assert_status 0
}

test_example_app_adopts_the_greeting_into_the_chezmoi_data() {
  mkdir -p "$sandbox/state"
  cp -R "$root/example/apps" "$root/example/home" "$root/example/.chezmoiroot" "$sandbox/state/"
  printf 'contract 1\n' >"$sandbox/state/macelium.conf"
  make_state
  mkdir -p "$HOME/.config/macelium-example"
  echo hello >"$HOME/.config/macelium-example/greeting"
  run_tty r r y -- "$tool" resolve
  echo "hi there" >"$HOME/.config/macelium-example/greeting"
  export STUB_CHEZMOI_STATUS=$'MM .config/macelium-example/greeting\n'
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == home/.chezmoidata.toml ]] ||
    fail "the commit holds: $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)"
  git --git-dir="$sandbox/state.git" show HEAD:home/.chezmoidata.toml >"$sandbox/data"
  assert_contains "$sandbox/data" 'greeting = "hi there"'
}

test_triage_apps_offers_no_adoption_for_all_macs_of_a_replaced_value_without_drop_local() {
  apps_state apps/one/check $'printf \'k\\tk differs\\tred\\tblue\\tgreen\\n\'\nexit 2\n' \
    apps/one/adopt $'true\n' apps/one/adopt-local $'true\n' apps/one/after-apply $'true\n'
  run_tty s s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "1 of 1 · Apps" "  Saved in state                blue   (apps/one)" \
    "Update this machine to green, saved for this machine only  o" "Keep on this machine only  l"
  assert_not_contains "$out" "Update state"
}

test_triage_apps_a_value_only_this_mac_has_is_saved_or_skipped() {
  apps_state apps/one/check $'printf \'color\\tthe color is red\\tred\\t\\t\\n\'\nexit 2\n' \
    apps/one/adopt $'true\n' apps/one/adopt-local $'true\n' apps/one/after-apply $'true\n'
  run_tty s s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "On this machine, not in state (1)" "one: the color is red" "Keep on this machine only  l" "Add to state  m" "Skip for now  s"
  assert_not_contains "$out" "from state"
}

test_triage_apps_an_item_a_check_reports_can_be_ignored() {
  apps_state apps/one/check $'printf \'first\\tthe first differs\\nsecond:b\\tthe second differs\\n\'\nexit 2\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'app-item:one:second:b\n' >"$HOME/.config/macelium/ignored"
  run diff
  assert_status 2
  assert_contains "$out" "one: the first differs"
  assert_not_contains "$out" "the second differs"
  run config ignored
  assert_contains "$out" "app item one second:b"
  run_tty ' ' '' -- "$tool" config ignored
  assert_contains "$out" "No longer ignored: app item one second:b."
  run diff
  assert_contains "$out" "one: the second differs"
}
