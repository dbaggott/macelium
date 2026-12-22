# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# Triage of the macOS settings: adopting a setting's value on this Mac for
# all Macs, through macos.sh, or for this Mac only, through macos.local.sh,
# and, for a setting macos.local.sh replaces, restoring the local or the
# shared value.

# The chezmoi data that names the adoption commit's author.
export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

# Takes a domain and the plist entries of its preferences, which the
# defaults stub then exports.
prefs() {
  export STUB_DEFAULTS_DIR=$sandbox/defaults
  mkdir -p "$STUB_DEFAULTS_DIR"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict>%s</dict></plist>\n' "$2" >"$STUB_DEFAULTS_DIR/$1.plist"
}

local_list() {
  echo "$HOME/.config/macelium/macos.local.sh"
}

record() { echo "$HOME/.config/macelium/ignored"; }

local_file() {
  mkdir -p "$HOME/.config/macelium"
  printf '%s' "$1" >"$(local_list)"
}

remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

# Prints the lines the remote's last commit adds and removes.
last_diff() {
  git --git-dir="$sandbox/state.git" show --format= --unified=0 HEAD | grep '^[-+][^-+]'
}

test_triage_macos_adopts_a_changed_key_for_all_macs_in_its_line_keeping_the_comment() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'# Keys\nsetting com.example.mac speed int 2 # fast\nsetting com.example.mac other int 1\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Different on this machine (1)" "── com.example.mac speed ─" "Update this machine to 2, from state  r" "Keep on this machine only  l" "Update state to 5  m" "Skip for now  s" \
    "── Ready to apply" "Update state from this machine" "macos: com.example.mac speed: 5 → 2" "Go ahead?" "Changes applied"
  [[ $(cat "$state/macos.sh") == $'# Keys\nsetting com.example.mac speed int 5 # fast\nsetting com.example.mac other int 1' ]] ||
    fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(last_diff) == $'-setting com.example.mac speed int 2 # fast\n+setting com.example.mac speed int 5 # fast' ]] ||
    fail "the commit's diff: $(last_diff)"
  assert_not_contains "$STUB_LOG" "defaults write"
}

# Updating the state repo leaves out what would delete a declaration for every
# Mac, an unset key and Touch ID for sudo kept off, and a value no list can say.
test_triage_macos_adopts_a_section_without_deleting_a_declaration() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'touch_id_sudo\nsetting com.example.mac speed int 2\nsetting com.example.mac gone string x\nsetting com.example.mac shape string flat\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>shape</key><dict><key>a</key><string>b</string></dict>'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty s m s n -- "$harness" resolve
  assert_status 0
  assert_order "$out" "── macOS settings ─" "In state, not on this machine (2)" "gone: (not set) → x" "Touch ID for sudo: off → on" \
    "Update both from state  r" "Ignore both on this machine  i" "✔ Skip for now" "Different on this machine (2)" \
    "Update both from state  r" "Update 1 macOS setting in state from this machine, then decide the rest  m" \
    "── com.example.mac shape" "Update this machine to flat, from state  r" "Skip for now  s" "── Ready to apply" \
    "Update state from this machine" "macos: com.example.mac speed: 5 → 2" "✔ Stop, change nothing" "No changes made."
}

test_triage_macos_deletes_an_unset_keys_declaration_for_all_macs_and_ignores_one_on_this_mac() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac gone string x # was here\nsetting com.example.mac mine string y\nsetting com.example.mac kept int 1\n'
  prefs com.example.mac '<key>kept</key><integer>1</integer>'
  export_author
  run_tty e mji y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac mine string y\nsetting com.example.mac kept int 1' ]] ||
    fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(cat "$(record)") == $'macos:com.example.mac:mine\tsetting com.example.mac mine' && ! -e $(local_list) ]] || fail "ignored: $(cat "$(record)")"
  run diff
  assert_status 0
}

test_triage_macos_adopts_a_changed_key_for_this_mac_only_with_mode_0600() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting -g com.example.speed int 2\nsetting com.example.mac name string hello\n'
  prefs NSGlobalDomain '<key>com.example.speed</key><integer>2</integer>'
  prefs com.example.mac "<key>name</key><string>it's {me}</string>"
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty l y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_list)") == "setting com.example.mac name string 'it'\\''s {me}'" ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  [[ $(stat -f %Lp "$(local_list)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_list)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
  run diff
  assert_status 0
}

test_triage_macos_offers_only_restore_and_skip_for_a_dict() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac shape string flat\n'
  prefs com.example.mac '<key>shape</key><dict><key>a</key><string>b</string></dict>'
  run_tty --after "↑↓ move" m l s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "(dictionary)" "Update this machine to flat, from state  r" "Skip for now  s" "✔ Skip for now"
  assert_not_contains "$out" "Update state"
}

test_triage_macos_refuses_a_declaration_spanning_lines_and_offers_the_editor() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed \\\n  int 2\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer>'
  export_author
  run_tty m y n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Not adopted: com.example.mac speed: 5 → 2"
  assert_contains "$out" "macos.sh: line 1 declares com.example.mac speed over more than one line, so macelium won't edit it line by line."
  assert_order "$out" "Open $state/macos.sh in your editor to make the change yourself?" "left undecided: com.example.mac speed: 5 → 2"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
}

# A key both lists declare, which this Mac has at neither value.
replaced() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac speed int 2 # shared\nsetting com.example.mac other int 1\n'
  local_file $'# Mine\nsetting com.example.mac speed int 3 # local\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
}

test_triage_macos_shows_the_three_values_of_a_replaced_key() {
  replaced
  run_tty s -- "$tool" resolve
  assert_status 0
  # Its only item replaced, the section has no choice of its own.
  assert_not_contains "$out" "Decide each"
  assert_order "$out" "com.example.mac speed" "  Current value                 5" "  Saved for this machine only   3   (macos.local.sh)" \
    "  Saved in state                2   (macos.sh)" "Update this machine to 3, saved for this machine only  o" "Update this machine to 2, from state  r" \
    "Keep on this machine only  l" "Update state to 5  m" "Skip for now  s"
}

test_triage_macos_keeps_a_replaced_keys_value_on_this_mac_only() {
  replaced
  run_tty l y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_list)") == $'# Mine\nsetting com.example.mac speed int 5 # local' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac speed int 2 # shared\nsetting com.example.mac other int 1' ]] || fail "macos.sh changed"
}

test_triage_macos_keeps_a_replaced_keys_value_on_all_macs_and_removes_the_local_value_after_the_push() {
  replaced
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(last_diff) == $'-setting com.example.mac speed int 2 # shared\n+setting com.example.mac speed int 5 # shared' ]] ||
    fail "the commit's diff: $(last_diff)"
  [[ $(cat "$(local_list)") == '# Mine' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  [[ $(kept_copy .config/macelium/macos.local.sh) == $'# Mine\nsetting com.example.mac speed int 3 # local' ]] ||
    fail "the copy of macos.local.sh: $(kept_copy .config/macelium/macos.local.sh)"
  assert_order "$out" "Commit this and push it" "Removing this machine's own values: macos" "Wrote $(local_list)"
  run diff
  assert_status 0
}

test_triage_macos_leaves_the_local_value_when_the_push_fails() {
  replaced
  export_author
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "but not pushed"
  [[ $(cat "$(local_list)") == $'# Mine\nsetting com.example.mac speed int 3 # local' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

test_triage_macos_restores_a_replaced_keys_local_value() {
  replaced
  run_tty o y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.mac speed -int 3"
  [[ $(cat "$(local_list)") == $'# Mine\nsetting com.example.mac speed int 3 # local' ]] || fail "macos.local.sh changed"
}

test_triage_macos_restores_a_replaced_keys_shared_value_and_removes_the_local_value() {
  replaced
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.mac speed -int 2"
  assert_not_contains "$STUB_LOG" "defaults write com.example.mac speed -int 3"
  [[ $(cat "$(local_list)") == '# Mine' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

# A section's choice to update this Mac from the state repo leaves an
# replaced key out, which is asked about on its own, where its local value's
# value is o and the shared one r.
test_triage_macos_leaves_a_replaced_key_out_of_the_sections_restore() {
  replaced
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>9</integer>'
  run_tty r o y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── macOS settings ─" "Different on this machine (1)" \
    "Update this machine to 1, from state  r" "speed: 5 → 3 (asked on its own)" \
    "com.example.mac speed" "Update this machine to 3, saved for this machine only  o" \
    "Update this machine from state" "macos: com.example.mac other: 9 → 1" \
    "Update this machine to what's saved for this machine only" "macos: com.example.mac speed: 5 → 3"
  assert_contains "$STUB_LOG" "defaults write com.example.mac speed -int 3"
  assert_contains "$STUB_LOG" "defaults write com.example.mac other -int 1"
}

test_triage_macos_appends_a_key_only_this_mac_declares_after_its_domain_when_kept_for_all_macs() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac other int 1 # note\n\n# Elsewhere\nsetting com.example.far x int 1\n'
  local_file $'setting com.example.mac speed int 3\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
  prefs com.example.far '<key>x</key><integer>1</integer>'
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "  Saved for this machine only   3   (macos.local.sh)"
  assert_not_contains "$out" "Saved in state"
  assert_not_contains "$out" "from state"
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac other int 1 # note\nsetting com.example.mac speed int 5\n\n# Elsewhere\nsetting com.example.far x int 1' ]] ||
    fail "macos.sh: $(cat "$state/macos.sh")"
  [[ -z $(cat "$(local_list)") ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

test_triage_macos_restores_the_shared_value_of_a_key_at_it_by_removing_the_local_value_only() {
  replaced
  prefs com.example.mac '<key>speed</key><integer>2</integer><key>other</key><integer>1</integer>'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "  Current value                 2" "Update this machine to 3, saved for this machine only  o" "Update this machine to 2, from state  r" "Skip for now  s"
  assert_not_contains "$out" "Update state"
  assert_not_contains "$STUB_LOG" "defaults write"
  [[ $(cat "$(local_list)") == '# Mine' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

test_triage_macos_deletes_every_declaration_of_an_unset_key_adopted_for_all_macs() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac gone int 1\nsetting com.example.mac kept int 1\nsetting com.example.mac gone int 2\n'
  prefs com.example.mac '<key>kept</key><integer>1</integer>'
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$state/macos.sh") == 'setting com.example.mac kept int 1' ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  run diff
  assert_status 0
}

# R25: the local edit after the publish fails. It is reported, naming the
# local value, nothing is rolled back, and the item shows again at the next
# diff.
test_triage_macos_reports_a_local_value_it_cannot_remove_after_the_push() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac speed int 2\nsetting com.example.mac other int 1\n'
  local_file $'setting com.example.mac speed int 3; setting com.example.mac other int 1\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y n -- "$tool" resolve
  assert_status 0
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac speed int 5\nsetting com.example.mac other int 1' ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  assert_contains "$out" "left undecided: com.example.mac speed: 5 → 3"
  [[ $(cat "$(local_list)") == 'setting com.example.mac speed int 3; setting com.example.mac other int 1' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  assert_contains "$HOME/Library/Logs/macelium/resolve.log" "Not removed: macos macos:com.example.mac:speed — $(local_list): line 1 declares com.example.mac speed and more"
  assert_not_contains "$HOME/Library/Logs/macelium/resolve.log" "5 → 3"
  run diff
  assert_status 2
  assert_contains "$out" "com.example.mac speed: 5 → 3"
}

test_triage_macos_restores_nothing_for_a_local_value_it_cannot_remove_when_the_editor_is_declined() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac speed int 2\nsetting com.example.mac other int 1\n'
  local_file $'setting com.example.mac speed int 3; setting com.example.mac other int 1\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
  run_tty r y n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Not removed: com.example.mac speed: 5 → 3"
  assert_contains "$out" "left undecided: com.example.mac speed: 5 → 3"
  assert_order "$HOME/Library/Logs/macelium/resolve.log" "Not removed: macos macos:com.example.mac:speed — " \
    "Left undecided: macos macos:com.example.mac:speed"
  assert_not_contains "$HOME/Library/Logs/macelium/resolve.log" "5 → 3"
  assert_not_contains "$STUB_LOG" "defaults write com.example.mac speed"
  [[ $(cat "$(local_list)") == 'setting com.example.mac speed int 3; setting com.example.mac other int 1' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

# Runs the test build's diff, which reads this sandbox's PAM file in place
# of /etc/pam.d/sudo_local, as run does.
harness_diff() {
  out=$sandbox/out err=$sandbox/err
  "$harness" diff >"$out" 2>"$err" </dev/null
  # shellcheck disable=SC2034 # assert_status reads it
  status=$?
}

# The bioutil stub reports a finger enrolled.
test_triage_macos_turns_on_touch_id_for_sudo_with_no_question_of_its_own() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  harness_diff
  assert_status 2
  assert_order "$out" "macOS settings" "Touch ID for sudo: off → on"
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_not_contains "$out" "Enable Touch ID"
  [[ $(cat "$MACELIUM_HARNESS_SUDO_LOCAL") == 'auth       sufficient     pam_tid.so' ]] ||
    fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  assert_contains "$STUB_LOG" "sudo tee -a $MACELIUM_HARNESS_SUDO_LOCAL"
  harness_diff
  assert_status 0
}

test_triage_macos_skipping_touch_id_for_sudo_leaves_it_to_the_next_diff() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\nsetting com.example.mac speed int 2\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty e rjs y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.mac speed -int 2"
  assert_not_contains "$STUB_LOG" "sudo tee"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  harness_diff
  assert_status 2
  assert_contains "$out" "Touch ID for sudo: off → on"
}

test_triage_macos_lists_no_touch_id_for_sudo_this_mac_ignores() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  mkdir -p "$HOME/.config/macelium"
  echo macos:touch_id_sudo >"$(record)"
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  harness_diff
  assert_status 0
  assert_not_contains "$out" "Touch ID"
}

test_triage_macos_keeps_touch_id_for_sudo_off_on_this_mac_only() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty i y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "Update this machine to on, from state  r" "Remove from state  m" "Ignore on this machine  i" "Skip for now  s"
  [[ $(cat "$(record)") == $'macos:touch_id_sudo\tTouch ID for sudo' && ! -e $(local_list) ]] || fail "ignored: $(cat "$(record)")"
  [[ $(stat -f %Lp "$(record)") == 600 ]] || fail "mode $(stat -f %Lp "$(record)")"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  assert_not_contains "$STUB_LOG" "sudo tee"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
  harness_diff
  assert_status 0
}

test_triage_macos_keeps_touch_id_for_sudo_off_for_all_macs_deleting_every_line() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'touch_id_sudo # first\nsetting com.example.mac speed int 2\ntouch_id_sudo\n'
  prefs com.example.mac '<key>speed</key><integer>2</integer>'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$harness" resolve
  assert_status 0
  [[ $(cat "$state/macos.sh") == 'setting com.example.mac speed int 2' ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  [[ ! -e $(local_list) ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  harness_diff
  assert_status 0
}

test_triage_macos_drops_touch_id_for_sudo_only_this_macs_list_declares() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed int 2\n'
  local_file $'touch_id_sudo\nsetting com.example.mac other int 1\ntouch_id_sudo # again\n'
  prefs com.example.mac '<key>speed</key><integer>2</integer><key>other</key><integer>1</integer>'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty l y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "  Saved for this machine only   on   (macos.local.sh)" "Update this machine to on, saved for this machine only  o" "Remove from macos.local.sh  l" "Skip for now  s"
  assert_not_contains "$out" "from state  m"
  [[ $(cat "$(local_list)") == 'setting com.example.mac other int 1' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  harness_diff
  assert_status 0
}

test_triage_macos_keeps_touch_id_for_sudo_both_lists_declare_off_on_this_mac_only() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  local_file $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  # Nothing removes the state repo's declaration alone, so m does nothing.
  run_tty --after "↑↓ move" m i y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "── Touch ID for sudo ─" "Update this machine to on, from state  r" "✔ Ignore on this machine"
  assert_not_contains "$out" "Remove from state"
  [[ $(cat "$(record)") == $'macos:touch_id_sudo\tTouch ID for sudo' && ! -s $(local_list) ]] || fail "ignored: $(cat "$(record)")"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  harness_diff
  assert_status 0
}

# The catalog: settings no list declares, changed from macOS's default.

test_catalog_setting_is_added_for_all_macs_and_for_this_mac_only() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.apple.dock autohide bool true\nsetting com.example.mac k int 1\n'
  prefs com.example.mac '<key>k</key><integer>1</integer>'
  prefs com.apple.dock '<key>autohide</key><true/><key>show-recents</key><false/>'
  prefs com.apple.screencapture "<key>location</key><string>$HOME/My Shots</string><key>type</key><string>png</string>"
  export_author
  run diff
  assert_status 2
  assert_contains "$out" "Show recent apps in the Dock: off (macOS default: on)"
  assert_contains "$out" "Folder screenshots are saved in: $HOME/My Shots (macOS default: ~/Desktop)"
  run_tty e mjl y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── macOS settings ─" "Show recent apps in the Dock: off (macOS default: on)" \
    "Add both to state  m" "Keep both on this machine only  l" "m add · l this machine only · s skip" "✔ 1 add · 1 this machine only"
  assert_not_contains "$out" "Ignore"
  [[ $(last_diff) == '+setting com.apple.dock show-recents bool false # Show recent apps in the Dock' ]] || fail "the commit: $(last_diff)"
  [[ $(sed -n 2p "$state/macos.sh") == 'setting com.apple.dock show-recents '* ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(cat "$(local_list)") == "setting com.apple.screencapture location string ~/'My Shots' # Folder screenshots are saved in" ]] ||
    fail "macos.local.sh: $(cat "$(local_list)")"
  run diff
  assert_status 0
}

# Declared, it would name this Mac's home folder on every Mac.
test_catalog_value_with_the_home_folder_inside_is_not_offered_for_all_macs() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.apple.finder NewWindowTarget string PfLo\n'
  prefs com.apple.finder "<key>NewWindowTarget</key><string>PfLo</string><key>NewWindowTargetPath</key><string>file://$HOME/Code/</string>"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Folder new Finder windows show" "  Current value   file://$HOME/Code/" "Keep on this machine only  l" "Skip for now  s"
  assert_not_contains "$out" "Add to state"
  prefs com.apple.dock '<key>autohide</key><true/><key>show-recents</key><false/>'
  export_author
  run_tty m s y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Add 2 macOS settings to state, then decide the rest" "── Folder new Finder windows show"
  [[ $(last_diff | wc -l | tr -d ' ') == 2 ]] || fail "the commit: $(last_diff)"
  assert_not_contains "$state/macos.sh" NewWindowTargetPath
}

test_declared_value_under_the_home_folder_is_adopted_with_a_tilde() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac dir string ~/old\n'
  prefs com.example.mac "<key>dir</key><string>$HOME/new dir</string>"
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$state/macos.sh") == "setting com.example.mac dir string ~/'new dir'" ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  run diff
  assert_status 0
}

# Its folder stays on this Mac, so "another folder" does too.
test_catalog_finder_target_is_not_offered_for_all_macs_without_its_folder() {
  make_state macelium.conf $'contract 1\n' macos.sh ''
  prefs com.apple.finder "<key>NewWindowTarget</key><string>PfLo</string><key>NewWindowTargetPath</key><string>file://$HOME/Code/</string><key>FXPreferredViewStyle</key><string>Nlsv</string><key>ShowPathbar</key><true/>"
  export_author
  run_tty m l s y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Finder view: list (macOS default: icons)" "What new Finder windows show: another folder (macOS default: Recents)" \
    "Add 2 macOS settings to state, then decide the rest" "── 1 of 2 · What new Finder windows show" "Keep on this machine only  l" "── 2 of 2 · "
  assert_not_contains "$out" "    Add to state  m"
  [[ $(last_diff) == $'+setting com.apple.finder ShowPathbar bool true # Show the path bar in Finder\n+setting com.apple.finder FXPreferredViewStyle string Nlsv # Finder view' ]] ||
    fail "the commit: $(last_diff)"
  [[ $(cat "$(local_list)") == 'setting com.apple.finder NewWindowTarget string PfLo # What new Finder windows show' ]] ||
    fail "macos.local.sh: $(cat "$(local_list)")"
}

test_catalog_finder_folder_is_shown_only_for_another_folder() {
  make_state macelium.conf $'contract 1\n' macos.sh ''
  prefs com.apple.finder "<key>NewWindowTarget</key><string>PfHm</string><key>NewWindowTargetPath</key><string>file://$HOME/</string>"
  run diff
  assert_status 2
  assert_contains "$out" "What new Finder windows show: home folder (macOS default: Recents)"
  assert_not_contains "$out" "Folder new Finder windows show"
}
