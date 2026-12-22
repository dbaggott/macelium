# shellcheck shell=bash
# shellcheck disable=SC2034,SC2154 # shared with lib.sh: root, sandbox, status, out, err and listing
# tests/reset-mac.sh, against the sandbox's home.

# A Mac set up from me/macelium-state, with what macelium shares with the
# rest of the Mac beside it. gh's answers are as its --jq would give them.
set_up_mac() {
  export STUB_GH_API_DIR=$sandbox/api
  mkdir -p "$STUB_GH_API_DIR"
  echo me >"$STUB_GH_API_DIR/user.json"
  echo "me/macelium-state private, created then, last pushed now" >"$STUB_GH_API_DIR/repos_me_macelium-state.json"
  clone=$HOME/.local/share/macelium/macelium-state
  git init -q "$clone"
  git -C "$clone" remote add origin https://github.com/Me/macelium-state.git
  chezmoi_config "$clone/home"
  mkdir -p "$HOME/.config/macelium" "$HOME/.local/state/macelium" "$HOME/Library/Logs/macelium"
  touch "$HOME/.config/chezmoi/chezmoistate.boltdb" "$HOME/.config/macelium/config" "$HOME/.local/state/macelium/last-check" \
    "$HOME/Library/Logs/macelium/resolve.log" "$HOME/Library/Logs/other.log" "$HOME/.zshrc"
}

# Takes the line to type, then the script's arguments.
reset_mac() {
  out=$sandbox/out err=$sandbox/out
  printf '%s\n' "$1" | "$root/tests/reset-mac.sh" "${@:2}" >"$out" 2>&1
  status=${PIPESTATUS[1]}
}

# Takes the line to type, then the script's arguments. Checks that the run
# exits 1 and deletes nothing.
assert_deletes_nothing() {
  listing_now
  local before=$listing
  reset_mac "$@"
  assert_status 1
  assert_contains "$out" "Nothing was deleted."
  assert_not_contains "$STUB_LOG" "brew uninstall"
  listing_now
  [[ $listing == "$before" ]] || fail "files changed"
}

test_reset_mac_removes_macelium_and_leaves_the_rest() {
  set_up_mac
  touch "$HOME/.config/chezmoi/key.txt"
  reset_mac me/macelium-state
  assert_status 0
  assert_order "$STUB_LOG" "gh repo delete github.com/me/macelium-state --yes" "brew services stop dbaggott/tap/macelium" \
    "brew uninstall --formula --force dbaggott/tap/macelium" "brew untrust --formula dbaggott/tap/macelium"
  local left
  left=$(cd "$HOME" && find . -type f | sort)
  [[ $left == $'./.config/chezmoi/key.txt\n./.zshrc\n./Library/Logs/other.log' ]] || fail "left: $left"
  [[ ! -e $HOME/.local/share/macelium ]] || fail "the clone's directory is left"
}

test_reset_mac_repo_only_leaves_this_mac() {
  set_up_mac
  listing_now
  local before=$listing
  reset_mac me/macelium-state --repo-only
  assert_status 0
  assert_contains "$STUB_LOG" "gh repo delete github.com/me/macelium-state --yes"
  assert_not_contains "$STUB_LOG" "brew"
  listing_now
  [[ $listing == "$before" ]] || fail "files changed"
}

test_reset_mac_finishes_when_the_repo_is_already_gone() {
  set_up_mac
  rm "$STUB_GH_API_DIR/repos_me_macelium-state.json"
  reset_mac me/macelium-state
  assert_status 0
  assert_not_contains "$STUB_LOG" "gh repo delete"
  [[ ! -e $clone ]] || fail "the clone is left"
}

test_reset_mac_needs_the_repo_name_typed() {
  set_up_mac
  assert_deletes_nothing y
  assert_contains "$out" "GitHub repo   me/macelium-state private"
  assert_contains "$out" "$HOME/.config/macelium/config"
  assert_not_contains "$STUB_LOG" "gh repo delete"
}

test_reset_mac_refuses_a_renamed_repo() {
  set_up_mac
  echo "me/macelium-state-original private, created then, last pushed now" >"$STUB_GH_API_DIR/repos_me_macelium-state.json"
  assert_deletes_nothing me/macelium-state
  assert_not_contains "$STUB_LOG" "gh repo delete"
}

test_reset_mac_refuses_another_chezmoi_source() {
  set_up_mac
  other_source
  chezmoi_config "$other"
  assert_deletes_nothing me/macelium-state
  assert_not_contains "$STUB_LOG" "gh repo delete"
}

test_reset_mac_refuses_a_clone_of_another_repo() {
  set_up_mac
  git -C "$clone" remote set-url origin git@github.com:team/macelium-state.git
  assert_deletes_nothing me/macelium-state
  assert_not_contains "$STUB_LOG" "gh repo delete"
}

test_reset_mac_keeps_this_mac_when_the_repo_is_not_deleted() {
  set_up_mac
  export STUB_GH_DELETE_FAILS=1
  assert_deletes_nothing me/macelium-state
}

test_reset_mac_refuses_files_that_are_not_a_state_repo() {
  set_up_mac
  mv "$clone/.git" "$clone/git"
  echo mine >"$clone/notes"
  assert_deletes_nothing me/macelium-state
  assert_not_contains "$STUB_LOG" "gh repo delete"
}

test_reset_mac_leaves_chezmoi_state_that_has_no_config() {
  set_up_mac
  rm "$HOME/.config/chezmoi/chezmoi.toml"
  reset_mac me/macelium-state
  assert_status 0
  [[ -e $HOME/.config/chezmoi/chezmoistate.boltdb ]] || fail "chezmoi's state was deleted"
}
