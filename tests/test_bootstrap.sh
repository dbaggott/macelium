# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# bootstrap's checkout, and the state repo's init_notes.

test_bootstrap_refuses_a_directory_without_manifest() {
  mkdir -p "$sandbox/not-state"
  run_tty -- "$harness" __bootstrap "$sandbox/not-state"
  assert_status 3
  assert_contains "$out" "macelium setup: no macelium.conf in $sandbox/not-state"
}

test_setup_on_a_mac_set_up_already_bootstraps_the_checkout_chezmoi_names() {
  # The stray line stops the run at the settings check, naming the list.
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

test_setup_logs_to_the_logs_folder() {
  notes_state
  run_tty -- "$harness" __bootstrap "$state"
  assert_contains "$HOME/Library/Logs/macelium/setup.log" "Outcome: Setup complete."
}

test_bootstrap_skips_init_notes_with_a_chezmoi_config() {
  notes_state
  mkdir -p "$HOME/.config/chezmoi"
  touch "$HOME/.config/chezmoi/chezmoi.toml"
  run_tty -- "$harness" __bootstrap "$state"
  assert_contains "$out" "STUB chezmoi init"
  assert_not_contains "$out" "NOTES:"
}

test_bootstrap_asks_about_the_upgrades_and_offers_no_self_upgrade() {
  make_outdated_self Brewfile $'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always\nbrew "hello"\nbrew "extra"\n'
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello' STUB_BREW_MISSING='Formula extra'
  run_tty r s y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── Homebrew upgrades (2)" "hello" "── Ready to apply" "Formula extra needs to be installed." "Go ahead?" "Setup complete"
  assert_order "$STUB_LOG" "brew bundle --file=-" "HOMEBREW_BUNDLE_NO_UPGRADE=1"
  assert_not_contains "$out" "0.99.0 available"
}

# The banner.

test_setup_opens_with_the_banner_then_the_welcome_then_the_first_question() {
  make_state macelium.conf $'contract 1\n'
  chezmoi_config "$state"
  run_tty '' -- "$tool" setup
  assert_order "$out" "________" "m a c e l i u m" "Welcome to Macelium!" "This Mac is already set up from $state" \
    "==> Setting up this Mac from $state" "==> Connecting this Mac to state"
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

# A logged step's display, its detection of a prompt, and its output. Its
# status line and the detection on their own are internal/term's tests.

# Takes a step's command. Runs it as a logged step on a terminal, with a
# tick of a second, keeping what the terminal showed as raw bytes.
logged_step_on_tty() {
  run_tty_raw 4 "$harness" __logged-step --tick 1 step "$@"
}

waiting_hint_text='waiting for input above, such as a password'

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
  [[ $(tr -cd '\a' <"$out" | wc -c) -eq 1 ]] || fail "the bell did not ring once"
}

# Takes the stty setting a program changes before it asks. Checks that the
# step leaves the program's prompt on screen and points at it.
assert_step_leaves_a_prompt() {
  # shellcheck disable=SC2016 # expanded by the inner bash
  logged_step_on_tty /bin/bash -c 'stty "$@" </dev/tty; printf Question: >/dev/tty
    read -r _ </dev/tty; echo answered >/dev/tty; stty sane </dev/tty' _ "$@"
  assert_status 0
  local waited
  waited=$(cat "$out")
  [[ $waited == *Question:* ]] || fail "no prompt"
  waited=${waited#*Question:}
  waited=${waited%%answered*}
  [[ $waited != *$'\033[K'* && $waited != *" step,"* ]] || fail "the status was drawn while a program asked"
  [[ $waited == *"$waiting_hint_text"* ]] || fail "the step did not point at the prompt"
}

test_logged_step_leaves_a_passphrase_prompt_on_screen() {
  assert_step_leaves_a_prompt -echo
}

# As ssh asks about a host key on macOS.
test_logged_step_leaves_an_echoed_question_on_screen() {
  [[ $(uname) == Darwin ]] || return 0
  assert_step_leaves_a_prompt status undef
}

# Homebrew runs its commands in the background, where one that changes the
# terminal to ask is stopped for good.
test_logged_step_ends_what_homebrew_leaves_stopped() {
  # shellcheck disable=SC2016 # expanded by the inner bash
  printf '#!/bin/bash\n[[ $1 == --cache ]] && exit\nset -m\nstty -echo </dev/tty &\nwait $!\nwhile jobs -s | grep -q .; do sleep 0.2; done\necho "Error: tap failed"\nexit 1\n' >"$sandbox/brew"
  chmod +x "$sandbox/brew"
  PATH=$sandbox:$PATH logged_step_on_tty brew bundle
  assert_status 1
  assert_contains "$out" "ended stty"
  assert_contains "$out" "stty needed an answer from you"
}

test_logged_step_stops_its_spinner_while_a_sudo_asks() {
  mkdir -p "$sandbox/standin"
  ln -s /bin/bash "$sandbox/standin/sudo"
  mkfifo "$sandbox/answer"
  # The sudo starts once the spinner has turned, and is answered once the
  # step has pointed at it, which takes two ticks that find it asking. The
  # wait for that is outside the sudo, since one with a child is not asking,
  # and the last wait keeps bash from becoming the sudo, and so its parent.
  # shellcheck disable=SC2016 # expanded by the inner bash
  logged_step_on_tty bash -c 'source "$1"
    wait_for_text "$2" "$3" "$4"
    { wait_for_text "$2" "$5" "$4"; echo >"$6"; } &
    "$7" -c "printf Password: >/dev/tty; read -r _ <\"\$0\"; echo answered >/dev/tty" "$6"
    wait' \
    _ "$root/tests/lib.sh" "$sandbox/out" $'\0337' "$sandbox/no-pid" "$waiting_hint_text" "$sandbox/answer" "$sandbox/standin/sudo"
  assert_status 0
  local raw waited frames
  raw=$(cat "$out")
  [[ $raw == *$'\0337'*Password:* ]] || fail "no spinner frame before the prompt"
  waited=${raw#*Password:}
  waited=${waited%%answered*}
  [[ $waited == *"$waiting_hint_text"* ]] || fail "the sudo was answered before the step pointed at it"
  # One frame may fall between its sudo check and the prompt.
  frames=${waited//$'\0337'/$'\001'}
  frames=${frames//[!$'\001']/}
  ((${#frames} <= 1)) || fail "the spinner turned ${#frames} times while the sudo asked"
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
  [[ $raw =~ " step, "[1-9][0-9]*" s" ]] || fail "no status line was redrawn"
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
  run_tty r r y -- "$harness" __bootstrap "$state"
  assert_status 0
  # The log joins arguments with spaces, so it shows a split path as one
  # apply line for each fragment.
  local applies
  applies=$(grep "^chezmoi apply" "$STUB_LOG")
  [[ $applies == "chezmoi apply --force --keep-going --recursive=false $HOME/.zshrc"$'\n'"chezmoi apply --force --recursive=false $HOME/.local/run once/setup.sh"$'\n'"chezmoi apply --force --recursive=false $HOME/.local/other.sh" ]] ||
    fail "the apply lines are:"$'\n'"$applies"
  assert_order "$out" "==> ~/.local/run once/setup.sh" "==> ~/.local/other.sh" "Setup complete"
}

test_bootstrap_goes_on_past_a_failed_script_and_lists_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=$' R .local/first.sh\n' STUB_CHEZMOI_APPLY_FAILS=1 STUB_BREW_MISSING='Formula hello'
  run_tty r r y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$STUB_LOG" "brew bundle --file=-"
  assert_order "$out" "── Manual steps" "── Failed (1)" "/.local/first.sh: chezmoi: apply failed" "Everything else is done."
}

test_bootstrap_runs_the_scripts_after_the_files_fail() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' A .zshrc\n R .local/first.sh\n' STUB_CHEZMOI_APPLY_FAILS=1
  run_tty r r y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$STUB_LOG" "chezmoi apply --force --keep-going --recursive=false $HOME/.zshrc" "chezmoi apply --force --recursive=false $HOME/.local/first.sh"
}

test_bootstrap_goes_on_past_upgrades_that_fail_with_no_homebrew_item_chosen() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' macos.sh $'setting com.example.d k int 2\n'
  export STUB_BREW_OUTDATED='Formula hello' STUB_BREW_BUNDLE_FAILS=1
  run_tty r u y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$STUB_LOG" "defaults write com.example.d k"
  assert_contains "$out" "── Failed (1)"
}

test_bootstrap_script_reading_input_leaves_the_list_alone() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' R .local/first.sh\n R .local/second.sh\n' STUB_CHEZMOI_APPLY_READS=1
  run_tty r y -- "$harness" __bootstrap "$state"
  assert_contains "$STUB_LOG" "chezmoi apply --force --recursive=false $HOME/.local/first.sh"
  assert_contains "$STUB_LOG" "chezmoi apply --force --recursive=false $HOME/.local/second.sh"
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

# Takes the first line setup refuses with, and what follows it. Checks that
# __bootstrap and setup refuse with them, changing nothing, and without the
# steps that delete chezmoi's source.
assert_bootstrap_refused_without_switching() {
  local before
  listing_now
  before=$listing
  run_tty -- "$harness" __bootstrap "$state"
  assert_refused_without_switching "$@"
  run_tty -- "$tool" setup
  assert_refused_without_switching "$@"
  listing_now
  [[ $listing == "$before" ]] || fail "files changed: $(diff <(printf '%s\n' "$before") <(printf '%s\n' "$listing"))"
}

assert_refused_without_switching() {
  assert_status 3
  assert_order "$out" "macelium setup: $1" "$2"
  assert_not_contains "$out" "not macelium's"
  assert_not_contains "$out" "Delete chezmoi's config and state"
  assert_not_contains "$STUB_LOG" "chezmoi init"
}

test_bootstrap_refuses_a_config_naming_a_missing_source() {
  make_state macelium.conf $'contract 1\n'
  chezmoi_config "$sandbox/missing"
  assert_bootstrap_refused_without_switching "can't find the state repo: $HOME/.config/chezmoi/chezmoi.toml names a source that doesn't exist. It may have been moved or deleted." \
    "Delete $HOME/.config/chezmoi/chezmoi.toml, then run \`macelium setup <owner>/<repo> <checkout>\`"
}

test_bootstrap_names_a_missing_directory_before_refusing_a_setup() {
  other_source
  chezmoi_config "$other"
  run_tty -- "$harness" __bootstrap "$sandbox/missing"
  assert_status 3
  assert_contains "$out" "macelium setup: no directory $sandbox/missing"
  assert_not_contains "$out" "not macelium's"
}

test_bootstrap_refuses_a_config_chezmoi_cannot_read() {
  make_state macelium.conf $'contract 1\n'
  chezmoi_config
  assert_bootstrap_refused_without_switching "couldn't look up the state repo:" "\`chezmoi source-path\` exited 1:"
}

test_bootstrap_refuses_a_config_naming_a_checkout_git_fails_in() {
  make_state macelium.conf $'contract 1\n'
  mkdir "$sandbox/broken"
  echo "gitdir: $sandbox/nowhere" >"$sandbox/broken/.git"
  chezmoi_config "$sandbox/broken"
  assert_bootstrap_refused_without_switching "couldn't look up the state repo:" "\`git -C $sandbox/broken rev-parse --show-toplevel\` exited 128:"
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
  assert_order "$out" "FYI: Your macOS FileVault is off." "==> Connecting this Mac to state" "── Manual steps"
  grep -A2 -F "FYI: Your macOS FileVault is off." "$out" | tail -n 2 | head -n 1 | grep -q '^best practice' ||
    fail "the FileVault note's lines are not consecutive"
  sed -n '/^── Manual steps /,$p' "$out" | grep -qF "FileVault is off: enable it through System Settings → Privacy & Security → FileVault" ||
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

# Touch ID for sudo is the macOS settings item resolve lists, asked about at
# most once. The bioutil stub reports a finger enrolled.

test_bootstrap_asks_about_touch_id_for_sudo_as_a_setting_and_skipping_leaves_it_off() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── macOS settings ─" "Touch ID for sudo" "No changes made." "This Mac is connected to state"
  assert_not_contains "$out" "Enable Touch ID for sudo"
  [[ ! -e $sandbox/sudo_local ]] || fail "Touch ID was turned on after it was skipped"
}

test_bootstrap_turns_touch_id_on_naming_it_in_the_summary() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty r y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── Ready to apply" "Touch ID for sudo" "Go ahead?" "Setup complete"
  assert_contains "$sandbox/sudo_local" "pam_tid.so"
}

test_bootstrap_with_ignored_touch_id_for_sudo_says_nothing_of_it() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  mkdir -p "$HOME/.config/macelium"
  echo macos:touch_id_sudo >"$HOME/.config/macelium/ignored"
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_not_contains "$out" "Touch ID"
}

# Nothing changes before the go-ahead.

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

test_bootstrap_changes_nothing_before_the_go_ahead() {
  unset_mac
  run_tty r r r n -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "STUB chezmoi init" "1 file differs · 1 Homebrew item differs · 1 macOS setting differs." "── Files ─" "── Homebrew ─" \
    "── macOS settings ─" "── Ready to apply" "Go ahead?" "No changes made." "This Mac is connected to state. Run \`macelium resolve\` to go on."
  assert_not_contains "$out" "How do you want to set up this Mac?"
  assert_not_contains "$out" "Setup complete"
  assert_changed_nothing
}

# A file already on this Mac that was never synced: macelium's sync record has
# no entry of it.

# Takes chezmoi status's code for ~/.zshrc. Makes a state repo whose
# .zshrc is not this Mac's, which was never synced.
unwritten_zshrc() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/dot_zshrc $'repo\n'
  printf 'mine\n' >"$HOME/.zshrc"
  export STUB_CHEZMOI_STATUS="$1 .zshrc"$'\n' \
    STUB_CHEZMOI_SOURCES=$'.zshrc\tdot_zshrc' STUB_CHEZMOI_APPLY_COPIES=1
}

# A sync record that can't be read is empty, so the file is this Mac's own.
test_bootstrap_reads_a_sync_record_it_cannot_parse_as_empty() {
  unwritten_zshrc ' M'
  mkdir -p "$HOME/.local/state/macelium"
  echo 'not a record' >"$HOME/.local/state/macelium/sync-record"
  run_tty s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_contains "$out" "── ~/.zshrc · already on this Mac, differs from state"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_bootstrap_applies_a_directory_without_the_skipped_file_in_it() {
  make_state macelium.conf $'contract 1\n' private_dot_priv/foo $'repo\n'
  mkdir "$HOME/.priv"
  printf 'mine\n' >"$HOME/.priv/foo"
  export STUB_CHEZMOI_STATUS=$' M .priv\n M .priv/foo\n' STUB_CHEZMOI_SOURCES=$'.priv\tprivate_dot_priv\n.priv/foo\tprivate_dot_priv/foo'
  run_tty r s y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── ~/.priv/foo · already on this Mac, differs from state" "── Ready to apply"
  grep -qxF "chezmoi apply --force --keep-going --recursive=false $HOME/.priv" "$STUB_LOG" || fail "applied: $(grep '^chezmoi apply' "$STUB_LOG")"
}

# Checks that a file never
# synced is asked about on its own and left as it is when skipped, then
# written when the state repo's version is chosen.
assert_asks_before_overwriting() {
  unwritten_zshrc ' M'
  run_tty s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── ~/.zshrc · already on this Mac, differs from state" "-mine" "+repo" \
    "Update this Mac from state  r" "Update state from this Mac  m" "Skip for now  s" "No changes made."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(cat "$HOME/.zshrc") == mine ]] || fail ".zshrc was overwritten when skipped"
  run_tty r y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_contains "$STUB_LOG" "chezmoi apply --force"
}

test_bootstrap_asks_before_overwriting_a_file_chezmoi_never_wrote() {
  export STUB_CHEZMOI_DIFF=$'diff --git a/.zshrc b/.zshrc\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1 +1 @@\n-mine\n+repo\n'
  assert_asks_before_overwriting
}

test_bootstrap_asks_before_removing_a_file_chezmoi_never_wrote() {
  make_state macelium.conf $'contract 1\n' .chezmoiremove $'.old\n'
  printf 'mine\n' >"$HOME/.old"
  export STUB_CHEZMOI_STATUS=$' D .old\n'
  run_tty s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── ~/.old · already on this Mac, state removes it" \
    "Remove from this Mac  r" "Skip for now  s" "No changes made."
  assert_not_contains "$out" "Update state"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_bootstrap_asks_before_overwriting_a_target_an_app_lists_that_chezmoi_never_wrote() {
  make_state macelium.conf $'contract 1\n' apps/one/targets $'~/.config/app/greeting\n' apps/one/adopt $'exit 0\n'
  mkdir -p "$HOME/.config/app"
  printf 'mine\n' >"$HOME/.config/app/greeting"
  export STUB_CHEZMOI_STATUS=$' M .config/app/greeting\n'
  run_tty s -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── 1 of 1 · Apps" "one: ~/.config/app/greeting is already on this Mac, and differs from the state repo's" \
    "Update this Mac from state  r" "Update state from this Mac  m" "Skip for now  s" "No changes made."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

# The drift check.

own_line='brew "dbaggott/tap/macelium", trusted: true, restart_service: :always'

# Quitting, at a question or at the go-ahead, leaves this Mac connected and
# the drift check running.
test_bootstrap_quit_during_the_questions_leaves_the_drift_check_running() {
  make_state macelium.conf $'contract 1\n' Brewfile "brew \"hello\""$'\n'"$own_line"$'\n'
  export STUB_BREW_MISSING='Formula hello'
  run_tty --after "── Homebrew ─" "$eof" -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "==> Connecting this Mac to state" "==> Starting macelium's drift check" "── Homebrew ─" \
    "This Mac is connected to state. Run \`macelium resolve\` to go on."
  assert_order "$STUB_LOG" "chezmoi init --source $state" "brew bundle --file=-" "HOMEBREW_BUNDLE_NO_UPGRADE=1" "brew bundle check"
  [[ $(brew_bundle_stdin 1) == "$own_line" ]] || fail "brew bundle read: $(brew_bundle_stdin 1)"
  run_tty r n -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_contains "$out" "This Mac is connected to state. Run \`macelium resolve\` to go on."
}

# A drift check that failed to start is listed by an ending that changed
# nothing, before the way on.
test_bootstrap_quit_during_the_questions_lists_a_drift_check_that_failed_to_start() {
  make_state macelium.conf $'contract 1\n' Brewfile "brew \"hello\""$'\n'"$own_line"$'\n'
  export STUB_BREW_MISSING='Formula hello' STUB_BREW_BUNDLE_FAILS=1
  run_tty --after "── Homebrew ─" "$eof" -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "── Failed (1)" "Starting macelium's drift check: the bundle failed" \
    "This Mac is connected to state. Run \`macelium resolve\` to go on."
}

test_bootstrap_skipping_everything_lists_a_drift_check_that_failed_to_start() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/dot_zshrc $'repo\n' Brewfile "$own_line"$'\n'
  printf 'mine\n' >"$HOME/.zshrc"
  export STUB_CHEZMOI_STATUS=$' M .zshrc\n' STUB_CHEZMOI_SOURCES=$'.zshrc\tdot_zshrc' STUB_BREW_BUNDLE_FAILS=1 \
    STUB_CHEZMOI_DIFF=$'diff --git a/.zshrc b/.zshrc\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1 +1 @@\n-mine\n+repo\n'
  run_tty s -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "No changes made." "── Failed (1)" "Starting macelium's drift check: the bundle failed" \
    "This Mac is connected to state. Run \`macelium resolve\` to go on."
}

# The first try fails, as before its tap is trusted.
test_bootstrap_tries_a_drift_check_it_could_not_start_again_at_the_end() {
  make_state macelium.conf $'contract 1\n' Brewfile "$own_line"$'\n'
  mv "$sandbox/bin/brew" "$sandbox/bin/real-brew"
  cat >"$sandbox/bin/brew" <<'STUB'
#!/bin/bash
if [[ $* == "bundle --file=-" && ! -e $STUB_LOG.tried ]]; then
  touch "$STUB_LOG.tried"
  exit 1
fi
exec real-brew "$@"
STUB
  chmod +x "$sandbox/bin/brew"
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "macelium will check for drift in the background." "Setup complete"
}

test_bootstrap_promises_no_drift_check_it_did_not_start() {
  make_state macelium.conf $'contract 1\n' Brewfile "$own_line"$'\n'
  STUB_BREW_BUNDLE_FAILS=1 run_tty -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$out" "Starting macelium's drift check: the bundle failed"
  assert_not_contains "$out" "check for drift in the background"
  printf 'brew "hello"\n' >"$state/Brewfile"
  # setup works from what is committed.
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -am hello
  git -C "$state" push -q
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_not_contains "$out" "check for drift in the background"
}

# setup's offer of a newer macelium, made once.

test_setup_offers_the_self_upgrade_once_and_kept_back_still_runs_its_own_line() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello' STUB_BREW_UNMET='Service dbaggott/tap/macelium needs to be started.'
  chezmoi_config "$state"
  run_tty p --after "Set it up again from there" '' --after "── Homebrew ─" r u y -- "$tool" setup
  assert_status 0
  [[ $(grep -c "0.99.0 available" "$out") == 1 ]] || fail "the upgrade was offered $(grep -c "0.99.0 available" "$out") times"
  assert_order "$out" "==> Starting macelium's drift check" "── Homebrew upgrades (1)" "hello" "── Manual steps" "macelium will check for drift in the background." "Setup complete"
  assert_order "$STUB_LOG" "brew bundle --file=-" "HOMEBREW_BUNDLE_NO_UPGRADE=1" "HOMEBREW_BUNDLE_BREW_SKIP=macelium dbaggott/tap/macelium"
  [[ $(brew_bundle_stdin 1) == "$own_line" ]] || fail "the first brew bundle read: $(brew_bundle_stdin 1)"
}

test_setup_goes_on_past_its_own_line_and_a_failed_bundle_to_brewfile_local() {
  make_outdated_self_listed
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "mine"\n' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello\nFormula mine' STUB_BREW_BUNDLE_FAILS=1
  chezmoi_config "$state"
  run_tty p --after "Set it up again from there" '' --after "── Homebrew upgrades" u y -- "$tool" setup
  assert_status 1
  assert_order "$out" "── Failed (3)" "brew bundle, the state repo's Brewfile: the bundle failed" \
    "brew bundle, this Mac's Brewfile.local: the bundle failed" "Starting macelium's drift check: the bundle failed"
}
