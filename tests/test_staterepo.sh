# shellcheck shell=bash disable=SC2154,SC2034 # tests/lib.sh sets tool, sandbox, eof, and reads out, err and status
# The state repo's one write path, internal/staterepo, as setup and init take
# it. Its own Go tests cover the preconditions, the writers, and what a gate
# scans after an edit made during the review.

# The guided setup's fakes, guided_mac and the rest, without test_setup.sh's
# tests, which run from that file.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_setup.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_setup/ { print $3 }')

# Takes the state repo's path. Fails the test unless every gitleaks call,
# but the scans of a file's text before its capture, scans it, reading its allowlist, with no dir or detect scan.
assert_gitleaks_scans() {
  local line n=0
  while IFS= read -r line; do
    [[ $line == "gitleaks git "* ]] || fail "not a gitleaks git scan: $line"
    [[ $line == *" --gitleaks-ignore-path $1 "* && $line == *" $1" ]] || fail "not of $1: $line"
    ((++n))
  done < <(grep '^gitleaks ' "$STUB_LOG" | grep -v '^gitleaks stdin ')
  ((n > 0)) || fail "no gitleaks call"
}

test_staterepo_setup_commits_nothing_on_a_finding_whatever_is_answered() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_GITLEAKS_FINDS=1
  local answer
  for answer in "$down" "$down$down" "$eof"; do
    rm -f "$STUB_LOG.signed-in"
    : >"$STUB_LOG"
    # The path, the visibility, then the remedy.
    if [[ $answer == "$eof" ]]; then
      run_tty '' me "$down" '' '' "$eof" "$eof" -- macelium-setup
    else
      run_tty '' me "$down" '' '' "$answer" -- macelium-setup
    fi
    assert_status 1
    assert_order "$out" "Finding:     export API_TOKEN=REDACTED" "Which remedy?" \
      "Remove the secret from its file, then run macelium setup again" \
      "Move it to this Mac's local overlay, such as ~/.zshrc.local" \
      "Mark it a false positive: add its fingerprint to"
    assert_not_contains "$out" "API_TOKEN=abc"
    assert_not_contains "$out" "==> Committing"
    [[ -z $(git -C "$HOME/.local/share/macelium/macelium-state" rev-list --all) ]] || fail "it committed on $answer"
    [[ ! -e $HOME/.local/share/macelium/macelium-state/.gitleaksignore ]] || fail "it wrote .gitleaksignore on $answer"
    assert_not_contains "$STUB_LOG" "gh repo create"
    assert_gitleaks_scans "$HOME/.local/share/macelium/macelium-state"
  done
}

test_staterepo_setup_takes_the_fingerprint_remedy_into_the_same_commit() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_GITLEAKS_FINDS=1
  # The path, the visibility, the fingerprint remedy, then the review's yes.
  run_tty '' me "$down" '' '' "$down$down$down" '' -- macelium-setup
  assert_status 0
  local repo=$HOME/.local/share/macelium/macelium-state
  [[ $(cat "$repo/.gitleaksignore") == home/dot_zshrc:generic-api-key:1 ]] || fail ".gitleaksignore: $(cat "$repo/.gitleaksignore")"
  [[ $(git -C "$repo" rev-list --count HEAD) == 1 ]] || fail "more than one commit"
  [[ $(git -C "$repo" show --format= --name-only HEAD) == $'.gitleaksignore\nmacelium.conf' ]] ||
    fail "committed: $(git -C "$repo" show --format= --name-only HEAD)"
  [[ $(grep -A 1 -F "This change edits the secret scan's allowlist: .gitleaksignore." "$out" | tail -n 1) == \
    "Commit this and push it to me/macelium-state?"* ]] || fail "the allowlist line is not above the prompt"
  assert_order "$out" "+home/dot_zshrc:generic-api-key:1" "This change edits the secret scan's allowlist"
  [[ $(grep -c '^gitleaks git --pre-commit --staged' "$STUB_LOG") == 2 ]] || fail "the staged changes were not scanned again"
  assert_gitleaks_scans "$repo"
  assert_pushed "$sandbox/github/me/macelium-state.git"
}

test_staterepo_setup_scans_the_whole_history_before_the_first_push() {
  guided_mac
  git init -q --bare "$sandbox/empty.git"
  git config --global url."file://$sandbox/empty.git".insteadOf https://git.example.org/me/empty
  mkdir -p "$HOME/.local/share/macelium/empty"
  run_tty "$down" https://git.example.org/me/empty '' '' -- macelium-setup
  assert_status 0
  assert_contains "$STUB_LOG" "gitleaks git --log-opts=HEAD --no-banner"
  assert_not_contains "$STUB_LOG" "--not --remotes"
  assert_gitleaks_scans "$HOME/.local/share/macelium/empty"
  assert_pushed "$sandbox/empty.git"
}

test_staterepo_init_commits_nothing_on_a_finding() {
  local repo=$sandbox/state
  export STUB_BREW_DUMP='brew "jq"' STUB_GITLEAKS_FINDS=1
  git config --global user.name 'Git Name'
  git config --global user.email git@example.com
  run_tty '' '' -- "$harness" __capture "$repo"
  assert_status 1
  assert_order "$out" "Finding:     export API_TOKEN=REDACTED" \
    "Mark it a false positive: add these lines to $repo/.gitleaksignore, then run macelium setup to commit and push it:" \
    "       home/dot_zshrc:generic-api-key:1" "macelium setup: gitleaks found what look like secrets in $repo, so nothing was committed"
  [[ -z $(git -C "$repo" rev-list --all) ]] || fail "it committed"
  assert_gitleaks_scans "$repo"
}

test_staterepo_no_code_bypasses_the_hooks_or_stages_everything() {
  local found
  found=$(grep -rnE -e '--no-verify' -e '"add", "-A"' -e 'add -A' "$(dirname "$tool")/internal") || true
  [[ -z $found ]] || fail "found: $found"
}
