# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# App Store apps and VS Code extensions: those no Brewfile lists, which plan
# reports and apply adds, ignores or uninstalls, and those a Brewfile lists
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

test_plan_reports_an_unlisted_store_app_and_extension_as_the_service_does() {
  one_of_each
  run plan
  assert_status 2
  assert_order "$out" "── Homebrew (2)" "App Store app Example App" "VS Code extension me.extension"
  service_path
  run_due_notify
  assert_status 2
  assert_contains "$STUB_LOG" "2 Homebrew items differ. Run"
}

test_plan_reports_no_listed_excluded_or_apple_app_or_extension() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'mas "Renamed", id: 1234567\nmas "Kept Off", id: 22\nvscode "Me.Extension"\nvscode "me.excluded"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'mas "Local", id: 33\nvscode "me.local"\n' >"$(local_brewfile)"
  printf 'mas "Kept Off"\nvscode "me.excluded"\n' >"$HOME/.config/macelium/Brewfile.exclude"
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
  export STUB_BREW_EXTENSIONS=$'me.extension\nme.excluded\nme.local'
  run plan
  assert_status 0
  # brew bundle check reads neither excluded entry, so it reports neither
  # missing.
  assert_not_contains <(awk '/^==> brew / { reading = ($0 ~ /bundle check/); next } reading' "$STUB_BREW_STDIN") "Kept Off"
  assert_not_contains <(awk '/^==> brew / { reading = ($0 ~ /bundle check/); next } reading' "$STUB_BREW_STDIN") "me.excluded"
  run config ignored
  [[ $(cat "$out") == $'App Store app Kept Off\nVS Code extension me.excluded' ]] || fail "config ignored"
}

test_plan_warns_when_brew_cannot_list_the_extensions() {
  one_of_each
  export STUB_BREW_EXTENSIONS_FAIL=1
  run plan
  assert_status 2
  assert_contains "$out" "App Store app Example App"
  cat "$err" >>"$out"
  assert_contains "$out" "could not check for VS Code extensions no Brewfile lists: \`brew bundle dump --vscode\` exited 1"
}

test_apply_offers_to_uninstall_only_the_extension() {
  one_of_each
  run_tty e s r y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Add all 2 Homebrew items to state  m" "Ignore all 2 Homebrew items on this Mac  i" \
    "1 of 2 · Homebrew" "App Store app Example App" "Add this app to state  m" "Add this app to Brewfile.local (this Mac only)  l" \
    "Ignore this app on this Mac  i" "Skip for now  s" \
    "2 of 2 · Homebrew" "VS Code extension me.extension" "Update this Mac from state (removes it)  r" "Add this extension to state  m" \
    "Add this extension to Brewfile.local (this Mac only)  l" "Ignore this extension on this Mac  i" "Skip for now  s" "── Ready to apply"
  [[ $(grep -c "(removes it)  r" <(sed '/── Ready/,$d' "$out" | sed -n '/1 of 2/,/2 of 2/p')) == 0 ]] || fail "the app offers uninstalling"
  assert_contains "$STUB_LOG" "code --uninstall-extension me.extension"
}

test_apply_uninstalls_an_extension_before_the_cask_of_its_editor() {
  one_of_each
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  export STUB_BREW_UNLISTED_CASKS=visual-studio-code
  run_tty e r r y -- "$tool" apply
  assert_status 0
  assert_order "$STUB_LOG" "code --uninstall-extension me.extension" "brew uninstall --cask visual-studio-code"
}

test_apply_passes_over_an_extension_its_pack_took_with_it() {
  one_of_each
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  export STUB_BREW_EXTENSIONS=$'me.a-pack\nme.member' STUB_CODE_PACK=me.a-pack
  run_tty e r r y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "code --uninstall-extension me.a-pack"
  assert_not_contains "$STUB_LOG" "code --uninstall-extension me.member"
  assert_not_contains "$out" "Warning:"
}

test_apply_goes_on_past_an_extension_that_will_not_uninstall() {
  one_of_each
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  export STUB_CODE_FAILS=1 STUB_BREW_UNLISTED=jq
  run_tty e r r y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "Apply finished with 1 failed"
  assert_order "$STUB_LOG" "code --uninstall-extension me.extension" "brew uninstall jq"
  assert_contains "$out" "VS Code extension me.extension was not uninstalled, so the next plan shows it again"
}

# An editor brew bundle installs in the same run may come first on the list
# of editors, and would not have the extension.
test_apply_uninstalls_an_extension_with_the_editor_it_was_listed_from() {
  one_of_each
  no_mas
  rm -r "$MACELIUM_HARNESS_APPLICATIONS"
  sed 's/echo "code /echo "cursor /' "$sandbox/bin/code" >"$sandbox/bin/cursor"
  chmod +x "$sandbox/bin/cursor"
  mv "$sandbox/bin/code" "$sandbox/new-code"
  # The stub's brew bundle runs it from here on.
  sed -i '' "s|^echo \"brew |[[ \"\$*\" != \"bundle --file=-\" ]] \|\| cp \"$sandbox/new-code\" \"$sandbox/bin/code\"; &|" "$sandbox/bin/brew"
  run_tty e r y -- "$tool" apply
  assert_status 0
  [[ -x $sandbox/bin/code ]] || fail "brew bundle put no code on PATH"
  assert_contains "$STUB_LOG" "cursor --uninstall-extension me.extension"
  assert_not_contains "$STUB_LOG" "code --uninstall-extension"
}

test_plan_reports_no_store_app_an_installed_cask_or_the_record_of_ignored_apps_has() {
  one_of_each
  unset STUB_BREW_EXTENSIONS
  export STUB_BREW_CASK_APPS='--installed Example App.app'
  run plan
  assert_status 0
  unset STUB_BREW_CASK_APPS
  run plan
  assert_status 2
  # As removing a cask's line records it.
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.app\tExample App\n' >"$HOME/.config/macelium/ignored"
  run plan
  assert_status 0
}

test_adding_to_all_macs_lists_mas_and_installs_it_once_published() {
  one_of_each
  no_mas
  run_tty m y n -- "$tool" apply
  assert_status 1
  assert_not_contains "$STUB_LOG" "brew install mas"
  run_tty m y y -- "$tool" apply
  assert_status 0
  [[ $(cat "$state/Brewfile") == $'brew "hello"\nbrew "mas"\nmas "Example App", id: 1234567\nvscode "me.extension"' ]] ||
    fail "Brewfile: $(cat "$state/Brewfile")"
  assert_contains "$STUB_LOG" "brew install mas"
  run plan
  assert_status 0
}

test_adding_to_this_mac_lists_mas_there_unless_a_brewfile_does() {
  one_of_each
  no_mas
  run_tty e l s y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(local_brewfile)") == $'brew "mas"\nmas "Example App", id: 1234567' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  assert_contains "$STUB_LOG" "brew install mas"
  # With mas installed and listed, the next app adds only its own line.
  : >"$STUB_LOG"
  store_app "Second" 222 com.example.second
  run_tty e l l y -- "$tool" apply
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
  run_tty e l s y -- "$tool" apply
  assert_status 1
  assert_order "$out" "==> brew install mas" "==> brew bundle, the state repo's Brewfile" "==> mise install" "Apply finished with 1 failed"
  assert_contains "$out" "brew install mas failed, so the next plan reports the App Store apps as missing"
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
  run_tty "$@" -- "$tool" apply
  assert_status 0
}

test_a_missing_app_and_extension_are_ignored_in_brewfile_exclude() {
  resolve_missing e i i y
  assert_order "$out" "Update this Mac from state  r" "Remove this app from state  m" "Ignore this app on this Mac  i" "Skip for now  s" \
    "Remove this extension from state  m" "Ignore this extension on this Mac  i" "── Ready to apply" "Ignore on this Mac"
  [[ $(cat "$HOME/.config/macelium/Brewfile.exclude") == $'mas "Example App"\nvscode "Me.Extension"' ]] ||
    fail "Brewfile.exclude: $(cat "$HOME/.config/macelium/Brewfile.exclude")"
  [[ $(brew_bundle_stdin 1) == 'brew "hello"' ]] || fail "brew bundle read: $(brew_bundle_stdin 1)"
}

test_a_missing_app_and_extension_are_removed_from_the_state_repo() {
  resolve_missing e m m y y
  [[ $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "Brewfile: $(cat "$state/Brewfile")"
  assert_not_contains "$STUB_LOG" "brew install mas"
}

test_a_missing_app_and_extension_are_removed_from_brewfile_local() {
  where=local resolve_missing e l l y
  assert_order "$out" "Remove this app from Brewfile.local  l" "Remove this extension from Brewfile.local  l"
  [[ ! -s $(local_brewfile) ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
}

test_a_missing_app_is_restored_and_a_skipped_extension_left_out() {
  resolve_missing e r s y
  [[ $(brew_bundle_stdin 1) == $'brew "hello"\nmas "Example App", id: 1234567' ]] || fail "brew bundle read: $(brew_bundle_stdin 1)"
}

test_installing_everything_does_not_ask_about_an_unlisted_app_or_extension() {
  one_of_each
  export STUB_BREW_MISSING='Formula hello'
  run_tty --after "How do you want to set up this Mac?" i y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "── Ready to apply" "Formula hello needs to be installed." "Skip for now" "App Store app Example App" \
    "VS Code extension me.extension" "Go ahead?" "Setup complete"
  assert_not_contains "$out" " of 2 · "
  assert_not_contains "$STUB_LOG" "uninstall"
}

# A3 of https://github.com/dbaggott/macelium/issues/141.
test_an_ignored_extension_unchecked_in_config_ignored_is_reported_again() {
  one_of_each
  run_tty i y -- "$tool" apply
  assert_status 0
  [[ $(cat "$HOME/.config/macelium/ignored") == $'app:com.example.app\tExample App\nvscode:me.extension\tme.extension' ]] ||
    fail "ignored: $(cat "$HOME/.config/macelium/ignored")"
  run plan
  assert_status 0
  run_tty "$up " -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: me.extension. Run \`macelium apply\`."
  run plan
  assert_status 2
  assert_contains "$out" "VS Code extension me.extension"
  assert_not_contains "$out" "Example App"
}
