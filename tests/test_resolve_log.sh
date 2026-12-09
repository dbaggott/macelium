# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# What resolve records in ~/Library/Logs/macelium/resolve.log besides its
# steps' output: a header for the run, the decisions as soon as they are made,
# the answers to the questions after them, each refusal, editor offer and
# stop, and how the run ended. Items are named by their component and key,
# never by their summaries, which can hold the values that differ.

resolve_log() {
  echo "$HOME/Library/Logs/macelium/resolve.log"
}

export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

test_resolve_log_records_each_choice_the_go_ahead_and_the_outcome() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' \
    macos.sh $'setting com.example.log speed int 2\n'
  export_author
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_BREW_UNLISTED=extra
  export STUB_DEFAULTS_DIR=$sandbox/defaults
  mkdir -p "$STUB_DEFAULTS_DIR"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>speed</key><integer>5</integer></dict></plist>\n' \
    >"$STUB_DEFAULTS_DIR/com.example.log.plist"
  # The file's section uses the repo's version; the Homebrew items are decided
  # in the list, firefox kept for all Macs and extra for this Mac
  # only; the macOS section is skipped; then the go-ahead and the review.
  run_tty r e mjl s y y -- "$tool" resolve
  assert_status 0
  local log
  log=$(resolve_log)
  assert_order "$log" "macelium $version resolve" "Decisions:" \
    "Add to state:" "state repo this Mac's version, this Mac follow the repo: brew brew:cask:firefox" \
    "Update this Mac from state:" "state repo as is, this Mac follow the repo: dotfiles dotfile:~/.zshrc" \
    "Keep on this Mac only:" "state repo as is, this Mac local, with what it has now: brew brew:formula:extra" \
    "Skip for now:" "undecided: macos " \
    "Go ahead? yes" "Published: commit $(git -C "$state" rev-parse HEAD) pushed to origin/" \
    "Written on this Mac only: $HOME/.config/macelium/Brewfile.local" "Outcome: Changes applied"
  # The steps' output stays between the lines resolve records.
  assert_order "$log" "Go ahead? yes" "brew bundle --file=-" "Outcome: Changes applied"
}

test_resolve_log_records_an_editor_offer_and_the_stop_with_no_restore_after_them() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r m y n -- "$tool" resolve
  assert_status 1
  local log
  log=$(resolve_log)
  assert_order "$log" "state repo remove, this Mac follow the repo: brew brew:formula:wget" "Go ahead? yes" \
    'Not adopted: brew brew:formula:wget — Brewfile: its line 2 does not hold the whole entry' \
    "Open $state/Brewfile in your editor to make the change yourself? no" \
    "Stopped: nothing was committed"
  sed -n '/Go ahead? yes/,$p' "$log" >"$sandbox/after"
  assert_not_contains "$sandbox/after" "==> "
}

test_resolve_log_records_the_decisions_and_a_declined_go_ahead() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r n -- "$tool" resolve
  assert_status 0
  assert_order "$(resolve_log)" "Decisions:" "state repo as is, this Mac follow the repo: dotfiles dotfile:~/.zshrc" "Go ahead? no" "Outcome: no changes made."
}

test_resolve_log_records_each_item_a_section_restores_and_the_outcome() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' M .a\n M .b\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$(resolve_log)" "Update this Mac from state:" "state repo as is, this Mac follow the repo: dotfiles dotfile:~/.a" "state repo as is, this Mac follow the repo: dotfiles dotfile:~/.b" \
    "Outcome: Changes applied"
}

test_resolve_log_records_every_item_skipped_and_no_changes_made() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' M .a\n M .b\n'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$(resolve_log)" "Skip for now:" "undecided: dotfiles dotfile:~/.a" "undecided: dotfiles dotfile:~/.b" \
    "Outcome: no changes made."
  assert_not_contains "$(resolve_log)" "Go ahead?"
}

test_resolve_log_never_holds_a_settings_values() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed \\\n  string declaredQZX\n'
  export STUB_DEFAULTS_DIR=$sandbox/defaults
  mkdir -p "$STUB_DEFAULTS_DIR"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>speed</key><string>currentQZX</string></dict></plist>\n' \
    >"$STUB_DEFAULTS_DIR/com.example.mac.plist"
  export_author
  # Kept for all Macs, which the declaration spanning lines refuses; the
  # editor is declined.
  run_tty m y n -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "currentQZX"
  local log
  log=$(resolve_log)
  assert_order "$log" "state repo this Mac's version, this Mac follow the repo: macos " "Go ahead? yes" "Not adopted: macos " "Stopped: nothing was committed"
  assert_not_contains "$log" "currentQZX"
  assert_not_contains "$log" "declaredQZX"
}

test_resolve_log_records_nothing_for_a_run_with_no_terminal() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run resolve
  assert_status 1
  [[ ! -e $(resolve_log) ]] || fail "it wrote the log: $(cat "$(resolve_log)")"
}
