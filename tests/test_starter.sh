# shellcheck shell=bash disable=SC2154,SC2034 # tests/lib.sh sets sandbox, eof and down, and reads out and status
# What setup starts a new state repo with, in an empty repo on a host other
# than GitHub.

url=https://git.example.org/me/new

# A Mac whose gh is signed in as $STUB_GH_USER, a gh api user reply, when that
# is set, and else signed out. The new state repo's checkout goes to $repo.
starter_mac() {
  repo=$HOME/.local/share/macelium/new
  # Not ~/.gitconfig, for a Mac that has none.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git init -q --bare -b main "$sandbox/new.git"
  git config --global url."file://$sandbox/new.git".insteadOf "$url"
  cat >"$sandbox/bin/gh" <<'STUB'
#!/bin/bash
[[ -n ${STUB_GH_USER:-} ]] || exit 1
case "$1 ${2:-}" in
  "auth status") exit 0 ;;
  "api --hostname") [[ ${4:-} != user ]] || printf '%s\n' "$STUB_GH_USER" ;;
esac
STUB
  chmod +x "$sandbox/bin/gh"
  unset STUB_GH_USER
}

# A git identity, which the name and email default to.
git_user() {
  git config --global user.name 'Git Name'
  git config --global user.email git@example.com
}

# Takes the answers from the git name on. Runs setup, its bootstrap stubbed.
start() { run_tty "$down" "$url" '' "$@" -- macelium-setup; }

starter_files=$'.chezmoiroot\nBrewfile\nhome/.chezmoi.toml.tmpl\nhome/.chezmoidata.toml\nmacelium.conf\nmacos.sh'

test_starter_commit_holds_only_what_macelium_needs_and_names_this_mac() {
  starter_mac
  git_user
  printf 'a=1\n' >"$HOME/.zshrc"
  export STUB_BREW_UNLISTED=jq STUB_COMPUTER_NAME="Ann's Mac"
  start '' ''
  assert_status 0
  assert_order "$out" "Your git name and email, for macelium's commits and the git config your Macs share." \
    "No secrets detected in the staged changes." "==> Pushing $repo to $url" "✔ $url is ready." \
    "Next, choose what goes in it. Nothing on this Mac changes until you say go ahead," "and everything is scanned for secrets before it's committed." \
    "==> Setting up this Mac from $repo"
  assert_not_contains "$out" "Commit this and push it"
  [[ $(git --git-dir="$sandbox/new.git" ls-tree -r --name-only HEAD) == "$starter_files" ]] || fail "pushed: $(git --git-dir="$sandbox/new.git" ls-tree -r --name-only HEAD)"
  [[ $(git --git-dir="$sandbox/new.git" log --format='%(trailers:key=Macelium-Mac,valueonly,separator=)') == "Ann's Mac" ]] ||
    fail "commits: $(git --git-dir="$sandbox/new.git" log)"
  [[ $(cat "$repo/macelium.conf") == *$'\ncontract 1' ]] || fail "macelium.conf: $(cat "$repo/macelium.conf")"
  [[ $(cat "$repo/.chezmoiroot") == home ]] || fail ".chezmoiroot: $(cat "$repo/.chezmoiroot")"
  [[ $(cat "$repo/Brewfile") == 'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always' ]] || fail "Brewfile: $(cat "$repo/Brewfile")"
  ! grep -qv '^#' "$repo/macos.sh" || fail "macos.sh holds more than comments"
  assert_contains "$repo/home/.chezmoi.toml.tmpl" 'sourceDir = {{ .chezmoi.workingTree | quote }}'
  assert_contains "$repo/home/.chezmoidata.toml" 'git_name = "Git Name"'
  assert_contains "$repo/home/.chezmoidata.toml" 'git_email = "git@example.com"'
  [[ -z $(git -C "$repo" status --porcelain) ]] || fail "uncommitted: $(git -C "$repo" status --porcelain)"
}

# A run killed before the commit, and one whose push failed after it.
test_starter_a_run_ended_before_the_push_is_picked_up_with_no_review() {
  starter_mac
  git_user
  export STUB_CHEZMOI_DATA='{"git_name": "Git Name", "git_email": "git@example.com"}'
  local ended
  for ended in scan push; do
    rm -rf "$repo" "$sandbox/new.git"
    git init -q --bare -b main "$sandbox/new.git"
    if [[ $ended == scan ]]; then
      cp "$sandbox/bin/gitleaks" "$sandbox/gitleaks"
      # shellcheck disable=SC2016 # expanded when gitleaks runs
      printf '#!/bin/bash\nkill -9 $PPID\n' >"$sandbox/bin/gitleaks"
    else
      printf '#!/bin/bash\nexit 1\n' >"$sandbox/new.git/hooks/pre-receive"
      chmod +x "$sandbox/new.git/hooks/pre-receive"
    fi
    start '' ''
    [[ $status != 0 ]] || fail "it was not stopped at the $ended"
    [[ -z $(git --git-dir="$sandbox/new.git" for-each-ref) ]] || fail "it pushed"
    [[ $ended == push ]] || cp "$sandbox/gitleaks" "$sandbox/bin/gitleaks"
    rm -f "$sandbox/new.git/hooks/pre-receive"
    run_tty "$down" "$url" -- macelium-setup
    assert_status 0
    assert_order "$out" "Found a state repo not pushed yet at $repo." "✔ $repo already holds the new state repo" "==> Setting up this Mac from $repo"
    assert_not_contains "$out" "Git name"
    assert_not_contains "$out" "Commit this and push it"
    [[ $(git --git-dir="$sandbox/new.git" ls-tree -r --name-only HEAD) == "$starter_files" ]] || fail "pushed after the $ended: $(git --git-dir="$sandbox/new.git" ls-tree -r --name-only HEAD)"
    [[ $(git --git-dir="$sandbox/new.git" rev-list --count HEAD) == 1 ]] || fail "more than one commit"
  done
}

# Nothing but what setup wrote goes up unseen.
test_starter_picked_up_with_anything_more_is_reviewed() {
  starter_mac
  git_user
  export STUB_CHEZMOI_DATA='{"git_name": "Git Name", "git_email": "git@example.com"}'
  local change
  for change in "echo x >notes" "echo 'host = \"work\"' >>home/.chezmoidata.toml" "echo 'brew \"jq\"' >>Brewfile"; do
    rm -rf "$repo"
    STUB_GITLEAKS_FAILS=1 start '' ''
    assert_status 1
    (cd "$repo" && eval "$change")
    run_tty "$down" "$url" --after "Commit this and push it" n -- macelium-setup
    assert_status 0
    assert_contains "$out" "Nothing was committed or pushed."
    [[ -z $(git --git-dir="$sandbox/new.git" for-each-ref) ]] || fail "it pushed"
  done
}

# Named as an argument, an empty repo is cloned, then started the same way.
test_starter_goes_into_an_empty_repo_named_as_an_argument_and_is_picked_up_there() {
  starter_mac
  git_user
  STUB_GITLEAKS_FAILS=1 run_tty '' '' -- macelium-setup "$url"
  assert_status 1
  export STUB_CHEZMOI_DATA='{"git_name": "Git Name", "git_email": "git@example.com"}'
  run_tty -- macelium-setup "$url"
  assert_status 0
  assert_contains "$out" "✔ $repo already holds the new state repo"
  [[ $(git --git-dir="$sandbox/new.git" ls-tree -r --name-only HEAD) == "$starter_files" ]] || fail "pushed: $(git --git-dir="$sandbox/new.git" ls-tree -r --name-only HEAD)"
  assert_contains "$STUB_LOG" "Setting up this Mac from $repo tty=yes"
}

test_starter_refuses_a_clone_made_while_the_repo_was_empty_once_it_is_not() {
  starter_mac
  git clone -q "$url" "$repo" 2>/dev/null
  git clone -q "$url" "$sandbox/other" 2>/dev/null
  touch "$sandbox/other/macelium.conf"
  git -C "$sandbox/other" add -A
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -m other
  git -C "$sandbox/other" push -q
  run_tty -- macelium-setup "$url"
  assert_status 1
  assert_contains "$out" "stopped: $repo was made while $url was empty, and has none of its commits"
}

test_starter_defaults_to_the_git_config_before_gh() {
  starter_mac
  git_user
  export STUB_GH_USER='{"name":"Gh Name","id":42,"login":"gh-user"}'
  start 'Edited Name' ''
  assert_status 0
  assert_contains "$out" "Git name [Git Name]:"
  assert_contains "$out" "Git email [git@example.com]:"
  assert_contains "$repo/home/.chezmoidata.toml" 'git_name = "Edited Name"'
  assert_contains "$repo/home/.chezmoidata.toml" 'git_email = "git@example.com"'
}

test_starter_defaults_to_gh_and_commits_with_no_git_identity() {
  starter_mac
  export GIT_CONFIG_NOSYSTEM=1
  export STUB_GH_USER='{"name":"Gh Name","id":42,"login":"gh-user"}'
  start '' ''
  assert_status 0
  assert_contains "$out" "Git name [Gh Name]:"
  assert_contains "$out" "Git email [42+gh-user@users.noreply.github.com]:"
  [[ $(git -C "$repo" log -1 --format='%an <%ae> %cn <%ce>') == 'Gh Name <42+gh-user@users.noreply.github.com> Gh Name <42+gh-user@users.noreply.github.com>' ]] ||
    fail "commit: $(git -C "$repo" log -1 --format='%an <%ae> %cn <%ce>')"
}

test_starter_asks_with_no_default_when_neither_names_one() {
  starter_mac
  start 'Typed "Name"' '' typed@example.com
  assert_status 0
  assert_contains "$out" "Git name: "
  assert_contains "$repo/home/.chezmoidata.toml" 'git_name = "Typed \"Name\""'
  assert_contains "$repo/home/.chezmoidata.toml" 'git_email = "typed@example.com"'
}

test_starter_with_no_answer_writes_nothing() {
  starter_mac
  git_user
  local answer
  for answer in "$eof" "Part$eof$eof"; do
    start --after "Git name" "$answer" "$eof"
    assert_status 1
    assert_contains "$out" "stopped: no answer"
    [[ ! -e $repo ]] || fail "it wrote $repo"
  done
}

test_starter_commits_past_a_global_hook_and_signing() {
  starter_mac
  git_user
  mkdir -p "$sandbox/hooks"
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/hooks/pre-commit"
  chmod +x "$sandbox/hooks/pre-commit"
  git config --global core.hooksPath "$sandbox/hooks"
  git config --global commit.gpgsign true
  git config --global gpg.program false
  start '' ''
  assert_status 0
  [[ $(git -C "$repo" rev-list --count HEAD) == 1 ]] || fail "no commit"
}

test_ci_checks_steps_have_a_timeout() {
  local step
  for step in "Run the static checks" "Run the Go tests" "Run the shell tests"; do
    awk -v name="- name: $step" 'index($0, name) { step = 1; next } step && /^ *- / { exit } step && /timeout-minutes:/ { found = 1 } END { exit !found }' \
      "$root/.github/workflows/ci.yml" || fail "$step has no timeout-minutes"
  done
}
