# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# Apps installed by hand that Homebrew has a cask for, with a Homebrew that
# keeps state (tests/fixtures/homebrew), and the project's end-to-end tests,
# from setup on one Mac to setup on a second.

local_brewfile() { echo "$HOME/.config/macelium/Brewfile.local"; }
record() { echo "$HOME/.config/macelium/ignored"; }
assert_cask_ignored() { [[ $(cat "$(record)") == $'cask:example-app\tcask example-app' ]] || fail "ignored: $(cat "$(record)" 2>&1)"; }

# Puts the Homebrew with state in place of the stub, with Homebrew's casks,
# and the cask list that curl gives of them.
use_homebrew() {
  cp "$root/tests/fixtures/homebrew" "$sandbox/bin/brew"
  # A developer's mas and editors would be found past the sandbox's.
  export PATH=$sandbox/bin:/usr/bin:/bin:/usr/sbin:/sbin
  export HOMEBREW_MAC=$sandbox/homebrew HOMEBREW_CASKS=$sandbox/casks STUB_CASK_LIST=$sandbox/cask.json
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  unset HOMEBREW_REFUSES
  mkdir -p "$HOMEBREW_MAC"
  casks 'example-app|Example App|2.0||An example|com.example.app|' \
    'example-app@beta|Example App|3.0||An example|com.example.app|' \
    'second|Second|1.0||Another example|com.example.second|' \
    'updates|Updates|9.0|auto|It updates itself|com.example.updates|'
}

# Takes Homebrew's casks, as tests/fixtures/homebrew reads them.
casks() {
  printf '%s\n' "$@" >"$HOMEBREW_CASKS"
  awk -F '|' '{ printf "%s{\"token\": \"%s\", \"artifacts\": [{\"app\": [\"%s.app\"], \"target\": \"/Applications/%s.app\"}]}", (NR > 1 ? "," : "["), $1, $2, $2 } END { print "]" }' \
    "$HOMEBREW_CASKS" >"$STUB_CASK_LIST"
}

# Takes an app's name, bundle ID and version, and puts it in the applications
# folder, as by hand.
hand_app() {
  local contents="$MACELIUM_HARNESS_APPLICATIONS/$1.app/Contents"
  mkdir -p "$contents"
  printf '<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>%s</string><key>CFBundleShortVersionString</key><string>%s</string></dict></plist>\n' \
    "$2" "$3" >"$contents/Info.plist"
}

# Takes an app's name, bundle ID and App Store ID, and puts it there as the
# App Store does.
store_app() {
  hand_app "$1" "$2" 1.0
  mkdir -p "$MACELIUM_HARNESS_APPLICATIONS/$1.app/Contents/_MASReceipt"
  printf '%s' "$3" >"$MACELIUM_HARNESS_APPLICATIONS/$1.app/Contents/adam-id"
}

# Takes the Brewfile, and makes a state repo with it, on a Mac with that
# Homebrew.
hand_state() {
  use_homebrew
  make_state macelium.conf $'contract 1\n' Brewfile "$1"
  echo hello >"$HOMEBREW_MAC/formulae"
}

# Fails the test unless the next plan finds nothing.
assert_plan_clean() {
  run plan
  assert_status 0
}

requests() { grep -c '^curl ' "$STUB_LOG"; }

test_hand_apps_are_reported_and_asked_about_as_a_group_of_their_own() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  run plan
  assert_status 2
  assert_order "$out" "── Homebrew ─" "1.   app Example App (cask example-app)" "0 to change, 0 to upgrade, 1 undecided."
  run_tty e us -- "$tool" apply
  assert_status 0
  assert_order "$out" "Apps you installed yourself (1)" "app Example App (cask example-app)" "Add it to state, and let Homebrew manage it  m" \
    "Let Homebrew manage it, on this Mac only  l" "Ignore it on this Mac  i" "Decide each  e" "Skip for now  s" "m add · l this Mac only · i ignore · s skip"
  assert_not_contains "$out" "ninstall"
  run_due_notify
  assert_status 2
  assert_contains "$STUB_LOG" "1 Homebrew item differs."
}

test_hand_apps_leaves_out_what_is_no_hand_installed_app_homebrew_can_install() {
  hand_state $'brew "hello"\ncask "ignored"\n%w[looped].each { |c| cask c }\n'
  mkdir -p "$HOME/.config/macelium"
  casks 'apple|Apple|1.0||x|x|' 'store|Store|1.0||x|x|' 'installed|Installed|1.0||x|x|' 'ignored|Ignored|1.0||x|x|' \
    'looped|Looped|1.0||x|x|' 'disabled|Disabled|1.0||x|x|"disabled": true' 'deprecated|Deprecated|1.0||x|x|"deprecated": true' \
    'newer|Newer|1.0||x|x|"depends_on": {"macos": {">=": ["99"]}}' 'arch|Arch|1.0||x|x|"depends_on": {"arch": [{"type": "vax"}]}' \
    'conflicts|Conflicts|1.0||x|x|"conflicts_with": {"cask": ["installed"]}'
  echo installed >"$HOMEBREW_MAC/casks"
  printf 'cask "installed"\n' >"$(local_brewfile)"
  hand_app Apple com.apple.example 1.0
  hand_app "No Cask" com.example.none 1.0
  local name
  for name in Installed Ignored Looped Disabled Deprecated Newer Arch Conflicts; do hand_app "$name" "com.example.$name" 1.0; done
  store_app Store com.example.store 77
  printf 'app:com.example.store\tStore\ncask:ignored\n' >"$(record)"
  assert_plan_clean
}

# 150-D1 of https://github.com/dbaggott/macelium/issues/141.
test_hand_apps_leaves_out_what_it_cannot_take_over_or_ignore() {
  hand_state $'brew "hello"\n'
  # The list has a cask this Homebrew does not know yet.
  sed -i '' 's/^\[/[{"token": "unknown", "artifacts": [{"app": ["Unknown.app"]}]},/' "$STUB_CASK_LIST"
  hand_app Unknown com.example.unknown 1.0
  mkdir -p "$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents"
  printf '<plist version="1.0"><dict/></plist>\n' >"$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents/Info.plist"
  assert_plan_clean
  # Another app is still found.
  hand_app Second com.example.second 1.0
  run plan
  assert_status 2
  assert_contains "$out" "── Homebrew ─"
  # Not when casks install apps elsewhere, or with the installed casks unknown.
  mkdir -p "$HOME/.config/macelium"
  echo 'cask_args appdir: "~/Applications"' >"$(local_brewfile)"
  assert_plan_clean
  rm "$(local_brewfile)"
  # A cask Homebrew has no definition of fails brew info --installed.
  printf 'cask "gone"\n' >"$(local_brewfile)"
  echo gone >"$HOMEBREW_MAC/casks"
  assert_plan_clean
}

test_hand_apps_a_store_app_of_the_same_name_is_not_the_one_listed() {
  hand_state $'brew "hello"\nmas "Example App", id: 99\n'
  store_app "Example App" com.example.app 1234
  run plan
  assert_status 2
  assert_contains "$out" "1.   App Example App"
  assert_not_contains "$out" "(asked on its own)"
  assert_contains "$out" "1 to change"
}

test_hand_apps_added_to_all_macs_are_taken_over_once_published() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app Updates com.example.updates 1.0
  run_tty m y n -- "$tool" apply
  assert_status 1
  assert_not_contains "$STUB_LOG" "brew install"
  run_tty m y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Add both to state, and let Homebrew manage them  m" "Let Homebrew manage both, on this Mac only  l" "Ignore both on this Mac  i" "Add to state" \
    "==> brew install --cask --adopt example-app" "==> brew install --cask --adopt updates" "Apply complete"
  [[ $(git -C "$sandbox/state.git" show HEAD:Brewfile) == $'brew "hello"\ncask "example-app"\ncask "updates"' ]] || fail "not published"
  assert_plan_clean
}

test_hand_apps_added_to_this_mac_are_taken_over_and_stay_out_of_the_state_repo() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  run_tty e l '' y -- "$tool" apply
  assert_status 0
  assert_order "$STUB_LOG" "skips casks: example-app" "brew install --cask --adopt example-app"
  [[ $(cat "$(local_brewfile)") == 'cask "example-app"' && $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "listed elsewhere"
  assert_plan_clean
}

test_hand_apps_that_homebrew_refuses_after_all_are_asked_about_and_kept() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  export HOMEBREW_REFUSES=--adopt
  run_tty m y y --after "it may be a different version." i -- "$tool" apply
  assert_status 0
  assert_order "$out" "==> Pushing" "Homebrew can't take over your copy of Example App: it may be a different version." "Replace it with Homebrew's version  r"
  assert_not_contains "$out" "Remove this app"
  assert_cask_ignored
  assert_plan_clean
}

# An app of another version, beside one that bulk choices cover.

different_version() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 1.0
  hand_app Second com.example.second 1.0
}

test_hand_apps_of_another_version_are_in_no_bulk_choice_and_ask_whether_to_replace() {
  different_version
  run_tty m m r y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Apps you installed yourself (1)" "Add it to state, and let Homebrew manage it  m" "app Example App (cask example-app) (asked on its own)" \
    "Add this app to state, and let Homebrew manage it  m" "you have 1.0, Homebrew has 2.0." "Replace it with Homebrew's 2.0  r" \
    "Keep your copy, and ignore this app on this Mac  i" "Skip for now  s" "── Ready to apply" "Add to state" "app Example App" "Replace with Homebrew's version" "app Example App"
  assert_not_contains "$out" "Ignore all"
  assert_not_contains "$out" "Remove this app"
  assert_contains "$STUB_LOG" "brew install --cask --force example-app"
  assert_plan_clean
}

test_hand_apps_kept_after_adding_to_all_macs_are_ignored_once_published() {
  different_version
  run_tty m m i y n -- "$tool" apply
  assert_status 1
  [[ ! -e $(record) && $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "ignored with nothing published"
  run plan
  assert_status 2
  run_tty m m i y y -- "$tool" apply
  assert_status 0
  assert_cask_ignored
  assert_contains "$state/Brewfile" 'cask "example-app"'
  assert_not_contains "$STUB_LOG" "--force"
  assert_plan_clean
}

test_hand_apps_kept_after_adding_to_this_mac_are_ignored() {
  different_version
  run_tty s l i y -- "$tool" apply
  assert_status 0
  assert_not_contains "$(local_brewfile)" example-app
  [[ $(cat "$(record)") == $'app:com.example.app\tExample App' ]] || fail "not ignored"
}

test_hand_apps_skipped_at_the_question_about_their_version_are_left_undecided() {
  different_version
  run_tty s l s -- "$tool" apply
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$STUB_LOG" "brew install"
  [[ ! -e $HOME/.config/macelium/Brewfile.local ]] || fail "it was listed"
  run plan
  assert_status 2
  assert_contains "$out" "app Example App (cask example-app)"
}

test_hand_apps_stay_ignored_when_the_cask_is_renamed_or_the_app_comes_from_the_store() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  run_tty e i '' y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(record)") == $'app:com.example.app\tExample App' ]] || fail "ignored: $(cat "$(record)")"
  casks 'renamed|Example App|2.0||An example|com.example.app|'
  rm "$HOME/.local/state/macelium/casks.json"
  assert_plan_clean
  store_app "Example App" com.example.app 1234
  assert_plan_clean
}

# A3 of https://github.com/dbaggott/macelium/issues/141.
test_hand_apps_ignored_then_unchecked_in_config_ignored_are_reported_again() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app Second com.example.second 1.0
  store_app "From Store" com.example.store 1234
  echo me.extension >"$HOMEBREW_MAC/extensions"
  run_tty l i y -- "$tool" apply
  assert_status 0
  assert_order "$out" "On this Mac, not in state (2)" "✔ Keep both on this Mac only" "Apps you installed yourself (2)" "✔ Ignore both on this Mac"
  [[ $(sort "$(record)") == $'app:com.example.app\tExample App\napp:com.example.second\tSecond' ]] || fail "ignored: $(cat "$(record)")"
  assert_plan_clean
  run_tty " " -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: app Example App. Run \`macelium apply\`."
  run plan
  assert_status 2
  assert_contains "$out" "app Example App (cask example-app)"
  assert_not_contains "$out" "cask second"
}

# Homebrew's cask list.

test_hand_apps_offline_with_no_copy_of_the_list_reports_nothing() {
  hand_state $'brew "hello"\n'
  unset STUB_CASK_LIST
  hand_app "Example App" com.example.app 2.0
  assert_plan_clean
  run_due_notify
  assert_status 0
  assert_not_contains "$STUB_LOG" "osascript"
  [[ $(requests) == 1 ]] || fail "$(requests) requests in the hour after one failed"
  cat "$err" >>"$out"
  assert_not_contains "$out" "Warning"
  sed -i '' 's/"failed":"20[0-9][0-9]/"failed":"2001/' "$HOME/.local/state/macelium/casks.json"
  run plan
  [[ $(requests) == 2 ]] || fail "$(requests) requests after the hour"
}

test_hand_apps_offline_with_an_old_copy_of_the_list_uses_it() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app "No Cask" com.example.none 1.0
  run plan
  assert_status 2
  sed -i '' 's/"checked":"20[0-9][0-9]/"checked":"2001/' "$HOME/.local/state/macelium/casks.json"
  unset STUB_CASK_LIST
  run plan
  assert_status 2
  assert_contains "$out" "app Example App (cask example-app)"
  [[ $(requests) == 2 ]] || fail "$(requests) requests"
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.app\tExample App\n' >"$(record)"
  run_due_notify
  assert_status 0
  assert_not_contains "$STUB_LOG" "osascript"
}

test_hand_apps_fetch_the_list_at_most_daily_and_only_for_an_app_with_no_cask() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app "No Cask" com.example.none 1.0
  run plan
  run plan
  [[ $(requests) == 1 ]] || fail "$(requests) requests in a day"
  local copy=$HOME/.local/state/macelium/casks.json
  sed -i '' 's/"checked":"20[0-9][0-9]/"checked":"2001/' "$copy"
  run plan
  assert_contains "$STUB_LOG" "If-None-Match: W/"
  assert_not_contains "$copy" 2001-
  assert_contains "$out" "app Example App (cask example-app)"
  # With each app matched or ignored, a copy out of date stays so.
  sed -i '' 's/"checked":"20[0-9][0-9]/"checked":"2001/' "$copy"
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.none\tNo Cask\n' >"$(record)"
  run plan
  [[ $(requests) == 2 ]] || fail "$(requests) requests"
}

# A Brewfile entry whose app this Mac has in another form.

test_hand_apps_never_install_a_store_entry_over_another_copy() {
  hand_state $'brew "hello"\nmas "Example App", id: 1234\nmas "Other", id: 99\n'
  hand_app "Example App" com.example.app 2.0
  run_tty r s y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Example App can't be installed from the App Store: this Mac already has a copy." "Ignore this app on this Mac  i" \
    "Remove this app from state  m" "Skip for now  s"
  assert_contains "$STUB_LOG" "App Store apps: 1234"
  assert_not_contains "$STUB_LOG" "bundle mas Example App"
  assert_contains "$STUB_LOG" "bundle mas Other"
}

# D13 of https://github.com/dbaggott/macelium/issues/176. brew bundle gets
# neither app's entry, even the one that would adopt any version.
test_hand_apps_ignored_stay_ignored_when_the_state_repo_lists_them() {
  use_homebrew
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "example-app"\ncask "updates"\nmas "Updates", id: 99\nbrew "tree"\n'
  echo hello >"$HOMEBREW_MAC/formulae"
  hand_app "Example App" com.example.app 1.0
  hand_app Updates com.example.updates 1.0
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.app\tExample App\napp:com.example.updates\tUpdates\n' >"$(record)"
  run_tty r y -- "$tool" apply
  assert_status 0
  assert_not_contains "$out" "example-app"
  assert_not_contains "$out" "Warning:"
  assert_contains "$STUB_LOG" "bundle brew tree"
  assert_contains "$STUB_LOG" "skips casks: example-app updates; App Store apps: 99"
  assert_not_contains "$STUB_LOG" "bundle cask"
  assert_not_contains "$STUB_LOG" "bundle mas"
  assert_plan_clean
  # With its cask installed, the app's record has no effect.
  echo updates >"$HOMEBREW_MAC/casks"
  printf 'brew "hello"\nbrew "tree"\n' >"$state/Brewfile"
  run plan
  assert_status 2
  assert_contains "$out" "cask updates"
}

# Preflight asks for no permission to change an ignored app.
test_hand_apps_ignored_are_none_setup_has_homebrew_take_over() {
  hand_state $'brew "hello"\ncask "example-app"\n'
  hand_app "Example App" com.example.app 1.0
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.app\tExample App\n' >"$(record)"
  chmod 555 "$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents"
  run_tty -- "$harness" __bootstrap "$state"
  chmod 755 "$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents"
  assert_status 0
  assert_not_contains "$STUB_LOG" "brew install"
  assert_not_contains <(awk '/^brew bundle list/ { print }' "$STUB_LOG") example-app
}


test_hand_apps_matched_by_file_name_alone_are_in_no_bulk_choice() {
  hand_state $'brew "hello"\n'
  casks 'unsure|Unsure|9.0|auto|Perhaps another app|x|"artifacts": [{"app": ["Unsure.app"]}]' 'second|Second|1.0||Another example|com.example.second|'
  hand_app Unsure com.example.unsure 1.0
  hand_app Second com.example.second 1.0
  run_tty m m y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Apps you installed yourself (1)" "Add it to state, and let Homebrew manage it  m" "app Unsure (cask unsure) (asked on its own)" \
    "Perhaps another app" "Add this app to state, and let Homebrew manage it  m" "── Ready to apply"
  assert_not_contains "$out" "Ignore all"
  assert_contains "$STUB_LOG" "brew install --cask --adopt unsure"
  assert_plan_clean
}

test_hand_apps_a_pkg_cask_goes_through_brew_bundle() {
  hand_state $'brew "hello"\ncask "word"\n'
  casks 'word|Not Word|1.0||x|x|"artifacts": [{"pkg": ["word.pkg"]}]'
  hand_app Word com.example.word 0.5
  run_tty r y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "bundle cask word"
  assert_contains "$STUB_LOG" "skips casks: ;"
}

test_hand_apps_a_store_entry_of_another_name_goes_through_brew_bundle() {
  hand_state $'brew "hello"\nmas "Example App: Notes", id: 1234\n'
  casks 'none|None|1.0||x|x|'
  hand_app "Example App" com.example.app 2.0
  run_tty r y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "bundle mas Example App: Notes"
}

# One failure never stops the rest.

test_hand_apps_a_failed_uninstall_untap_or_pin_leaves_the_rest_to_run() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello", pin: true\nbrew "node", pin: true\n'
  export STUB_BREW_UNLISTED=$'jq\nwget' STUB_BREW_UNLISTED_TAPS=$'a/tap\nb/tap'
  # shellcheck disable=SC2016 # expanded when the stub runs
  sed -i '' '2i\
case "$*" in "uninstall jq" | "untap a/tap" | "pin --formula hello") echo "brew $*" >>"$STUB_LOG"; echo "Error: no" >\&2; exit 1 ;; esac
' "$sandbox/bin/brew"
  run_tty e ujujuju r y -- "$tool" apply
  assert_status 1
  assert_order "$STUB_LOG" "brew pin --formula hello" "brew pin --formula node" "brew uninstall jq" "brew uninstall wget" \
    "brew untap a/tap" "brew untap b/tap" "mise -C"
  assert_order "$out" "==> brew pin --formula hello" "Failed, exit status 1:" "==> brew uninstall jq" "Failed, exit status 1:" \
    "==> brew untap a/tap" "Failed, exit status 1:" "── Failed (3)"
}

test_hand_apps_a_failed_take_over_leaves_the_rest_to_run() {
  different_version
  export HOMEBREW_REFUSES="--force"
  run_tty l l r y -- "$tool" apply
  assert_status 1
  assert_order "$STUB_LOG" "brew bundle --file=-" "brew install --cask --force example-app" "brew install --cask --adopt second" "mise -C"
  assert_contains "$out" "── Failed (1)"
}

# A1 and A2 of https://github.com/dbaggott/macelium/issues/141.

# Captures a first Mac with setup into a new state repo at $state, keeping jq
# on that Mac only, then has apply add Example App, an App Store app and a
# changed setting to all Macs, keep the app Second and an extension on that
# Mac only, and ignore the app Updates.
first_mac() {
  use_homebrew
  printf 'hello\njq\n' >"$HOMEBREW_MAC/formulae"
  echo me.extension >"$HOMEBREW_MAC/extensions"
  hand_app "Example App" com.example.app 2.0
  hand_app Second com.example.second 1.0
  hand_app Updates com.example.updates 1.0
  store_app "From Store" com.example.store 1234
  export STUB_DEFAULTS_DIR=$sandbox/defaults
  mkdir -p "$STUB_DEFAULTS_DIR"
  printf '<plist version="1.0"><dict><key>ShowPathbar</key><true/></dict></plist>\n' >"$STUB_DEFAULTS_DIR/com.apple.finder.plist"
  # Not ~/.gitconfig, which apply would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global user.name Test
  git config --global user.email test@example.com
  git init -q --bare "$sandbox/new.git"
  git config --global url."file://$sandbox/new.git".insteadOf https://git.example.org/me/new
  state=$HOME/.local/share/macelium/new
  export STUB_SOURCE_PATH=$state MACELIUM_SKIP_SELF_UPGRADE=1
  run_tty "$down" https://git.example.org/me/new '' '' '' e "$down " y -- "$harness" setup
  assert_status 0
  assert_order "$out" "✔ This Mac is captured in" "Next, run \`macelium apply\`. It goes through what still differs on this Mac,"
  run_tty e mjl e mjlji m y y -- "$tool" apply
  assert_status 0
}

test_a1_a_captured_mac_is_clean_once_apply_has_gone_through_it() {
  first_mac
  assert_plan_clean
  [[ $(git -C "$sandbox/new.git" show HEAD:Brewfile) == 'brew "hello"
brew "dbaggott/tap/macelium", trusted: true, restart_service: :always
brew "mas"
cask "example-app"
mas "From Store", id: 1234' ]] || fail "Brewfile: $(git -C "$sandbox/new.git" show HEAD:Brewfile)"
  assert_contains <(git -C "$sandbox/new.git" show HEAD:macos.sh) "setting com.apple.finder ShowPathbar bool true"
  [[ $(cat "$(local_brewfile)") == $'brew "jq"\ncask "second"\nvscode "me.extension"' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ $(cat "$(record)") == $'app:com.example.updates\tUpdates' ]] || fail "ignored: $(cat "$(record)")"
  local name
  for name in jq second updates extension; do
    if git -C "$sandbox/new.git" grep -iwq "$name" HEAD; then fail "the state repo names $name"; fi
  done
}

# Takes the answers to setup's questions on a second Mac, after "Install
# everything", which has its own, older Example App, and sets that Mac up
# from the first one's state repo.
second_mac() {
  first_mac
  export HOME=$sandbox/home2 HOMEBREW_MAC=$sandbox/homebrew2 MACELIUM_HARNESS_APPLICATIONS=$sandbox/Applications2 STUB_DEFAULTS_DIR=$sandbox/defaults2
  mkdir -p "$HOME" "$HOMEBREW_MAC" "$MACELIUM_HARNESS_APPLICATIONS"
  rm "$sandbox/bin/mas"
  state=$HOME/.local/share/macelium/new
  export STUB_SOURCE_PATH=$state
  : >"$STUB_LOG"
  hand_app "Example App" com.example.app 1.0
  [[ -z ${own_copy:-} ]] || hand_app "$own_copy" com.example.store 1.0
  run_tty --after "── Homebrew ─" r "$@" -- "$harness" setup https://git.example.org/me/new
  assert_status 0
  assert_order "$out" "Homebrew can't take over your copy of Example App: you have 1.0, Homebrew has 2.0." "── Ready to apply" "Setup complete"
  [[ $(sort "$HOMEBREW_MAC/formulae") == $'dbaggott/tap/macelium\nhello\nmas' ]] || fail "formulae: $(cat "$HOMEBREW_MAC/formulae")"
  [[ ! -s $HOMEBREW_MAC/extensions && ! -e $MACELIUM_HARNESS_APPLICATIONS/Second.app && ! -e $MACELIUM_HARNESS_APPLICATIONS/Updates.app ]] ||
    fail "it has what the first Mac kept to itself"
  assert_contains "$STUB_LOG" "defaults write com.apple.finder ShowPathbar -bool true"
}

assert_got_the_store_app() {
  [[ -e "$MACELIUM_HARNESS_APPLICATIONS/From Store.app/Contents/_MASReceipt" ]] || fail "no App Store app"
}

test_a2_a_second_mac_replaces_its_own_copy() {
  second_mac r r y
  assert_got_the_store_app
  [[ $(cat "$HOMEBREW_MAC/casks") == example-app ]] || fail "casks: $(cat "$HOMEBREW_MAC/casks")"
}

# With its own copy of the App Store app too.
test_a2_a_second_mac_keeps_its_own_copies() {
  own_copy="From Store" second_mac i i r y
  assert_contains "$out" "From Store can't be installed from the App Store: this Mac already has a copy."
  [[ ! -s $HOMEBREW_MAC/casks && ! -e "$MACELIUM_HARNESS_APPLICATIONS/From Store.app/Contents/_MASReceipt" ]] || fail "a copy was replaced"
  [[ $(sort "$(record)") == $'cask:example-app\tcask example-app\nmas:From Store\tApp Store app From Store' ]] || fail "ignored: $(cat "$(record)")"
}

test_a2_a_second_mac_removes_the_app_from_the_state_repo() {
  second_mac m r y y
  assert_got_the_store_app
  assert_not_contains <(git -C "$sandbox/new.git" show HEAD:Brewfile) example-app
  assert_contains "$(record)" "app:com.example.app"
}

test_a2_a_second_mac_skips_its_own_copy() {
  second_mac s r y
  assert_got_the_store_app
  [[ ! -s $HOMEBREW_MAC/casks ]] || fail "casks: $(cat "$HOMEBREW_MAC/casks")"
}

# An app added to the state repo with its copy here kept, beside a script and
# a hook, which could run brew bundle.
test_hand_apps_an_added_apps_ignore_that_cannot_be_recorded_stops_before_any_install() {
  local run
  for run in apply setup; do
    rm -rf "$sandbox/state" "$sandbox/state.git" "$sandbox/homebrew" "$HOME/.config"
    hand_state $'brew "hello"\n'
    hand_app "Example App" com.example.app 1.0
    mkdir -p "$state/apps/one" "$(dirname "$(record)")"
    # shellcheck disable=SC2016 # expanded when the hook runs
    echo 'echo "hook ran" >>"$STUB_LOG"' >"$state/apps/one/after-apply"
    git -C "$state" add -A
    git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m hook
    git -C "$state" push -q
    export STUB_CHEZMOI_STATUS=$' R script.sh\n'
    touch "$(record)"
    chmod 400 "$(record)"
    : >"$STUB_LOG"
    if [[ $run == apply ]]; then
      run_tty m i r y y -- "$harness" apply
    else
      run_tty m i r y y -- "$harness" __bootstrap "$state"
    fi
    assert_status 1
    assert_order "$out" "Commit this and push it to" "stopped: couldn't write ~/.config/macelium/ignored" "permission denied" \
      "state is pushed, but nothing was installed or changed on this Mac after that." "── Not run (3)" "script.sh" "Example App" "run one" \
      "Run \`macelium apply\` again once that's fixed."
    [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == *example-app* ]] || fail "not pushed"
    local call
    for call in "chezmoi apply" "brew bundle --file" "brew install" "hook ran"; do
      assert_not_contains "$STUB_LOG" "$call"
    done
  done
}
