# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# What this Mac ignores: macelium config ignored, which lists it and stops
# ignoring what is unchecked, and the apps recorded when a cask's line is
# removed while this Mac has its app.

record() { echo "$HOME/.config/macelium/ignored"; }
exclusions() { echo "$HOME/.config/macelium/Brewfile.exclude"; }

# Records two apps and excludes two packages.
ignore_four() {
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.one\tExample One\napp:com.example.two\tExample Two\n' >"$(record)"
  printf '# mine\nbrew "wget"\ncask "firefox" # no\n' >"$(exclusions)"
}

test_config_ignored_with_nothing_recorded() {
  run config ignored
  assert_status 0
  [[ $(cat "$out") == "Nothing is ignored on this Mac." ]] || fail "config ignored"
  run_tty -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "Nothing is ignored on this Mac."
}

test_config_ignored_without_a_terminal_lists_both_sources() {
  ignore_four
  run config ignored
  assert_status 0
  [[ $(cat "$out") == $'Example One\nExample Two\nformula wget\ncask firefox' ]] || fail "config ignored"
  run config
  assert_status 0
  assert_contains "$out" "ignored   4 items   (macelium config ignored)"
  run config ignored x
  assert_status 1
  assert_contains "$err" "macelium config: ignored takes no value"
}

test_config_ignored_removes_what_is_unchecked_of_each_kind() {
  ignore_four
  # The space unchecks the row the cursor is on, and Enter confirms.
  run_tty " " -- "$tool" config ignored
  assert_status 0
  assert_order "$out" "Checked: ignored on this Mac. Unchecked: shown again." "[x] Example One" "[x] cask firefox" \
    "No longer ignored: Example One. Run \`macelium apply\`."
  [[ $(cat "$(record)") == $'app:com.example.two\tExample Two' ]] || fail "ignored: $(cat "$(record)")"
  [[ $(cat "$(exclusions)") == $'# mine\nbrew "wget"\ncask "firefox" # no' ]] || fail "Brewfile.exclude: $(cat "$(exclusions)")"
  run_tty "$up " -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: cask firefox. Run \`macelium apply\`."
  [[ $(cat "$(exclusions)") == $'# mine\nbrew "wget"' ]] || fail "Brewfile.exclude: $(cat "$(exclusions)")"
  run_tty n '' -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: Example Two, formula wget. Run \`macelium apply\`."
  run config ignored
  assert_contains "$out" "Nothing is ignored on this Mac."
}

test_config_ignored_changes_nothing_with_every_row_checked_or_no_answer() {
  ignore_four
  run_tty '' -- "$tool" config ignored
  assert_status 0
  assert_not_contains "$out" "No longer ignored"
  run_tty " $eof" -- "$tool" config ignored
  assert_status 1
  assert_contains "$out" "macelium config: stopped: no answer"
  run config ignored
  [[ $(cat "$out") == $'Example One\nExample Two\nformula wget\ncask firefox' ]] || fail "config ignored"
}

test_config_reports_exclusions_it_cannot_read() {
  mkdir -p "$HOME/.config/macelium"
  printf 'npm "x"\n' >"$(exclusions)"
  run config
  assert_status 1
  assert_contains "$out" "schedule  every 4h  (default)"
  assert_contains "$err" "Brewfile.exclude:1: npm \"x\""
  run config ignored
  assert_status 1
}

# Only an app's line of the record counts. An excluded extension's key is
# vscode: too, and still does.
test_lines_of_the_record_that_are_no_apps_have_no_effect() {
  make_state macelium.conf $'contract 1\n' Brewfile $'vscode "me.excluded"\n' macos.sh ''
  local contents="$MACELIUM_HARNESS_APPLICATIONS/From Store.app/Contents"
  mkdir -p "$contents/_MASReceipt" "$HOME/.config/macelium" "$sandbox/defaults"
  printf 1234 >"$contents/adam-id"
  printf '<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.store</string></dict></plist>\n' >"$contents/Info.plist"
  export STUB_BREW_EXTENSIONS=$'me.excluded\nme.extension' STUB_DEFAULTS_DIR=$sandbox/defaults
  printf '<plist version="1.0"><dict><key>ShowPathbar</key><true/></dict></plist>\n' >"$STUB_DEFAULTS_DIR/com.apple.finder.plist"
  printf '%s\tNot an app\n' vscode:me.extension mas:1234 macos:com.apple.finder:ShowPathbar >"$(record)"
  printf 'app:com.example.one\tExample One\n' >>"$(record)"
  echo 'vscode "me.excluded"' >"$(exclusions)"
  run plan
  assert_status 2
  assert_order "$out" "── Homebrew (2)" "App Store app From Store" "VS Code extension me.extension" "── macOS settings (1)" "Show the path bar in Finder: on"
  run config ignored
  [[ $(cat "$out") == $'Example One\nVS Code extension me.excluded' ]] || fail "config ignored"
  run_tty "$up " -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: VS Code extension me.excluded."
  assert_not_contains "$(exclusions)" me.excluded
}

# Prints the Brewfile plan's missing check read.
check_read() {
  awk '/^==> brew / { reading = ($0 == "==> brew bundle check --no-upgrade --verbose --file=-"); next } reading' "$STUB_BREW_STDIN"
}

# The brew stub reports what it is told to, so the Brewfile plan's check
# reads stands in for what brew would report missing.
test_a_package_unchecked_in_config_ignored_is_checked_by_the_next_plan() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "wget"\n' >"$(exclusions)"
  run plan
  assert_status 0
  [[ $(check_read) == 'brew "hello"' ]] || fail "plan checked: $(check_read)"
  run_tty " " -- "$tool" config ignored
  assert_contains "$out" "No longer ignored: formula wget."
  export STUB_BREW_MISSING='Formula wget'
  : >"$STUB_BREW_STDIN"
  run plan
  assert_status 2
  [[ $(check_read) == $'brew "hello"\nbrew "wget"' ]] || fail "plan checked: $(check_read)"
  assert_contains "$out" "Formula wget needs to be installed."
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
  run_tty e m y n -- "$harness" apply
  assert_status 1
  assert_contains "$out" "nothing was committed"
  [[ ! -e $(record) ]] || fail "a removal not committed was recorded: $(cat "$(record)")"
  run_tty e m y y -- "$harness" apply
  assert_status 0
  assert_order "$out" "Remove this package from state  m" "── Ready to apply" "Remove from state" "brew: Cask example-app" \
    "Commit this and push it" "Wrote $(record)" "Written on this Mac only: $(record)"
  [[ $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "Brewfile: $(cat "$state/Brewfile")"
  assert_app_recorded
}

test_removing_a_casks_shared_line_records_nothing_when_the_push_fails() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example-app"\n'
  example_app
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty e m y y -- "$harness" apply
  assert_status 1
  assert_contains "$out" "but not pushed"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_a_casks_local_line_records_its_app() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  example_app
  mkdir -p "$HOME/.config/macelium"
  printf 'cask "example-app"\n' >"$HOME/.config/macelium/Brewfile.local"
  run_tty e l y -- "$harness" apply
  assert_status 0
  assert_contains "$out" "Remove this package from Brewfile.local  l"
  assert_app_recorded
}

test_removing_a_casks_line_records_nothing_without_its_app() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  rm -r "$MACELIUM_HARNESS_APPLICATIONS/Example App.app"
  run_tty e m y y -- "$harness" apply
  assert_status 0
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_a_casks_line_records_no_app_without_a_bundle_id() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict></dict></plist>\n' \
    >"$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents/Info.plist"
  run_tty e m y y -- "$harness" apply
  assert_status 0
  assert_contains "$STUB_LOG" "brew info --cask --json=v2 --installed"
  assert_not_contains "$out" "Warning:"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_the_line_of_a_cask_homebrew_no_longer_has_records_nothing_and_warns_of_nothing() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  export STUB_BREW_INFO_FAILS=1
  run_tty e m y y -- "$harness" apply
  assert_status 0
  assert_contains "$STUB_LOG" "brew info --cask --json=v2 example-app"
  assert_not_contains "$out" "Warning:"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

test_removing_a_casks_line_warns_when_its_app_cannot_be_looked_up() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  export STUB_BREW_INFO_ERROR='no network'
  run_tty e m y y -- "$harness" apply
  assert_status 0
  assert_contains "$out" "Warning:"
  assert_contains "$out" "Error: no network"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

# Brewfile.exclude already keeps its app from being offered.
test_ignoring_a_missing_cask_excludes_it_and_records_no_app() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  run_tty e i y -- "$harness" apply
  assert_status 0
  [[ $(cat "$(exclusions)") == 'cask "example-app"' ]] || fail "Brewfile.exclude: $(cat "$(exclusions)")"
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

# One both Brewfiles list keeps the override's labels, and its app is
# recorded once neither lists it.
test_a_missing_cask_both_brewfiles_list_keeps_the_override_labels() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  mkdir -p "$HOME/.config/macelium"
  printf 'cask "example-app", greedy: true\n' >"$HOME/.config/macelium/Brewfile.local"
  run_tty m y y -- "$harness" apply
  assert_status 0
  assert_order "$out" "Update this Mac from its override  o" "Update this Mac from state (removes this Mac's override)  r" \
    "Update state from this Mac (removes this Mac's override)  m" \
    "Keep this Mac's value on this Mac only (replaces its override)  l" \
    "── Ready to apply" "Update state from this Mac (removes the override)" "brew: Cask example-app"
  assert_app_recorded
}

test_a_missing_tap_is_called_a_tap() {
  make_state macelium.conf $'contract 1\n' Brewfile $'tap "some/tap"\n'
  export STUB_BREW_UNMET='Tap some/tap needs to be tapped.'
  run_tty e s -- "$tool" apply
  assert_status 0
  assert_order "$out" "Remove this tap from state  m" "Ignore this tap on this Mac  i"
}

test_an_unlisted_tap_is_called_a_tap_and_offers_no_ignore() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED_TAPS=some/tap
  run_tty e s -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 of 1 · Homebrew" "Update this Mac from state (removes it)  r" "Add this tap to state  m" \
    "Add this tap to Brewfile.local (this Mac only)  l" "Skip for now  s"
  assert_not_contains "$out" "Ignore"
}

test_removing_a_casks_line_records_no_app_another_installed_cask_has() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\n'
  example_app
  STUB_BREW_CASK_APPS+=$'\n--installed Example App.app'
  run_tty m y y -- "$harness" apply
  assert_status 0
  [[ ! -e $(record) ]] || fail "recorded: $(cat "$(record)")"
}

# The local Brewfile's formula of the same name is not the cask's line.
test_a_missing_cask_is_removed_from_the_brewfile_that_lists_the_cask() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "docker"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "docker"\n' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_BREW_MISSING='Cask docker'
  run_tty e s -- "$tool" apply
  assert_status 0
  assert_order "$out" "Remove this package from state  m" "Ignore this package on this Mac  i"
  assert_not_contains "$out" "from Brewfile.local"
}
