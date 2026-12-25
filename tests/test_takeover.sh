# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# A missing cask whose app this Mac already has: whether to replace the app,
# keep it, or remove the cask's line, and the rest of resolve running whichever
# is chosen.

record() { echo "$HOME/.config/macelium/ignored"; }
assert_cask_ignored() { [[ $(cat "$(record)") == $'cask:example-app\tcask example-app' ]] || fail "ignored: $(cat "$(record)" 2>&1)"; }
local_brewfile() { echo "$HOME/.config/macelium/Brewfile.local"; }

# Takes this Mac's version of Example App, or '' for none, and Homebrew's, as
# $STUB_BREW_CASK_VERSIONS has it. Puts the app where the test build looks
# for casks' apps, of the cask example-app, which brew reports missing.
example_app() {
  export MACELIUM_HARNESS_APPLICATIONS=$sandbox/Applications
  local contents="$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents" version=''
  mkdir -p "$contents"
  [[ -z $1 ]] || version="<key>CFBundleShortVersionString</key><string>$1</string>"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.app</string>%s</dict></plist>\n' \
    "$version" >"$contents/Info.plist"
  export STUB_BREW_MISSING='Cask example-app' STUB_BREW_CASK_APPS='example-app Example App.app'
  export STUB_BREW_CASK_VERSIONS="example-app $2"
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

# Takes where the cask is listed: shared, local or both. Makes a state repo
# with hello, this Mac's own Brewfile with jq, and wget installed and
# unlisted.
listed_in() {
  local shared=$'brew "hello"\n' own=$'brew "jq"\n'
  [[ $1 == local ]] || shared+=$'cask "example-app"\n'
  [[ $1 == shared ]] || own+=$'cask "example-app"\n'
  make_state macelium.conf $'contract 1\n' Brewfile "$shared"
  mkdir -p "$HOME/.config/macelium"
  printf '%s' "$own" >"$(local_brewfile)"
  export STUB_BREW_UNLISTED=wget
}

# Checks that the uninstall ran, and that no brew bundle but the take-over's
# own read the cask or the packages nobody decided.
assert_rest_ran() {
  assert_not_contains "$out" "==> brew bundle, the state repo's Brewfile"
  assert_not_contains "$out" "==> brew bundle, this Mac's Brewfile.local"
  assert_contains "$STUB_LOG" "brew uninstall wget"
  assert_not_contains "$out" "Warning:"
}

# Checks that no take-over ran: no brew bundle adopting or replacing an app.
assert_not_installed() {
  assert_not_contains "$STUB_LOG" "brew install"
  assert_not_contains "$out" "the app of cask"
}

assert_app_recorded() {
  [[ $(cat "$(record)") == $'app:com.example.app\tExample App' ]] || fail "ignored: $(cat "$(record)" 2>&1)"
}

test_takeover_wording_by_version() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example-app"\n'
  example_app 5.2.0 5.3.0,1234
  run_tty s -- "$harness" resolve
  assert_status 0
  assert_order "$out" "Homebrew can't take over your copy of Example App: you have 5.2.0, Homebrew has 5.3.0." \
    "Replace it with Homebrew's 5.3.0  r" "Keep your copy, and ignore on this Mac  i" \
    "Remove from state  m" "Skip for now  s" "No changes made."
  assert_not_contains "$out" "❯"
  example_app 5.10.0 5.2.0
  run_tty s -- "$harness" resolve
  assert_contains "$out" "you have 5.10.0, Homebrew has 5.2.0."
  assert_contains "$out" "Replace it with Homebrew's older 5.2.0  r"
  example_app 5.2.0 latest
  run_tty s -- "$harness" resolve
  assert_contains "$out" "your copy of Example App: it may be a different version."
  assert_contains "$out" "Replace it with Homebrew's version  r"
  example_app '' 5.2.0
  run_tty s -- "$harness" resolve
  assert_contains "$out" "your copy of Example App: it may be a different version."
}

test_takeover_is_left_out_of_the_bulk_choice() {
  listed_in shared
  example_app 5.2.0 5.3.0
  STUB_BREW_MISSING+=$'\nFormula hello'
  unset STUB_BREW_UNLISTED
  run_tty r s y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "In state, not on this Mac (1)" "Formula hello" "Install  r" "Cask example-app needs to be installed. (asked on its own)" "Homebrew can't take over"
  assert_not_installed
}

takeover_replace() {
  listed_in "$1"
  example_app 5.2.0 5.3.0
  # The unlisted package is asked about first.
  run_tty u r y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "Replace it with Homebrew's 5.3.0  r" "── Ready to apply" "Replace with Homebrew's version" "brew: Cask example-app" "Changes applied."
  assert_contains "$out" "==> brew bundle --force, replacing the app of cask example-app"
  assert_contains "$STUB_LOG" "brew bundle --force --file=-"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  assert_not_contains "$STUB_LOG" "brew install"
  assert_rest_ran
  [[ ! -e $(record) ]] || fail "ignored after a replacement"
}
test_takeover_replace_shared() { takeover_replace shared; }
test_takeover_replace_local() {
  takeover_replace local
  assert_not_contains "$out" "Remove from"
}
test_takeover_replace_both() { takeover_replace both; }

takeover_keep() {
  listed_in "$1"
  example_app 5.2.0 5.3.0
  run_tty u i y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "── Ready to apply" "Ignore on this Mac" "brew: Cask example-app"
  assert_not_installed
  assert_rest_ran
  assert_not_contains "$(local_brewfile)" example-app
}
test_takeover_keep_shared() {
  takeover_keep shared
  assert_cask_ignored
}
test_takeover_keep_local() {
  takeover_keep local
  assert_app_recorded
}
test_takeover_keep_both() {
  takeover_keep both
  assert_cask_ignored
}

takeover_remove() {
  listed_in "$1"
  example_app 5.2.0 5.3.0
  run_tty u m y y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "── Ready to apply" "Remove from state" "brew: Cask example-app"
  assert_not_installed
  assert_rest_ran
  [[ $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "Brewfile: $(cat "$state/Brewfile")"
  assert_not_contains "$(local_brewfile)" example-app
  assert_app_recorded
}
test_takeover_remove_shared() { takeover_remove shared; }
test_takeover_remove_both() { takeover_remove both; }

test_takeover_skip_leaves_the_rest_to_run() {
  listed_in shared
  example_app 5.2.0 5.3.0
  run_tty u s y -- "$harness" resolve
  assert_status 0
  assert_not_installed
  assert_rest_ran
}

# brew bundle's skip list keeps out a line macelium can't leave out.
test_takeover_skip_of_a_line_in_a_ruby_list_leaves_the_rest_to_run() {
  make_state macelium.conf $'contract 1\n' Brewfile $'%w[example-app].each { |c| cask c }\n'
  example_app 5.2.0 5.3.0
  export STUB_BREW_UNLISTED=wget
  run_tty u s y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew uninstall wget"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  assert_not_contains "$out" "Warning:"
}

test_takeover_replacement_that_fails_leaves_the_rest_to_run_and_exits_1() {
  listed_in shared
  example_app 5.2.0 5.3.0
  export STUB_BREW_INSTALL_FAILS=--force
  run_tty u r y -- "$harness" resolve
  assert_status 1
  assert_order "$out" "==> brew bundle --force, replacing the app of cask example-app" "Failed, exit status 1:" "==> brew uninstall wget" \
    "── Failed (1)"
  assert_rest_ran
}

# Takes what brew bundle's cask skip list held before the run, and fails
# unless each brew bundle it logged was given just that.
assert_bundle_skips_only() {
  local skips
  skips=$(grep '^HOMEBREW_BUNDLE_CASK_SKIP=' "$STUB_LOG")
  [[ -n $skips && $(sort -u <<<"$skips") == "HOMEBREW_BUNDLE_CASK_SKIP=$1" ]] || fail "skips: $skips"
}

# Prints the Brewfile the first brew bundle --force read.
forced_bundle_stdin() { awk '/^==> brew / { reading = ($0 == "==> brew bundle --force --file=-") && !done; done = done || reading; next } reading' "$STUB_BREW_STDIN"; }

# The cask's line with its options, and the cask_args line it needs, lifted out.
cask_lines=$'cask_args require_sha: true\ncask "example-app", args: { no_quarantine: true }, pin: true, postinstall: "touch done"'

test_takeover_adopts_through_the_casks_own_brewfile_line() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'"$cask_lines"$'\n'
  example_app 5.3 5.3.0
  export HOMEBREW_BUNDLE_CASK_SKIP=other
  run_tty r y -- "$harness" resolve
  assert_status 0
  [[ $(brew_bundle_stdin 1) == "$cask_lines" ]] || fail "take-over's bundle: $(brew_bundle_stdin 1)"
  assert_bundle_skips_only other
  assert_not_contains "$STUB_LOG" "brew install"
  assert_not_contains "$STUB_LOG" "--force"
}

test_takeover_replaces_through_the_casks_own_brewfile_line() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'"$cask_lines"$'\n'
  example_app 5.2.0 5.3.0
  export HOMEBREW_BUNDLE_CASK_SKIP=other
  run_tty r y -- "$harness" resolve
  assert_status 0
  [[ $(forced_bundle_stdin) == "$cask_lines" ]] || fail "take-over's bundle: $(forced_bundle_stdin)"
  assert_bundle_skips_only other
  assert_not_contains "$STUB_LOG" "brew install"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

test_takeover_of_a_line_it_cannot_lift_out_stops_before_the_go_ahead() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n%w[example-app].each { |c| cask c }\n'
  example_app 5.2.0 5.3.0
  run_tty r -- "$harness" resolve
  assert_status 1
  assert_order "$out" "These can't be installed or upgraded on their own:" \
    'Cask example-app needs to be installed — cask "example-app" is not on a line of its own in Brewfile, which it needs to be installed or upgraded alone' \
    "stopped: no changes made"
  assert_not_contains "$out" "Go ahead?"
  assert_not_installed
}

# Has Example App run for as many looks as $1 says.
running_for() {
  echo "$1" >"$sandbox/looks"
  # shellcheck disable=SC2016 # expanded when the stub runs
  printf '#!/bin/bash\nn=$(<"%s"); ((n > 0)) || exit 1\necho $((n - 1)) >"%s"\necho "1 /Applications/Example App.app/Contents/MacOS/x"\n' \
    "$sandbox/looks" "$sandbox/looks" >"$sandbox/bin/pgrep"
}

test_takeover_asks_to_quit_a_running_app_until_it_has() {
  listed_in shared
  example_app 5.2.0 5.3.0
  running_for 2
  run_tty u r y r r -- "$harness" resolve
  assert_status 0
  assert_order "$out" "Quit Example App to replace it." "Replace it now  r" "Skip for now  s" \
    "Quit Example App to replace it." "==> brew bundle --force, replacing the app of cask example-app"
  assert_rest_ran
}

test_takeover_skips_a_running_app() {
  listed_in shared
  example_app 5.2.0 5.3.0
  running_for 9
  run_tty u r y r s -- "$harness" resolve
  assert_status 0
  assert_not_installed
  assert_rest_ran
}

test_takeover_adopts_an_equal_version_without_asking() {
  listed_in shared
  example_app 5.3 5.3.0,1234
  run_tty s r y -- "$harness" resolve
  assert_status 0
  assert_not_contains "$out" "can't take over"
  assert_contains "$out" "==> brew bundle, adopting the app of cask example-app"
  [[ $(brew_bundle_stdin 1) == 'cask "example-app"' ]] || fail "take-over's bundle: $(brew_bundle_stdin 1)"
  assert_not_contains "$STUB_LOG" "--force"
  assert_not_contains "$STUB_LOG" "brew install"
  assert_not_contains "$out" "Warning:"
}

test_takeover_shows_the_caveats_of_the_cask_it_adopts() {
  listed_in shared
  example_app 5.3 5.3.0,1234
  export STUB_BREW_CAVEATS='example-app Restart your Mac.' STUB_BREW_BUNDLE_OUTPUT='Installing example-app'
  run_tty s r y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "==> brew bundle, adopting the app of cask example-app" "Caveats for example-app:" "  Restart your Mac."
}

# Takes the answers after the go-ahead, for an adoption Homebrew refuses with
# nothing else being adopted.
takeover_refused() {
  listed_in "${listed:-shared}"
  example_app 5.3.0 5.3.0
  STUB_BREW_INSTALL_FAILS="--adopt ${STUB_BREW_INSTALL_FAILS:-}"
  export STUB_BREW_INSTALL_FAILS
  local install=r
  [[ ${listed:-} != local ]] || install=o
  run_tty u "$install" y --after "it may be a different version." "$@" -- "$harness" resolve
  assert_order "$out" "Go ahead" "==> brew bundle, adopting the app of cask example-app" "Failed, exit status 1:" \
    "Homebrew can't take over your copy of Example App: it may be a different version." "Replace it with Homebrew's version  r"
  assert_rest_ran
}

test_takeover_refused_then_replaced() {
  takeover_refused r
  assert_status 0
  assert_order "$STUB_LOG" "brew bundle --file=-" "brew bundle --force --file=-"
  assert_not_contains "$STUB_LOG" "brew install"
}

test_takeover_refused_then_kept() {
  takeover_refused i
  assert_status 0
  assert_cask_ignored
  assert_contains "$out" "Written on this Mac only: $(record)"
  assert_not_contains "$STUB_LOG" "--force"
}

test_takeover_refused_then_kept_local() {
  listed=local takeover_refused i
  assert_status 0
  assert_not_contains "$(local_brewfile)" example-app
  assert_app_recorded
}

test_takeover_refused_then_skipped() {
  export STUB_BREW_CAVEATS='example-app Restart your Mac.'
  takeover_refused s
  assert_status 0
  assert_not_contains "$STUB_LOG" "--force"
  assert_not_contains "$STUB_LOG" "brew info --cask example-app"
  assert_not_contains "$out" "Restart your Mac."
}

test_takeover_adoption_that_fails_otherwise_asks_nothing_and_exits_1() {
  listed_in shared
  example_app 5.3.0 5.3.0
  export STUB_BREW_INSTALL_FAILS=--adopt STUB_BREW_INSTALL_ERROR='Download failed'
  run_tty u r y -- "$harness" resolve
  assert_status 1
  assert_order "$out" "==> brew bundle, adopting the app of cask example-app" "Error: Download failed" "── Failed (1)"
  assert_not_contains "$out" "can't take over"
  assert_rest_ran
}

# brew bundle's skip list names a tap's cask without its tap.
test_takeover_of_a_taps_cask() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "me/tap/example-app"\n'
  example_app 5.2.0 5.3.0
  export STUB_BREW_MISSING='Cask me/tap/example-app' STUB_BREW_CASK_APPS='me/tap/example-app Example App.app'
  STUB_BREW_CASK_VERSIONS='me/tap/example-app 5.3.0'
  export HOMEBREW_BUNDLE_CASK_SKIP=other
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "==> brew bundle --force, replacing the app of cask me/tap/example-app"
  assert_bundle_skips_only other
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

test_takeover_leaves_a_cask_that_updates_itself_to_brew_bundle() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example-app"\n'
  example_app 5.2.0 '5.3.0 auto_updates'
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_not_contains "$out" "can't"
  [[ $(brew_bundle_stdin 1) == 'cask "example-app"' ]] || fail "shared bundle: $(brew_bundle_stdin 1)"
  assert_not_installed
}

test_takeover_leaves_a_cask_installed_in_another_folder_to_brew_bundle() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask_args appdir: "~/Applications"\ncask "example-app"\n'
  example_app 5.2.0 5.3.0
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_BREW_STDIN" 'cask "example-app"'
  assert_not_contains "$out" "can't"
  assert_not_installed
}

# Takes where the cask is listed, its version as example_app has it, and the
# answers about it, its app being example-app@beta's.
takeover_provided() {
  listed_in "$1"
  example_app 5.3.0 "$2"
  STUB_BREW_CASK_APPS+=$'\n--installed=example-app@beta Example App.app'
  run_tty u "${@:3}" -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "example-app@beta already provides Example App, and Homebrew can't install example-app beside it."
  assert_not_contains "$out" "Replace it"
  assert_not_installed
  assert_rest_ran
  ! grep -qs '^app:' "$(record)" || fail "recorded: $(cat "$(record)")"
}

test_takeover_provided_ignore() {
  takeover_provided shared 5.3.0 i y
  assert_order "$out" "already provides" "Ignore on this Mac  i" "Remove from state  m" "Skip for now  s"
  assert_cask_ignored
}

test_takeover_provided_remove() {
  takeover_provided shared '5.4.0 auto_updates' m y y
  [[ $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "Brewfile: $(cat "$state/Brewfile")"
}

test_takeover_provided_skip() { takeover_provided shared 5.4.0 s y; }

test_takeover_provided_local() {
  takeover_provided local 5.4.0 l y
  assert_contains "$out" "Remove from Brewfile.local  l"
  assert_not_contains "$(local_brewfile)" example-app
}

test_takeover_provided_both() {
  takeover_provided both 5.4.0 i y
  assert_contains "$out" "Ignore on this Mac  i"
  assert_cask_ignored
  assert_not_contains "$(local_brewfile)" example-app
}

# Takes the answers. The shared cask's app is example-app@beta's, which no
# Brewfile lists and which is asked about first.
takeover_switch() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example-app"\n'
  example_app 5.3.0 5.4.0
  STUB_BREW_CASK_APPS+=$'\n--installed=example-app@beta Example App.app'
  export STUB_BREW_UNLISTED_CASKS=example-app@beta
  run_tty "$@" -- "$harness" resolve
}

takeover_switches() {
  takeover_switch "$1" r y
  assert_status 0
  assert_order "$out" "example-app@beta already provides Example App, and Homebrew can't install example-app beside it." \
    "Uninstall example-app@beta and install  r" "Ignore on this Mac  i" "Remove from state  m" "Skip for now  s" \
    "── Ready to apply" "Cask example-app needs to be installed. ⚠ uninstalls example-app@beta" "Changes applied."
  assert_order "$STUB_LOG" "brew fetch --cask example-app" "brew uninstall --cask example-app@beta" "brew bundle --file=-"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_CASK_SKIP"
  [[ $(grep -c "brew uninstall" "$STUB_LOG") == 1 ]] || fail "uninstalled twice: $(cat "$STUB_LOG")"
  [[ $(brew_bundle_stdin 1) == 'cask "example-app"' ]] || fail "shared bundle: $(brew_bundle_stdin 1)"
}
test_takeover_switches_casks_in_one_run() { takeover_switches u; }
test_takeover_switches_from_a_cask_skipped_before() { takeover_switches s; }

test_takeover_switch_skipped_keeps_the_old_cask() {
  takeover_switch s s
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$STUB_LOG" "brew uninstall"
  assert_not_contains "$STUB_LOG" "brew fetch"
}

test_takeover_switch_keeps_an_old_cask_kept_in_the_same_run() {
  takeover_switch l r y
  assert_status 1
  assert_contains "$out" "cask example-app@beta provides the same app, and a Brewfile lists it now"
  assert_contains "$(local_brewfile)" 'cask "example-app@beta"'
  assert_not_contains "$STUB_LOG" "brew uninstall"
  assert_not_contains "$STUB_LOG" "brew fetch"
}

# Takes the cask's version as example_app has it, its app being the App
# Store's and brew unable to list the installed casks.
takeover_store_app_owners_unknown() {
  listed_in shared
  example_app 5.3.0 "$1"
  mkdir "$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents/_MASReceipt"
  export STUB_BREW_INFO_INSTALLED_ERROR='no list'
  run_tty u s y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "example-app can't be installed: the App Store already provides Example App."
  assert_not_contains "$out" "To switch"
  assert_not_contains "$out" "Replace it"
  assert_not_installed
  assert_rest_ran
}
test_takeover_store_app_owners_unknown() { takeover_store_app_owners_unknown 5.4.0; }
test_takeover_store_app_owners_unknown_auto_updates() { takeover_store_app_owners_unknown '5.4.0 auto_updates'; }

# Takes the cask's version as example_app has it. Its app may be another
# cask's, since brew can't list the installed ones.
takeover_owners_unknown() {
  listed_in shared
  example_app 5.2.0 "$1"
  export STUB_BREW_INFO_INSTALLED_ERROR='no list'
  run_tty u s y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "example-app can't be installed yet: another cask may provide Example App, and Homebrew can't list the installed casks (Error: no list)."
  assert_not_contains "$out" "Replace it"
  assert_not_installed
  assert_rest_ran
}
test_takeover_owners_unknown() { takeover_owners_unknown 5.3.0; }
test_takeover_owners_unknown_auto_updates() { takeover_owners_unknown '5.3.0 auto_updates'; }

test_takeover_owners_unknown_and_the_cask_not_described() {
  listed_in shared
  example_app 5.2.0 5.3.0
  export STUB_BREW_INFO_ERROR='no info'
  run_tty u s y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "example-app can't be installed yet: Homebrew can't describe it or list the installed casks (Error: no info), so it could take over an app that another cask provides."
  assert_not_installed
  assert_rest_ran
}

test_takeover_owners_unknown_holds_back_no_cask_that_installs_elsewhere() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example-app", args: { appdir: "~/Applications" }\n'
  example_app 5.2.0 5.3.0
  export STUB_BREW_INFO_ERROR='no info'
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_not_contains "$out" "can't"
  [[ $(brew_bundle_stdin 1) == *'cask "example-app"'* ]] || fail "shared bundle: $(brew_bundle_stdin 1)"
}

test_takeover_goes_ahead_once_owners_are_known() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "example-app"\n'
  example_app 5.2.0 '5.3.0 auto_updates'
  STUB_BREW_INFO_INSTALLED_ERROR='no list' run_tty s -- "$harness" resolve
  assert_contains "$out" "can't be installed yet"
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_not_contains "$out" "can't"
  [[ $(brew_bundle_stdin 1) == 'cask "example-app"' ]] || fail "shared bundle: $(brew_bundle_stdin 1)"
}

test_takeover_is_asked_by_setup() {
  listed_in shared
  example_app 5.2.0 5.3.0
  run_tty s r y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "Homebrew can't take over your copy of Example App" "── Ready to apply"
  assert_contains "$out" "==> brew bundle --force, replacing the app of cask example-app"
}

# The rest of resolve runs, and once Homebrew can describe the cask it installs.
test_a_cask_homebrew_cannot_describe_is_held_back_beside_an_ignored_app() {
  # shellcheck source=/dev/null
  source "$root/tests/test_hand_apps.sh"
  hand_state $'brew "hello"\nbrew "tree"\ncask "unknown"\n'
  hand_app "Example App" com.example.app 1.0
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.app\tExample App\n' >"$(record)"
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "unknown can't be installed yet: Homebrew can't describe it, so it could take over an app this Mac ignores, such as Example App." \
    "Ignore on this Mac  i" "Remove from state  m" "Skip for now  s" "── Ready to apply"
  assert_contains "$STUB_LOG" "bundle brew tree"
  assert_contains "$STUB_LOG" "skips casks: unknown;"
  assert_not_contains "$STUB_LOG" "bundle cask unknown"
  run diff
  assert_status 2
  echo 'unknown|Other|1.0||x|com.example.other|' >>"$HOMEBREW_CASKS"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "bundle cask unknown"
  assert_diff_clean
}

test_a_cask_homebrew_cannot_describe_is_held_back_beside_an_app_ignored_in_the_same_run() {
  # shellcheck source=/dev/null
  source "$root/tests/test_hand_apps.sh"
  hand_state $'brew "hello"\nbrew "tree"\ncask "unknown"\n'
  hand_app "Example App" com.example.app 1.0
  run_tty r i y -- "$tool" resolve
  assert_status 0
  assert_app_recorded
  assert_contains "$out" "unknown was not installed: Homebrew can't describe it, so it could take over an app this Mac ignores, such as Example App."
  assert_contains "$STUB_LOG" "bundle brew tree"
  assert_contains "$STUB_LOG" "skips casks: example-app unknown;"
  assert_not_contains "$STUB_LOG" "bundle cask unknown"
}

# A removal from Brewfile.local records the app it leaves.
test_a_cask_homebrew_cannot_describe_is_held_back_beside_an_app_a_removal_leaves() {
  # shellcheck source=/dev/null
  source "$root/tests/test_hand_apps.sh"
  hand_state $'brew "hello"\ncask "unknown"\n'
  hand_app "Example App" com.example.app 1.0
  mkdir -p "$HOME/.config/macelium"
  echo 'cask "example-app"' >"$(local_brewfile)"
  run_tty r i y -- "$tool" resolve
  assert_status 0
  assert_app_recorded
  assert_contains "$out" "unknown was not installed: Homebrew can't describe it"
  assert_not_contains "$STUB_LOG" "bundle cask unknown"
}

# aaa, which Homebrew adopts first, is not listed as left to do.
test_takeover_refused_offers_no_removal_and_stops_when_the_ignore_cannot_be_recorded() {
  local run
  listed_in shared
  example_app 5.3.0 5.3.0
  printf 'cask "aaa"\n' >>"$state/Brewfile"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -qam aaa
  git -C "$state" push -q
  cp -R "$MACELIUM_HARNESS_APPLICATIONS/Example App.app" "$MACELIUM_HARNESS_APPLICATIONS/Aaa.app"
  sed -i '' 's/com.example.app/com.example.aaa/' "$MACELIUM_HARNESS_APPLICATIONS/Aaa.app/Contents/Info.plist"
  export STUB_BREW_MISSING=$'Cask aaa\nCask example-app'
  export STUB_BREW_CASK_APPS+=$'\naaa Aaa.app' STUB_BREW_CASK_VERSIONS+=$'\naaa 5.3.0'
  export STUB_BREW_INSTALL_FAILS=example-app
  touch "$(record)"
  chmod 400 "$(record)"
  for run in resolve "__bootstrap $state"; do
    : >"$STUB_LOG"
    # shellcheck disable=SC2086 # the command and its argument
    run_tty u r r y --after "it may be a different version." i -- "$harness" $run
    assert_status 1
    assert_order "$out" "it may be a different version." "Replace it with Homebrew's version  r" "Keep your copy, and ignore on this Mac  i" \
      "Skip for now  s" "stopped: couldn't write ~/.config/macelium/ignored" "permission denied" "── Not run (2)" \
      "brew: formula wget" "brew: Cask example-app needs to be installed" "Run \`macelium resolve\` again once that's fixed."
    assert_not_contains "$out" "Remove from"
    assert_contains "$out" "==> brew bundle, adopting the app of cask aaa"
    assert_not_contains "$out" "==> brew bundle, the state repo's Brewfile"
    assert_not_contains "$STUB_LOG" "--force"
    assert_not_contains "$STUB_LOG" "brew uninstall"
  done
}

# An immutable bundle refuses a change as App Management does.
test_takeover_without_app_management_skips_the_app_and_does_the_rest() {
  local run
  unset __CFBundleIdentifier
  listed_in shared
  example_app 5.2.0 5.3.0
  local contents="$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents"
  chflags uchg "$contents"
  trap 'chflags -R nouchg "$sandbox/Applications"; rm -rf "$sandbox"' EXIT
  for run in resolve "__bootstrap $state"; do
    : >"$STUB_LOG"
    # wget is installed again for the second run.
    rm -f "$STUB_LOG".uninstalled*
    # shellcheck disable=SC2086 # the command and its argument
    run_tty u r --after "Skip these apps for now" c s y -- "$harness" $run
    assert_status 0
    assert_order "$out" "macOS won't let your terminal app change these apps, so Homebrew can't take them over:" "  Example App" \
      "Allow your terminal app in System Settings → Privacy & Security → App Management." "Check again  c" "Skip these apps for now  s" \
      "── Ready to apply" "Skip for now" "Cask example-app" "Go ahead?"
    assert_not_installed
    assert_contains "$STUB_LOG" "brew uninstall wget"
  done
}
