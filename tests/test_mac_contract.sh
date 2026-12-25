# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, root, sandbox, state, out, err and status
# shellcheck disable=SC2088 # a ~ in quotes is text macelium prints
# The Mac contract, ~/.config/macelium/contract: a command that reads or
# writes this Mac's own files stops on one newer than it reads, and a restore
# never lowers it. The contract's own rules are internal/machine's tests.

# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_history.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

contract_file() { echo "$HOME/.config/macelium/contract"; }

# Takes the contract file's text, and writes it.
mac_contract() {
  mkdir -p "$HOME/.config/macelium"
  printf '%s' "$1" >"$(contract_file)"
}

# What every file under the home folder and the state repo holds, but
# macelium's lock, which a refused command took first, with its folders.
mac_now() {
  (cd "$sandbox" && find home state ! -path home/.local ! -path home/.local/state ! -path home/.local/state/macelium \
    ! -path home/.local/state/macelium/lock -print0 | sort -z | xargs -0 ls -ld | awk '{ print $1, $NF }')
  find "$sandbox/home" -type f ! -path "$sandbox/home/.local/state/macelium/lock" -print0 | sort -z | xargs -0 cat
}

# shellcheck disable=SC2016 # the backticks quote a command
newer_refusal='is written to Mac contract 4, and this macelium reads Mac contract 3: upgrade macelium (`brew upgrade macelium`)'

test_mac_contract_newer_stops_each_command_without_a_terminal_and_changes_nothing() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract 4\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'pattern\t~/.zsh/*\n' >"$HOME/.config/macelium/ignored"
  past_run 2026-12-08-153012 resolve "[$(changed .edited replace asked true)]"
  local before command name args
  before=$(mac_now)
  # Each a command's name, then a colon and its arguments.
  for command in diff: resolve: setup: setup:example/state config: "config get:schedule" \
    "config set:schedule every 2h" "config unset:schedule" "config ignored:" "config catalog:" \
    "config catalog:add ~/.foo" "history local:" "history local:~/.edited" "history restore:~/.edited"; do
    name=${command%%:*} args=${command#*:}
    : >"$STUB_LOG"
    # shellcheck disable=SC2086 # the command's words
    run $name $args
    assert_status 3
    [[ $(cat "$err") == "macelium $name: ~/.config/macelium/contract $newer_refusal" ]] ||
      fail "$command: $(cat "$err")"
    [[ ! -s $out ]] || fail "$command printed: $(cat "$out")"
    [[ ! -s $STUB_LOG ]] || fail "$command ran: $(cat "$STUB_LOG")"
  done
  [[ $(mac_now) == "$before" ]] || fail "files changed: $(diff <(printf '%s\n' "$before") <(mac_now))"
}

test_mac_contract_newer_has_the_scheduled_check_log_it_and_notify_once_per_due_check() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract 4\n'
  # A schedule it can't read: the default's due check still holds.
  printf 'schedule every 1m\n' >"$HOME/.config/macelium/config"
  run_due_check
  assert_status 1
  assert_contains "$out" " mac_contract=error notified=yes mac_contract_error="
  assert_contains "$out" "upgrade\\ macelium"
  assert_not_contains "$out" "config_error"
  if grep -v '^osascript ' "$STUB_LOG" | grep -q .; then
    fail "ran a check: $(cat "$STUB_LOG")"
  fi
  [[ -s $HOME/.local/state/macelium/last-check ]] || fail "recorded no check"
  run scheduled-check
  assert_status 0
  [[ ! -s $out ]] || fail "printed: $(cat "$out")"
}

test_mac_contract_newer_offers_the_upgrade_on_a_terminal_then_runs_the_same_command() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract 4\n'
  make_outdated_self_prefix
  local command
  for command in diff resolve setup "config ignored" "history restore -- ~/.edited"; do
    : >"$STUB_LOG"
    # shellcheck disable=SC2086 # the command's words
    run_tty '' -- "$tool" $command
    assert_status 0
    assert_order "$out" "~/.config/macelium/contract $newer_refusal" "Upgrade macelium, then proceed" "Exit"
    assert_not_contains "$out" "Proceed without upgrading"
    assert_upgraded_and_execd "$command"
  done
}

test_mac_contract_newer_exits_changing_nothing_and_a_pinned_macelium_stops() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract 4\n'
  make_outdated_self_prefix
  local before
  before=$(mac_now)
  run_tty "$down" -- "$tool" config ignored
  assert_status 3
  assert_order "$out" "✔ Exit" "No changes made."
  assert_not_contains "$STUB_LOG" "brew upgrade"
  [[ $(mac_now) == "$before" ]] || fail "files changed: $(diff <(printf '%s\n' "$before") <(mac_now))"

  export STUB_BREW_SELF_PINNED=1
  run_tty -- "$tool" diff
  assert_status 3
  assert_order "$out" "macelium diff: ~/.config/macelium/contract $newer_refusal" "macelium is pinned"

  # The command to run again, without the token in the URL it was given.
  run_tty -- "$tool" setup https://me:tok123@git.example.org/me/state
  assert_status 3
  assert_contains "$out" "then run macelium setup https://git.example.org/me/state again."
  assert_not_contains "$out" tok123
}

test_mac_contract_that_is_not_a_number_stops_with_no_upgrade_offer() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract two\n'
  make_outdated_self_prefix
  run_tty -- "$tool" diff
  assert_status 3
  assert_contains "$out" "macelium diff: ~/.config/macelium/contract: contract two: not a contract number"
  assert_not_contains "$out" "Upgrade macelium"
  assert_not_contains "$STUB_LOG" "brew"
}

test_mac_contract_one_reads_as_no_file_does() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract 1\n'
  run config
  assert_status 0
  assert_contains "$out" "ignored   0 on this Mac"
}

# A restore, at Mac contract 2, which this build reads.

test_mac_contract_restore_never_lowers_it() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract 2\n'
  past_run 2026-12-08-153012 "config ignored" "[$(changed .config/macelium/contract edit asked true)]"
  printf 'contract 1\n' >"$(replaced)/2026-12-08-153012/files/.config/macelium/contract"
  run history restore "~/.config/macelium/contract"
  assert_status 1
  [[ $(cat "$err") == "macelium history restore: ~/.config/macelium/contract can't go back to Mac contract 1: this Mac's files are written to contract 2" ]] ||
    fail "printed: $(cat "$err")"
  [[ $(cat "$(contract_file)") == "contract 2" ]] || fail "the contract file: $(cat "$(contract_file)")"

  # A copy at the same contract goes back as any other file does.
  printf '# kept\ncontract 2\n' >"$(replaced)/2026-12-08-153012/files/.config/macelium/contract"
  run history restore "~/.config/macelium/contract"
  assert_status 0
  [[ $(cat "$(contract_file)") == $'# kept\ncontract 2' ]] || fail "the contract file: $(cat "$(contract_file)")"
}

test_mac_contract_restore_of_a_folder_holding_it_never_lowers_it() {
  make_state macelium.conf $'contract 1\n'
  mac_contract $'contract 2\n'
  past_run 2026-12-08-153012 resolve "[$(changed .config replace asked true)]"
  local copy
  copy=$(replaced)/2026-12-08-153012/files/.config
  rm "$copy" && mkdir -p "$copy/macelium" && printf 'x\n' >"$copy/macelium/config"
  run history restore "~/.config"
  assert_status 1
  assert_contains "$err" "~/.config/macelium/contract can't go back to Mac contract 1: this Mac's files are written to contract 2"
  [[ $(cat "$(contract_file)") == "contract 2" ]] || fail "the contract file: $(cat "$(contract_file)")"
}

# Each contract's fixture, read by this build.

test_mac_contract1_fixture_is_read() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.local greeting string hello\nsetting com.example.local ignored string x\n'
  mkdir -p "$HOME/.config"
  cp -R "$root/tests/fixtures/mac-contract1" "$HOME/.config/macelium"
  run config
  assert_status 0
  assert_contains "$out" "history-days   30"
  assert_contains "$out" "ignored   10 on this Mac"
  [[ ! -s $err ]] || fail "config warned: $(cat "$err")"
  run diff
  assert_status 2
  assert_contains "$out" "com.example.local greeting: (not set) → hi"
  assert_not_contains "$out" "com.example.local ignored"
  assert_not_contains "$err" "couldn't read"
}

test_state_repo_contract2_fixture_is_read() {
  cp -R "$root/tests/fixtures/contract2-example" "$sandbox/state"
  make_state
  run config get history-days
  assert_status 0
  assert_contains "$out" "history-days   400"
  run diff
  assert_status 2
  assert_contains "$out" "com.example.macelium-example greeting: (not set) → hello"
}
