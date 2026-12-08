# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# What this Mac ignores: that it stays ignored whatever the state repo lists,
# macelium config ignored, which lists it and stops ignoring what is
# unchecked, and the apps recorded when a cask's line is removed while this
# Mac has its app.

record() { echo "$HOME/.config/macelium/ignored"; }
mise_config() { echo "$HOME/.config/mise/config.local.toml"; }

# Ignores one of each kind.
ignore_each() {
  mkdir -p "$HOME/.config/macelium" "$HOME/.config/mise"
  printf '%s\n' brew:wget cask:iterm2 tap:some/tap "mas:From Store" vscode:me.ext macos:com.apple.dock:autohide \
    macos:com.apple.symbolichotkeys:AppleSymbolicHotKeys:64 macos:touch_id_sudo $'app:us.zoom.xos\tZoom' >"$(record)"
  printf '[settings]\ndisable_tools = ["node"]\n' >"$(mise_config)"
}

each_label=$'formula wget\ncask iterm2\ntap some/tap\nApp Store app From Store\nVS Code extension me.ext\nsetting com.apple.dock autohide
setting com.apple.symbolichotkeys AppleSymbolicHotKeys 64\nTouch ID for sudo\napp Zoom\nmise tool node'

# R7 of https://github.com/dbaggott/macelium/issues/176, for each kind of
# entry, with this Mac lacking it, then having it.
test_what_is_ignored_is_settled_whatever_the_state_repo_and_this_mac_have() {
  # shellcheck source=/dev/null
  source "$root/tests/test_hand_apps.sh"
  use_homebrew
  casks 'iterm2|iTerm|1.0||x|com.example.iterm|' 'iterm2@beta|iTerm|2.0||x|com.example.iterm|'
  ignore_each
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'tap "some/tap"\nbrew "wget"\ncask "iterm2"\ncask "iterm2@beta"\nmas "From Store", id: 1234\nvscode "Me.Ext"\n' \
    macos.sh $'touch_id_sudo\nsetting com.apple.dock autohide bool true\ndisabled_hotkey 64 65535 49 1048576\n'
  export MACELIUM_HARNESS_SUDO_LOCAL=$sandbox/sudo_local
  touch "$HOMEBREW_MAC/taps"
  hand_app iTerm com.example.iterm 2.0
  echo iterm2@beta >"$HOMEBREW_MAC/casks"
  local lists
  for lists in all none; do
    if [[ $lists == none ]]; then
      echo 'cask "iterm2@beta"' >"$state/Brewfile"
      : >"$state/macos.sh"
    fi
    rm -f "$HOMEBREW_MAC"/{formulae,extensions}
    rm -rf "$MACELIUM_HARNESS_APPLICATIONS/From Store.app"
    : >"$HOMEBREW_MAC/taps"
    run_harness_diff
    assert_status 0
    # As when another package pulled in the formula.
    echo wget >"$HOMEBREW_MAC/formulae"
    echo some/tap >"$HOMEBREW_MAC/taps"
    echo me.ext >"$HOMEBREW_MAC/extensions"
    store_app "From Store" com.example.store 1234
    run_harness_diff
    assert_status 0
  done
  # The same diff, with nothing ignored.
  rm "$(record)"
  run_harness_diff
  assert_status 2
  assert_contains "$out" "── Homebrew ─"
}

# run diff, with the test build.
run_harness_diff() { tool=$harness run diff; }

test_a_setting_ignored_under_one_spelling_stays_ignored_under_another() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting NSGlobalDomain com.example.k int 1\n'
  run diff
  assert_status 2
  mkdir -p "$HOME/.config/macelium"
  echo macos:-g:com.example.k >"$(record)"
  run diff
  assert_status 0
}

# Adding a package of an ignored tap. The brew stub reports a formula
# unlisted though it is ignored.
test_adding_an_entry_deletes_its_taps_record_once_published() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=some/tap/tool STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  mkdir -p "$HOME/.config/macelium"
  printf '%s\tx\n' brew:wget tap:some/tap >"$(record)"
  run_tty e m '' y n -- "$tool" resolve
  assert_status 1
  [[ $(wc -l <"$(record)") -eq 2 ]] || fail "ignored, with nothing published: $(cat "$(record)")"
  run_tty e m '' y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(record)") == $'brew:wget\tx' ]] || fail "ignored: $(cat "$(record)")"
  assert_contains "$state/Brewfile" 'tap "some/tap"'
}

test_adding_an_entry_to_brewfile_local_deletes_its_taps_record() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=some/tap/tool
  mkdir -p "$HOME/.config/macelium"
  printf '%s\tx\n' brew:wget tap:some/tap >"$(record)"
  run_tty e l '' y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(record)") == $'brew:wget\tx' ]] || fail "ignored: $(cat "$(record)")"
  [[ $(brew_bundle_stdin 2) == $'tap "some/tap"\nbrew "some/tap/tool", trusted: true' ]] || fail "brew bundle read: $(brew_bundle_stdin 2)"
}

test_an_unreadable_record_stops_resolve_and_setup_and_fails_diff() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_MISSING='Formula hello'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew:wget\nnpm:x\n' >"$(record)"
  local why
  why="couldn't read what this Mac ignores: $(record):2: not an item macelium can ignore: npm:x"
  run diff
  assert_status 1
  assert_contains "$err" "$why"
  run config ignored
  assert_status 1
  assert_contains "$err" "$why"
  : >"$STUB_LOG"
  run_tty -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "macelium resolve: $why"
  run_tty -- "$harness" setup me/state
  assert_status 1
  assert_contains "$out" "macelium setup: $why"
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$out" "$why"
  assert_not_contains "$STUB_LOG" brew
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "chezmoi init"
}

test_config_ignored_with_nothing_recorded() {
  run config ignored
  assert_status 0
  [[ $(cat "$out") == "Nothing is ignored on this Mac." ]] || fail "config ignored"
  run_tty -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "Nothing is ignored on this Mac."
}

test_config_ignored_without_a_terminal_lists_every_kind() {
  ignore_each
  run config ignored
  assert_status 0
  [[ $(cat "$out") == "$each_label" ]] || fail "config ignored: $(cat "$out")"
  run config
  assert_status 0
  assert_contains "$out" "ignored   10 items  (macelium config ignored)"
  run config ignored x
  assert_status 1
  assert_contains "$err" "macelium config: ignored takes no value"
}

test_config_ignored_lists_the_record_when_it_cannot_read_mises() {
  ignore_each
  echo 'settings = { disable_tools = ["node"] }' >"$(mise_config)"
  run config ignored
  assert_status 0
  [[ $(cat "$out") == "${each_label%$'\n'*}" ]] || fail "config ignored: $(cat "$out")"
  assert_contains "$err" "could not list the mise tools this Mac ignores: $(mise_config): line 1 sets disable_tools in an inline table"
}

test_config_ignored_removes_what_is_unchecked_of_each_kind() {
  ignore_each
  # The space unchecks the row the cursor is on, and Enter confirms.
  run_tty " " -- "$tool" config ignored
  assert_status 0
  assert_order "$out" "Checked: ignored on this Mac. Unchecked: shown again." "[x] formula wget" "[x] mise tool node" \
    "No longer ignored: formula wget. Run \`macelium resolve\`."
  assert_not_contains "$(record)" wget
  assert_contains "$(record)" $'cask:iterm2\tcask iterm2'
  run_tty "$up " -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: mise tool node. Run \`macelium resolve\`."
  [[ $(cat "$(mise_config)") == $'[settings]\ndisable_tools = []' ]] || fail "config.local.toml: $(cat "$(mise_config)")"
  ignore_each
  run_tty n '' -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: formula wget, cask iterm2, "
  run config ignored
  assert_contains "$out" "Nothing is ignored on this Mac."
}

test_config_ignored_changes_nothing_with_every_row_checked_or_no_answer() {
  ignore_each
  run_tty '' -- "$tool" config ignored
  assert_status 0
  assert_not_contains "$out" "No longer ignored"
  run_tty " $eof" -- "$tool" config ignored
  assert_status 1
  assert_contains "$out" "stopped: no answer"
  run config ignored
  [[ $(cat "$out") == "$each_label" ]] || fail "config ignored: $(cat "$out")"
}

# Prints the Brewfile diff's missing check read.
check_read() {
  awk '/^==> brew / { reading = ($0 == "==> brew bundle check --no-upgrade --verbose --file=-"); next } reading' "$STUB_BREW_STDIN"
}

# The brew stub reports what it is told to, so the Brewfile diff's check
# reads stands in for what brew would report missing.
test_a_package_unchecked_in_config_ignored_is_checked_by_the_next_diff() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  mkdir -p "$HOME/.config/macelium"
  echo brew:wget >"$(record)"
  run diff
  assert_status 0
  [[ $(check_read) == 'brew "hello"' ]] || fail "diff checked: $(check_read)"
  run_tty " " -- "$tool" config ignored
  assert_contains "$out" "No longer ignored: formula wget."
  export STUB_BREW_MISSING='Formula wget'
  : >"$STUB_BREW_STDIN"
  run diff
  assert_status 2
  [[ $(check_read) == $'brew "hello"\nbrew "wget"' ]] || fail "diff checked: $(check_read)"
  assert_contains "$out" "1.   Formula wget"
}

# Puts an app bundle, Example App, where the test build looks for casks'
# apps, of the cask example-app, which brew reports missing, and whose app
# updates itself, so that Homebrew can take it over.
example_app() {
  local contents="$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents"
  mkdir -p "$contents"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.app</string></dict></plist>\n' \
    >"$contents/Info.plist"
  export STUB_BREW_MISSING='Cask example-app' STUB_BREW_CASK_APPS='example-app Example App.app' STUB_BREW_CASK_VERSIONS='example-app 5.3.0 auto_updates'
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

assert_app_recorded() {
  [[ $(cat "$(record)") == $'app:com.example.app\tExample App' ]] || fail "ignored: $(cat "$(record)" 2>&1)"
}

test_removing_a_casks_shared_line_records_its_app_once_published() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  run_tty e m '' y n -- "$harness" resolve
  assert_status 1
  assert_contains "$out" "nothing was committed"
  [[ ! -e $(record) ]] || fail "a removal not committed was recorded: $(cat "$(record)")"
  run_tty e m '' y y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "Cask example-app   remove from state" "── Ready to apply" "Remove from state" "brew: Cask example-app" \
    "Commit this and push it" "Wrote $(record)" "Written on this Mac only: $(record)"
  [[ $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "Brewfile: $(cat "$state/Brewfile")"
  assert_app_recorded
}

test_removing_a_casks_shared_line_records_nothing_when_the_push_fails() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example-app"\n'
  example_app
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty e m '' y y -- "$harness" resolve
  assert_status 1
  assert_contains "$out" "but not pushed"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_a_casks_local_line_records_its_app() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  example_app
  mkdir -p "$HOME/.config/macelium"
  printf 'cask "example-app"\n' >"$HOME/.config/macelium/Brewfile.local"
  run_tty l y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "Remove this package from Brewfile.local  l"
  assert_app_recorded
}

test_removing_a_casks_line_records_nothing_without_its_app() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  rm -r "$MACELIUM_HARNESS_APPLICATIONS/Example App.app"
  run_tty e m '' y y -- "$harness" resolve
  assert_status 0
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_a_casks_line_records_no_app_without_a_bundle_id() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict></dict></plist>\n' \
    >"$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents/Info.plist"
  run_tty e m '' y y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew info --cask --json=v2 --installed"
  assert_not_contains "$out" "Warning:"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_the_line_of_a_cask_homebrew_no_longer_has_records_nothing_and_warns_of_nothing() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  export STUB_BREW_INFO_FAILS=1
  run_tty e m '' y y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew info --cask --json=v2 example-app"
  assert_not_contains "$out" "Warning:"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_a_casks_line_warns_when_its_app_cannot_be_looked_up() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  export STUB_BREW_INFO_ERROR='no network'
  run_tty e m '' y y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "Warning:"
  assert_contains "$out" "Error: no network"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

# The cask's record already keeps its app from being offered.
test_ignoring_a_missing_cask_records_the_cask_and_no_app() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  run_tty e i '' y -- "$harness" resolve
  assert_status 0
  [[ $(cat "$(record)") == $'cask:example-app\tcask example-app' ]] || fail "ignored: $(cat "$(record)")"
}

# One both Brewfiles list shows each one's line, and its app is
# recorded once neither lists it.
test_a_missing_cask_both_brewfiles_list_shows_both_values() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  mkdir -p "$HOME/.config/macelium"
  printf 'cask "example-app", greedy: true\n' >"$HOME/.config/macelium/Brewfile.local"
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "  Current value             not installed" "  Saved for this Mac only   cask \"example-app\", greedy: true   (Brewfile.local)" \
    "  Saved in state            cask \"example-app\"                 (Brewfile)" \
    "Use cask \"example-app\", greedy: true, saved for this Mac only  o" "Use cask \"example-app\", saved in state  r" \
    "Remove this package from state  m" "Ignore this package on this Mac  i" \
    "── Ready to apply" "Remove from state" "brew: Cask example-app" "Ignore on this Mac" "brew: Cask example-app"
  assert_app_recorded
}

test_a_missing_tap_is_called_a_tap() {
  make_state macelium.conf $'contract 1\n' Brewfile $'tap "some/tap"\n'
  export STUB_BREW_UNMET='Tap some/tap needs to be tapped.'
  run_tty e s '' -- "$tool" resolve
  assert_status 0
  assert_order "$out" "1.   Tap some/tap" "r install · i ignore · m remove · s skip"
}

test_an_unlisted_tap_is_called_a_tap_and_offers_no_ignore() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED_TAPS=some/tap
  run_tty e s '' -- "$tool" resolve
  assert_status 0
  assert_order "$out" "tap some/tap" "m add · l this Mac only · u uninstall · s skip"
  assert_not_contains "$out" "Ignore"
}

test_removing_a_casks_line_records_no_app_another_installed_cask_has() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  STUB_BREW_CASK_APPS+=$'\n--installed Example App.app'
  run_tty m y y -- "$harness" resolve
  assert_status 0
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

# The local Brewfile's formula of the same name is not the cask's line.
test_a_missing_cask_is_removed_from_the_brewfile_that_lists_the_cask() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "docker"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "docker"\n' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_BREW_MISSING='Cask docker'
  run_tty e m '' n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Cask docker   remove from state" "Remove from state" "brew: Cask docker"
  assert_not_contains "$out" "from Brewfile.local"
}
