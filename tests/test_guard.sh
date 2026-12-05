# shellcheck shell=bash disable=SC2154,SC2034,SC2016 # tests/lib.sh sets tool, sandbox, state and reads out, err and status; the stand-in hooks expand their own variables
# The guard hooks: the pre-commit and pre-push hooks that scan commits and
# pushes made by hand in the checkout, and the guard check that reports
# them missing or changed.

hooks_dir() {
  git -C "$state" rev-parse --path-format=absolute --git-path hooks
}

# Takes a message. Commits a new file in the checkout by hand, setting
# status.
commit_by_hand() {
  echo "$1" >"$state/by-hand-$RANDOM"
  git -C "$state" add -A
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m "$1" >"$out" 2>&1
  status=$?
}

test_guard_bootstrap_installs_both_hooks_and_plan_reports_no_drift() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  rm -f "$(hooks_dir)/pre-commit" "$(hooks_dir)/pre-push"
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "==> Guard hooks" "Installed $(hooks_dir)/pre-commit" "Installed $(hooks_dir)/pre-push" \
    "No changes. This machine matches the state repo."
  local hook
  for hook in pre-commit pre-push; do
    [[ -x $(hooks_dir)/$hook ]] || fail "no $hook"
    grep -qx '# macelium-guard v[0-9]*' "$(hooks_dir)/$hook" || fail "$hook has no marker"
  done
  run plan --notify
  assert_status 0
  assert_contains "$out" " guard=clean notified=no"
}

test_guard_hooks_refuse_a_commit_and_a_push_made_by_hand_with_a_secret() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  export STUB_GITLEAKS_FINDS=1
  commit_by_hand secret
  assert_status 1
  assert_contains "$out" "macelium-guard: gitleaks found what look like secrets, so the commit is refused"
  [[ $(git -C "$state" rev-list --count HEAD) == 1 ]] || fail "it committed"
  # A commit the hook does not run on, then the push.
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --no-verify -m secret
  : >"$STUB_LOG"
  git -C "$state" push -q origin HEAD >"$out" 2>&1
  status=$?
  assert_status 1
  assert_contains "$out" "macelium-guard: gitleaks found what look like secrets, so the push is refused"
  assert_contains "$STUB_LOG" "gitleaks git --log-opts=$(git -C "$state" rev-parse HEAD) --not --remotes=origin "
  [[ $(git -C "$state" rev-parse HEAD) != $(git --git-dir="$sandbox/state.git" rev-parse HEAD) ]] || fail "it pushed"
}

test_guard_hooks_let_a_clean_commit_and_push_through() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  commit_by_hand clean
  assert_status 0
  assert_contains "$STUB_LOG" "gitleaks git --pre-commit --staged --no-banner --redact --verbose --log-level warn --exit-code 3 --gitleaks-ignore-path $state $state"
  git -C "$state" push -q origin HEAD 2>"$out" || fail "the push failed: $(cat "$out")"
}

test_guard_hook_refuses_an_allowlist_it_would_read_but_the_commit_does_not_take() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  echo staged >"$state/staged"
  git -C "$state" add staged
  echo home/dot_zshrc:generic-api-key:1 >"$state/.gitleaksignore"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m staged >"$out" 2>&1
  status=$?
  assert_status 1
  assert_contains "$out" "has changes to the secret scan's allowlist that are not staged, which gitleaks would read: .gitleaksignore; the commit is refused"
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
  run plan
  assert_status 2
  assert_contains "$out" "macelium's pre-commit hook protects against accidentally committing secrets into source control. Another hook has replaced it:"
  # A hook not macelium's is asked about on its own, and reinstalling it is
  # the default.
  run_tty '' r y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Guard hooks (2)" "pre-commit hook   replaced by another hook" \
    "── 1 of 2 · pre-commit hook · replaced by another hook" \
    "macelium's pre-commit hook protects against accidentally committing secrets into source control. Another hook has replaced it:" \
    "r) Reinstall macelium's hook, and keep the other one running as pre-commit.local" "s) Skip for now, leaving commits unchecked" \
    "Choose r or s [r]:" "── 2 of 2 · pre-push hook · replaced by another hook" "s) Skip for now, leaving pushes unchecked" \
    "Install   pre-commit hook" "Go ahead? [Y/n]"
  assert_not_contains "$out" "replaced by another hook → "
  assert_not_contains "$out" "Go through each"
  grep -qx '# macelium-guard v[0-9]*' "$dir/pre-commit" || fail "pre-commit is not macelium's"
  grep -qF 'own pre-commit' "$dir/pre-commit.local" || fail "pre-commit.local is not the own hook"
  : >"$STUB_LOG"
  commit_by_hand chained
  assert_status 0
  assert_order "$STUB_LOG" "own pre-commit 0" "gitleaks git --pre-commit --staged"
  export OWN_FAILS=1
  commit_by_hand refused
  assert_status 1
  unset OWN_FAILS
  : >"$STUB_LOG"
  git -C "$state" push -q origin HEAD 2>"$out" || fail "the push failed: $(cat "$out")"
  local head
  head=$(git -C "$state" rev-parse HEAD)
  assert_order "$STUB_LOG" "own pre-push origin $sandbox/state.git" "own pre-push read HEAD $head refs/heads/" \
    "gitleaks git --log-opts=$head --not --remotes=origin"
}

# A hook whose reinstall loses and moves nothing (deleted, an older version,
# not executable) is reinstalled on the go-ahead without a question; one that
# is not macelium's or was edited is asked about first.
test_guard_reports_each_change_to_a_hook_and_apply_reinstalls_it() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  local dir change want answers
  dir=$(hooks_dir)
  for change in deleted unmarked version content mode; do
    case $change in
      deleted) rm "$dir/pre-push" ; want="pre-push: missing from $dir" answers=(y) ;;
      unmarked) sed -i '' '/^# macelium-guard v/d' "$dir/pre-push" ; want="macelium's pre-push hook protects against accidentally pushing secrets into source control. Another hook has replaced it:" answers=(r y) ;;
      version) sed -i '' 's/^# macelium-guard v.*/# macelium-guard v0/' "$dir/pre-push" ; want="pre-push: macelium-guard v0, and this macelium writes v" answers=(y) ;;
      content) echo 'exit 0' >>"$dir/pre-push" ; want="macelium's pre-push hook protects against accidentally pushing secrets into source control. It has been edited on this Mac:" answers=(r y) ;;
      mode) chmod -x "$dir/pre-push" ; want="pre-push: $dir/pre-push is not executable, so git does not run it" answers=(y) ;;
    esac
    run plan
    assert_status 2
    assert_order "$out" "Guard hooks (the secret scan of commits and pushes made by hand)" "$want" "Plan: 1 to change"
    run plan --notify
    assert_contains "$out" " guard=drift notified="
    run_tty "${answers[@]}" -- "$tool" apply
    assert_status 0
    assert_order "$out" "Install   pre-push hook" "Go ahead? [Y/n]" "==> Guard hooks" "Installed $dir/pre-push" "Apply complete"
    if ((${#answers[@]} == 1)); then
      assert_order "$out" "guard hook needs installing"
      assert_not_contains "$out" "── Guard hooks"
    else
      assert_contains "$out" "r) Reinstall macelium's hook, "
    fi
    # Reinstalling over the unmarked hook moved it aside, where it would run
    # first and keep the next change from starting from macelium's alone.
    rm -f "$dir/pre-push.local"
    run plan
    assert_status 0
  done
}

# Takes a scope and its config's file. Fails the test unless, with
# core.hooksPath set there, plan reports drift with only Skip, naming the
# directory, and apply writes nothing in it.
assert_guard_writes_nothing_in() {
  local dir=$1 why=$2
  run plan
  assert_status 2
  assert_contains "$out" "pre-commit: missing from $dir ($why, where macelium writes no hooks: to scan commits and pushes made by hand, put the hook in $dir yourself)"
  assert_contains "$out" "Plan: 0 to change, 0 to upgrade, 2 undecided."
  run_tty -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Guard hooks (2)" "put the hook in $dir yourself) (skipped)" "No changes made."
  [[ ! -e $dir/pre-commit && ! -e $dir/pre-push ]] || fail "it wrote in $dir"
}

test_guard_writes_nothing_where_core_hooks_path_is_set_globally() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  mkdir -p "$HOME/hooks"
  git config --global core.hooksPath "$HOME/hooks"
  assert_guard_writes_nothing_in "$HOME/hooks" "core.hooksPath is set in git's global config"
  run_tty -- "$harness" __bootstrap "$state"
  assert_order "$out" "==> Guard hooks" "Not installed: pre-commit: missing from $HOME/hooks" "Steps:" "skipped Guard hooks"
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
  run plan
  assert_contains "$out" "pre-commit: missing from $sandbox/own-hooks"
  run_tty y -- "$tool" apply
  assert_contains "$out" "2 guard hooks need installing"
  assert_status 0
  [[ -x $sandbox/own-hooks/pre-commit && -x $sandbox/own-hooks/pre-push ]] || fail "not installed"
  run plan
  assert_status 0
}

test_guard_hooks_scan_the_linked_worktree_they_run_in() {
  make_state macelium.conf $'contract 1\n'
  out=$sandbox/out
  local tree=$sandbox/linked
  git -C "$state" worktree add -q -b linked "$tree"
  echo other:generic-api-key:1 >"$tree/.gitleaksignore"
  git -C "$tree" add .gitleaksignore
  : >"$STUB_LOG"
  git -C "$tree" -c user.name=test -c user.email=test@example.com commit -q -m linked 2>"$out" || fail "the commit failed: $(cat "$out")"
  assert_contains "$STUB_LOG" "gitleaks git --pre-commit --staged --no-banner --redact --verbose --log-level warn --exit-code 3 --gitleaks-ignore-path $tree $tree"
  : >"$STUB_LOG"
  git -C "$tree" push -q origin linked 2>"$out" || fail "the push failed: $(cat "$out")"
  assert_contains "$STUB_LOG" "--gitleaks-ignore-path $tree $tree"
  assert_not_contains "$STUB_LOG" "--gitleaks-ignore-path $state "
}

# A hook that is not macelium's while <hook>.local exists too cannot be
# installed: apply shows what to do and skips it, so an adoption in the same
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
  run_tty m y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Guard hooks (1)" "merge them into $dir/pre-push.local and remove $dir/pre-push before reinstalling (skipped)" \
    "Keep and adopt   brew: cask firefox" "Skip for now     pre-push hook" "Go ahead? [Y/n]" "Apply complete"
  assert_not_contains "$out" "==> Guard hooks"
  [[ $(git --git-dir="$sandbox/state.git" rev-list --count HEAD) == $((before + 1)) ]] || fail "the adoption was not pushed"
  grep -qF 'own' "$dir/pre-push" || fail "the hook was replaced"
}
