# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# Brewfile.local replacing the state repo's Brewfile: brew reads only the
# local entry of a package both list, and an entry whose link, service or
# pin this Mac lacks offers keeping this Mac's state, for this Mac or all
# Macs, restoring the local entry, or restoring the shared one. A pin: true
# entry installed but not pinned is drift; a pin no entry asks for is not.

# The chezmoi data that names the adoption commit's author.
export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

local_brewfile() {
  echo "$HOME/.config/macelium/Brewfile.local"
}

local_file() {
  mkdir -p "$HOME/.config/macelium"
  printf '%s' "$1" >"$(local_brewfile)"
}

remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

# Prints the lines the remote's last commit adds and removes.
last_diff() {
  git --git-dir="$sandbox/state.git" show --format= --unified=0 HEAD | grep '^[-+][^-+]'
}

# Takes a brew call. Prints the Brewfile it first read on stdin.
brew_stdin_of() {
  awk -v call="==> brew $*" '
    /^==> brew / { if (seen) exit; reading = ($0 == call); if (reading) seen = 1; next }
    reading' "$STUB_BREW_STDIN"
}

# A formula both Brewfiles list, the local entry unlinking it, which this
# Mac has linked.
replaced() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "jq"\nbrew "node" # shared\n'
  local_file $'# Mine\nbrew "node", link: false # local\n'
  export STUB_BREW_UNMET='Formula node needs to be unlinked.'
}

test_triage_brew_reads_only_the_local_entry_of_a_replaced_one() {
  replaced
  unset STUB_BREW_UNMET
  run diff
  assert_status 0
  local read
  read=$(brew_stdin_of "bundle check --no-upgrade --verbose --file=-")
  [[ $read == $'brew "jq"\n\n# Mine\nbrew "node", link: false # local' ]] || fail "the check read: $read"
  export STUB_BREW_MISSING='Formula jq'
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ $(brew_bundle_stdin 1) == 'brew "jq"' ]] || fail "the Brewfile step read: $(brew_bundle_stdin 1)"
  assert_not_contains "$out" "brew bundle, this machine's Brewfile.local"
}

test_triage_brew_shows_the_three_values_of_a_replaced_entry() {
  replaced
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Homebrew ─" "Formula node needs to be unlinked." "1 of 1 · Homebrew" "  Current value                 linked" \
    "  Saved for this machine only   brew \"node\", link: false # local   (Brewfile.local)" \
    "  Saved in state                brew \"node\" # shared               (Brewfile)" \
    "Update this machine to the value saved for this machine only  o" "Update this machine from state  r" \
    "Keep on this machine only  l" "Update state from this machine  m" "Skip for now  s"
}

test_triage_brew_keeps_a_replaced_entrys_link_on_all_macs_and_removes_the_local_value_after_the_push() {
  replaced
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(last_diff) == $'-brew "node" # shared\n+brew "node", link: true # shared' ]] || fail "the commit's diff: $(last_diff)"
  [[ $(cat "$(local_brewfile)") == '# Mine' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ $(kept_copy .config/macelium/Brewfile.local) == $'# Mine\nbrew "node", link: false # local' ]] ||
    fail "the copy of Brewfile.local: $(kept_copy .config/macelium/Brewfile.local)"
  assert_order "$out" "Commit this and push it" "Removing this machine's own values: brew" "Wrote $(local_brewfile)"
}

test_triage_brew_leaves_the_local_value_when_the_push_fails() {
  replaced
  export_author
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "but not pushed"
  [[ $(cat "$(local_brewfile)") == $'# Mine\nbrew "node", link: false # local' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
}

test_triage_brew_keeps_a_replaced_entrys_link_on_this_mac_only() {
  replaced
  run_tty l y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_brewfile)") == $'# Mine\nbrew "node", link: true # local' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ $(stat -f %Lp "$(local_brewfile)") == 600 ]] || fail "Brewfile.local mode $(stat -f %Lp "$(local_brewfile)")"
  [[ $(cat "$state/Brewfile") == $'brew "jq"\nbrew "node" # shared' ]] || fail "Brewfile changed"
}

test_triage_brew_restores_a_replaced_entrys_local_value() {
  replaced
  run_tty o y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "brew bundle, this machine's Brewfile.local"
  assert_not_contains "$out" "brew bundle, the state repo's Brewfile"
  [[ $(brew_bundle_stdin 1) == 'brew "node", link: false # local' ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 1)"
}

test_triage_brew_restores_a_replaced_entrys_shared_value_and_removes_the_local_value() {
  replaced
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_brewfile)") == '# Mine' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ $(brew_bundle_stdin 1) == 'brew "node" # shared' ]] || fail "the Brewfile step read: $(brew_bundle_stdin 1)"
}

test_triage_brew_refuses_a_replaced_entry_inside_a_ruby_block_and_offers_the_editor() {
  make_state macelium.conf $'contract 1\n' Brewfile $'if OS.mac?\n  brew "node"\nend\n'
  local_file $'brew "node", link: false\n'
  export STUB_BREW_UNMET='Formula node needs to be unlinked.'
  export_author
  run_tty m y n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Not adopted: Formula node needs to be unlinked."
  assert_contains "$out" "Brewfile: its line 2 is inside a Ruby block, so macelium won't edit it line by line."
  assert_order "$out" "Open $state/Brewfile in your editor to make the change yourself?" "left undecided: Formula node needs to be unlinked."
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
  [[ $(cat "$(local_brewfile)") == 'brew "node", link: false' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
}

# No local entry replaces a shared one spanning lines, so an entry spanning
# lines reaches the option writer only in Brewfile.local, beside the copy
# a pin adopted for this Mac only would add.
test_triage_brew_refuses_a_pin_adopted_for_this_mac_beside_a_local_entry_spanning_lines() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "node", pin: true\n'
  local_file $'brew "node",\n  args: []\n'
  run_tty l y n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Not saved: Formula node needs to be pinned."
  assert_contains "$out" "so macelium won't edit it line by line."
  assert_contains "$out" "left undecided: Formula node needs to be pinned."
  assert_contains "$out" "Open $(local_brewfile) in your editor to make the change yourself?"
  [[ $(cat "$(local_brewfile)") == $'brew "node",\n  args: []' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
  assert_not_contains "$STUB_LOG" "brew pin"
}

test_triage_brew_reports_an_unpinned_pin_entry_and_restore_pins_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "node", pin: true\ncask "firefox", pin: true\n'
  export STUB_BREW_PINNED_CASKS=firefox
  run diff
  assert_status 2
  assert_order "$out" "── Homebrew ─" "1.   Formula node needs to be pinned."
  assert_not_contains "$out" "Cask firefox needs to be pinned."
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" "brew bundle --file=-" "brew pin --formula node"
  assert_not_contains "$STUB_LOG" "brew pin --cask"
}

test_triage_brew_adopts_an_unpinned_shared_entry_for_this_mac_only_with_a_local_copy() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "node", pin: true, args: ["x"] # lts\n'
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Homebrew ─" "Formula node needs to be pinned." "Update this machine from state  r" "Update state from this machine  m" \
    "this machine only"
  [[ $(cat "$(local_brewfile)") == 'brew "node", args: ["x"] # lts' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  assert_not_contains "$STUB_LOG" "brew pin"
  run diff
  assert_status 0
}

test_triage_brew_adopts_an_unpinned_entry_for_all_macs_by_removing_its_pin() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "node", pin: true # lts\n'
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(last_diff) == $'-brew "node", pin: true # lts\n+brew "node" # lts' ]] || fail "the commit's diff: $(last_diff)"
}

test_diff_does_not_report_a_package_pinned_with_no_pin_entry() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "node"\n'
  export STUB_BREW_PINNED=node
  run diff
  assert_status 0
  assert_not_contains "$out" "pinned"
  assert_not_contains "$STUB_LOG" "brew list"
}

# An replacing entry whose link and pin this Mac both lacks.
link_and_pin() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "node"\n'
  local_file $'brew "node", link: false, pin: true\n'
  export STUB_BREW_UNMET='Formula node needs to be unlinked.'
}

test_triage_brew_pins_without_restoring_a_skipped_link_of_the_same_entry() {
  link_and_pin
  run_tty s o y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew pin --formula node"
  [[ -z $(brew_bundle_stdin 2) ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 2)"
}

test_triage_brew_warns_that_a_link_sharing_its_entry_with_a_skipped_pin_is_not_restored() {
  link_and_pin
  run_tty o s y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Formula node needs to be unlinked was not restored: brew bundle would also have restored Formula node needs to be pinned, which was not chosen"
  assert_not_contains "$STUB_LOG" "brew pin"
}
