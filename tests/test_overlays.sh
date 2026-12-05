# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# This Mac's overlays on the state repo: ~/.config/macelium/macos.local.sh
# over the settings list, and ~/.config/macelium/Brewfile.exclude leaving
# entries of the state repo's Brewfile out.

local_file() {
  mkdir -p "$HOME/.config/macelium"
  printf '%s' "$2" >"$HOME/.config/macelium/$1"
}

# Takes the call's arguments. Prints what brew read on stdin for the first
# call recorded with them.
brew_stdin_of() {
  awk -v call="==> brew $*" '
    /^==> brew / { if (seen) exit; reading = ($0 == call); if (reading) seen = 1; next }
    reading' "$STUB_BREW_STDIN"
}

test_a_local_setting_overrides_the_state_repos() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.overlay greeting string hello\nsetting com.example.overlay other string kept\n'
  local_file macos.local.sh $'setting com.example.overlay greeting string hi\n'
  run plan
  assert_status 2
  assert_contains "$out" "com.example.overlay greeting: (not set) → hi"
  assert_not_contains "$out" "→ hello"
  assert_contains "$out" "com.example.overlay other: (not set) → kept"
}

test_an_unmanaged_setting_is_neither_compared_nor_written() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.overlay greeting string hello\nsetting com.example.overlay other string kept\ndisabled_hotkey 64 65535 49 1048576\n'
  local_file macos.local.sh $'unmanaged com.example.overlay greeting\nunmanaged_hotkey 64\n'
  run plan
  assert_status 2
  assert_not_contains "$out" "greeting"
  assert_not_contains "$out" "AppleSymbolicHotKeys"
  assert_contains "$out" "com.example.overlay other: (not set) → kept"
  run_tty t y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.overlay other -string kept"
  assert_not_contains "$STUB_LOG" "defaults write com.example.overlay greeting"
  assert_not_contains "$STUB_LOG" "defaults write com.apple.symbolichotkeys"
}

test_unmanaged_in_the_state_repos_list_is_a_plan_error() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.overlay greeting string hello\nunmanaged com.example.overlay greeting\n'
  run plan
  assert_status 1
  assert_contains "$err" "$state/macos.sh:2: unmanaged is valid only in this Mac's own list, ~/.config/macelium/macos.local.sh"
}

test_restarts_from_both_lists_combine() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.overlay greeting string hello\nrestart_on_change com.example.overlay SharedApp\n'
  local_file macos.local.sh $'restart_on_change com.example.overlay LocalApp\n'
  run_tty t y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "killall SharedApp"
  assert_contains "$STUB_LOG" "killall LocalApp"
}

test_an_excluded_entry_is_left_out_of_the_checks_and_the_install() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'tap "some/tap"\nbrew "hello"\ncask "firefox" # a browser\nbrew "wget", args: ["with-x"]\n'
  local_file Brewfile.local $'brew "tree"\n'
  local_file Brewfile.exclude $'# not on this Mac\ncask "firefox"\nbrew \'wget\'\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty t y -- "$tool" apply
  assert_status 0
  local call read
  for call in "bundle check --no-upgrade --verbose --file=-" "bundle --file=-"; do
    read=$(brew_stdin_of "$call")
    [[ $read == *'brew "hello"'* && $read == *'tap "some/tap"'* ]] || fail "brew $call did not read the rest of the Brewfile: $read"
    [[ $read != *firefox* && $read != *wget* ]] || fail "brew $call read an excluded entry: $read"
  done
  [[ $(brew_stdin_of "bundle check --no-upgrade --verbose --file=-") == *'brew "tree"'* ]] || fail "the check did not read Brewfile.local"
  [[ $(brew_bundle_stdin 2) == 'brew "tree"' ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 2)"
}

test_an_exclusion_matching_no_simple_entry_is_a_plan_error() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'brew "hello"\nbrew "wget",\n  args: ["with-x"]\n'
  local_file Brewfile.exclude $'brew "wget"\ncask "absent"\n'
  run plan
  assert_status 1
  assert_contains "$err" "these exclusions match no simple single-line entry of $state/Brewfile:"
  assert_contains "$err" "$HOME/.config/macelium/Brewfile.exclude:1: brew \"wget\""
  assert_contains "$err" "$HOME/.config/macelium/Brewfile.exclude:2: cask \"absent\""
  assert_not_contains "$STUB_LOG" "brew bundle check"
}

test_an_exclusion_that_is_not_an_entry_is_a_plan_error() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  local_file Brewfile.exclude $'brew "hello", args: []\n'
  run plan
  assert_status 1
  assert_contains "$err" "$HOME/.config/macelium/Brewfile.exclude:1: brew \"hello\", args: []"
}

test_an_overlay_without_its_state_repo_file_is_warned_about() {
  make_state macelium.conf $'contract 1\n'
  local_file macos.local.sh $'setting -g KeyRepeat int 1\n'
  local_file Brewfile.exclude $'brew "hello"\n'
  run plan
  assert_status 0
  assert_contains "$err" "Warning: macelium reads ~/.config/macelium/macos.local.sh only with the state repo's settings list, and $state/macos.sh does not exist: its settings are not checked or written"
  assert_contains "$err" "Warning: macelium reads ~/.config/macelium/Brewfile.exclude only with the state repo's Brewfile, and $state/Brewfile does not exist: its exclusions apply to nothing"
}

test_bootstrap_preflight_names_an_exclusion_that_cannot_apply() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  local_file Brewfile.exclude $'cask "absent"\n'
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$out" "$HOME/.config/macelium/Brewfile.exclude:1: cask \"absent\""
  assert_not_contains "$out" "Could not list the apps Homebrew would take over"
}
