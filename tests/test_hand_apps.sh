# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out, err and status
# Apps installed by hand that Homebrew has a cask for, with a Homebrew that
# keeps state (tests/fixtures/homebrew).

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

# Fails the test unless the next diff finds nothing.
assert_diff_clean() {
  run diff
  assert_status 0
}

requests() { grep -c '^curl ' "$STUB_LOG"; }

test_hand_apps_are_reported_and_asked_about_as_a_group_of_their_own() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  run diff
  assert_status 2
  assert_order "$out" "── Homebrew ─" "1.   app Example App (cask example-app)" "1 Homebrew item differs."
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Apps you installed yourself (1)" "app Example App (cask example-app)" "Add to state, and let Homebrew manage it  m" \
    "Let Homebrew manage it, on this machine only  l" "Ignore on this machine  i" "Skip for now  s"
  assert_not_contains "$out" "ninstall"
  run_due_check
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
  assert_diff_clean
}

# 150-D1 of https://github.com/dbaggott/macelium/issues/141.
test_hand_apps_leaves_out_what_it_cannot_take_over_or_ignore() {
  hand_state $'brew "hello"\n'
  # The list has a cask this Homebrew does not know yet.
  sed -i '' 's/^\[/[{"token": "unknown", "artifacts": [{"app": ["Unknown.app"]}]},/' "$STUB_CASK_LIST"
  hand_app Unknown com.example.unknown 1.0
  mkdir -p "$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents"
  printf '<plist version="1.0"><dict/></plist>\n' >"$MACELIUM_HARNESS_APPLICATIONS/Example App.app/Contents/Info.plist"
  assert_diff_clean
  # Another app is still found.
  hand_app Second com.example.second 1.0
  run diff
  assert_status 2
  assert_contains "$out" "── Homebrew ─"
  # Not when casks install apps elsewhere, or with the installed casks unknown.
  mkdir -p "$HOME/.config/macelium"
  echo 'cask_args appdir: "~/Applications"' >"$(local_brewfile)"
  assert_diff_clean
  rm "$(local_brewfile)"
  # A cask Homebrew has no definition of fails brew info --installed.
  printf 'cask "gone"\n' >"$(local_brewfile)"
  echo gone >"$HOMEBREW_MAC/casks"
  assert_diff_clean
}

test_hand_apps_a_store_app_of_the_same_name_is_not_the_one_listed() {
  hand_state $'brew "hello"\nmas "Example App", id: 99\n'
  store_app "Example App" com.example.app 1234
  run diff
  assert_status 2
  assert_contains "$out" "1.   App Example App"
  assert_not_contains "$out" "(asked on its own)"
  assert_contains "$out" "2 Homebrew items differ."
}

test_hand_apps_added_to_all_macs_are_taken_over_once_published() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app Updates com.example.updates 1.0
  run_tty m y n -- "$tool" resolve
  assert_status 1
  assert_not_contains "$STUB_LOG" "brew install"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Add both to state, and let Homebrew manage them  m" "Let Homebrew manage both, on this machine only  l" "Ignore both on this machine  i" "Add to state" \
    "==> brew bundle, adopting the app of cask example-app" "==> brew bundle, adopting the app of cask updates" "Changes applied"
  [[ $(git -C "$sandbox/state.git" show HEAD:Brewfile) == $'brew "hello"\ncask "example-app"\ncask "updates"' ]] || fail "not published"
  assert_diff_clean
}

test_hand_apps_added_to_this_mac_are_taken_over_and_stay_out_of_the_state_repo() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "==> brew bundle, adopting the app of cask example-app"
  assert_not_contains "$out" "==> brew bundle, the state repo's Brewfile"
  assert_not_contains "$out" "==> brew bundle, this machine's Brewfile.local"
  [[ $(cat "$(local_brewfile)") == 'cask "example-app"' && $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "listed elsewhere"
  assert_diff_clean
}

test_hand_apps_that_homebrew_refuses_after_all_are_asked_about_and_kept() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  export HOMEBREW_REFUSES=--adopt
  run_tty m y y --after "it may be a different version." i -- "$tool" resolve
  assert_status 0
  assert_order "$out" "==> Pushing" "Homebrew can't take over your copy of Example App: it may be a different version." "Replace it with Homebrew's version  r"
  assert_not_contains "$out" "Remove from"
  assert_cask_ignored
  assert_diff_clean
}

# An app of another version, beside one that bulk choices cover.

different_version() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 1.0
  hand_app Second com.example.second 1.0
}

test_hand_apps_of_another_version_are_in_no_bulk_choice_and_ask_whether_to_replace() {
  different_version
  run_tty m m r y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Apps you installed yourself (1)" "Add to state, and let Homebrew manage it  m" "app Example App (cask example-app) (asked on its own)" \
    "Add to state, and let Homebrew manage it  m" "you have 1.0, Homebrew has 2.0." "Replace it with Homebrew's 2.0  r" \
    "Keep your copy, and ignore on this machine  i" "Skip for now  s" "── Ready to apply" "Add to state" "app Example App" "Replace with Homebrew's version" "app Example App"
  assert_not_contains "$out" "Ignore all"
  assert_not_contains "$out" "Remove from"
  assert_contains "$out" "==> brew bundle --force, replacing the app of cask example-app"
  assert_diff_clean
}

test_hand_apps_kept_after_adding_to_all_macs_are_ignored_once_published() {
  different_version
  run_tty m m i y n -- "$tool" resolve
  assert_status 1
  [[ ! -e $(record) && $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "ignored with nothing published"
  run diff
  assert_status 2
  run_tty m m i y y -- "$tool" resolve
  assert_status 0
  assert_cask_ignored
  assert_contains "$state/Brewfile" 'cask "example-app"'
  assert_not_contains "$STUB_LOG" "--force"
  assert_diff_clean
}

test_hand_apps_kept_after_adding_to_this_mac_are_ignored() {
  different_version
  run_tty s l i y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$(local_brewfile)" example-app
  [[ $(cat "$(record)") == $'app:com.example.app\tExample App' ]] || fail "not ignored"
}

test_hand_apps_skipped_at_the_question_about_their_version_are_left_undecided() {
  different_version
  run_tty s l s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$STUB_LOG" "brew install"
  [[ ! -e $HOME/.config/macelium/Brewfile.local ]] || fail "it was listed"
  run diff
  assert_status 2
  assert_contains "$out" "app Example App (cask example-app)"
}

test_hand_apps_stay_ignored_when_the_cask_is_renamed_or_the_app_comes_from_the_store() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  run_tty i y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(record)") == $'app:com.example.app\tExample App' ]] || fail "ignored: $(cat "$(record)")"
  casks 'renamed|Example App|2.0||An example|com.example.app|'
  rm "$HOME/.local/state/macelium/casks.json"
  assert_diff_clean
  store_app "Example App" com.example.app 1234
  assert_diff_clean
}

# A3 of https://github.com/dbaggott/macelium/issues/141.
test_hand_apps_ignored_then_unchecked_in_config_ignored_are_reported_again() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app Second com.example.second 1.0
  store_app "From Store" com.example.store 1234
  echo me.extension >"$HOMEBREW_MAC/extensions"
  run_tty l i y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "On this machine, not in state (2)" "✔ Keep both on this machine only" "Apps you installed yourself (2)" "✔ Ignore both on this machine"
  [[ $(sort "$(record)") == $'app:com.example.app\tExample App\napp:com.example.second\tSecond' ]] || fail "ignored: $(cat "$(record)")"
  assert_diff_clean
  run_tty " " -- "$tool" config ignored
  assert_status 0
  assert_contains "$out" "No longer ignored: app Example App. Run \`macelium resolve\`."
  run diff
  assert_status 2
  assert_contains "$out" "app Example App (cask example-app)"
  assert_not_contains "$out" "cask second"
}

# Homebrew's cask list.

test_hand_apps_offline_with_no_copy_of_the_list_reports_nothing() {
  hand_state $'brew "hello"\n'
  unset STUB_CASK_LIST
  hand_app "Example App" com.example.app 2.0
  assert_diff_clean
  run_due_check
  assert_status 0
  assert_not_contains "$STUB_LOG" "osascript"
  [[ $(requests) == 1 ]] || fail "$(requests) requests in the hour after one failed"
  cat "$err" >>"$out"
  assert_not_contains "$out" "Warning"
  sed -i '' 's/"failed":"20[0-9][0-9]/"failed":"2001/' "$HOME/.local/state/macelium/casks.json"
  run diff
  [[ $(requests) == 2 ]] || fail "$(requests) requests after the hour"
}

test_hand_apps_offline_with_an_old_copy_of_the_list_uses_it() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app "No Cask" com.example.none 1.0
  run diff
  assert_status 2
  sed -i '' 's/"checked":"20[0-9][0-9]/"checked":"2001/' "$HOME/.local/state/macelium/casks.json"
  unset STUB_CASK_LIST
  run diff
  assert_status 2
  assert_contains "$out" "app Example App (cask example-app)"
  [[ $(requests) == 2 ]] || fail "$(requests) requests"
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.app\tExample App\n' >"$(record)"
  run_due_check
  assert_status 0
  assert_not_contains "$STUB_LOG" "osascript"
}

test_hand_apps_fetch_the_list_at_most_daily_and_only_for_an_app_with_no_cask() {
  hand_state $'brew "hello"\n'
  hand_app "Example App" com.example.app 2.0
  hand_app "No Cask" com.example.none 1.0
  run diff
  run diff
  [[ $(requests) == 1 ]] || fail "$(requests) requests in a day"
  local copy=$HOME/.local/state/macelium/casks.json
  sed -i '' 's/"checked":"20[0-9][0-9]/"checked":"2001/' "$copy"
  run diff
  assert_contains "$STUB_LOG" "If-None-Match: W/"
  assert_not_contains "$copy" 2001-
  assert_contains "$out" "app Example App (cask example-app)"
  # With each app matched or ignored, a copy out of date stays so.
  sed -i '' 's/"checked":"20[0-9][0-9]/"checked":"2001/' "$copy"
  mkdir -p "$HOME/.config/macelium"
  printf 'app:com.example.none\tNo Cask\n' >"$(record)"
  run diff
  [[ $(requests) == 2 ]] || fail "$(requests) requests"
}

# https://github.com/dbaggott/macelium/issues/354.
news="You already have Example App. It was newly added to Homebrew, which is why it's listed now."

# Has the next diff ask Homebrew for the list again.
list_is_old() { sed -i '' 's/"checked":"20[0-9][0-9]/"checked":"2001/' "$HOME/.local/state/macelium/casks.json"; }

test_hand_apps_whose_cask_is_new_say_the_app_was_already_here() {
  hand_state $'brew "hello"\n'
  casks 'second|Second|1.0||Another example|com.example.second|'
  hand_app "Example App" com.example.app 2.0
  assert_diff_clean
  list_is_old
  # Installed once its cask existed.
  casks 'example-app|Example App|2.0||An example|com.example.app|' 'second|Second|1.0||Another example|com.example.second|'
  hand_app Second com.example.second 1.0
  run diff
  assert_status 2
  assert_order "$out" "app Second (cask second)" "app Example App (cask example-app)" "$news"
  [[ $(grep -cF "$news" "$out") == 1 ]] || fail "not said of the one app"
  rm -r "$MACELIUM_HARNESS_APPLICATIONS/Second.app"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "app Example App (cask example-app)" "An example" "$news" "Add to state, and let Homebrew manage it  m"
  sed -i '' 's/"example app.app":"20[0-9][0-9]/"example app.app":"2001/' "$HOME/.local/state/macelium/casks.json"
  run diff
  assert_status 2
  assert_not_contains "$out" "$news"
}

test_hand_apps_with_an_old_cask_are_not_news_beside_or_after_a_copy_of_another_name() {
  hand_state $'brew "hello"\n'
  hand_app "Example App 2" com.example.app 2.0
  assert_diff_clean
  hand_app "Example App" com.example.app 2.0
  run diff
  assert_status 2
  assert_contains "$out" "app Example App (cask example-app)"
  assert_not_contains "$out" "$news"
}

test_hand_apps_with_a_new_cask_asked_about_on_their_own_say_so() {
  hand_state $'brew "hello"\n'
  casks 'second|Second|1.0||Another example|com.example.second|'
  hand_app "Example App" com.example.app 1.0
  assert_diff_clean
  list_is_old
  casks 'example-app|Example App|2.0||An example|com.example.app|'
  run diff
  assert_status 2
  assert_order "$out" "app Example App (cask example-app) (asked on its own)" "$news"
}

# A Brewfile entry whose app this Mac has in another form.

test_hand_apps_never_install_a_store_entry_over_another_copy() {
  hand_state $'brew "hello"\nmas "Example App", id: 1234\nmas "Other", id: 99\n'
  hand_app "Example App" com.example.app 2.0
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Example App can't be installed from the App Store: this machine already has a copy." "Ignore on this machine  i" \
    "Remove from state  m" "Skip for now  s"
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
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "example-app"
  assert_not_contains "$out" "Warning:"
  assert_contains "$STUB_LOG" "bundle brew tree"
  assert_contains "$STUB_LOG" "skips casks: example-app updates; App Store apps: 99"
  assert_not_contains "$STUB_LOG" "bundle cask"
  assert_not_contains "$STUB_LOG" "bundle mas"
  assert_diff_clean
  # With its cask installed, the app's record has no effect.
  echo updates >"$HOMEBREW_MAC/casks"
  printf 'brew "hello"\nbrew "tree"\n' >"$state/Brewfile"
  run diff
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
  run_tty m m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Apps you installed yourself (1)" "Add to state, and let Homebrew manage it  m" "app Unsure (cask unsure) (asked on its own)" \
    "Perhaps another app" "Add to state, and let Homebrew manage it  m" "── Ready to apply"
  assert_not_contains "$out" "Ignore all"
  assert_contains "$out" "==> brew bundle, adopting the app of cask unsure"
  assert_diff_clean
}

test_hand_apps_a_pkg_cask_goes_through_brew_bundle() {
  hand_state $'brew "hello"\ncask "word"\n'
  casks 'word|Not Word|1.0||x|x|"artifacts": [{"pkg": ["word.pkg"]}]'
  hand_app Word com.example.word 0.5
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "bundle cask word"
  assert_contains "$STUB_LOG" "skips casks: ;"
}

test_hand_apps_a_store_entry_of_another_name_goes_through_brew_bundle() {
  hand_state $'brew "hello"\nmas "Example App: Notes", id: 1234\n'
  casks 'none|None|1.0||x|x|'
  hand_app "Example App" com.example.app 2.0
  run_tty r y -- "$tool" resolve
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
  run_tty e ujujuju r y -- "$tool" resolve
  assert_status 1
  assert_order "$STUB_LOG" "brew pin --formula hello" "brew pin --formula node" "brew uninstall jq" "brew uninstall wget" \
    "brew untap a/tap" "brew untap b/tap" "mise -C"
  assert_order "$out" "==> brew pin --formula hello" "Failed, exit status 1:" "==> brew uninstall jq" "Failed, exit status 1:" \
    "==> brew untap a/tap" "Failed, exit status 1:" "── Failed (3)"
}

test_hand_apps_a_failed_take_over_leaves_the_rest_to_run() {
  different_version
  export HOMEBREW_REFUSES="--force"
  run_tty l l r y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "==> brew bundle --force, replacing the app of cask example-app" "==> brew bundle, adopting the app of cask second"
  assert_contains "$out" "── Failed (1)"
}

# An app added to the state repo with its copy here kept, beside a script and
# a hook, which could run brew bundle.
test_hand_apps_an_added_apps_ignore_that_cannot_be_recorded_stops_before_any_install() {
  local run
  for run in resolve setup; do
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
    if [[ $run == resolve ]]; then
      run_tty m i r y y -- "$harness" resolve
    else
      run_tty m i r y y -- "$harness" __bootstrap "$state"
    fi
    assert_status 1
    assert_order "$out" "Commit this and push it to" "stopped: couldn't write ~/.config/macelium/ignored" "permission denied" \
      "state is pushed, but nothing was installed or changed on this machine after that." "── Not run (3)" "script.sh" "Example App" "run one" \
      "Run \`macelium resolve\` again once that's fixed."
    [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == *example-app* ]] || fail "not pushed"
    local call
    for call in "chezmoi apply" "brew bundle --file" "brew install" "hook ran"; do
      assert_not_contains "$STUB_LOG" "$call"
    done
  done
}
