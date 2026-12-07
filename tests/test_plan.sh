# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# plan's warnings about per-machine Brewfiles it does not read, its
# comparison of the macOS settings, and its lists of what differs.

test_plan_warns_when_local_brewfile_has_no_state_brewfile() {
  make_state macelium.conf $'contract 1\n'
  run plan
  assert_status 0
  assert_not_contains "$err" "Brewfile.local"

  mkdir -p "$HOME/.config/macelium"
  echo 'brew "jq"' >"$HOME/.config/macelium/Brewfile.local"
  run plan
  assert_status 0
  assert_contains "$err" "Warning: macelium reads ~/.config/macelium/Brewfile.local only with the state repo's Brewfile, and $state/Brewfile does not exist: its packages are not checked or installed"

  echo 'brew "git"' >"$state/Brewfile"
  run plan
  assert_not_contains "$err" "Brewfile.local"
}

# A settings domain may be a plist's path, which macOS's defaults accepts.
test_plan_compares_a_setting_whose_domain_is_a_path() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting ~/Library/Preferences/com.example.plist greeting string hello\n'
  run plan
  assert_status 2
  assert_contains "$out" "$HOME/Library/Preferences/com.example.plist greeting: (not set) → hello"
  assert_contains "$STUB_LOG" "defaults export $HOME/Library/Preferences/com.example.plist -"
}

test_plan_fails_on_touch_id_sudo_with_arguments() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo yes\n'
  run plan
  assert_status 1
  assert_contains "$err" "touch_id_sudo takes no arguments"
}

# The spinner while plan and apply check.

test_with_spinner_turns_beside_its_label_then_clears_its_line() {
  # shellcheck disable=SC2016 # expanded by the inner bash
  run_tty_raw 2 /bin/bash -c '"$1" __with-spinner "Working it out" sleep 0.5; printf "[done]\n"' _ "$harness"
  assert_status 0
  local raw
  raw=$(cat "$out")
  [[ $raw == *$'\r  '???' Working it out'* ]] || fail "no spinner frame was drawn beside the label"
  [[ $raw == *$'\r\033[K[done]'* ]] || fail "the line was not cleared"
}

test_with_spinner_off_a_terminal_draws_nothing() {
  local status
  "$harness" __with-spinner "Working it out" false >"$sandbox/out" </dev/null
  status=$?
  ((status == 1)) || fail "with_spinner returned $status, not the command's 1"
  [[ ! -s $sandbox/out ]] || fail "drew: $(cat "$sandbox/out")"
}

test_plan_on_a_terminal_shows_the_spinner_then_the_plan() {
  make_state macelium.conf $'contract 1\n'
  run_tty_raw 2 "$tool" plan
  assert_status 0
  local raw
  raw=$(cat "$out")
  [[ $raw == *' Comparing this machine with the state repo'* ]] || fail "no spinner while comparing"
  [[ $raw == *$'\r\033[K'*'No changes. This machine matches the state repo.'* ]] || fail "the spinner's line was not cleared before the plan"
}

test_with_spinner_cuts_its_line_to_the_terminal_width_and_turns_in_place() {
  # shellcheck disable=SC2016 # expanded by the inner bash
  run_tty_raw 2 /bin/bash -c 'stty cols 20; "$1" __with-spinner "a label far wider than the terminal" sleep 0.5' _ "$harness"
  assert_status 0
  local raw
  raw=$(cat "$out")
  [[ $raw == *$'\r  '???' a label far w'$'\0337\r  '???$'\0338'* ]] || fail "the line was not cut to 19 columns, or no frame was drawn in place"
}

# A newer macelium: plan off a terminal names it first, asking nothing;
# plan --notify leaves it out.
test_plan_names_a_newer_macelium_first() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_SELF_OUTDATED='0.21.0 0.99.0' STUB_BREW_OUTDATED='Formula hello'
  run plan
  assert_status 0
  [[ $(head -n 1 "$out") == "macelium 0.21.0 → 0.99.0 available" ]] || fail "not named first"
  assert_order "$STUB_LOG" "brew update --quiet" "brew outdated --json=v2 dbaggott/tap/macelium" "brew bundle check"
  local n
  n=$(grep -cxF "brew update --quiet" "$STUB_LOG")
  ((n == 1)) || fail "ran brew update $n times"
  assert_not_contains "$STUB_LOG" "brew upgrade"

  export STUB_BREW_SELF_PINNED=1
  run plan
  [[ $(head -n 1 "$out") == "macelium 0.21.0 → 0.99.0 available, pinned; consider upgrading" ]] || fail "not named first, pinned"

  : >"$STUB_LOG"
  run_due_notify
  assert_not_contains "$out" "→ 0.99.0"
  assert_not_contains "$STUB_LOG" "brew update"
  assert_not_contains "$STUB_LOG" "brew outdated"
}

# On a terminal, plan asks apply's question about a newer macelium, before
# comparing this Mac with the state repo.

test_plan_upgrades_itself_first_then_execs_the_new_versions_plan() {
  make_outdated_self_listed
  run_tty '' -- "$tool" plan
  assert_status 0
  assert_order "$out" "macelium 0.21.0 → 0.99.0 available." "Upgrade macelium, then proceed" "Proceed without upgrading" "Exit"
  assert_upgraded_and_execd plan
  assert_compared_nothing
}

test_plan_continuing_without_the_self_upgrade_holds_macelium_back() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello'
  run_tty "$down" -- "$tool" plan
  assert_status 0
  assert_order "$out" "✔ Proceed without upgrading" "── Homebrew upgrades (1) " "Formulae:" "    hello" "1 to upgrade"
  assert_not_contains "$out" "macelium (dbaggott/tap)"
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
}

test_plan_exiting_at_the_self_upgrade_compares_nothing_and_exits_1() {
  make_outdated_self_listed
  run_tty "$down$down" -- "$tool" plan
  assert_status 1
  assert_order "$out" "✔ Exit" "Stopped before comparing this Mac with the state repo."
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_compared_nothing
}

test_plan_after_a_self_upgrade_asks_nothing_of_it() {
  make_outdated_self_listed
  export MACELIUM_UPGRADED_FROM=0.0.1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty -- "$tool" plan
  assert_status 0
  assert_order "$out" "Upgraded macelium to $version." "── Homebrew upgrades (1) " "    hello"
  assert_not_contains "$out" "→ 0.99.0"
  assert_not_contains "$STUB_LOG" "brew outdated --json=v2 dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
}

test_plan_with_macelium_pinned_names_the_upgrade_on_a_terminal_and_goes_on() {
  make_outdated_self_listed
  export STUB_BREW_SELF_PINNED=1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty -- "$tool" plan
  assert_status 0
  assert_contains "$out" "macelium 0.21.0 → 0.99.0 available, pinned; consider upgrading"
  assert_not_contains "$out" "Proceed without upgrading"
}

# plan prints apply's lists of what differs, without its questions.

# Takes a file of output, \r and escapes kept or not. Prints the section
# lists in it: each rule but an item's, the go-ahead summary's and the
# silent entries', with the lines under it up to a blank line.
section_lists() {
  tr -d '\r' <"$1" | awk '
    /^(\033\[[0-9;]*m)*── / { keep = ($0 !~ /── ([0-9]+ of [0-9]+|Ready to apply|Installed without asking) /) }
    /^$/ { keep = 0 }
    keep'
}

# A file edited on both sides, one with a diff to count, an unlisted cask,
# a macOS setting, a missing guard hook, which apply installs without
# asking, and an upgrade.
drift_state() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/dot_config/app/plain $'shared\n' \
    Brewfile $'brew "hello"\n' macos.sh $'setting com.example greeting string hello\n'
  mkdir -p "$HOME/.config/app"
  printf 'shared\nmine\n' >"$HOME/.config/app/plain"
  rm "$(git -C "$state" rev-parse --path-format=absolute --git-path hooks)/pre-push"
  export STUB_CHEZMOI_STATUS=$'MM .config/app/plain\n M .zshrc\n' STUB_CHEZMOI_SOURCES=$'.config/app/plain\tdot_config/app/plain'
  export STUB_CHEZMOI_STATE='{"entryState": {"'"$HOME"'/.config/app/plain": {"contentsSHA256": "0000"}}}'
  export STUB_CHEZMOI_DIFF=$'diff --git a/.zshrc b/.zshrc\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1 +1,2 @@\n-old\n+new\n+more\n'
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_BREW_OUTDATED='Formula hello'
}

test_plan_prints_the_section_lists_apply_prints_before_its_questions() {
  drift_state
  # Each section skipped, the upgrade chosen, and the go-ahead declined.
  run_tty --after "Decide each separately" s s s u n -- "$tool" apply
  assert_status 0
  assert_contains "$out" "No changes made."
  local applied planned
  applied=$(section_lists "$sandbox/typescript")
  [[ $applied == *$'\033[1m── Files (2) '* && $applied == *'── Homebrew upgrades (1) '* ]] || fail "apply's lists: $applied"
  # On a terminal, in color, as apply draws them.
  run_tty -- "$tool" plan
  assert_status 2
  planned=$(section_lists "$sandbox/typescript")
  [[ $planned == "$applied" ]] || fail "plan's lists differ from apply's: $(diff <(echo "$applied") <(echo "$planned") | cat -v)"
  # Off a terminal, without color.
  run_tty --after "Decide each separately" s s s u n -- "$tool" apply
  applied=$(section_lists "$out")
  run plan
  assert_status 2
  planned=$(section_lists "$out")
  [[ $planned == "$applied" ]] || fail "plan's lists differ from apply's: $(diff <(echo "$applied") <(echo "$planned"))"
  if grep -q $'\033' "$out"; then fail "plan drew escapes off a terminal"; fi
}

test_plan_lists_the_upgrades_once_after_the_sections_and_names_each_silent_entry() {
  drift_state
  run plan
  assert_status 2
  assert_order "$out" "── macOS settings (1)" "── Installed without asking (1) " "1.   pre-push hook   missing" \
    "── Homebrew upgrades (1) " "Formulae:" "hello" "Plan: 4 to change, 1 to upgrade, 1 undecided."
  local n
  n=$(grep -c "Homebrew upgrades" "$out")
  ((n == 1)) || fail "the upgrades are listed $n times"
  assert_not_contains "$out" "upgrades available"
  # Lists, not diffs.
  assert_not_contains "$out" "@@"
  assert_not_contains "$out" "+more"
}

# A chezmoi diff that fails is the dotfiles check's failure, said once: the
# files are still listed, with no counts.
test_plan_reports_a_failed_chezmoi_diff_once() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_CHEZMOI_DIFF_FAILS=1
  run plan
  assert_status 1
  assert_contains "$err" "Check 'chezmoi' failed: \`chezmoi diff\` exited 1"
  assert_not_contains "$err" "could not show the dotfiles' diffs"
  assert_order "$out" "── Files (1)" "1.   ~/.zshrc   changed in state" "Partial plan (error)"
  local n
  n=$(grep -c "^chezmoi diff" "$STUB_LOG")
  ((n == 1)) || fail "ran chezmoi diff $n times"
}

test_plan_writes_nothing_outside_its_caches_and_state_directory() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "firefox"\n' \
    macos.sh $'setting com.example greeting string hello\n' apps/one/check $'printf \'k\\tdiffers\\n\'\nexit 2\n'
  export STUB_BREW_UNLISTED=extra STUB_BREW_MISSING='Formula hello' STUB_CHEZMOI_STATUS=$' M .zshrc\n' STUB_CHEZMOI_MANAGED=$'.zshrc\n.vimrc\n'
  mkdir -p "$HOME/.config/macelium"
  echo 'brew "jq"' >"$HOME/.config/macelium/Brewfile.local"
  contents() { find "$HOME" "$state" -path "$HOME/.local/state/macelium" -prune -o -path "$state/.git" -prune -o -type f -exec shasum {} + | sort; }
  local before
  before=$(contents)
  run plan
  assert_status 2
  [[ $(contents) == "$before" ]] || fail "files changed: $(diff <(echo "$before") <(contents))"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "defaults write"
}
