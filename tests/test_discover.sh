# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# App Store apps and VS Code extensions: those no Brewfile lists, which diff
# reports and resolve adds or uninstalls, and those a Brewfile lists
# and this Mac lacks.

local_brewfile() { echo "$HOME/.config/macelium/Brewfile.local"; }

# Takes an app's name, its App Store ID and its bundle ID, and puts it in the
# sandbox's applications folder, as the App Store installs one.
store_app() {
  local contents="$MACELIUM_HARNESS_APPLICATIONS/$1.app/Contents"
  mkdir -p "$contents/_MASReceipt"
  printf '%s' "$2" >"$contents/adam-id"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>%s</string></dict></plist>\n' "$3" \
    >"$contents/Info.plist"
}

# The PATH of macelium's background service on Apple silicon, after the
# stubs.
service_path() {
  export PATH=$sandbox/bin:/opt/homebrew/bin:/opt/homebrew/sbin:/usr/bin:/bin:/usr/sbin:/sbin
}

# A PATH without Homebrew's directories, where a developer's mas would be.
no_mas() {
  export PATH=$sandbox/bin:/usr/bin:/bin:/usr/sbin:/sbin
}

# A state repo that lists no App Store app and no extension, and a Mac with
# one of each.
one_of_each() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  store_app "Example App" 1234567 com.example.app
  export STUB_BREW_EXTENSIONS=me.extension
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

test_diff_reports_an_unlisted_store_app_and_extension_as_the_service_does() {
  one_of_each
  run diff
  assert_status 2
  assert_order "$out" "── Homebrew ─" "App Store app Example App" "VS Code extension me.extension"
  service_path
  run_due_check
  assert_status 2
  assert_contains "$STUB_LOG" "2 Homebrew items differ."$'\nRun'
}

test_diff_reports_no_listed_ignored_or_apple_app_or_extension() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'mas "Renamed", id: 1234567\nmas "Kept Off", id: 22\nvscode "Me.Extension"\nvscode "me.ignored"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'mas "Local", id: 33\nvscode "me.local"\n' >"$(local_brewfile)"
  printf 'mas:Kept Off\nvscode:me.ignored\n' >"$HOME/.config/macelium/ignored"
  store_app "Example App" 1234567 com.example.app
  store_app "Kept Off" 22 com.example.off
  store_app "Local" 33 com.example.local
  store_app "GarageBand" 682658836 com.apple.garageband10
  store_app "iMovie" 408981434 com.apple.iMovieApp
  store_app "Keynote" 409183694 com.apple.iWork.Keynote
  store_app "Numbers" 409203825 com.apple.iWork.Numbers
  store_app "Pages" 409201541 com.apple.iWork.Pages
  store_app "New Keynote" 361285480 com.apple.Keynote
  store_app "New Numbers" 361304891 com.apple.Numbers
  store_app "New Pages" 361309726 com.apple.Pages
  # One whose ID mdls does not give.
  store_app "No ID" "(null)" com.example.none
  export STUB_BREW_EXTENSIONS=$'me.extension\nme.ignored\nme.local'
  run diff
  assert_status 0
  # brew bundle check reads neither ignored entry, so it reports neither
  # missing.
  assert_not_contains <(awk '/^==> brew / { reading = ($0 ~ /bundle check/); next } reading' "$STUB_BREW_STDIN") "Kept Off"
  assert_not_contains <(awk '/^==> brew / { reading = ($0 ~ /bundle check/); next } reading' "$STUB_BREW_STDIN") "me.ignored"
  run config ignored
  [[ $(cat "$out") == $'App Store app Kept Off\nVS Code extension me.ignored' ]] || fail "config ignored"
}

test_diff_warns_when_brew_cannot_list_the_extensions() {
  one_of_each
  export STUB_BREW_EXTENSIONS_FAIL=1
  run diff
  assert_status 2
  assert_contains "$out" "App Store app Example App"
  cat "$err" >>"$out"
  assert_contains "$out" "could not check for VS Code extensions no Brewfile lists: \`brew bundle dump --vscode\` exited 1"
}

test_resolve_offers_to_uninstall_only_the_extension() {
  one_of_each
  run_tty e uju y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Add both to state  m" "Keep both on this machine only  l" "❯ VS Code extension me.extension   uninstall" "✔ 1 add · 1 uninstall" "── Ready to apply"
  assert_not_contains "$out" "Ignore"
  assert_contains "$STUB_LOG" "code --uninstall-extension me.extension"
}

test_resolve_uninstalls_an_extension_before_the_cask_of_its_editor() {
  one_of_each
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  export STUB_BREW_UNLISTED_CASKS=visual-studio-code
  run_tty e uju y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" "code --uninstall-extension me.extension" "brew uninstall --cask visual-studio-code"
}

test_resolve_passes_over_an_extension_its_pack_took_with_it() {
  one_of_each
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  export STUB_BREW_EXTENSIONS=$'me.a-pack\nme.member' STUB_CODE_PACK=me.a-pack
  run_tty e uju y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "code --uninstall-extension me.a-pack"
  assert_not_contains "$STUB_LOG" "code --uninstall-extension me.member"
  assert_not_contains "$out" "Warning:"
}

test_resolve_goes_on_past_an_extension_that_will_not_uninstall() {
  one_of_each
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  export STUB_CODE_FAILS=1 STUB_BREW_UNLISTED=jq
  run_tty e uju y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "── Failed (1)"
  assert_order "$STUB_LOG" "code --uninstall-extension me.extension" "brew uninstall jq"
  assert_contains "$out" "VS Code extension me.extension was not uninstalled, so the next diff shows it again"
}

# An editor brew bundle installs in the same run may come first on the list
# of editors, and would not have the extension.
test_resolve_uninstalls_an_extension_with_the_editor_it_was_listed_from() {
  one_of_each
  no_mas
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  sed 's/echo "code /echo "cursor /' "$sandbox/bin/code" >"$sandbox/bin/cursor"
  chmod +x "$sandbox/bin/cursor"
  mv "$sandbox/bin/code" "$sandbox/new-code"
  # The stub's brew bundle runs it from here on.
  sed -i '' "s|^echo \"brew |[[ \"\$*\" != \"bundle --file=-\" ]] \|\| cp \"$sandbox/new-code\" \"$sandbox/bin/code\"; &|" "$sandbox/bin/brew"
  # Something to install, so that brew bundle runs.
  export STUB_BREW_MISSING='Formula hello'
  run_tty u r y -- "$tool" resolve
  assert_status 0
  [[ -x $sandbox/bin/code ]] || fail "brew bundle put no code on PATH"
  assert_contains "$STUB_LOG" "cursor --uninstall-extension me.extension"
  assert_not_contains "$STUB_LOG" "code --uninstall-extension"
}

test_diff_reports_no_store_app_an_installed_cask_or_the_record_of_ignored_apps_has() {
  one_of_each
  unset STUB_BREW_EXTENSIONS
  export STUB_BREW_CASK_APPS='--installed Example App.app'
  run diff
  assert_status 0
  unset STUB_BREW_CASK_APPS
  run diff
  assert_status 2
  # As removing a cask's line records it.
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.app\tExample App\n' >"$HOME/.config/macelium/ignored"
  run diff
  assert_status 0
}

test_adding_to_all_macs_lists_mas_and_installs_it_once_published() {
  one_of_each
  no_mas
  run_tty m y n -- "$tool" resolve
  assert_status 1
  assert_not_contains "$STUB_LOG" "brew install mas"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$state/Brewfile") == $'brew "hello"\nbrew "mas"\nmas "Example App", id: 1234567\nvscode "me.extension"' ]] ||
    fail "Brewfile: $(cat "$state/Brewfile")"
  assert_contains "$STUB_LOG" "brew install mas"
  run diff
  assert_status 0
}

test_adding_to_this_mac_lists_mas_there_unless_a_brewfile_does() {
  one_of_each
  no_mas
  run_tty e ljs y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_brewfile)") == $'brew "mas"\nmas "Example App", id: 1234567' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  assert_contains "$STUB_LOG" "brew install mas"
  # With mas installed and listed, the next app adds only its own line.
  : >"$STUB_LOG"
  store_app "Second" 222 com.example.second
  run_tty e ljl y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_brewfile)") == $'brew "mas"\nmas "Example App", id: 1234567\nmas "Second", id: 222\nvscode "me.extension"' ]] ||
    fail "Brewfile.local: $(cat "$(local_brewfile)")"
  assert_not_contains "$STUB_LOG" "brew install mas"
  [[ $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "Brewfile: $(cat "$state/Brewfile")"
}

test_adding_an_app_goes_on_and_exits_1_when_mas_cannot_be_installed() {
  one_of_each
  no_mas
  export STUB_BREW_INSTALL_FAILS=mas
  run_tty e ljs y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "==> brew install mas" "── Failed (1)"
  assert_not_contains "$out" "==> brew bundle"
  assert_contains "$out" "without mas, the next diff reports the App Store apps as missing"
}

# Takes the answers for a missing app and a missing extension, listed in the
# shared Brewfile, or in Brewfile.local with $where set to local.
resolve_missing() {
  local entries=$'mas "Example App", id: 1234567\nvscode "Me.Extension"\n'
  if [[ ${where:-} == local ]]; then
    make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
    mkdir -p "$HOME/.config/macelium"
    printf '%s' "$entries" >"$(local_brewfile)"
  else
    make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'"$entries"
  fi
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  export STUB_BREW_MISSING=$'App Example App\nVSCode Extension Me.Extension'
  run_tty "$@" -- "$tool" resolve
  assert_status 0
}

test_a_missing_app_and_extension_are_recorded_as_ignored() {
  resolve_missing e iji y
  assert_order "$out" "Install both  r" "Ignore both on this machine  i" "✔ 2 ignore" "── Ready to apply" "Ignore on this machine"
  [[ $(cat "$HOME/.config/macelium/ignored") == $'mas:Example App\tApp Store app Example App\nvscode:Me.Extension\tVS Code extension Me.Extension' ]] ||
    fail "ignored: $(cat "$HOME/.config/macelium/ignored")"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

test_a_missing_app_and_extension_are_removed_from_the_state_repo() {
  resolve_missing e mjm y y
  [[ $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "Brewfile: $(cat "$state/Brewfile")"
  assert_not_contains "$STUB_LOG" "brew install mas"
}

test_a_missing_app_and_extension_are_removed_from_brewfile_local() {
  where=local resolve_missing l l y
  assert_order "$out" "Remove from Brewfile.local  l" "Remove from Brewfile.local  l"
  [[ ! -s $(local_brewfile) ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
}

test_a_missing_app_is_restored_and_a_skipped_extension_left_out() {
  resolve_missing e rjs y
  [[ $(brew_bundle_stdin 1) == 'mas "Example App", id: 1234567' ]] || fail "brew bundle read: $(brew_bundle_stdin 1)"
}

