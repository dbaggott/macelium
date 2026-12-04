# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# publish pr: an adoption for all Macs goes to a new branch, built in a
# temporary worktree and opened as a pull request, leaving the checkout as
# it is; the adopted item then awaits the pull request, which plan lists
# and apply leaves alone, until gh reports it merged, with the checkout
# not behind, or closed.

export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

# Takes a domain and the plist entries of its preferences, which the
# defaults stub then exports.
prefs() {
  export STUB_DEFAULTS_DIR=$sandbox/defaults
  mkdir -p "$STUB_DEFAULTS_DIR"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict>%s</dict></plist>\n' "$2" >"$STUB_DEFAULTS_DIR/$1.plist"
}

local_list() {
  echo "$HOME/.config/macelium/macos.local.sh"
}

pending() {
  echo "$HOME/.local/state/macelium/pending.json"
}

url=https://github.com/example/state/pull/1

# Takes the state gh reports of the pull request.
pr_state() {
  export STUB_GH_PR_STATE=$sandbox/pr-state
  echo "$1" >"$STUB_GH_PR_STATE"
}

# A state repo publishing by pr, one of whose settings differs on this Mac.
pr_repo() {
  make_state macelium.conf $'contract 2\npublish pr\n' \
    macos.sh $'setting com.example.mac speed int 2 # shared\nsetting com.example.mac other int 1\n'
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>1</integer>'
  export_author
  pr_state OPEN
}

# Adopts the setting for all Macs: its choice is 2, after the repo's
# version, or the one given, such as 3 for an overridden setting.
adopt_all() {
  run_tty m "${1:-2}" y y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Put in the repo, all Macs"
  assert_contains "$out" "(a pull request to state)"
}

# Prints the branches macelium pushed to the bare remote.
pushed_branches() {
  git --git-dir="$sandbox/state.git" for-each-ref --format='%(refname:short)' 'refs/heads/macelium/'
}

# Takes how: merge or squash. Merges the branch pushed into the bare
# remote's default branch from another clone, as GitHub would.
merge_pr() {
  local branch
  branch=$(pushed_branches)
  git clone -q "$sandbox/state.git" "$sandbox/other"
  if [[ $1 == squash ]]; then
    git -C "$sandbox/other" merge -q --squash "origin/$branch" >/dev/null
    git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -m "squashed"
  else
    git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com merge -q --no-ff -m merged "origin/$branch"
  fi
  git -C "$sandbox/other" push -q
}

# Prints the checkout's HEAD, index and working tree.
checkout_snapshot() {
  git -C "$state" symbolic-ref HEAD
  git -C "$state" rev-parse HEAD
  git -C "$state" ls-files --stage
  git -C "$state" status --porcelain --ignored
  find "$state" -path "$state/.git" -prune -o -type f -print | sort | xargs shasum
}

test_publish_pr_pushes_a_branch_opens_its_pr_and_leaves_the_checkout_as_it_was() {
  pr_repo
  local before base
  before=$(checkout_snapshot)
  base=$(git -C "$state" symbolic-ref --short HEAD)
  adopt_all
  assert_contains "$out" "Publishes to $sandbox/state.git, branch macelium/"
  assert_contains "$out" ", by pr."
  local branch
  branch=$(pushed_branches)
  [[ $branch =~ ^macelium/$(hostname -s)-[0-9]{8}-[0-9]{6}$ ]] || fail "the remote's macelium branches: $branch"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --unified=0 "$branch" | grep '^[-+][^-+]') == \
    $'-setting com.example.mac speed int 2 # shared\n+setting com.example.mac speed int 5 # shared' ]] ||
    fail "the branch's diff: $(git --git-dir="$sandbox/state.git" show "$branch")"
  assert_contains "$STUB_LOG" "gh pr create --head $branch --base $base --title macelium: adopt 1 change from $(hostname -s) --body macos:com.example.mac:speed"
  assert_contains "$out" "Opened $url"
  [[ $(checkout_snapshot) == "$before" ]] || fail "the checkout changed: $(diff <(echo "$before") <(checkout_snapshot))"
  [[ $(git -C "$state" worktree list | wc -l) -eq 1 ]] || fail "a worktree stays: $(git -C "$state" worktree list)"
  [[ -z $(git -C "$state" branch --list 'macelium/*') ]] || fail "the branch stays in the checkout"
  [[ $(cat "$state/macos.sh") == $'setting com.example.mac speed int 2 # shared\nsetting com.example.mac other int 1' ]] ||
    fail "macos.sh: $(cat "$state/macos.sh")"
}

test_publish_pr_runs_both_gates_in_the_worktree() {
  pr_repo
  adopt_all
  local tree
  tree=$(grep -m 1 '^gitleaks git --pre-commit --staged ' "$STUB_LOG" | awk '{ print $NF }')
  [[ -n $tree && $tree != "$state" && $tree == */macelium-pr-*/state ]] || fail "gate 1 scanned: $tree"
  # gitleaks git --pre-commit --staged, then --log-opts="HEAD --not
  # --remotes=origin", each on the worktree, reading its allowlist, from it;
  # and the guard hooks' calls, too.
  assert_order "$STUB_LOG" "gitleaks git --pre-commit --staged --no-banner --redact --verbose --log-level warn --exit-code 3 --gitleaks-ignore-path $tree --report-format" \
    "gitleaks git --log-opts=HEAD --not --remotes=origin --no-banner --redact --verbose --log-level warn --exit-code 3 --gitleaks-ignore-path $tree --report-format"
  local line next n=0
  while IFS= read -r line && IFS= read -r next; do
    [[ $line == *" --gitleaks-ignore-path $tree "* && $line == *" $tree" ]] || fail "not of the worktree: $line"
    [[ $next == "gitleaks-cwd $tree" ]] || fail "$line ran in: $next"
    ((++n))
  done < <(grep -A 1 '^gitleaks git ' "$STUB_LOG" | grep -v '^--$')
  ((n >= 2)) || fail "only $n gitleaks calls"
}

test_publish_pr_lists_the_item_as_awaiting_and_apply_leaves_it() {
  pr_repo
  adopt_all
  : >"$STUB_LOG"
  run plan
  assert_status 0
  assert_order "$out" "Adopted, awaiting $url" "  macos: com.example.mac speed: 5 → 2" \
    "No changes. This machine matches the state repo, but for the adoptions awaiting their pull requests."
  assert_not_contains "$out" "macOS settings"
  assert_contains "$STUB_LOG" "gh pr view $url --json state --jq .state"
  run_tty -- "$tool" apply
  assert_status 0
  assert_order "$out" "No changes. This machine matches the state repo, but for the adoptions awaiting their pull requests." \
    "Adopted, awaiting $url" "  macos: com.example.mac speed: 5 → 2"
  assert_not_contains "$out" "Go ahead?"
  assert_not_contains "$STUB_LOG" "defaults write"
  grep -qF "macos:com.example.mac:speed" "$(pending)" || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_restores_the_rest_leaving_the_awaiting_item_out() {
  pr_repo
  adopt_all
  prefs com.example.mac '<key>speed</key><integer>5</integer><key>other</key><integer>9</integer>'
  : >"$STUB_LOG"
  run_tty r y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 macOS setting differs" "Adopted, awaiting $url" "── macOS settings (1)" "com.example.mac other: 9 → 1"
  assert_contains "$STUB_LOG" "defaults write com.example.mac other"
  assert_not_contains "$STUB_LOG" "defaults write com.example.mac speed"
}

test_publish_pr_drops_the_record_once_merged_and_pulled() {
  pr_repo
  adopt_all
  merge_pr merge
  pr_state MERGED
  git -C "$state" pull -q
  run plan
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
  assert_not_contains "$out" "awaiting"
  [[ ! -e $(pending) ]] || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_drops_the_record_of_a_squash_merge_once_the_checkout_is_not_behind() {
  pr_repo
  adopt_all
  merge_pr squash
  pr_state MERGED
  local branch
  branch=$(pushed_branches)
  git --git-dir="$sandbox/state.git" merge-base --is-ancestor "$branch" HEAD && fail "the branch is an ancestor of the squash"
  # The fetch finds the checkout behind, so the record stays.
  run plan
  assert_status 2
  assert_contains "$out" "Adopted, awaiting $url"
  grep -qF "macos:com.example.mac:speed" "$(pending)" || fail "pending.json: $(cat "$(pending)")"
  git -C "$state" pull -q
  run plan
  assert_status 0
  assert_not_contains "$out" "awaiting"
  [[ ! -e $(pending) ]] || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_drops_the_record_of_a_closed_pr_and_shows_the_item_as_drift() {
  pr_repo
  adopt_all
  pr_state CLOSED
  run plan
  assert_status 2
  assert_order "$out" "macOS settings" "com.example.mac speed: 5 → 2"
  assert_not_contains "$out" "awaiting"
  [[ ! -e $(pending) ]] || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_plan_notify_leaves_the_pending_file() {
  pr_repo
  adopt_all
  pr_state CLOSED
  local before
  before=$(shasum "$(pending)")
  run plan --notify
  # The record would drop, so the item shows as drift, but the file stays.
  assert_status 2
  [[ $(shasum "$(pending)") == "$before" ]] || fail "pending.json changed: $(cat "$(pending)")"
}

test_publish_pr_removes_a_replaced_override_only_once_merged() {
  pr_repo
  mkdir -p "$HOME/.config/macelium"
  printf '# Mine\nsetting com.example.mac speed int 3 # local\n' >"$(local_list)"
  adopt_all 3
  local kept=$'# Mine\nsetting com.example.mac speed int 3 # local'
  [[ $(cat "$(local_list)") == "$kept" ]] || fail "macos.local.sh while open: $(cat "$(local_list)")"
  grep -qF '"drop_override": true' "$(pending)" || fail "pending.json: $(cat "$(pending)")"
  run plan
  assert_status 0
  [[ $(cat "$(local_list)") == "$kept" ]] || fail "macos.local.sh after plan while open: $(cat "$(local_list)")"
  merge_pr merge
  pr_state MERGED
  git -C "$state" pull -q
  run plan
  assert_status 0
  assert_contains "$out" "Wrote $(local_list)"
  [[ $(cat "$(local_list)") == '# Mine' ]] || fail "macos.local.sh after the merge: $(cat "$(local_list)")"
  [[ ! -e $(pending) ]] || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_leaves_a_replaced_override_when_the_pr_closes() {
  pr_repo
  mkdir -p "$HOME/.config/macelium"
  printf '# Mine\nsetting com.example.mac speed int 3 # local\n' >"$(local_list)"
  adopt_all 3
  pr_state CLOSED
  run plan
  assert_status 2
  [[ $(cat "$(local_list)") == $'# Mine\nsetting com.example.mac speed int 3 # local' ]] ||
    fail "macos.local.sh: $(cat "$(local_list)")"
  [[ ! -e $(pending) ]] || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_converges_no_dotfile_and_shows_it_as_drift_after_the_merge() {
  make_state macelium.conf $'contract 2\npublish pr\n' .chezmoiroot $'home\n' home/dot_config/app/plain $'shared\n'
  mkdir -p "$HOME/.config/app"
  printf 'shared\nmine\n' >"$HOME/.config/app/plain"
  export STUB_CHEZMOI_STATUS=$'MM .config/app/plain\n' STUB_CHEZMOI_SOURCES=$'.config/app/plain\tdot_config/app/plain'
  export_author
  pr_state OPEN
  run_tty m 2 y y -- "$tool" apply
  assert_status 0
  local tree
  tree=$(grep -m 1 '^gitleaks git --pre-commit --staged ' "$STUB_LOG" | awk '{ print $NF }')
  assert_contains "$STUB_LOG" "chezmoi --source $tree/home re-add $HOME/.config/app/plain"
  [[ $(git --git-dir="$sandbox/state.git" show "$(pushed_branches):home/dot_config/app/plain") == $'shared\nmine' ]] ||
    fail "the branch's source: $(git --git-dir="$sandbox/state.git" show "$(pushed_branches):home/dot_config/app/plain")"
  run plan
  assert_status 0
  assert_contains "$out" "Adopted, awaiting $url"
  merge_pr merge
  pr_state MERGED
  git -C "$state" pull -q
  run plan
  assert_status 2
  assert_order "$out" "Files" ".config/app/plain"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(cat "$HOME/.config/app/plain") == $'shared\nmine' ]] || fail "the live file: $(cat "$HOME/.config/app/plain")"
  [[ ! -e $(pending) ]] || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_settings_leaves_a_setting_awaiting_its_pr() {
  pr_repo
  adopt_all
  : >"$STUB_LOG"
  run settings
  assert_status 0
  assert_not_contains "$STUB_LOG" "defaults write com.example.mac speed"
}

# The edit that would keep brew bundle off an adopted entry is in the
# worktree, which brew bundle does not read, so apply stops before the
# go-ahead.
test_publish_pr_stops_before_the_go_ahead_on_an_adopted_entry_spanning_lines() {
  make_state macelium.conf $'contract 2\npublish pr\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export_author
  export STUB_BREW_MISSING='Formula wget'
  run_tty m 2 -- "$tool" apply
  assert_status 1
  assert_contains "$out" "adopted with no edit that can stop it"
  assert_not_contains "$out" "Go ahead?"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  [[ -z $(pushed_branches) ]] || fail "pushed $(pushed_branches)"
}

# gh opens the pull request in the repo the branch is pushed to.
test_publish_pr_opens_the_pr_in_the_repo_pushed_to() {
  pr_repo
  git -C "$state" remote set-url origin https://github.com/example/state.git
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state.git
  adopt_all
  assert_contains "$STUB_LOG" " --repo github.com/example/state"
}

# A push URL that only ssh config or insteadOf resolves, such as an ssh
# host alias, is left to gh to resolve: it names no --repo.
test_publish_pr_leaves_an_aliased_push_url_to_gh() {
  pr_repo
  git -C "$state" remote set-url origin git@github-work:example/state.git
  git config --global url."file://$sandbox/state.git".insteadOf git@github-work:example/state.git
  adopt_all
  local create
  create=$(grep '^gh pr create ' "$STUB_LOG")
  [[ -n $create && $create != *" --repo "* ]] || fail "gh pr create: $create"
}

# An item that shares the adopted one's key but is of another kind, such as
# the same package's upgrade, is not held.
test_publish_pr_holds_only_the_adopted_kind_of_a_key() {
  make_state macelium.conf $'contract 2\npublish pr\n' Brewfile $'brew "hello"\n'
  export_author
  pr_state OPEN
  export STUB_BREW_UNLISTED_CASKS=firefox
  run_tty 2 y y -- "$tool" apply
  assert_status 0
  export STUB_BREW_OUTDATED='Cask firefox'
  run plan
  assert_order "$out" "Adopted, awaiting $url" "brew: cask firefox" "Homebrew: upgrades available" "  Cask firefox"
  grep -qF '"kind": "unlisted"' "$(pending)" || fail "pending.json: $(cat "$(pending)")"
}

test_publish_pr_plan_notify_holds_a_merged_item_whose_override_is_still_to_go() {
  pr_repo
  mkdir -p "$HOME/.config/macelium"
  printf '# Mine\nsetting com.example.mac speed int 3 # local\n' >"$(local_list)"
  adopt_all 3
  merge_pr merge
  pr_state MERGED
  git -C "$state" pull -q
  local before
  before=$(shasum "$(pending)" "$(local_list)")
  run plan --notify
  assert_status 0
  [[ $(shasum "$(pending)" "$(local_list)") == "$before" ]] || fail "plan --notify wrote"
}
