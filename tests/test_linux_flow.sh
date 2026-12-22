# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# The Linux flow, which the test build runs on any system: dotfiles, the state
# repo and its guard hooks, with the state repo's other parts left alone.

# A state repo with a dotfile that differs, and parts for a Mac that a Mac
# could not read.
linux_state() {
  export MACELIUM_HARNESS_PLATFORM=linux
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "jq\n' macos.sh $'echo hi\n' \
    apps/demo/watches $'nonsense\n' apps/demo/manual-steps $'Open Demo.\n' home/dot_zshrc $'shared\n'
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  export STUB_CHEZMOI_STATUS=$' M .zshrc\n' STUB_CHEZMOI_MANAGED=$'.zshrc\n' STUB_CHEZMOI_SOURCES=$'.zshrc\thome/dot_zshrc' STUB_CHEZMOI_APPLY_COPIES=1
  export STUB_FDESETUP_STATUS='FileVault is Off.' STUB_BREW_UNLISTED=hello
  printf 'mine\n' >"$HOME/.zshrc"
}

# Checks the last run's output and the call log.
assert_macs_parts_left_alone() {
  local text
  for text in "this Mac" "This Mac" FileVault Homebrew Brewfile macos.sh Demo "Warning:" "notifications"; do
    assert_not_contains "$out" "$text"
    assert_not_contains "$err" "$text"
  done
  for text in "brew " "defaults " "osascript " "macelium-notifier " "open "; do
    assert_not_contains "$STUB_LOG" "$text"
  done
}

test_linux_flow_setup_and_resolve_write_dotfiles_alone() {
  linux_state
  run_tty r y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "Connecting this machine to state" "already on this machine, differs from state" "Update this machine from state" "Manual steps" "Run \`exec \$SHELL -l\`" "Setup complete."
  assert_macs_parts_left_alone
  [[ $(cat "$HOME/.zshrc") == shared ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
  assert_contains "$HOME/.local/state/macelium/logs/setup.log" "Outcome: Setup complete."
  [[ ! -e $HOME/Library ]] || fail "wrote ~/Library"
  # shellcheck disable=SC2016 # the hook's own text
  assert_contains "$state/.git/hooks/pre-commit" 'PATH=$PATH:~/.local/bin'

  printf 'mine again\n' >"$HOME/.zshrc"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_macs_parts_left_alone
  [[ $(cat "$HOME/.zshrc") == shared ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
}

test_linux_flow_diff_and_scheduled_check_compare_dotfiles_alone() {
  linux_state
  # make_state installed the Linux flow's hooks.
  run diff
  assert_status 2
  assert_contains "$out" "already on this machine, differs from state"
  assert_macs_parts_left_alone
  run_due_check
  assert_status 2
  assert_contains "$out" " chezmoi=drift behind=clean guard=clean "
  assert_contains "$out" " notified=off"
  assert_macs_parts_left_alone
}

test_linux_flow_setup_needs_no_homebrew() {
  linux_state
  unset STUB_CHEZMOI_STATUS
  rm "$sandbox/bin/brew"
  chezmoi_config "$state"
  PATH=$sandbox/bin:/usr/bin:/bin run_tty '' -- "$tool" setup
  assert_status 0
  assert_order "$out" "This machine is already set up from $state" "Setup complete."
}

# Runs setup up to the question that
# follows the sign-up page.
sign_up() {
  export MACELIUM_HARNESS_PLATFORM=linux STUB_GH_LOGIN=
  printf '#!/bin/bash\nexit 1\n' >"$sandbox/bin/gh"
  PATH=$sandbox/bin:/usr/bin:/bin run_tty '' '' '' "$eof" "$eof" -- "$tool" setup
  assert_contains "$out" "Create the account there, then come back and press Enter to sign in"
}

test_linux_flow_sign_up_prints_the_address() {
  sign_up
  assert_contains "$out" "You'll need a GitHub account: https://github.com/signup"
  sed 's/^echo "open /echo "xdg-open /' "$sandbox/bin/open" >"$sandbox/bin/xdg-open"
  chmod +x "$sandbox/bin/xdg-open"
  sign_up
  assert_contains "$out" "You'll need a GitHub account. Opening https://github.com/signup in your browser."
  # setup doesn't wait for it.
  local tries=50
  until grep -q '^xdg-open ' "$STUB_LOG" || ((--tries == 0)); do sleep 0.1; done
  assert_contains "$STUB_LOG" "xdg-open https://github.com/signup"
  if grep -q '^open ' "$STUB_LOG"; then fail "ran open"; fi
}

test_linux_flow_groups_fit_80_columns() {
  export MACELIUM_HARNESS_PLATFORM=linux
  make_state macelium.conf $'contract 1\n' home/dot_one $'x\n' home/dot_two $'x\n'
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}' STUB_CHEZMOI_STATUS=$' A .one\n A .two\n'
  export STUB_CHEZMOI_MANAGED=$'.one\n.two\n' STUB_CHEZMOI_SOURCES=$'.one\thome/dot_one\n.two\thome/dot_two' STUB_CHEZMOI_APPLY_COPIES=1
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "In state, not on this machine (2)" "── Ready to apply" "Changes applied"
  local wide
  wide=$(sed -n '/── Files/,/Go ahead?/p' "$out" | grep -vF "$sandbox" | perl -CSD -ne 'print if length > 81')
  [[ -z $wide ]] || fail "wider than 80 columns: $wide"
}
