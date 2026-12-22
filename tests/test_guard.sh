# shellcheck shell=bash disable=SC2154,SC2034,SC2016 # tests/lib.sh sets tool, sandbox, state and reads out, err and status; the stand-in hooks expand their own variables
# The guard hooks: the pre-commit and pre-push hooks that scan commits and
# pushes made by hand in the checkout, and the guard check that reports
# them missing or changed.

hooks_dir() {
  git -C "$state" rev-parse --path-format=absolute --git-path hooks
}

# A line that looks like a secret, and the fingerprints of what it is found as
# on the first line of secret.sh.
secret='export DB_PASSWORD=hunter2'
fingerprints=$'secret.sh:macelium-password-variable:1\nsecret.sh:generic-password:1'

# Takes a message. Commits a new file in the checkout by hand, holding the
# message, setting status.
commit_by_hand() {
  echo "$1" >"$state/by-hand-$RANDOM"
  git -C "$state" add -A
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m "$1" >"$out" 2>&1
  status=$?
}

test_guard_bootstrap_installs_both_hooks_and_diff_reports_no_drift() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  rm -f "$(hooks_dir)/pre-commit" "$(hooks_dir)/pre-push"
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "==> Connecting this machine to state" \
    "No changes. This machine matches the state repo."
  local hook
  for hook in pre-commit pre-push; do
    [[ -x $(hooks_dir)/$hook ]] || fail "no $hook"
    grep -qx '# macelium-guard v[0-9]*' "$(hooks_dir)/$hook" || fail "$hook has no marker"
  done
  run_due_check
  assert_status 0
  assert_contains "$out" " guard=clean outdated=skipped tended=skipped:dev notified=no"
}

test_guard_hooks_refuse_a_commit_and_a_push_made_by_hand_with_a_secret() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  commit_by_hand "$secret"
  assert_status 1
  assert_contains "$out" "RuleID:      macelium-password-variable"
  assert_not_contains "$out" hunter2
  assert_contains "$out" "macelium-guard: betterleaks found what look like secrets, so the commit is refused"
  [[ $(git -C "$state" rev-list --count HEAD) == 1 ]] || fail "it committed"
  # A commit the hook does not run on, then the push.
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --no-verify -m secret
  : >"$STUB_LOG"
  git -C "$state" push -q origin HEAD >"$out" 2>&1
  status=$?
  assert_status 1
  assert_contains "$out" "macelium-guard: betterleaks found what look like secrets, so the push is refused"
  assert_contains "$STUB_LOG" "macelium guard-scan $state pushed $(git -C "$state" rev-parse HEAD) origin"
  [[ $(git -C "$state" rev-parse HEAD) != $(git --git-dir="$sandbox/state.git" rev-parse HEAD) ]] || fail "it pushed"
}

test_guard_hooks_let_a_clean_commit_and_push_through() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  commit_by_hand clean
  assert_status 0
  assert_contains "$STUB_LOG" "macelium guard-scan $state staged"
  git -C "$state" push -q origin HEAD 2>"$out" || fail "the push failed: $(cat "$out")"
}

# The allowlist the hooks read is the one the commit takes, or the pushed
# commit holds, not the working tree's.
test_guard_hooks_read_the_allowlist_the_commit_takes() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  echo "$secret" >"$state/secret.sh"
  git -C "$state" add secret.sh
  echo "$fingerprints" >"$state/.gitleaksignore"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m secret >"$out" 2>&1
  status=$?
  assert_status 1
  assert_contains "$out" "so the commit is refused"
  git -C "$state" add .gitleaksignore
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m secret >"$out" 2>&1 || fail "the commit failed: $(cat "$out")"
  git -C "$state" rm -q --cached .gitleaksignore
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --no-verify -m unlisted
  git -C "$state" push -q origin HEAD >"$out" 2>&1
  status=$?
  assert_status 1
  assert_contains "$out" "so the push is refused"
}

test_guard_chains_a_hook_it_replaces_with_the_same_arguments_and_input() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  local dir
  dir=$(hooks_dir)
  rm "$dir/pre-commit" "$dir/pre-push"
  printf '#!/bin/bash\necho "own pre-commit $#" >>"$STUB_LOG"\nexit "${OWN_FAILS:-0}"\n' >"$dir/pre-commit"
  printf '#!/bin/bash\necho "own pre-push $*" >>"$STUB_LOG"\nsed "s/^/own pre-push read /" >>"$STUB_LOG"\n' >"$dir/pre-push"
  chmod +x "$dir/pre-commit" "$dir/pre-push"
  run diff
  assert_status 2
  assert_order "$out" "── Guard hooks ─" "1.   pre-commit hook   replaced by another hook" "2.   pre-push hook     replaced by another hook"
  # A hook not macelium's is asked about on its own, and reinstalling it is
  # the default.
  run_tty '' r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Guard hooks ─" "pre-commit hook   replaced by another hook" \
    "── 1 of 2 · pre-commit hook · replaced by another hook" \
    "macelium's pre-commit hook protects against accidentally committing secrets into source control. Another hook has replaced it:" \
    "❯ Reinstall macelium's hook, and keep the other one running as" "Skip for now, leaving commits unchecked  s" \
    "── 2 of 2 · pre-push hook · replaced by another hook" "Skip for now, leaving pushes unchecked  s" \
    "Install" "pre-commit hook" "Go ahead?"
  assert_not_contains "$out" "replaced by another hook → "
  assert_not_contains "$out" "Decide each"
  grep -qx '# macelium-guard v[0-9]*' "$dir/pre-commit" || fail "pre-commit is not macelium's"
  grep -qF 'own pre-commit' "$dir/pre-commit.local" || fail "pre-commit.local is not the own hook"
  : >"$STUB_LOG"
  commit_by_hand chained
  assert_status 0
  assert_order "$STUB_LOG" "own pre-commit 0" "macelium guard-scan $state staged"
  export OWN_FAILS=1
  commit_by_hand refused
  assert_status 1
  unset OWN_FAILS
  : >"$STUB_LOG"
  git -C "$state" push -q origin HEAD 2>"$out" || fail "the push failed: $(cat "$out")"
  local head
  head=$(git -C "$state" rev-parse HEAD)
  assert_order "$STUB_LOG" "own pre-push origin $sandbox/state.git" "own pre-push read HEAD $head refs/heads/" \
    "macelium guard-scan $state pushed $head origin"
}

# A hook whose reinstall loses and moves nothing (deleted, an older version,
# not executable) is reinstalled on the go-ahead without a question; one that
# is not macelium's or was edited is asked about first.
test_guard_reports_each_change_to_a_hook_and_resolve_reinstalls_it() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  local dir change want answers
  dir=$(hooks_dir)
  for change in deleted unmarked version content mode; do
    case $change in
      deleted) rm "$dir/pre-push" ; want="missing" answers=(y) ;;
      unmarked) sed -i '' '/^# macelium-guard v/d' "$dir/pre-push" ; want="replaced by another hook" answers=(r y) ;;
      version) sed -i '' 's/^# macelium-guard v.*/# macelium-guard v0/' "$dir/pre-push" ; want="macelium-guard v0" answers=(y) ;;
      content) echo 'exit 0' >>"$dir/pre-push" ; want="edited on this machine" answers=(r y) ;;
      mode) chmod -x "$dir/pre-push" ; want="not executable" answers=(y) ;;
    esac
    run diff
    assert_status 2
    # resolve installs a hook it asks nothing about without asking.
    if ((${#answers[@]} == 1)); then
      assert_order "$out" "── Installed without asking (1)" "1.   pre-push hook   $want" "1 guard hook "
    else
      assert_order "$out" "── Guard hooks ─" "1.   pre-push hook   $want" "1 guard hook "
    fi
    run_due_check
    assert_contains "$out" " guard=drift outdated=skipped tended=skipped:dev notified="
    run_tty "${answers[@]}" -- "$tool" resolve
    assert_status 0
    assert_order "$out" "Install" "pre-push hook" "Go ahead?" "==> Guard hooks" "Installed $dir/pre-push" "Changes applied"
    if ((${#answers[@]} == 1)); then
      assert_order "$out" "guard hook needs installing"
      assert_not_contains "$out" "── Guard hooks"
    else
      assert_contains "$out" "Reinstall macelium's hook, "
    fi
    # Reinstalling over the unmarked hook moved it aside, where it would run
    # first and keep the next change from starting from macelium's alone.
    rm -f "$dir/pre-push.local"
    run diff
    assert_status 0
  done
}

# Takes a scope and its config's file. Fails the test unless, with
# core.hooksPath set there, diff reports drift with only Skip, naming the
# directory, and resolve writes nothing in it.
assert_guard_writes_nothing_in() {
  local dir=$1 why=$2
  run diff
  assert_status 2
  assert_contains "$out" "pre-commit: missing from $dir ($why, where macelium writes no hooks: to scan commits and pushes made by hand, put the hook in $dir yourself)"
  assert_contains "$out" "2 guard hooks differ."
  run_tty -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Guard hooks ─" "put the hook in $dir yourself) (skipped)" "No changes made."
  [[ ! -e $dir/pre-commit && ! -e $dir/pre-push ]] || fail "it wrote in $dir"
}

test_guard_writes_nothing_where_core_hooks_path_is_set_globally() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  mkdir -p "$HOME/hooks"
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global core.hooksPath "$HOME/hooks"
  assert_guard_writes_nothing_in "$HOME/hooks" "core.hooksPath is set in git's global config"
  run_tty -- "$harness" __bootstrap "$state"
  assert_order "$out" "==> Connecting this machine to state" "Not installed: pre-commit: missing from $HOME/hooks" "── Guard hooks ─" "(skipped)"
}

test_guard_writes_nothing_where_core_hooks_path_is_inside_the_work_tree() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  git -C "$state" config core.hooksPath .githooks
  assert_guard_writes_nothing_in "$state/.githooks" \
    "core.hooksPath is set to a directory inside the work tree, which only macelium's commits change"
}

test_guard_installs_where_core_hooks_path_is_set_locally_outside_the_work_tree() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  git -C "$state" config core.hooksPath "$sandbox/own-hooks"
  run diff
  assert_order "$out" "── Installed without asking (2)" "1.   pre-commit hook   missing" "2.   pre-push hook     missing"
  run_tty y -- "$tool" resolve
  assert_contains "$out" "2 guard hooks need installing"
  assert_status 0
  [[ -x $sandbox/own-hooks/pre-commit && -x $sandbox/own-hooks/pre-push ]] || fail "not installed"
  run diff
  assert_status 0
}

test_guard_hooks_scan_the_linked_worktree_they_run_in() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  local tree=$sandbox/linked
  git -C "$state" worktree add -q -b linked "$tree"
  echo "$secret" >"$tree/secret.sh"
  echo "$fingerprints" >"$tree/.gitleaksignore"
  git -C "$tree" add secret.sh .gitleaksignore
  : >"$STUB_LOG"
  git -C "$tree" -c user.name=test -c user.email=test@example.com commit -q -m linked 2>"$out" || fail "the commit failed: $(cat "$out")"
  assert_contains "$STUB_LOG" "macelium guard-scan $tree staged"
  : >"$STUB_LOG"
  git -C "$tree" push -q origin linked 2>"$out" || fail "the push failed: $(cat "$out")"
  assert_contains "$STUB_LOG" "macelium guard-scan $tree pushed"
}

# A hook that is not macelium's while <hook>.local exists too cannot be
# installed: resolve shows what to do and skips it, so an adoption in the same
# run still commits.
test_guard_skips_a_hook_it_cannot_install_and_still_commits_an_adoption() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  export STUB_BREW_UNLISTED_CASKS=firefox
  local dir before
  dir=$(hooks_dir)
  printf '#!/bin/bash\necho own\n' >"$dir/pre-push"
  printf '#!/bin/bash\necho own local\n' >"$dir/pre-push.local"
  chmod +x "$dir/pre-push" "$dir/pre-push.local"
  before=$(git --git-dir="$sandbox/state.git" rev-list --count HEAD)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Guard hooks ─" "merge them into $dir/pre-push.local and remove $dir/pre-push before reinstalling (skipped)" \
    "Add to state" "brew: cask firefox" "Skip for now" "pre-push hook" "Go ahead?" "Changes applied"
  assert_not_contains "$out" "==> Guard hooks"
  [[ $(git --git-dir="$sandbox/state.git" rev-list --count HEAD) == $((before + 1)) ]] || fail "the adoption was not pushed"
  grep -qF 'own' "$dir/pre-push" || fail "the hook was replaced"
}
