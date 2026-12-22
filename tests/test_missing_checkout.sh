# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, out and err
# diff and resolve with no state repo: one message. On a Mac never set up,
# nothing else runs, not even the offer of a newer macelium, which setup
# makes. With the checkout gone or not looked up, they offer a newer
# macelium first, which may be what fixes it.

assert_only_looked_for_the_checkout() {
  if grep -v '^chezmoi source-path$' "$STUB_LOG" | grep -q .; then
    fail "ran more than chezmoi source-path: $(cat "$STUB_LOG")"
  fi
}

assert_only_checked_for_macelium_and_looked_for_the_checkout() {
  if grep -v -e '^chezmoi source-path$' -e '^brew update --quiet$' -e '^brew outdated --json=v2 dbaggott/tap/macelium$' "$STUB_LOG" | grep -q .; then
    fail "ran more than the check for a newer macelium and chezmoi source-path: $(cat "$STUB_LOG")"
  fi
}

test_diff_and_resolve_before_setup_say_to_run_setup() {
  # chezmoi with no config names its default source, which does not exist.
  export STUB_SOURCE_PATH=$HOME/.local/share/chezmoi STUB_BREW_SELF_OUTDATED='0.21.0 0.99.0'
  local message="macelium isn't set up: no state repo on this machine. Run \`macelium setup\`."
  run diff
  assert_status 3
  [[ $(cat "$err") == "macelium diff: $message" ]] || fail "printed: $(cat "$err")"
  [[ ! -s $out ]] || fail "printed: $(cat "$out")"

  run_tty -- "$tool" resolve
  assert_status 3
  assert_contains "$out" "macelium resolve: $message"
  assert_not_contains "$out" "checkout not found"
  assert_not_contains "$out" "0.99.0"
  assert_only_looked_for_the_checkout
}

test_diff_and_resolve_with_the_checkout_gone_say_why() {
  chezmoi_config "$sandbox/gone"
  export STUB_BREW_SELF_OUTDATED='0.21.0 0.99.0'
  local message="can't find the state repo. It may have been moved or deleted. Run \`macelium setup\` to see how to fix it."
  run diff
  assert_status 3
  assert_order "$err" "macelium diff: $message" "  checkout not found: \`git -C $sandbox/gone rev-parse --show-toplevel\` exited 128:"
  assert_not_contains "$err" "Check '"

  run_tty "$down" -- "$tool" resolve
  assert_status 3
  assert_order "$out" "macelium 0.21.0 → 0.99.0 available." "✔ Proceed without upgrading" "macelium resolve: $message" "  checkout not found: "
  assert_not_contains "$out" "Check '"
  assert_only_checked_for_macelium_and_looked_for_the_checkout
}

# Takes how the lookup failed, as the error under the first line starts.
assert_diff_and_resolve_could_not_look_it_up() {
  run diff
  assert_status 3
  assert_order "$err" "macelium diff: couldn't look up the state repo:" "  checkout not found: $1"
  assert_not_contains "$err" "moved or deleted"
  assert_not_contains "$err" "macelium setup"

  run_tty -- "$tool" resolve
  assert_status 3
  assert_order "$out" "macelium resolve: couldn't look up the state repo:" "  checkout not found: $1"
  assert_not_contains "$out" "moved or deleted"
  assert_only_checked_for_macelium_and_looked_for_the_checkout
}

test_diff_and_resolve_when_chezmoi_cannot_name_the_checkout_say_why() {
  # chezmoi source-path fails, as on a config chezmoi can't parse.
  chezmoi_config
  assert_diff_and_resolve_could_not_look_it_up "\`chezmoi source-path\` exited 1:"
}

test_diff_and_resolve_when_git_fails_in_a_source_that_exists_say_why() {
  mkdir "$sandbox/no-git"
  chezmoi_config "$sandbox/no-git"
  assert_diff_and_resolve_could_not_look_it_up "\`git -C $sandbox/no-git rev-parse --show-toplevel\` exited 128:"
}

test_diff_and_resolve_find_the_state_repo_when_chezmoi_warns() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_SOURCE_PATH_WARNS=1
  run diff
  assert_status 0
  assert_not_contains "$err" "checkout not found"

  run_tty -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
}

test_diff_and_resolve_with_the_chezmoiroot_directory_missing_say_the_checkout_is_there() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n'
  chezmoi_config "$state/home"
  assert_diff_and_resolve_could_not_look_it_up "chezmoi's source, $state/home, is missing from the checkout $state"
}

test_diff_with_the_checkout_gone_inside_another_repo_says_moved_or_deleted() {
  git init -q "$sandbox/outer"
  chezmoi_config "$sandbox/outer/gone"
  run diff
  assert_status 3
  assert_contains "$err" "macelium diff: can't find the state repo. It may have been moved or deleted."
}

test_diff_before_setup_with_home_in_git_says_to_run_setup() {
  git init -q "$HOME"
  export STUB_SOURCE_PATH=$HOME/.local/share/chezmoi
  run diff
  assert_status 3
  [[ $(cat "$err") == "macelium diff: macelium isn't set up: no state repo on this machine. Run \`macelium setup\`." ]] || fail "printed: $(cat "$err")"
}

test_diff_and_resolve_when_git_fails_in_the_default_source_say_why() {
  # No chezmoi config, and chezmoi's default source a checkout git can't read.
  export STUB_SOURCE_PATH=$HOME/.local/share/chezmoi
  mkdir -p "$STUB_SOURCE_PATH"
  echo "gitdir: $sandbox/nowhere" >"$STUB_SOURCE_PATH/.git"
  assert_diff_and_resolve_could_not_look_it_up "\`git -C $STUB_SOURCE_PATH rev-parse --show-toplevel\` exited 128:"
}

test_diff_before_setup_with_chezmoi_naming_no_source_says_to_run_setup() {
  # No chezmoi config, and chezmoi source-path fails, as when it isn't
  # installed.
  unset STUB_SOURCE_PATH
  run diff
  assert_status 3
  [[ $(cat "$err") == "macelium diff: macelium isn't set up: no state repo on this machine. Run \`macelium setup\`." ]] || fail "printed: $(cat "$err")"
}
