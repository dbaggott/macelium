# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# This Mac's own files: ~/.config/macelium/macos.local.sh
# over the settings list, and ~/.config/macelium/ignored leaving out what
# this Mac ignores.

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

test_a_local_setting_replaces_the_state_repos() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.local greeting string hello\nsetting com.example.local other string kept\n'
  local_file macos.local.sh $'setting com.example.local greeting string hi\n'
  run diff
  assert_status 2
  assert_contains "$out" "com.example.local greeting: (not set) → hi"
  assert_not_contains "$out" "→ hello"
  assert_contains "$out" "com.example.local other: (not set) → kept"
}

test_an_ignored_setting_is_neither_compared_nor_written() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.local greeting string hello\nsetting com.example.local other string kept\ndisabled_hotkey 64 65535 49 1048576\n'
  local_file ignored $'macos:com.example.local:greeting\nmacos:com.apple.symbolichotkeys:AppleSymbolicHotKeys:64\n'
  run diff
  assert_status 2
  assert_not_contains "$out" "greeting"
  assert_not_contains "$out" "AppleSymbolicHotKeys"
  assert_contains "$out" "com.example.local other: (not set) → kept"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "defaults write com.example.local other -string kept"
  assert_not_contains "$STUB_LOG" "defaults write com.example.local greeting"
  assert_not_contains "$STUB_LOG" "defaults write com.apple.symbolichotkeys"
}

test_unmanaged_is_a_diff_error() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.local greeting string hello\n'
  local_file macos.local.sh $'unmanaged com.example.local greeting\n'
  run diff
  assert_status 1
  assert_contains "$err" "the settings list holds more than declarations and comments:"
  assert_contains "$err" "macos.local.sh:1: unmanaged com.example.local greeting"
}

test_restarts_from_both_lists_combine() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.local greeting string hello\nrestart_on_change com.example.local SharedApp\n'
  local_file macos.local.sh $'restart_on_change com.example.local LocalApp\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "killall SharedApp"
  assert_contains "$STUB_LOG" "killall LocalApp"
}

test_an_ignored_entry_is_left_out_of_the_checks_and_the_install() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'tap "some/tap"\nbrew "hello"\ncask "firefox" # a browser\nbrew "wget", args: ["with-x"]\n'
  local_file Brewfile.local $'brew "tree"\nbrew "wget"\n'
  local_file ignored $'cask:firefox\nbrew:wget\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  local call read
  for call in "bundle check --no-upgrade --verbose --file=-" "bundle --file=-"; do
    read=$(brew_stdin_of "$call")
    [[ $read == *'brew "hello"'* && $read == *'tap "some/tap"'* ]] || fail "brew $call did not read the rest of the Brewfile: $read"
    [[ $read != *firefox* && $read != *wget* ]] || fail "brew $call read an ignored entry: $read"
  done
  [[ $(brew_stdin_of "bundle check --no-upgrade --verbose --file=-") == *'brew "tree"'* ]] || fail "the check did not read Brewfile.local"
  [[ $(brew_bundle_stdin 2) == 'brew "tree"' ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 2)"
}

test_an_ignored_entry_that_cannot_be_left_out_is_a_diff_error() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'brew "hello"\nbrew "wget",\n  args: ["with-x"]\n'
  local_file ignored $'cask:absent\nbrew:wget\n'
  run diff
  assert_status 1
  assert_contains "$err" "macelium can't leave out brew \"wget\", which this Mac ignores: it isn't on a line of its own in Brewfile"
  assert_not_contains "$err" absent
  assert_not_contains "$STUB_LOG" "brew bundle check"
}

test_a_local_file_without_its_state_repo_file_is_warned_about() {
  make_state macelium.conf $'contract 1\n'
  local_file macos.local.sh $'setting -g KeyRepeat int 1\n'
  local_file ignored $'brew:hello\n'
  run diff
  assert_status 0
  assert_contains "$err" "Warning: macelium reads ~/.config/macelium/macos.local.sh only with the state repo's settings list, and $state/macos.sh does not exist: its settings are not checked or written"
  [[ $(grep -c Warning: "$err") == 1 ]] || fail "warnings: $(cat "$err")"
}

test_bootstrap_preflight_names_an_ignored_entry_that_cannot_be_left_out() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask("x")\n'
  local_file ignored $'cask:x\n'
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_contains "$out" "macelium can't leave out cask \"x\", which this Mac ignores"
  assert_not_contains "$out" "Could not list the apps Homebrew would take over"
}
