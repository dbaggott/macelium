# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# Triage of the macOS settings: adopting a setting's value on this Mac for
# all Macs, through macos.sh, or for this Mac only, through macos.local.sh,
# and, for a setting macos.local.sh overrides, restoring the local or the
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
  run_tty e m y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1.   com.example.mac speed: 5 → 2" "1 of 1 · com.example.mac speed" "  Current value    5" "  Saved in state   2   (macos.sh)" \
    "Use 2, saved in state  r" "Use 5, and save it for this Mac only  l" "Use 5, and save it in state  m" "Skip for now  s" \
    "── Ready to apply" "Save in state" "macos: com.example.mac speed: 5 → 2" "Go ahead?" "Apply complete"
  [[ $(cat "$state/macos.sh") == $'# Keys\nsetting com.example.mac speed int 5 # fast\nsetting com.example.mac other int 1' ]] ||
    fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(last_diff) == $'-setting com.example.mac speed int 2 # fast\n+setting com.example.mac speed int 5 # fast' ]] ||
    fail "the commit's diff: $(last_diff)"
  assert_not_contains "$STUB_LOG" "defaults write"
}

# Adopting the whole section never deletes a declaration for every Mac:
# an unset key and Touch ID for sudo kept off are asked about on their own.
test_triage_macos_adopts_a_section_without_deleting_a_declaration() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'touch_id_sudo\nsetting com.example.mac speed int 2\nsetting com.example.mac gone string x\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer>'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty m s s n -- "$harness" apply
  assert_status 0
  assert_order "$out" "── macOS settings (3)" "gone: (not set) → x" "Touch ID for sudo: off → on" \
    "Update all 3 macOS settings on this Mac from state  r" "Update 1 macOS setting in state from this Mac, and go through the other" \
    "Save in state" "macos: com.example.mac speed: 5 → 2" "✔ Stop, change nothing" "No changes made."
  assert_order "$out" "── 1 of 2 · com.example.mac gone" "  Current value    (not set)" "  Saved in state   x   (macos.sh)" \
    "Use x, saved in state  r" "Remove this setting from state  m" "Ignore this setting on this Mac  i" \
    "── 2 of 2 · Touch ID for sudo" "  Current value    off" "  Saved in state   on   (macos.sh)" "── Ready to apply"
}

test_triage_macos_deletes_an_unset_keys_declaration_for_all_macs_and_ignores_one_on_this_mac() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac gone string x # was here\nsetting com.example.mac mine string y\nsetting com.example.mac kept int 1\n'
  prefs com.example.mac '<key>kept</key><integer>1</integer>'
  export_author
  run_tty e m i y y -- "$tool" apply
  assert_status 0
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac mine string y\nsetting com.example.mac kept int 1' ]] ||
    fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(cat "$(record)") == $'macos:com.example.mac:mine\tsetting com.example.mac mine' && ! -e $(local_list) ]] || fail "ignored: $(cat "$(record)")"
  run plan
  assert_status 0
}

test_triage_macos_adopts_a_changed_key_for_this_mac_only_with_mode_0600() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting -g com.example.speed int 2\nsetting com.example.mac name string hello\n'
  prefs NSGlobalDomain '<key>com.example.speed</key><integer>2</integer>'
  prefs com.example.mac "<key>name</key><string>it's {me}</string>"
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty e l y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(local_list)") == "setting com.example.mac name string 'it'\\''s {me}'" ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  [[ $(stat -f %Lp "$(local_list)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_list)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
  run plan
  assert_status 0
}

test_triage_macos_offers_only_restore_and_skip_for_a_dict() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac shape string flat\n'
  prefs com.example.mac '<key>shape</key><dict><key>a</key><string>b</string></dict>'
  run_tty e s -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 of 1 · com.example.mac shape" "  Current value    {\"a\":\"b\"} (dictionary)" "Use flat, saved in state  r" "Skip for now  s"
  assert_not_contains "$out" "save it"
}

test_triage_macos_refuses_a_declaration_spanning_lines_and_offers_the_editor() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed \\\n  int 2\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer>'
  export_author
  run_tty e m y n -- "$tool" apply
  assert_status 1
  assert_contains "$out" "Not adopted: com.example.mac speed: 5 → 2"
  assert_contains "$out" "macos.sh: line 1 declares com.example.mac speed over more than one line, so macelium won't edit it line by line."
  assert_contains "$out" "Open $state/macos.sh in your editor to make the change yourself?"
  assert_contains "$out" "stopped: nothing was committed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
}

# A key both lists declare, which this Mac has at neither value.
overridden() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac speed int 2 # shared\nsetting com.example.mac other int 1\n'
  local_file $'# Mine\nsetting com.example.mac speed int 3 # local\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
}

test_triage_macos_shows_the_three_values_of_an_overridden_key() {
  overridden
  run_tty s -- "$tool" apply
  assert_status 0
  # Its only item overridden, the section has no choice of its own.
  assert_not_contains "$out" "Decide each separately"
  assert_order "$out" "1 of 1 · com.example.mac speed" "  Current value             5" "  Saved for this Mac only   3   (macos.local.sh)" \
    "  Saved in state            2   (macos.sh)" "Use 3, saved for this Mac only  o" "Use 2, saved in state  r" \
    "Use 5, and save it for this Mac only  l" "Use 5, and save it in state  m" "Skip for now  s"
}

test_triage_macos_keeps_an_overridden_keys_value_on_this_mac_only() {
  overridden
  run_tty l y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(local_list)") == $'# Mine\nsetting com.example.mac speed int 5 # local' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac speed int 2 # shared\nsetting com.example.mac other int 1' ]] || fail "macos.sh changed"
}

test_triage_macos_keeps_an_overridden_keys_value_on_all_macs_and_removes_the_override_after_the_push() {
  overridden
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" apply
  assert_status 0
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(last_diff) == $'-setting com.example.mac speed int 2 # shared\n+setting com.example.mac speed int 5 # shared' ]] ||
    fail "the commit's diff: $(last_diff)"
  [[ $(cat "$(local_list)") == '# Mine' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  assert_order "$out" "Commit this and push it" "Removing this Mac's own values: macos" "Wrote $(local_list)"
  run plan
  assert_status 0
}

test_triage_macos_leaves_the_override_when_the_push_fails() {
  overridden
  export_author
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty m y y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "but not pushed"
  [[ $(cat "$(local_list)") == $'# Mine\nsetting com.example.mac speed int 3 # local' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

test_triage_macos_restores_an_overridden_keys_local_value() {
  overridden
  run_tty o y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.mac speed -int 3"
  [[ $(cat "$(local_list)") == $'# Mine\nsetting com.example.mac speed int 3 # local' ]] || fail "macos.local.sh changed"
}

test_triage_macos_restores_an_overridden_keys_shared_value_and_removes_the_override() {
  overridden
  run_tty r y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.mac speed -int 2"
  assert_not_contains "$STUB_LOG" "defaults write com.example.mac speed -int 3"
  [[ $(cat "$(local_list)") == '# Mine' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

# A section's choice to update this Mac from the state repo leaves an
# overridden key out, which is asked about on its own, where its override's
# value is o and the shared one r.
test_triage_macos_leaves_an_overridden_key_out_of_the_sections_restore() {
  overridden
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>9</integer>'
  run_tty r o y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── macOS settings (2)" "speed: 5 → 3 (asked on its own)" \
    "Update 1 macOS setting on this Mac from state, and go through the other" "Decide each separately  e" \
    "1 of 1 · com.example.mac speed" "Use 3, saved for this Mac only  o" \
    "Use what's saved in state" "macos: com.example.mac other: 9 → 1" \
    "Use what's saved for this Mac only" "macos: com.example.mac speed: 5 → 3"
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
  run_tty m y y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "  Saved for this Mac only   3   (macos.local.sh)"
  assert_not_contains "$out" "Saved in state"
  assert_not_contains "$out" "saved in state"
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac other int 1 # note\nsetting com.example.mac speed int 5\n\n# Elsewhere\nsetting com.example.far x int 1' ]] ||
    fail "macos.sh: $(cat "$state/macos.sh")"
  [[ -z $(cat "$(local_list)") ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

test_triage_macos_restores_the_shared_value_of_a_key_at_it_by_removing_the_override_only() {
  overridden
  prefs com.example.mac '<key>speed</key><integer>2</integer><key>other</key><integer>1</integer>'
  run_tty r y -- "$tool" apply
  assert_status 0
  assert_order "$out" "  Current value             2" "Use 3, saved for this Mac only  o" "Use 2, saved in state  r" "Skip for now  s"
  assert_not_contains "$out" "save it"
  assert_not_contains "$STUB_LOG" "defaults write"
  [[ $(cat "$(local_list)") == '# Mine' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

test_triage_macos_deletes_every_declaration_of_an_unset_key_adopted_for_all_macs() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac gone int 1\nsetting com.example.mac kept int 1\nsetting com.example.mac gone int 2\n'
  prefs com.example.mac '<key>kept</key><integer>1</integer>'
  export_author
  run_tty e m y y -- "$tool" apply
  assert_status 0
  [[ $(cat "$state/macos.sh") == 'setting com.example.mac kept int 1' ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  run plan
  assert_status 0
}

# R25: the local edit after the publish fails. It is reported, naming the
# override, nothing is rolled back, and the item shows again at the next
# plan.
test_triage_macos_reports_an_override_it_cannot_remove_after_the_push() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac speed int 2\nsetting com.example.mac other int 1\n'
  local_file $'setting com.example.mac speed int 3; setting com.example.mac other int 1\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y n -- "$tool" apply
  assert_status 0
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac speed int 5\nsetting com.example.mac other int 1' ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  assert_contains "$out" "left undecided: com.example.mac speed: 5 → 3"
  [[ $(cat "$(local_list)") == 'setting com.example.mac speed int 3; setting com.example.mac other int 1' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  assert_contains "$HOME/Library/Logs/macelium-apply.log" "Not removed: macos macos:com.example.mac:speed — $(local_list): line 1 declares com.example.mac speed and more"
  assert_not_contains "$HOME/Library/Logs/macelium-apply.log" "5 → 3"
  run plan
  assert_status 2
  assert_contains "$out" "com.example.mac speed: 5 → 3"
}

test_triage_macos_restores_nothing_for_an_override_it_cannot_remove_when_the_editor_is_declined() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.mac speed int 2\nsetting com.example.mac other int 1\n'
  local_file $'setting com.example.mac speed int 3; setting com.example.mac other int 1\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
  run_tty r y n -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Not removed: com.example.mac speed: 5 → 3"
  assert_contains "$out" "left undecided: com.example.mac speed: 5 → 3"
  assert_order "$HOME/Library/Logs/macelium-apply.log" "Not removed: macos macos:com.example.mac:speed — " \
    "Left undecided: macos macos:com.example.mac:speed"
  assert_not_contains "$HOME/Library/Logs/macelium-apply.log" "5 → 3"
  assert_not_contains "$STUB_LOG" "defaults write com.example.mac speed"
  [[ $(cat "$(local_list)") == 'setting com.example.mac speed int 3; setting com.example.mac other int 1' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
}

# Runs the test build's plan, which reads this sandbox's PAM file in place
# of /etc/pam.d/sudo_local, as run does.
harness_plan() {
  out=$sandbox/out err=$sandbox/err
  "$harness" plan >"$out" 2>"$err" </dev/null
  # shellcheck disable=SC2034 # assert_status reads it
  status=$?
}

# The bioutil stub reports a finger enrolled.
test_triage_macos_turns_on_touch_id_for_sudo_with_no_question_of_its_own() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  harness_plan
  assert_status 2
  assert_order "$out" "macOS settings" "Touch ID for sudo: off → on"
  run_tty r y -- "$harness" apply
  assert_status 0
  assert_not_contains "$out" "Enable Touch ID"
  [[ $(cat "$MACELIUM_HARNESS_SUDO_LOCAL") == 'auth       sufficient     pam_tid.so' ]] ||
    fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  assert_contains "$STUB_LOG" "sudo tee -a $MACELIUM_HARNESS_SUDO_LOCAL"
  harness_plan
  assert_status 0
}

test_triage_macos_skipping_touch_id_for_sudo_leaves_it_to_the_next_plan() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\nsetting com.example.mac speed int 2\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty e r s y -- "$harness" apply
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.mac speed -int 2"
  assert_not_contains "$STUB_LOG" "sudo tee"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  harness_plan
  assert_status 2
  assert_contains "$out" "Touch ID for sudo: off → on"
}

test_triage_macos_lists_no_touch_id_for_sudo_this_mac_ignores() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  mkdir -p "$HOME/.config/macelium"
  echo macos:touch_id_sudo >"$(record)"
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  harness_plan
  assert_status 0
  assert_not_contains "$out" "Touch ID"
}

test_triage_macos_keeps_touch_id_for_sudo_off_on_this_mac_only() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty e i y -- "$harness" apply
  assert_status 0
  assert_order "$out" "  Saved in state   on   (macos.sh)" "Use on, saved in state  r" \
    "Remove this setting from state  m" "Ignore this setting on this Mac  i" "Skip for now  s"
  [[ $(cat "$(record)") == $'macos:touch_id_sudo\tTouch ID for sudo' && ! -e $(local_list) ]] || fail "ignored: $(cat "$(record)")"
  [[ $(stat -f %Lp "$(record)") == 600 ]] || fail "mode $(stat -f %Lp "$(record)")"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  assert_not_contains "$STUB_LOG" "sudo tee"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
  harness_plan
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
  run_tty e m y y -- "$harness" apply
  assert_status 0
  [[ $(cat "$state/macos.sh") == 'setting com.example.mac speed int 2' ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  [[ ! -e $(local_list) ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  harness_plan
  assert_status 0
}

test_triage_macos_drops_touch_id_for_sudo_only_this_macs_list_declares() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed int 2\n'
  local_file $'touch_id_sudo\nsetting com.example.mac other int 1\ntouch_id_sudo # again\n'
  prefs com.example.mac '<key>speed</key><integer>2</integer><key>other</key><integer>1</integer>'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty l y -- "$harness" apply
  assert_status 0
  assert_order "$out" "  Saved for this Mac only   on   (macos.local.sh)" "Use on, saved for this Mac only  o" "Remove this setting from macos.local.sh  l" "Skip for now  s"
  assert_not_contains "$out" "from state  m"
  [[ $(cat "$(local_list)") == 'setting com.example.mac other int 1' ]] || fail "macos.local.sh: $(cat "$(local_list)")"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  harness_plan
  assert_status 0
}

test_triage_macos_keeps_touch_id_for_sudo_both_lists_declare_off_on_this_mac_only() {
  make_state macelium.conf $'contract 1\n' macos.sh $'touch_id_sudo\n'
  local_file $'touch_id_sudo\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  run_tty e i y -- "$harness" apply
  assert_status 0
  assert_order "$out" "Use on, saved in state  r" "Ignore this setting on this Mac  i" "Skip for now  s"
  assert_not_contains "$out" "from state  m"
  [[ $(cat "$(record)") == $'macos:touch_id_sudo\tTouch ID for sudo' && ! -s $(local_list) ]] || fail "ignored: $(cat "$(record)")"
  [[ ! -e $MACELIUM_HARNESS_SUDO_LOCAL ]] || fail "sudo_local: $(cat "$MACELIUM_HARNESS_SUDO_LOCAL")"
  harness_plan
  assert_status 0
}

# The catalog: settings no list declares, changed from macOS's default.

test_catalog_setting_is_added_for_all_macs_and_for_this_mac_only() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.apple.dock autohide bool true\nsetting com.example.mac k int 1\n'
  prefs com.example.mac '<key>k</key><integer>1</integer>'
  prefs com.apple.dock '<key>autohide</key><true/><key>show-recents</key><false/>'
  prefs com.apple.screencapture "<key>location</key><string>$HOME/My Shots</string><key>type</key><string>png</string>"
  export_author
  run plan
  assert_status 2
  assert_contains "$out" "Show recent apps in the Dock: off (macOS default: on)"
  assert_contains "$out" "Folder screenshots are saved in: $HOME/My Shots (macOS default: ~/Desktop)"
  run_tty e m l y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── macOS settings (2)" "Show recent apps in the Dock: off (macOS default: on)" \
    "Add all 2 macOS settings to state  m" \
    "1 of 2 · Show recent apps in the Dock" "  Current value   off" "Use off, and save it for this Mac only  l" "Use off, and save it in state  m" "Skip for now  s"
  assert_not_contains "$out" "Ignore"
  [[ $(last_diff) == '+setting com.apple.dock show-recents bool false # Show recent apps in the Dock' ]] || fail "the commit: $(last_diff)"
  [[ $(sed -n 2p "$state/macos.sh") == 'setting com.apple.dock show-recents '* ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  [[ $(cat "$(local_list)") == "setting com.apple.screencapture location string ~/'My Shots' # Folder screenshots are saved in" ]] ||
    fail "macos.local.sh: $(cat "$(local_list)")"
  run plan
  assert_status 0
}

# Declared, it would name this Mac's home folder on every Mac.
test_catalog_value_with_the_home_folder_inside_is_not_offered_for_all_macs() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.apple.finder NewWindowTarget string PfLo\n'
  prefs com.apple.finder "<key>NewWindowTarget</key><string>PfLo</string><key>NewWindowTargetPath</key><string>file://$HOME/Code/</string>"
  run_tty e s -- "$tool" apply
  assert_status 0
  assert_order "$out" "Folder new Finder windows show: file://$HOME/Code/ (macOS default: none)" "and save it for this Mac only  l"
  assert_not_contains "$out" "and save it in state"
  prefs com.apple.dock '<key>autohide</key><true/><key>show-recents</key><false/>'
  export_author
  run_tty m s y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Add 2 macOS settings to state, and go through the other" "── 1 of 1 · Folder new Finder windows show"
  [[ $(last_diff | wc -l | tr -d ' ') == 2 ]] || fail "the commit: $(last_diff)"
  assert_not_contains "$state/macos.sh" NewWindowTargetPath
}

test_declared_value_under_the_home_folder_is_adopted_with_a_tilde() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac dir string ~/old\n'
  prefs com.example.mac "<key>dir</key><string>$HOME/new dir</string>"
  export_author
  run_tty e m y y -- "$tool" apply
  assert_status 0
  [[ $(cat "$state/macos.sh") == "setting com.example.mac dir string ~/'new dir'" ]] || fail "macos.sh: $(cat "$state/macos.sh")"
  run plan
  assert_status 0
}

# Its folder stays on this Mac, so "another folder" does too.
test_catalog_finder_target_is_not_offered_for_all_macs_without_its_folder() {
  make_state macelium.conf $'contract 1\n' macos.sh ''
  prefs com.apple.finder "<key>NewWindowTarget</key><string>PfLo</string><key>NewWindowTargetPath</key><string>file://$HOME/Code/</string><key>FXPreferredViewStyle</key><string>Nlsv</string><key>ShowPathbar</key><true/>"
  export_author
  run_tty m l s y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Finder view: list (macOS default: icons)" "What new Finder windows show: another folder (macOS default: Recents)" \
    "Add 2 macOS settings to state, and go through the other" "── 1 of 2 · What new Finder windows show" "Use another folder, and save it for this Mac only  l" "── 2 of 2 · "
  assert_not_contains "$out" "and save it in state"
  [[ $(last_diff) == $'+setting com.apple.finder ShowPathbar bool true # Show the path bar in Finder\n+setting com.apple.finder FXPreferredViewStyle string Nlsv # Finder view' ]] ||
    fail "the commit: $(last_diff)"
  [[ $(cat "$(local_list)") == 'setting com.apple.finder NewWindowTarget string PfLo # What new Finder windows show' ]] ||
    fail "macos.local.sh: $(cat "$(local_list)")"
}

test_catalog_finder_folder_is_shown_only_for_another_folder() {
  make_state macelium.conf $'contract 1\n' macos.sh ''
  prefs com.apple.finder "<key>NewWindowTarget</key><string>PfHm</string><key>NewWindowTargetPath</key><string>file://$HOME/</string>"
  run plan
  assert_status 2
  assert_contains "$out" "What new Finder windows show: home folder (macOS default: Recents)"
  assert_not_contains "$out" "Folder new Finder windows show"
}
