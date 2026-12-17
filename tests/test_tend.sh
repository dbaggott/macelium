# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, version, out and status
# Tend: each command brings macelium's own files in the state repo, in
# .macelium/, up to what it writes, committing and pushing them alone.

# A state repo with its dotfiles in home/, as setup creates one, and an
# author in its chezmoi data, with Tend on.
tend_state() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n'
  export STUB_CHEZMOI_DATA='{"git_name": "Test", "git_email": "test@example.com"}' MACELIUM_HARNESS_TEND=1
}

# Fails unless the state repo's remote has Tend's commit, of its files alone,
# on top.
assert_tended() {
  local subject files
  subject=$(git --git-dir="$sandbox/state.git" log -1 --format=%s)
  [[ $subject == "macelium: update its files for $version" ]] || fail "$1: last commit pushed: $subject"
  files=$(git --git-dir="$sandbox/state.git" show --name-only --format= HEAD)
  [[ $files == $'.macelium/AGENTS.md\n.macelium/README.md\nAGENTS.md\nCLAUDE.md\nREADME.md\nmacelium-flow-dark.png\nmacelium-flow-light.png\nmacelium-way-dark.png\nmacelium-way-light.png' ]] || fail "$1: committed: $files"
}

test_tend_runs_in_every_command_and_diff_shows_nothing_of_what_it_wrote() {
  local command
  for command in diff scheduled-check resolve setup; do
    rm -rf "$sandbox/state" "$sandbox/state.git"
    tend_state
    case $command in
      diff) run diff ;;
      scheduled-check) run_due_check ;;
      resolve) run_tty -- "$tool" resolve ;;
      setup) run_tty -- "$harness" __bootstrap "$state" ;;
    esac
    assert_tended "$command"
    [[ -z $(git -C "$state" status --porcelain) ]] || fail "$command left: $(git -C "$state" status --porcelain)"
  done
  assert_contains "$out" "Updated macelium's files in state for $version."
  run diff
  assert_status 0
  assert_not_contains "$out" "README.md"
  assert_not_contains "$out" "AGENTS.md"
  assert_not_contains "$out" ".macelium"
  run_due_check
  assert_contains "$out" " tended=skipped:up-to-date notified=no"
}

test_tend_failing_to_push_leaves_diff_as_it_was() {
  tend_state
  printf '#!/bin/bash\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  local before
  before=$(git -C "$state" rev-parse HEAD)
  run diff
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
  assert_contains "$err" "could not update macelium's files in state"
  [[ $(git -C "$state" rev-parse HEAD) == "$before" ]] || fail "the commit was kept"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "left: $(git -C "$state" status --porcelain)"
}
