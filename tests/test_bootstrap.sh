# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# bootstrap's checkout, and the state repo's init_notes.

test_bootstrap_refuses_a_directory_without_manifest() {
  mkdir -p "$sandbox/not-state"
  run_tty -- "$harness" __bootstrap "$sandbox/not-state"
  assert_status 1
  assert_contains "$out" "macelium setup: no macelium.conf in $sandbox/not-state"
}

test_setup_on_a_mac_set_up_already_bootstraps_the_checkout_chezmoi_names() {
  # The stray line stops the bootstrap at its preflight, naming the list.
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'defaults write com.example key -bool true\n'
  chezmoi_config "$state"
  run_tty '' -- "$tool" setup
  assert_status 1
  assert_order "$out" "This Mac is already set up from $state ($sandbox/state.git)." "Set it up again from there" \
    "Use a different state repo" "==> Setting up this Mac from $state"
  assert_contains "$STUB_LOG" "chezmoi source-path"
  assert_contains "$out" "$state/macos.sh:1: defaults write com.example key -bool true"
}

notes_state() {
  make_state macelium.conf $'contract 1\ninit_notes notes.txt\n' \
    notes.txt $'NOTES: chezmoi asks for your name.\n'
}

test_bootstrap_prints_init_notes_before_chezmoi_init() {
  notes_state
  run_tty -- "$harness" __bootstrap "$state"
  assert_order "$out" "NOTES: chezmoi asks for your name." "==> Connecting this Mac to state" "STUB chezmoi init"
}

test_bootstrap_skips_init_notes_with_a_chezmoi_config() {
  notes_state
  mkdir -p "$HOME/.config/chezmoi"
  touch "$HOME/.config/chezmoi/chezmoi.toml"
  run_tty -- "$harness" __bootstrap "$state"
  assert_contains "$out" "STUB chezmoi init"
  assert_not_contains "$out" "NOTES:"
}

test_bootstrap_installing_everything_asks_about_the_upgrades_and_offers_no_self_upgrade() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello' STUB_BREW_MISSING='Formula extra'
  run_tty --after "How do you want to set up this Mac?" i s y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "Install everything from state  i" "── Homebrew upgrades (2)" "hello" "── Ready to apply" "Formula extra needs to be installed." "Go ahead?" "Setup complete"
  assert_order "$STUB_LOG" "brew bundle --file=-" "HOMEBREW_BUNDLE_NO_UPGRADE=1"
  assert_not_contains "$out" "0.99.0 available"
}

test_bootstrap_installing_everything_leaves_what_only_this_mac_has_without_asking() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_MISSING='Formula hello' STUB_BREW_UNLISTED=extra STUB_BREW_UNLISTED_CASKS=firefox
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── Ready to apply" "Formula hello needs to be installed." "Skip for now" "Go ahead?" "Setup complete"
  assert_not_contains "$out" " of 1 · "
  assert_not_contains "$STUB_LOG" "brew uninstall"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
}

test_bootstrap_installing_everything_leaves_a_changed_catalog_setting_without_asking() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' macos.sh ''
  export STUB_BREW_MISSING='Formula hello' STUB_DEFAULTS_DIR=$sandbox/defaults
  mkdir -p "$STUB_DEFAULTS_DIR"
  echo '<plist version="1.0"><dict><key>autohide</key><true/></dict></plist>' >"$STUB_DEFAULTS_DIR/com.apple.dock.plist"
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── Ready to apply" "Formula hello needs to be installed." "Skip for now" "Hide and show the Dock automatically: on" "Go ahead?" "Setup complete"
  assert_not_contains "$out" " of 1 · "
  [[ ! -e $HOME/.config/macelium/macos.local.sh && ! -e $HOME/.config/macelium/ignored ]] || fail "the setting was decided"
}

# The banner.

test_setup_opens_with_the_banner_then_the_welcome_then_the_first_question() {
  make_state macelium.conf $'contract 1\n'
  chezmoi_config "$state"
  run_tty '' -- "$tool" setup
  assert_order "$out" "________" "m a c e l i u m" "Welcome to Macelium!" "This Mac is already set up from $state" \
    "==> Setting up this Mac from $state" "Checking what setup needs from macOS..."
  [[ $(grep -c "m a c e l i u m" "$out") == 1 ]] || fail "the banner drew more than once"
  run_tty -- "$tool" setup example/state "$sandbox/elsewhere"
  assert_order "$out" "m a c e l i u m" "Path: $sandbox/elsewhere"
}

test_banner_skips_a_terminal_too_narrow_or_short() {
  local size
  for size in 'rows 24 cols 63' 'rows 14 cols 80'; do
    # shellcheck disable=SC2016 # expanded by the inner bash
    run_tty_raw 1 /bin/bash -c 'stty $2; "$1" __banner' _ "$harness" "$size"
    assert_status 0
    [[ ! -s $out ]] || fail "the banner drew with $size"
  done
}

test_banner_shows_the_cursor_it_hid() {
  run_tty_raw 1 "$harness" __banner
  assert_status 0
  local raw
  raw=$(cat "$out")
  [[ $raw == *$'\033[?25l'* ]] || fail "the cursor was not hidden"
  [[ ${raw##*$'\033[?25l'} == *$'\033[?25h'* ]] || fail "the cursor was not shown again"
}

test_banner_without_color_under_no_color() {
  run_tty_raw 1 /usr/bin/env NO_COLOR=1 "$harness" __banner
  assert_status 0
  assert_contains "$out" "m a c e l i u m"
  if grep -qE $'\033\\[[0-9;]*m' "$out"; then fail "a color escape under NO_COLOR"; fi
}

test_banner_names_the_version_after_macelium() {
  run_tty_raw 1 /usr/bin/env NO_COLOR=1 "$harness" __banner
  assert_status 0
  assert_contains "$out" "m a c e l i u m  $version"
}

test_banner_ends_on_a_blank_line() {
  # shellcheck disable=SC2016 # expanded by the inner bash
  run_tty_raw 1 /usr/bin/env NO_COLOR=1 /bin/bash -c '"$1" __banner; echo after' _ "$harness"
  assert_status 0
  grep -A1 -F "m a c e l i u m" "$out" | tail -n 1 | grep -qx $'\r*' ||
    fail "no blank line after the banner"
}

# What the bootstrap says before sudo asks.

test_bootstrap_says_what_it_does_before_sudo_asks_once_it_has_the_go_ahead() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example"\n'
  export STUB_SUDO_ASKS=1 STUB_BREW_MISSING='Cask example'
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_order "$out" "Go ahead?" "Macelium will now configure your computer according to your specifications." \
    "password one or more times as part of installation." "STUB sudo Password:"
}

# A logged step's display, its sudo detection, and its output. Its status
# line and the sudo detection on their own are internal/term's tests.

# Takes a step's command. Runs it as a logged step on a terminal, with a
# tick of a second, keeping what the terminal showed as raw bytes.
logged_step_on_tty() {
  run_tty_raw 4 "$harness" __logged-step --tick 1 step "$@"
}

waiting_hint_text='waiting for input above (likely a password)'

test_logged_step_leaves_a_sudo_prompt_on_screen() {
  # ps names a symlink by its own name, where the sudo stub is /bin/bash.
  mkdir -p "$sandbox/standin"
  ln -s /bin/bash "$sandbox/standin/sudo"
  logged_step_on_tty "$sandbox/standin/sudo" -c 'printf Password: >/dev/tty; read -r _ </dev/tty; echo answered >/dev/tty'
  assert_status 0
  local raw after waited
  raw=$(cat "$out")
  after=${raw#*Password:}
  [[ $after != "$raw" ]] || fail "no Password: prompt"
  # A spinner frame drawn between its sudo check and the prompt repaints only
  # the frame's cells, so the line holds no clear.
  [[ ${after%%$'\n'*} != *$'\033[K'* ]] || fail "the prompt's line was cleared"
  waited=${after%%answered*}
  [[ $waited != *$'\033[K'* && $waited != *" step,"* ]] || fail "the status was drawn while sudo waited"
  [[ $(grep -cF "$waiting_hint_text" "$out") == 1 ]] || fail "the waiting line is not shown once"
}

test_logged_step_stops_its_spinner_while_a_sudo_asks() {
  mkdir -p "$sandbox/standin"
  ln -s /bin/bash "$sandbox/standin/sudo"
  # The sudo starts once the status is drawn, between the step's ticks.
  # shellcheck disable=SC2016 # expanded by the inner bash
  logged_step_on_tty bash -c 'sleep 0.5; exec "$1" -c "printf Password: >/dev/tty; read -r _ </dev/tty; echo answered >/dev/tty"' \
    _ "$sandbox/standin/sudo"
  assert_status 0
  local raw waited frames
  raw=$(cat "$out")
  [[ $raw == *$'\0337'*Password:* ]] || fail "no spinner frame before the prompt"
  waited=${raw#*Password:}
  waited=${waited%%answered*}
  # One frame may fall between its sudo check and the prompt.
  frames=${waited//$'\0337'/$'\001'}
  frames=${frames//[!$'\001']/}
  ((${#frames} <= 1)) || fail "the spinner turned ${#frames} times while the sudo asked"
}

test_logged_step_clears_the_status_after_a_sudo_that_never_prompted() {
  mkdir -p "$sandbox/standin"
  ln -s /bin/bash "$sandbox/standin/sudo"
  mkfifo "$sandbox/answer"
  # Only the tick at 1 s sees the sudo, so no hint moves the cursor off the
  # status line. The output line comes once it has gone, with no Return typed.
  # shellcheck disable=SC2016 # expanded by the inner bash
  logged_step_on_tty bash -c 'sleep 0.5; { sleep 1; echo >"$2"; } & "$1" -c "read -r _ <\"\$0\"" "$2"; echo "Installing b"' \
    _ "$sandbox/standin/sudo" "$sandbox/answer"
  assert_status 0
  local raw before
  raw=$(cat "$out")
  [[ $raw == *"Installing b"* ]] || fail "no output line"
  before=${raw%%Installing b*}
  [[ $before == *$'\033[K' || $before == *$'\n' ]] || fail "the output line follows status text"
}

test_logged_step_starts_each_output_line_on_a_clear_line() {
  logged_step_on_tty bash -c 'echo "Installing a"; sleep 1.5; echo unfiltered; echo "Installing b"; sleep 1.5'
  assert_status 0
  local raw rest before count=0
  raw=$(cat "$out")
  rest=$raw
  while [[ $rest == *Installing* ]]; do
    before=${rest%%Installing*}
    [[ $before == *$'\033[K' || $before == *$'\n' ]] || fail "an output line follows status text"
    rest=${rest#*Installing}
    ((count++))
  done
  ((count == 2)) || fail "expected 2 output lines, got $count"
  [[ $raw == *" step, 1 s"* ]] || fail "no status line was drawn"
  assert_not_contains "$out" unfiltered
}

test_logged_step_turns_its_spinner_in_place() {
  logged_step_on_tty sleep 1.5
  assert_status 0
  local raw
  raw=$(cat "$out")
  [[ $raw == *$'\0337\r  '???$'\0338'* ]] || fail "no spinner frame was drawn in place"
}

test_logged_step_cuts_its_status_to_the_terminal_width() {
  # shellcheck disable=SC2016 # expanded by the inner bash
  run_tty_raw 3 /bin/bash -c 'stty cols 30; "$1" __logged-step --tick 1 "a step with a long name" sleep 1.5' \
    _ "$harness"
  assert_status 0
  local raw shown
  raw=$(cat "$out")
  [[ $raw == *" a step with a long"* ]] || fail "no status line was drawn"
  shown=${raw#*$'\r\033[K'}
  # A spinner frame starts by saving the cursor.
  shown=${shown%%[$'\r\033']*}
  # The row keeps room for sudo's Password: prompt.
  ((${#shown} == 20)) || fail "status is ${#shown} columns wide: $shown"
}

# Takes a step's name and command. Runs it as a logged step with no
# terminal and Homebrew's cache in the sandbox, setting status, out to its
# output and results to how it recorded the step.
logged_step_off_tty() {
  export STUB_BREW_CACHE=$sandbox/cache
  mkdir -p "$STUB_BREW_CACHE/downloads"
  out=$sandbox/out
  "$harness" __logged-step --results "$@" >"$out" 2>&1 </dev/null
  # shellcheck disable=SC2034 # assert_status reads it
  status=$?
  results=$(sed -n 's/^results: //p' "$out")
}

test_logged_step_off_a_terminal_prints_plain_lines() {
  logged_step_off_tty "brew bundle" brew bundle
  [[ $(cat "$out") != *[$'\r\033']* ]] || fail "a \\r or escape in the output"
  assert_contains "$out" "==> brew bundle (output in $HOME/bootstrap.log)"
  assert_contains "$STUB_LOG" "brew --cache"
  [[ $results == $'brew bundle\tok' ]] || fail "results: $results"
}

test_logged_step_records_a_failing_command() {
  logged_step_off_tty fails bash -c 'echo "Installing x"; echo "Error: it broke"; exit 3'
  assert_status 3
  assert_contains "$out" "Installing x"
  assert_contains "$out" "Failed, exit status 3:"
  assert_contains "$out" "Error: it broke"
  [[ $results == $'fails\tfailed' ]] || fail "results: $results"
  assert_not_contains "$STUB_LOG" "brew --cache"
}

test_logged_step_returns_at_once_when_its_command_does() {
  local started=$SECONDS
  logged_step_off_tty quick true
  ((SECONDS - started < 2)) || fail "took $((SECONDS - started)) s with a tick of 5 s"
}

test_bootstrap_runs_each_script_as_a_step_of_its_own_after_the_files() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' A .zshrc\n R .local/run once/setup.sh\n R .local/other.sh\n'
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 0
  # The log joins arguments with spaces, so it shows a split path as one
  # apply line for each fragment.
  local applies
  applies=$(grep "^chezmoi apply" "$STUB_LOG")
  [[ $applies == "chezmoi apply --force --exclude scripts"$'\n'"chezmoi apply --force $HOME/.local/run once/setup.sh"$'\n'"chezmoi apply --force $HOME/.local/other.sh" ]] ||
    fail "the apply lines are:"$'\n'"$applies"
  assert_order "$out" "── Steps ─" "ok      ~/.local/run once/setup.sh" "ok      ~/.local/other.sh" "ok      Files"
}

test_bootstrap_goes_on_past_a_failed_script_and_lists_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=$' R .local/first.sh\n' STUB_CHEZMOI_APPLY_FAILS=1 STUB_BREW_MISSING='Formula hello'
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$STUB_LOG" "brew bundle --file=-"
  assert_order "$out" "── Steps ─" "failed  ~/.local/first.sh" "ok      Homebrew" "Setup finished with 1 failed"
}

test_bootstrap_runs_the_scripts_after_the_files_fail() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' A .zshrc\n R .local/first.sh\n' STUB_CHEZMOI_APPLY_FAILS=1
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$STUB_LOG" "chezmoi apply --force --exclude scripts" "chezmoi apply --force $HOME/.local/first.sh"
}

test_bootstrap_goes_on_past_upgrades_that_fail_with_no_homebrew_item_chosen() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' macos.sh $'setting com.example.d k int 2\n'
  export STUB_BREW_OUTDATED='Formula hello' STUB_BREW_BUNDLE_FAILS=1
  run_tty --after "How do you want to set up this Mac?" i u y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$STUB_LOG" "defaults write com.example.d k"
  assert_contains "$out" "Setup finished with 1 failed"
}

test_bootstrap_script_reading_input_leaves_the_list_alone() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' R .local/first.sh\n R .local/second.sh\n' STUB_CHEZMOI_APPLY_READS=1
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_contains "$STUB_LOG" "chezmoi apply --force $HOME/.local/first.sh"
  assert_contains "$STUB_LOG" "chezmoi apply --force $HOME/.local/second.sh"
  assert_not_contains "$STUB_LOG" "read stdin: .local/"
  assert_not_contains "$STUB_LOG" "read fd 3: .local/"
}

# A chezmoi setup that is not macelium's is refused, with a checkout named
# and with none, before anything changes. The checkout named is a state repo.

# Bootstraps the checkout, and runs setup with no argument, each refused.
assert_bootstrap_refused() {
  listing_now
  run_tty -- "$harness" __bootstrap "$state"
  assert_refused setup
  run_tty -- "$tool" setup
  assert_refused setup
}

test_bootstrap_refuses_a_config_naming_a_git_tree_without_manifest() {
  make_state macelium.conf $'contract 1\n'
  other_source
  chezmoi_config "$other"
  assert_bootstrap_refused
  assert_contains "$out" "names a source in $other, which has no macelium.conf"
}

test_bootstrap_refuses_a_config_naming_a_missing_source() {
  make_state macelium.conf $'contract 1\n'
  chezmoi_config "$sandbox/missing"
  assert_bootstrap_refused
  assert_contains "$out" "If it named a macelium checkout that has moved or been removed, run \`chezmoi init --source <checkout>\`"
}

test_bootstrap_names_a_missing_directory_before_refusing_a_setup() {
  other_source
  chezmoi_config "$other"
  run_tty -- "$harness" __bootstrap "$sandbox/missing"
  assert_status 1
  assert_contains "$out" "macelium setup: no directory $sandbox/missing"
  assert_not_contains "$out" "not macelium's"
}

test_bootstrap_refuses_a_config_chezmoi_cannot_read() {
  make_state macelium.conf $'contract 1\n'
  chezmoi_config
  assert_bootstrap_refused
}

test_bootstrap_refuses_a_source_without_config() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$HOME/.local/share/chezmoi"
  printf 'x\n' >"$HOME/.local/share/chezmoi/dot_zshrc"
  assert_bootstrap_refused
  assert_contains "$out" "$HOME/.local/share/chezmoi holds a chezmoi source, and there is no chezmoi config"
}

test_bootstrap_takes_a_config_naming_another_checkout() {
  make_state macelium.conf $'contract 1\n'
  local named=$state
  git clone -q "$sandbox/state.git" "$sandbox/second"
  chezmoi_config "$named"
  run_tty -- "$harness" __bootstrap "$sandbox/second"
  assert_contains "$out" "STUB chezmoi init"
  assert_not_contains "$out" "not macelium's"
  # The stub's init leaves the config naming the first, as a state repo whose
  # config template sets no sourceDir does, so nothing of the first's is
  # applied.
  assert_status 1
  assert_contains "$out" "stopped: chezmoi's config does not name $sandbox/second as its source"
  assert_not_contains "$STUB_LOG" "chezmoi status"
}

test_setup_takes_a_config_naming_the_chezmoiroot_directory() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/dot_zshrc $'x\n'
  chezmoi_config "$state/home"
  run_tty '' -- "$tool" setup
  assert_contains "$out" "==> Setting up this Mac from $state"
  assert_contains "$out" "STUB chezmoi init"
  assert_not_contains "$out" "not macelium's"
}

test_bootstrap_takes_no_config_and_an_empty_source_directory() {
  make_state macelium.conf $'contract 1\n'
  mkdir -p "$HOME/.local/share/chezmoi"
  run_tty -- "$harness" __bootstrap "$state"
  assert_contains "$out" "STUB chezmoi init"
  assert_not_contains "$out" "not macelium's"
}

# FileVault.

test_bootstrap_warns_when_filevault_is_off_and_goes_on() {
  make_state macelium.conf $'contract 1\n'
  export STUB_FDESETUP_STATUS='FileVault is Off.'
  run_tty -- "$harness" __bootstrap "$state"
  assert_order "$out" "FYI: Your macOS FileVault is off." "==> Connecting this Mac to state" "── Steps ─"
  grep -A2 -F "FYI: Your macOS FileVault is off." "$out" | tail -n 2 | head -n 1 | grep -q '^best practice' ||
    fail "the FileVault note's lines are not consecutive"
  sed -n '/^── Steps /,$p' "$out" | grep -qF "FileVault is off: enable it through System Settings → Privacy & Security → FileVault" ||
    fail "no FileVault warning at the end"
  assert_contains "$out" "Setup complete, with 1 warning."
  export STUB_FDESETUP_STATUS=$'FileVault is Off.\nA line after it.'
  run_tty -- "$harness" __bootstrap "$state"
  assert_contains "$out" "FYI: Your macOS FileVault is off."
}

test_bootstrap_says_nothing_of_filevault_when_on_or_unknown() {
  make_state macelium.conf $'contract 1\n'
  run_tty -- "$harness" __bootstrap "$state"
  assert_contains "$STUB_LOG" "fdesetup status"
  assert_contains "$out" "STUB chezmoi init"
  assert_not_contains "$out" "FileVault"
  export STUB_FDESETUP_FAILS=1
  run_tty -- "$harness" __bootstrap "$state"
  assert_contains "$out" "STUB chezmoi init"
  assert_not_contains "$out" "FileVault"
}

# Touch ID for sudo is the macOS settings item apply lists, asked about at
# most once. The bioutil stub reports a finger enrolled.

test_bootstrap_asks_about_touch_id_for_sudo_as_a_setting_and_skipping_leaves_it_off() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty --after "How do you want to set up this Mac?" g s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── macOS settings (1)" "Touch ID for sudo" "No changes made." "This Mac is connected to state"
  assert_not_contains "$out" "Enable Touch ID for sudo"
  [[ ! -e $sandbox/sudo_local ]] || fail "Touch ID was turned on after it was skipped"
}

test_bootstrap_installing_everything_turns_touch_id_on_naming_it_in_the_summary() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── Ready to apply" "Touch ID for sudo" "Go ahead?" "Setup complete"
  [[ $(grep -c "Touch ID for sudo" "$out") == 1 ]] || fail "Touch ID was named more than once before the go-ahead"
  assert_contains "$sandbox/sudo_local" "pam_tid.so"
}

test_bootstrap_with_unmanaged_touch_id_for_sudo_says_nothing_of_it() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  mkdir -p "$HOME/.config/macelium"
  printf 'unmanaged touch_id_sudo\n' >"$HOME/.config/macelium/macos.local.sh"
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_not_contains "$out" "Touch ID"
  assert_not_contains "$out" "How do you want to set up this Mac?"
}

# Nothing changes before the go-ahead, and "Stop here" changes nothing.

# Makes a state repo whose Brewfile lists a package this Mac lacks, with a
# dotfile new to it and a macOS setting it differs on.
unset_mac() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' macos.sh $'setting com.example.d k int 2\n'
  export STUB_BREW_MISSING='Formula hello' STUB_CHEZMOI_STATUS=$' A .zshrc\n'
}

# Checks that the run changed no dotfile, package or macOS setting.
assert_changed_nothing() {
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "defaults write"
  assert_not_contains "$STUB_LOG" "sudo"
}

test_bootstrap_stop_here_leaves_this_mac_connected_and_otherwise_as_it_was() {
  unset_mac
  run_tty --after "How do you want to set up this Mac?" x -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "STUB chezmoi init" "1 file differs · 1 Homebrew item differs · 1 macOS setting differs." \
    "No changes made." "This Mac is connected to state: run \`macelium apply\` to go on."
  assert_changed_nothing
  assert_not_contains "$out" "── Steps ─"
}

test_bootstrap_changes_nothing_before_the_go_ahead() {
  local how
  for how in i g; do
    unset_mac
    if [[ $how == i ]]; then
      run_tty --after "How do you want to set up this Mac?" i n -- "$harness" __bootstrap "$state"
    else
      run_tty --after "How do you want to set up this Mac?" g r r r n -- "$harness" __bootstrap "$state"
    fi
    assert_status 0
    assert_order "$out" "── Ready to apply" "Go ahead?" "No changes made." "This Mac is connected to state"
    assert_not_contains "$out" "Setup complete"
    assert_changed_nothing
    rm -rf "$state" "$sandbox/state.git"
    : >"$STUB_LOG"
  done
}

# A file already on this Mac that chezmoi never wrote: its state has no entry
# of it.

# Takes chezmoi status's code for ~/.zshrc. Makes a state repo whose
# .zshrc is not this Mac's, which chezmoi never wrote.
unwritten_zshrc() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/dot_zshrc $'repo\n'
  printf 'mine\n' >"$HOME/.zshrc"
  export STUB_CHEZMOI_STATUS="$1 .zshrc"$'\n' STUB_CHEZMOI_STATE='{"entryState": {}}' \
    STUB_CHEZMOI_SOURCES=$'.zshrc\tdot_zshrc' STUB_CHEZMOI_APPLY_COPIES=1
}

test_bootstrap_leaves_the_files_alone_when_chezmoi_state_cannot_be_read() {
  unwritten_zshrc ' M'
  export STUB_CHEZMOI_STATE='not JSON'
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "Check 'chezmoi' failed: chezmoi state dump --format=json printed no JSON" "failed  Files check"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_bootstrap_applies_a_directory_without_the_skipped_file_in_it() {
  make_state macelium.conf $'contract 1\n' private_dot_priv/foo $'repo\n'
  mkdir "$HOME/.priv"
  printf 'mine\n' >"$HOME/.priv/foo"
  export STUB_CHEZMOI_STATUS=$' M .priv\n M .priv/foo\n' STUB_CHEZMOI_SOURCES=$'.priv\tprivate_dot_priv\n.priv/foo\tprivate_dot_priv/foo'
  run_tty --after "How do you want to set up this Mac?" i s y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── 1 of 1 · ~/.priv/foo · already on this Mac, differs from state" "── Ready to apply"
  grep -qxF "chezmoi apply --force --recursive=false $HOME/.priv" "$STUB_LOG" || fail "applied: $(grep '^chezmoi apply' "$STUB_LOG")"
}

# Takes the answer to the first question, i or g. Checks that a file chezmoi
# never wrote is asked about on its own and left as it is when skipped, then
# written when the state repo's version is chosen.
assert_asks_before_overwriting() {
  unwritten_zshrc ' M'
  run_tty --after "How do you want to set up this Mac?" "$1" s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── 1 of 1 · ~/.zshrc · already on this Mac, differs from state" "-mine" "+repo" \
    "Update this Mac from state  r" "Update state from this Mac  m" "Skip for now  s" "No changes made."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(cat "$HOME/.zshrc") == mine ]] || fail "$1: ~/.zshrc was overwritten when skipped"
  run_tty --after "How do you want to set up this Mac?" "$1" r y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_contains "$STUB_LOG" "chezmoi apply --force"
}

test_bootstrap_installing_everything_asks_before_overwriting_a_file_chezmoi_never_wrote() {
  export STUB_CHEZMOI_DIFF=$'diff --git a/.zshrc b/.zshrc\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1 +1 @@\n-mine\n+repo\n'
  assert_asks_before_overwriting i
}

test_bootstrap_section_by_section_asks_before_overwriting_a_file_chezmoi_never_wrote() {
  export STUB_CHEZMOI_DIFF=$'diff --git a/.zshrc b/.zshrc\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1 +1 @@\n-mine\n+repo\n'
  assert_asks_before_overwriting g
}

test_bootstrap_asks_before_removing_a_file_chezmoi_never_wrote() {
  make_state macelium.conf $'contract 1\n' .chezmoiremove $'.old\n'
  printf 'mine\n' >"$HOME/.old"
  export STUB_CHEZMOI_STATUS=$' D .old\n' STUB_CHEZMOI_STATE='{"entryState": {}}'
  run_tty --after "How do you want to set up this Mac?" i s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── 1 of 1 · ~/.old · already on this Mac, state removes it" \
    "Update this Mac from state (removes it)  r" "Skip for now  s" "No changes made."
  assert_not_contains "$out" "Update state from this Mac"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_bootstrap_asks_before_overwriting_a_target_an_app_lists_that_chezmoi_never_wrote() {
  make_state macelium.conf $'contract 1\n' apps/one/targets $'~/.config/app/greeting\n' apps/one/adopt $'exit 0\n'
  mkdir -p "$HOME/.config/app"
  printf 'mine\n' >"$HOME/.config/app/greeting"
  export STUB_CHEZMOI_STATUS=$' M .config/app/greeting\n' STUB_CHEZMOI_STATE='{"entryState": {}}'
  run_tty --after "How do you want to set up this Mac?" i s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── 1 of 1 · Apps" "one: ~/.config/app/greeting is already on this Mac, and differs from the state repo's" \
    "Update this Mac from state  r" "Update state from this Mac  m" "Skip for now  s" "No changes made."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

# A failed check: the fetch, and an apps check that needs a package the
# Brewfile installs.

test_bootstrap_installs_the_packages_an_app_check_needs_then_runs_the_hooks_even_offline() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "needed"\n' \
    apps/one/check $'grep -q "brew bundle --file" "$STUB_LOG" || { echo "needed is missing" >&2; exit 1; }\n' \
    apps/one/after-apply $'echo "one: after-apply ran" >>"$STUB_LOG"\n'
  chmod +x "$state/apps/one/check" "$state/apps/one/after-apply"
  mv "$sandbox/state.git" "$sandbox/gone.git"
  export STUB_BREW_MISSING='Formula needed'
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "Could not fetch state, so this Mac is set up from the checkout as it is" \
    "── Ready to apply" "Formula needed needs to be installed." "The apps check failed, so it runs again once the rest is installed" "Go ahead?" \
    "── Steps ─" "ok      Apps hooks" "Setup complete"
  assert_order "$STUB_LOG" "brew bundle --file=-" "one: after-apply ran"
}

test_bootstrap_leaves_a_component_whose_check_failed_alone_and_exits_1() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' A .zshrc\n' STUB_MISE_FAILS=1
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "Check 'mise' failed" "Setup leaves mise as it is." "── Ready to apply" "    ~/.zshrc" \
    "── Steps ─" "failed  mise check" "Setup finished with 1 failed"
  assert_contains "$STUB_LOG" "chezmoi apply --force"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
}

test_bootstrap_offers_no_upgrades_of_homebrew_when_it_leaves_it_alone() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=$' A .zshrc\n' STUB_BREW_OUTDATED='Formula hello' STUB_BREW_CLEANUP_FAILS=1
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "Setup leaves Homebrew as it is." "── Ready to apply" "    ~/.zshrc" "Go ahead?" "failed  Homebrew check"
  assert_not_contains "$out" "Homebrew upgrade"
  assert_not_contains "$out" "Upgrade 1 Homebrew package"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

# Makes a state repo with an app whose check always fails, and whose hook is
# pending, and any files named.
failing_app() {
  make_state macelium.conf $'contract 1\n' apps/one/check $'echo "one is broken" >&2; exit 1\n' \
    apps/one/after-apply $'echo "one: after-apply ran NO_UPGRADE=${HOMEBREW_BUNDLE_NO_UPGRADE:-}" >>"$STUB_LOG"\n' "$@"
  chmod +x "$state/apps/one/check" "$state/apps/one/after-apply"
}

test_bootstrap_checks_the_apps_again_when_nothing_else_differs_once_it_has_the_go_ahead() {
  failing_app
  run_tty n -- "$harness" __bootstrap "$state"
  assert_order "$out" "one is broken" "Go ahead?" "No changes made."
  assert_not_contains "$STUB_LOG" "after-apply ran"
  run_tty y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_not_contains "$out" "No changes. This machine matches"
  assert_not_contains "$out" "How do you want to set up this Mac?"
  assert_order "$out" "one is broken" "Nothing else to apply." "── Ready to apply" "The apps check failed, so it runs again" "Go ahead?" \
    "── Steps ─" "failed  Apps check" "ok      Apps hooks" "Setup finished with 1 failed"
  assert_contains "$STUB_LOG" "one: after-apply ran NO_UPGRADE=1"
}

test_bootstrap_checks_the_apps_again_when_everything_else_is_skipped() {
  failing_app Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "── Ready to apply" "Go ahead?" "failed  Apps check"
  assert_contains "$STUB_LOG" "one: after-apply ran"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

# A state repo this Mac can't push to does not stop setup.

test_bootstrap_finishes_with_a_state_repo_that_blocks_pushes_offering_nothing_that_updates_it() {
  local branch api=repos/example/state
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  export STUB_BREW_UNLISTED_CASKS=firefox
  branch=$(git -C "$state" symbolic-ref --short HEAD)
  github_api "$api" '{"archived": false, "permissions": {"admin": false, "push": true}}' \
    "$api/branches/$branch" "{\"name\": \"$branch\"}" \
    "$api/branches/$branch/protection" '{"required_pull_request_reviews": {}, "enforce_admins": {"enabled": false}}' \
    "$api/rules/branches/$branch" '[]'
  run_tty --after "How do you want to set up this Mac?" g s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "This Mac can't push to state (github.com/example/state won't accept macelium's pushes to $branch), so nothing offered here updates it." \
    "── 1 of 1 · Homebrew" "Skip for now  s" "No changes made." "This Mac is connected to state"
  assert_not_contains "$out" "Update state from this Mac"
  run_tty --after "How do you want to set up this Mac?" x -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_contains "$out" "run \`macelium setup\` to go on, since \`macelium apply\` refuses a state repo it can't push to."
}

# Right after a capture.

captured_state() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'brew "hello"\nbrew "dbaggott/tap/macelium", trusted: true, restart_service: :always\n' \
    .chezmoiroot $'home\n' home/dot_zshrc $'source ~/.zshrc.local\n'
  printf 'mine\n' >"$HOME/.zshrc"
  mkdir -p "$HOME/.config/mise"
  printf '[tools]\n' >"$HOME/.config/mise/config.toml"
}

test_finish_capture_syncs_the_captured_files_and_starts_the_service_then_names_apply() {
  captured_state
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty -- "$harness" __finish-capture "$state" .zshrc .config/mise/config.toml
  assert_status 0
  assert_order "$out" "==> Connecting this Mac to state" "==> Starting macelium's drift check" \
    "✔ This Mac is captured in me/state." \
    ".zshrc now loads ~/.zshrc.local." "Put anything that belongs only on this Mac in that .local file." \
    "Macelium will check for drift in the background." \
    "Next, run \`macelium apply\`. It goes through what still differs on this Mac," "and offers to upgrade any out-of-date Homebrew packages."
  local text
  for text in "Go ahead?" "Homebrew upgrades" "── Steps" "── Manual steps" "Guard hooks" "Installed "; do
    assert_not_contains "$out" "$text"
  done
  assert_order "$STUB_LOG" "chezmoi init --source $state" \
    "chezmoi apply --force --recursive=false $HOME/.config $HOME/.config/mise $HOME/.config/mise/config.toml $HOME/.zshrc" \
    "brew bundle --file=-"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE=1"
  assert_not_contains "$STUB_LOG" "sudo"
  assert_contains "$STUB_BREW_STDIN" 'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always'
  assert_not_contains "$STUB_BREW_STDIN" 'brew "hello"'
}

test_finish_capture_leaves_symlinks_to_apply() {
  captured_state
  mv "$HOME/.zshrc" "$HOME/zshrc"
  ln -s zshrc "$HOME/.zshrc"
  mv "$HOME/.config/mise" "$HOME/mise"
  ln -s ../mise "$HOME/.config/mise"
  run_tty -- "$harness" __finish-capture "$state" .zshrc .config/mise/config.toml
  assert_status 0
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_contains "$out" "It goes through what still differs on this Mac"
  assert_not_contains "$out" "now loads"
}

test_finish_capture_leaves_to_apply_a_mode_it_would_open_up() {
  captured_state
  chmod 640 "$HOME/.zshrc"
  run_tty -- "$harness" __finish-capture "$state" .zshrc
  assert_status 0
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_finish_capture_of_an_earlier_run_changes_no_file() {
  captured_state
  run_tty -- "$harness" __finish-capture "$state"
  assert_status 0
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_order "$out" "==> Starting macelium's drift check" "It goes through what still differs on this Mac"
}

test_finish_capture_goes_on_past_a_failure_and_exits_1() {
  captured_state
  STUB_CHEZMOI_APPLY_FAILS=1 run_tty -- "$harness" __finish-capture "$state" .zshrc
  assert_status 1
  assert_order "$out" "chezmoi: apply failed" "==> Starting macelium's drift check" \
    "✔ This Mac is captured in me/state." "It offers to fix what failed above"
  assert_not_contains "$out" "now loads"
}

test_finish_capture_promises_no_drift_check_it_did_not_start() {
  captured_state
  STUB_BREW_BUNDLE_FAILS=1 run_tty -- "$harness" __finish-capture "$state" .zshrc
  assert_status 1
  assert_not_contains "$out" "check for drift in the background"
  printf 'brew "hello"\n' >"$state/Brewfile"
  run_tty -- "$harness" __finish-capture "$state" .zshrc
  assert_status 0
  assert_not_contains "$out" "check for drift in the background"
}

# setup's offer of a newer macelium, made once.

test_setup_offers_the_self_upgrade_once_and_kept_back_still_runs_its_own_line() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello' STUB_BREW_UNMET='Service macelium needs to be started.'
  chezmoi_config "$state"
  run_tty p --after "Set it up again from there" '' --after "How do you want to set up this Mac?" i u y -- "$tool" setup
  assert_status 0
  [[ $(grep -c "0.99.0 available" "$out") == 1 ]] || fail "the upgrade was offered $(grep -c "0.99.0 available" "$out") times"
  assert_order "$out" "── Homebrew upgrades (1)" "hello" "Setup complete"
  assert_order "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=macelium dbaggott/tap/macelium" "brew bundle --file=-" "HOMEBREW_BUNDLE_NO_UPGRADE=1"
  [[ $(tail -n 1 "$STUB_BREW_STDIN") == 'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always' ]] ||
    fail "the last brew bundle read: $(tail -n 2 "$STUB_BREW_STDIN")"
}

test_setup_goes_on_past_a_failed_bundle_to_brewfile_local_and_its_own_line() {
  make_outdated_self_listed
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "mine"\n' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello' STUB_BREW_BUNDLE_FAILS=1
  chezmoi_config "$state"
  run_tty p --after "Set it up again from there" '' --after "How do you want to set up this Mac?" i u y -- "$tool" setup
  assert_status 1
  assert_order "$out" "── Steps ─" "failed  brew bundle, the state repo's Brewfile" "failed  brew bundle, this machine's Brewfile.local" \
    "failed  brew bundle, macelium's own line, without its upgrade" "Setup finished with 3 failed"
}
