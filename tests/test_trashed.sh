# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# A cask whose app was dragged to the Trash, or lost to an upgrade cut off
# partway, which Homebrew still counts as installed: diff reports it, and each
# choice settles it.

local_brewfile() { echo "$HOME/.config/macelium/Brewfile.local"; }

# Takes where the cask is listed, shared or local. Makes a state repo, and
# Homebrew's record of the cask example-app, whose app is gone.
trashed_in() {
  local shared=$'brew "hello"\n' own=$'brew "jq"\n'
  if [[ $1 == shared ]]; then shared+=$'cask "example-app"\n'; else own+=$'cask "example-app"\n'; fi
  make_state macelium.conf $'contract 1\n' Brewfile "$shared"
  mkdir -p "$HOME/.config/macelium" "$sandbox/Applications"
  printf '%s' "$own" >"$(local_brewfile)"
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  export STUB_BREW_CASKROOM=$sandbox/Caskroom
  mkdir -p "$STUB_BREW_CASKROOM"
  installed_cask example-app "$sandbox/Applications/Example App.app"
}

# Takes a cask and the path of its app. Has Homebrew count it as installed.
installed_cask() {
  mkdir -p "$STUB_BREW_CASKROOM/$1/1.0"
  ln -s "$2" "$STUB_BREW_CASKROOM/$1/1.0/$(basename "$2")"
}

# Takes a cask, the app artifacts of its receipt as JSON, and the folder it was
# told to install apps in, if any. Writes Homebrew's record of installing it.
record_install() {
  local metadata=$STUB_BREW_CASKROOM/$1/.metadata explicit=
  [[ -z ${3:-} ]] || explicit="\"appdir\": \"$3\""
  mkdir -p "$metadata"
  printf '{"uninstall_artifacts": [%s]}\n' "$2" >"$metadata/INSTALL_RECEIPT.json"
  printf '{"default": {"appdir": "%s"}, "env": {}, "explicit": {%s}}\n' "$sandbox/Applications" "$explicit" >"$metadata/config.json"
}

# Takes where the cask is listed, shared or local. Does as trashed_in does, but
# with the app lost to an upgrade cut off once the old version was back in the
# Caskroom.
cut_off_in() {
  trashed_in "$1"
  export STUB_BREW_APPDIR=$sandbox/Applications
  leftover=$STUB_BREW_CASKROOM/example-app/1.0/"Example App.app"
  rm "$leftover"
  mkdir -p "$leftover/Contents"
  record_install example-app '{"app": ["Example App.app"]}'
}

assert_diff_reports() {
  run diff
  assert_status 2
  assert_contains "$out" "Cask example-app"
}

assert_diff_quiet() {
  run diff
  assert_status 0
  assert_not_contains "$out" "example-app"
}

test_trashed_app_is_reported_from_either_brewfile() {
  trashed_in shared
  assert_diff_reports
}

test_trashed_app_is_reported_from_brewfile_local() {
  trashed_in local
  assert_diff_reports
}

test_trashed_app_installed_again() {
  trashed_in shared
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "Install  r"
  assert_contains "$STUB_LOG" "brew reinstall --cask example-app"
  [[ -d "$sandbox/Applications/Example App.app" ]] || fail "the app is not back"
  assert_not_contains "$STUB_BREW_STDIN" "==> brew bundle --file=-"
  assert_diff_quiet
}

test_trashed_app_installed_again_from_brewfile_local() {
  trashed_in local
  run_tty o y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew reinstall --cask example-app"
  assert_diff_quiet
}

# Takes a Brewfile and a choice's label. Checks that the line went, and Homebrew's record with it.
assert_line_removed() {
  assert_status 0
  assert_contains "$out" "$2"
  assert_not_contains "$out" "Uninstall"
  assert_contains "$STUB_LOG" "brew uninstall --cask example-app"
  assert_not_contains "$1" "example-app"
  assert_diff_quiet
}

test_trashed_app_removed_from_the_shared_brewfile() {
  trashed_in shared
  run_tty m y y -- "$harness" resolve
  assert_line_removed "$state/Brewfile" "Remove from state  m"
  assert_not_contains "$STUB_LOG" "--force"
}

test_trashed_app_removed_from_brewfile_local() {
  trashed_in local
  run_tty l y -- "$harness" resolve
  assert_line_removed "$(local_brewfile)" "Remove from Brewfile.local  l"
}

test_trashed_app_ignored() {
  trashed_in shared
  run_tty i y -- "$harness" resolve
  assert_status 0
  assert_not_contains "$STUB_LOG" "brew uninstall"
  assert_not_contains "$STUB_LOG" "brew reinstall"
  assert_diff_quiet
}

test_trashed_app_put_back_while_the_rest_installs_is_kept() {
  trashed_in shared
  export STUB_BREW_MISSING='Formula jq'
  # The app comes back during the brew bundle that runs before the uninstall.
  mv "$sandbox/bin/brew" "$sandbox/bin/brew-stub"
  # shellcheck disable=SC2016 # the script expands them
  printf '#!/bin/bash\n[[ "$*" != "bundle --file=-" ]] || mkdir -p "%s"\nexec "%s" "$@"\n' \
    "$sandbox/Applications/Example App.app/Contents" "$sandbox/bin/brew-stub" >"$sandbox/bin/brew"
  chmod +x "$sandbox/bin/brew"
  run_tty m o y y -- "$harness" resolve
  assert_contains "$out" "example-app was not uninstalled: its app may be back."
  assert_contains "$STUB_BREW_STDIN" 'brew "jq"'
  assert_not_contains "$STUB_LOG" "brew uninstall"
}

test_trashed_pinned_app_installed_again_is_pinned_again() {
  trashed_in shared
  export STUB_BREW_PINNED_CASKS=example-app
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_order "$STUB_LOG" "brew unpin --cask example-app" "brew reinstall --cask example-app" "brew pin --cask example-app"
}

test_trashed_pinned_app_removed_is_unpinned_first() {
  trashed_in shared
  export STUB_BREW_PINNED_CASKS=example-app
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_order "$STUB_LOG" "brew unpin --cask example-app" "brew uninstall --cask example-app"
  assert_diff_quiet
}

test_trashed_pinned_app_that_fails_to_reinstall_is_pinned_again() {
  trashed_in shared
  export STUB_BREW_PINNED_CASKS=example-app STUB_BREW_REINSTALL_FAILS=1
  run_tty r y -- "$harness" resolve
  assert_status 1
  assert_order "$STUB_LOG" "brew unpin --cask example-app" "brew reinstall --cask example-app" "brew pin --cask example-app"
}

test_trashed_app_that_fails_to_reinstall_stops_the_uninstalls_alone() {
  trashed_in shared
  export STUB_BREW_REINSTALL_FAILS=1 STUB_BREW_MISSING='Formula jq' STUB_BREW_UNLISTED=wget
  run_tty u r o y -- "$harness" resolve
  assert_status 1
  assert_contains "$STUB_BREW_STDIN" 'brew "jq"'
  assert_not_contains "$STUB_LOG" "brew uninstall"
  assert_contains "$out" "uninstall formula wget"
}

test_trashed_outdated_app_is_left_out_of_every_brew_bundle() {
  trashed_in shared
  export STUB_BREW_OUTDATED=$'Cask example-app\nFormula hello' STUB_BREW_MISSING='Formula jq'
  run_tty r o u y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew reinstall --cask example-app"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_CASK_SKIP=example-app"
  assert_contains "$STUB_BREW_STDIN" 'brew "jq"'
  assert_not_contains "$out" "Upgrade Cask example-app"
}

test_trashed_outdated_app_skipped_is_left_out_of_every_brew_bundle() {
  trashed_in shared
  export STUB_BREW_OUTDATED=$'Cask example-app\nFormula hello'
  run_tty s u y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_CASK_SKIP=example-app"
  assert_contains "$STUB_BREW_STDIN" 'brew "hello"'
  assert_not_contains "$STUB_LOG" "brew reinstall"
}

test_trashed_app_is_not_uninstalled_when_another_install_fails() {
  trashed_in shared
  export STUB_BREW_MISSING='Formula jq' STUB_BREW_BUNDLE_FAILS=1
  run_tty m o y y -- "$harness" resolve
  assert_status 1
  assert_not_contains "$STUB_LOG" "brew uninstall"
  assert_contains "$out" "uninstall cask example-app"
}

test_app_not_known_to_be_gone_is_not_reported() {
  trashed_in shared
  mkdir -p "$sandbox/Applications/Example App.app/Contents"
  # The newest version names another app, which this Mac lacks.
  export STUB_BREW_CASK_APPS='example-app Renamed.app'
  assert_diff_quiet
}

test_app_in_another_folder_is_reported_only_while_the_folder_is_there() {
  trashed_in shared
  rm -rf "$STUB_BREW_CASKROOM/example-app"
  mkdir "$sandbox/Drive"
  installed_cask example-app "$sandbox/Drive/Example App.app"
  assert_diff_reports
  rmdir "$sandbox/Drive"
  assert_diff_quiet
}

test_cask_with_no_app_is_not_reported() {
  trashed_in shared
  rm "$STUB_BREW_CASKROOM"/example-app/1.0/*
  assert_diff_quiet
}

test_app_lost_to_a_cut_off_upgrade_is_reported_from_either_brewfile() {
  cut_off_in shared
  assert_diff_reports
}

test_app_lost_to_a_cut_off_upgrade_is_reported_from_brewfile_local() {
  cut_off_in local
  assert_diff_reports
}

test_app_lost_to_a_cut_off_upgrade_is_reported_with_an_empty_copy_left() {
  cut_off_in shared
  rmdir "$leftover/Contents"
  assert_diff_reports
}

test_app_emptied_by_a_cut_off_upgrade_is_reported() {
  cut_off_in shared
  mkdir "$sandbox/Applications/Example App.app"
  assert_diff_reports
}

test_app_lost_to_a_cut_off_upgrade_is_missing_to_the_scheduled_check() {
  cut_off_in shared
  run_due_check
  assert_status 2
  assert_contains "$out" " missing=drift "
}

test_app_lost_to_a_cut_off_upgrade_installed_again() {
  cut_off_in shared
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew reinstall --cask example-app"
  [[ -d "$sandbox/Applications/Example App.app/Contents" ]] || fail "the app is not back"
  assert_diff_quiet
}

test_app_lost_to_a_cut_off_upgrade_that_fails_to_reinstall_is_still_reported() {
  cut_off_in shared
  export STUB_BREW_REINSTALL_FAILS=1
  run_tty r y -- "$harness" resolve
  assert_status 1
  assert_diff_reports
}

test_app_lost_to_a_cut_off_upgrade_removed_from_the_shared_brewfile() {
  cut_off_in shared
  run_tty m y y -- "$harness" resolve
  assert_line_removed "$state/Brewfile" "Remove from state  m"
}

test_app_lost_to_a_cut_off_upgrade_removed_from_brewfile_local() {
  cut_off_in local
  run_tty l y -- "$harness" resolve
  assert_line_removed "$(local_brewfile)" "Remove from Brewfile.local  l"
}

test_app_from_a_subfolder_lost_to_a_cut_off_upgrade_removed_from_the_shared_brewfile() {
  cut_off_in shared
  mkdir "$STUB_BREW_CASKROOM/example-app/1.0/mac"
  mv "$leftover" "$STUB_BREW_CASKROOM/example-app/1.0/mac/"
  record_install example-app '{"app": ["mac/Example App.app"]}'
  run_tty m y y -- "$harness" resolve
  assert_line_removed "$state/Brewfile" "Remove from state  m"
}

test_app_here_with_a_copy_left_in_the_caskroom_is_not_reported() {
  cut_off_in shared
  mkdir -p "$sandbox/Applications/Example App.app/Contents"
  assert_diff_quiet
}

test_cask_that_uses_an_app_from_the_caskroom_is_not_reported() {
  cut_off_in shared
  record_install example-app '{"uninstall": [{"quit": "com.example.app"}]}'
  assert_diff_quiet
}

test_app_is_looked_for_in_the_folder_its_cask_was_told_to_use() {
  cut_off_in shared
  mkdir -p "$sandbox/Applications/Example App.app/Contents" "$sandbox/Own"
  record_install example-app '{"app": ["Example App.app"]}' "$sandbox/Own"
  assert_diff_reports
  mkdir -p "$sandbox/Own/Example App.app/Contents"
  assert_diff_quiet
}

test_renamed_app_put_in_place_by_an_upgrade_cut_off_later_is_not_reported() {
  cut_off_in shared
  mkdir -p "$sandbox/Applications/Renamed.app/Contents" "$STUB_BREW_CASKROOM/example-app/2.0"
  ln -s "$sandbox/Applications/Renamed.app" "$STUB_BREW_CASKROOM/example-app/2.0/Renamed.app"
  assert_diff_quiet
}
