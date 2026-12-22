# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# Triage in resolve: it goes through a section per component, each asking
# whether to update this Mac from the state repo for its items, decide each
# separately or skip them, and asks about every undecided item on its own;
# then it asks about the upgrades, shows what is ready to apply and asks once
# to go ahead, then writes this Mac's own files, restores the items chosen to
# update this Mac, and commits the adoptions for all Macs in one change set.

# The chezmoi data that names the adoption commit's author.
export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

# Prints the number of commits the bare remote has.
remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

own_file() {
  echo "$HOME/.config/macelium/$1"
}

# Makes items that offer only Skip: the guard hooks, with core.hooksPath set
# in git's global config, where macelium writes none.
skip_only_items() {
  mkdir -p "$HOME/hooks"
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global core.hooksPath "$HOME/hooks"
}

# A group's question has no default: an empty answer chooses nothing.
test_triage_using_the_repos_version_never_uninstalls_and_asks_about_an_unlisted_entry_with_no_default() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_UNLISTED=extra
  run_tty r --after "not in state (1)" '' s y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "1 file differs · 1 Homebrew item differs" "── Files ─" "── ~/.zshrc · changed in state" \
    "Update this machine from state  r" "Skip for now  s" "↑↓ move · enter or letter to choose · esc quit" \
    "── Homebrew ─" "  formula extra" "Add to state  m" "Keep on this machine only  l" "Uninstall  u" \
    "Skip for now  s" "choose one first: ↑↓ or a letter" "✔ Skip for now" \
    "── Ready to apply " "Update this machine from state" "    ~/.zshrc" "Skip for now" "brew: formula extra" "Go ahead?" "Changes applied"
  assert_not_contains "$out" "Ignore"
  assert_contains "$STUB_LOG" "chezmoi apply --force"
  assert_not_contains "$STUB_LOG" "brew uninstall"
}

test_triage_restores_an_unlisted_entry_only_when_chosen_on_its_own() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra STUB_BREW_UNLISTED_CASKS=firefox
  run_tty e uju y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "brew uninstall --cask firefox"
  assert_contains "$STUB_LOG" "brew uninstall extra"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

test_triage_adopts_an_unlisted_cask_for_all_macs_in_one_commit() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'# Browsers\ncask "chrome" # work\n\n# Tools\nbrew "hello"\n'
  export_author
  export STUB_BREW_UNLISTED_CASKS=firefox
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Ready to apply" "Add to state" "brew: cask firefox"
  assert_contains "$out" "Changes applied"
  [[ $(cat "$state/Brewfile") == $'# Browsers\ncask "chrome" # work\ncask "firefox"\n\n# Tools\nbrew "hello"' ]] ||
    fail "Brewfile: $(cat "$state/Brewfile")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  local diff
  diff=$(git --git-dir="$sandbox/state.git" show --format= --unified=0 HEAD | grep '^[-+][^-+]')
  [[ $diff == '+cask "firefox"' ]] || fail "the commit's diff: $diff"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%B HEAD) == "macelium: adopt 1 change from $(hostname -s)"$'\n\nbrew:cask:firefox\n\nMacelium-Mac: Test Mac' ]] ||
    fail "message: $(git --git-dir="$sandbox/state.git" log -1 --format=%B HEAD)"
  assert_not_contains "$STUB_LOG" "brew uninstall"
}

test_triage_adopts_a_formula_from_an_unlisted_third_party_tap_with_its_tap_first() {
  make_state macelium.conf $'contract 1\n' Brewfile $'tap "other/tap"\nbrew "hello"\n'
  export_author
  export STUB_BREW_UNLISTED=some/tap/tool
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$state/Brewfile") == $'tap "other/tap"\ntap "some/tap"\nbrew "hello"\nbrew "some/tap/tool", trusted: true' ]] ||
    fail "Brewfile: $(cat "$state/Brewfile")"
}

test_triage_adopts_an_unlisted_entry_for_this_mac_only_with_no_commit() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED_CASKS=firefox
  local before
  before=$(git -C "$state" rev-parse HEAD)
  run_tty l y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(own_file Brewfile.local)") == 'cask "firefox"' ]] || fail "Brewfile.local: $(cat "$(own_file Brewfile.local)")"
  [[ $(stat -f %Lp "$(own_file Brewfile.local)") == 600 ]] || fail "mode $(stat -f %Lp "$(own_file Brewfile.local)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$before" ]] || fail "it committed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
  assert_order "$out" "── Ready to apply" "Keep on this machine only" "brew: cask firefox" "Written on this machine only: $(own_file Brewfile.local)"
}

# Removing their declarations for every Mac takes a list's row each.
test_triage_offers_no_one_answer_that_removes_missing_entries() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\nbrew "jq"\n'
  export STUB_BREW_MISSING=$'Formula wget\nFormula jq'
  run_tty s y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Homebrew ─" "In state, not on this machine (2)" "1.   Formula wget" "2.   Formula jq" "Install both  r" "Ignore both on this machine  i" "Decide each  e" "✔ Skip for now"
  assert_not_contains "$out" "emove"
  assert_not_contains "$out" "in state from this machine"
}

test_triage_adding_what_only_this_mac_has_leaves_what_it_lacks_to_its_own_question() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  export STUB_BREW_MISSING='Formula wget' STUB_BREW_UNLISTED=extra
  run_tty m s n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Homebrew ─" "On this machine, not in state (1)" "formula extra" "Add to state  m" "Keep on this machine only  l" "✔ Add to state" \
    "In state, not on this machine (1)" "Formula wget" "Install  r" "✔ Skip for now" \
    "Add to state" "brew: formula extra" "Skip for now" "brew: Formula wget" "✔ Stop, change nothing" "No changes made."
  assert_not_contains "$out" "(asked on its own)"
}

# Arrow keys answer each kind of question, all typed ahead in one write:
# from nothing highlighted Up reaches the last choice, Down the first, and
# from a default each moves one away.
test_triage_answers_each_kind_of_question_with_arrow_keys() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED='Formula hello'
  run_tty "$down" "$down$down" "$up$up" -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Files ─" "── ~/.zshrc" "✔ Update this machine from state" \
    "── Homebrew upgrades (1)" "❯ Skip for now" "✔ Upgrade it" "Upgrade 1 Homebrew package" "❯ Stop, change nothing" "✔ Go ahead" "Changes applied"
  assert_contains "$STUB_LOG" "chezmoi apply --force"
}

test_triage_adopts_a_missing_entry_for_this_mac_only_by_ignoring_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  export STUB_BREW_MISSING='Formula wget'
  run_tty i y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "  Formula wget" "Install  r" "Remove from state  m" "Ignore on this machine  i" "Skip for now  s" "✔ Ignore on this machine" \
    "── Ready to apply" "Ignore on this machine" "brew: Formula wget"
  assert_not_contains "$out" "Warning:"
  [[ $(cat "$(own_file ignored)") == $'brew:wget\tformula wget' ]] || fail "ignored: $(cat "$(own_file ignored)")"
  [[ $(stat -f %Lp "$(own_file ignored)") == 600 ]] || fail "mode $(stat -f %Lp "$(own_file ignored)")"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

test_triage_adopts_a_missing_entry_from_brewfile_local_for_this_mac_only_by_deleting_it_there() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$HOME/.config/macelium"
  printf '# mine\nbrew "tree"\nbrew "jq"\n' >"$(own_file Brewfile.local)"
  export STUB_BREW_MISSING='Formula tree'
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Install  o" "Remove from Brewfile.local  l" "Skip for now  s" \
    "── Ready to apply" "Remove what's saved for this machine only" "brew: Formula tree"
  assert_not_contains "$out" "Ignore"
  [[ $(cat "$(own_file Brewfile.local)") == $'# mine\nbrew "jq"' ]] || fail "Brewfile.local: $(cat "$(own_file Brewfile.local)")"
  [[ ! -e $(own_file ignored) ]] || fail "it ignored it"
}

test_triage_refuses_an_entry_inside_a_ruby_block_and_offers_the_editor() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nif OS.mac?\n  brew "wget"\nend\n'
  export_author
  export STUB_BREW_MISSING='Formula wget'
  # The editor deletes the block, as the operator would.
  cat >"$sandbox/bin/edit" <<'EOF'
#!/bin/bash
echo "edit $1" >>"$STUB_LOG"
echo 'brew "hello"' >"$1"
EOF
  chmod +x "$sandbox/bin/edit"
  export EDITOR=edit
  run_tty m y y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Not adopted: Formula wget needs to be installed." "Brewfile: its line 3 is inside a Ruby block, so macelium won't edit it line by line." \
    "Open $state/Brewfile in your editor to make the change yourself?" "Changes applied"
  assert_contains "$STUB_LOG" "edit $state/Brewfile"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == 'brew "hello"' ]] || fail "pushed: $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile)"
}

test_triage_commits_nothing_when_the_editor_is_declined_for_a_refused_entry() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nif OS.mac?\n  brew "wget"\nend\n'
  export_author
  export STUB_BREW_MISSING='Formula wget'
  local before
  before=$(remote_commits)
  run_tty m y n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Brewfile: its line 3 is inside a Ruby block" "left undecided:"
  [[ $(remote_commits) == "$before" ]] || fail "it pushed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
}

test_triage_installs_only_the_missing_entries_chosen_restore() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  export STUB_BREW_MISSING=$'Formula hello\nFormula wget'
  run_tty e js y -- "$tool" resolve
  assert_status 0
  local read
  read=$(brew_bundle_stdin 1)
  [[ $read == *'brew "hello"'* && $read != *wget* ]] || fail "brew bundle read: $read"
}

test_triage_leaves_a_skipped_missing_entry_of_brewfile_local_out_of_its_step() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "tree"\nbrew "jq"\n' >"$(own_file Brewfile.local)"
  export STUB_BREW_MISSING='Formula tree'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  [[ $(cat "$(own_file Brewfile.local)") == $'brew "tree"\nbrew "jq"' ]] || fail "Brewfile.local changed"
}

test_triage_restores_only_the_dotfiles_and_settings_chosen() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.triage one string a\nsetting com.example.triage two string b\nrestart_on_change com.example.triage TriageApp\n'
  export STUB_CHEZMOI_STATUS=$' M .a\n M .b\n'
  run_tty e s r e sjr y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "chezmoi apply --force --recursive=false $HOME/.b"
  assert_not_contains "$STUB_LOG" "$HOME/.a"
  assert_not_contains "$STUB_LOG" "defaults write com.example.triage one"
  assert_contains "$STUB_LOG" "defaults write com.example.triage two -string b"
  assert_contains "$STUB_LOG" "killall TriageApp"
}

test_triage_runs_no_command_while_it_asks() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_BREW_MISSING='Formula hello'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run diff
  local diffed ran
  diffed=$(sort "$STUB_LOG")
  : >"$STUB_LOG"
  run_tty r m i n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes made."
  ran=$(sort "$STUB_LOG")
  [[ $ran == "$diffed" ]] || fail "ran: $(diff <(echo "$diffed") <(echo "$ran"))"
  [[ ! -e $(own_file Brewfile.local) && ! -e $(own_file ignored) ]] || fail "it wrote a file"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
}

test_triage_shows_a_skipped_item_at_the_next_diff() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED_CASKS=firefox
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r s y -- "$tool" resolve
  assert_status 0
  run diff
  assert_status 2
  assert_contains "$out" "cask firefox"
}

test_triage_commits_nothing_on_a_secret_and_changes_nothing_on_this_mac() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export_author
  # A formula whose Brewfile line looks like a secret.
  export STUB_BREW_UNLISTED=DB_PASSWORD=hunter2 STUB_BREW_UNLISTED_CASKS=firefox
  local head remote
  head=$(git -C "$state" rev-parse HEAD) remote=$(remote_commits)
  # firefox for this Mac, extra for all; then the go-ahead, then stop.
  run_tty e ljm y "$down" -- "$tool" resolve
  assert_status 1
  assert_contains "$out" 'Finding:     brew "DB_PASSWORD=REDACTED'
  assert_contains "$out" "RuleID:      macelium-password-variable"
  assert_order "$out" "Include these lines?" "stopped: nothing was committed" "Nothing on this machine was changed."
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && $(remote_commits) == "$remote" ]] || fail "it committed or pushed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the Brewfile edit stayed: $(git -C "$state" status --porcelain)"
  [[ ! -e $(own_file Brewfile.local) ]] || fail "it wrote Brewfile.local"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

# R23: scheduled-check writes nothing macelium writes but, as diff does, the
# remote-tracking refs its fetch updates and the fast-forward of the checkout
# to them, and the state directory's last-check, the time of the last check,
# which only its own schedule reads, and its lock, which every run that
# fetches or writes takes: not the state repo's config or hooks, its working
# tree, index, local branches and HEAD past the fast-forward, any of this
# Mac's own files, the rest of the state directory or the resolve log.
test_scheduled_check_changes_nothing_macelium_writes() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' \
    macos.sh $'setting com.example.notify greeting string hello\n' \
    apps/one/after-apply $'echo ran\n'
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_BREW_MISSING='Formula hello'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  mkdir -p "$HOME/.config/macelium" "$HOME/.local/state/macelium"
  printf 'brew "tree"\n' >"$(own_file Brewfile.local)"
  printf '' >"$(own_file ignored)"
  printf 'setting com.example.notify other string x\n' >"$(own_file macos.local.sh)"
  echo old >"$HOME/.local/state/macelium/apps-hooks.sha"
  local old_check
  old_check=$(date -u -v-3d +%Y-%m-%dT%H:%M:%SZ)
  echo "$old_check" >"$HOME/.local/state/macelium/last-check"
  mkdir -p "$HOME/Library/Logs/macelium"
  echo earlier >"$HOME/Library/Logs/macelium/resolve.log"
  # A hook missing and one changed, which the guard check reports.
  local hooks
  hooks=$(git -C "$state" rev-parse --path-format=absolute --git-common-dir)/hooks
  rm "$hooks/pre-commit"
  echo '#!/bin/bash' >"$hooks/pre-push"
  # The remote moves on, so the fetch has something to update.
  git clone -q "$sandbox/state.git" "$sandbox/other"
  echo more >"$sandbox/other/more"
  git -C "$sandbox/other" add more
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -m more
  git -C "$sandbox/other" push -q
  snapshot() {
    git -C "$state" status --porcelain --ignored
    git -C "$state" ls-files --stage
    git -C "$state" for-each-ref refs/heads
    git -C "$state" rev-parse HEAD
    git -C "$state" symbolic-ref HEAD
    cat "$state/.git/config"
    find "$hooks" "$HOME/.config/macelium" "$HOME/.local/state/macelium" "$HOME/Library/Logs" -mindepth 1 ! -name last-check ! -name lock | sort | xargs ls -ld
    find "$hooks" "$HOME/.config/macelium" "$HOME/.local/state/macelium" "$HOME/Library/Logs" -type f ! -name last-check ! -name lock | sort | xargs cat
    find "$state" -path "$state/.git" -prune -o -type f -print | sort | xargs shasum
  }
  local before head
  before=$(snapshot)
  head=$(git -C "$state" rev-parse HEAD)
  run scheduled-check
  assert_status 2
  assert_contains "$out" " guard=drift outdated=clean tended=skipped:dev notified="
  [[ $(git -C "$state" rev-parse HEAD) == $(git --git-dir="$sandbox/state.git" rev-parse HEAD) ]] ||
    fail "the checkout was not fast-forwarded"
  # Undone, the fast-forward leaves the checkout as it was.
  git -C "$state" reset -q --keep "$head"
  local check
  check=$(cat "$HOME/.local/state/macelium/last-check")
  [[ $check =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ && $check > $old_check ]] ||
    fail "last-check was not written: $check"
  [[ $(snapshot) == "$before" ]] || fail "it changed: $(diff <(echo "$before") <(snapshot))"
  [[ $(git -C "$state" rev-parse origin/HEAD 2>/dev/null || git -C "$state" rev-parse '@{upstream}') == $(git --git-dir="$sandbox/state.git" rev-parse HEAD) ]] ||
    fail "the fetch did not update the remote-tracking ref"
}

# Updating this Mac from the state repo is r, for the version it keeps; t,
# its key before, answers nothing.
test_triage_t_answers_nothing_and_r_updates_this_mac() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty --after "↑↓ move" t '' r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Update this machine from state  r" "choose one first: ↑↓ or a letter" \
    "✔ Update this machine from state" "Changes applied"
}

test_triage_asks_a_sections_question_again_on_an_answer_it_does_not_know_then_asks_about_the_upgrades() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty --after "↑↓ move" x '' r u y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "1 file differs · 1 Homebrew upgrade" "choose one first: ↑↓ or a letter" "✔ Update this machine from state" \
    "── Homebrew upgrades (1) " "Formulae:" "    hello" "✔ Upgrade it" \
    "Update this machine from state" "    ~/.zshrc" "Upgrade 1 Homebrew package" "Go ahead?" "Changes applied"
  assert_order "$HOME/Library/Logs/macelium/resolve.log" "Homebrew upgrades (1): Upgrade it" "brew brew:formula:hello" "Decisions:" "Go ahead? yes"
  assert_not_contains "$out" "upgrades run with"
}

test_triage_lists_items_with_nothing_to_choose_without_asking_and_still_asks_the_go_ahead() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  skip_only_items
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Guard hooks ─" "(skipped)" "── Ready to apply " \
    "Update this machine from state" "    ~/.zshrc" "Skip for now" "Go ahead?" "Changes applied"
  [[ $(grep -c "✔" "$out") == 2 ]] || fail "asked about the guard hooks"
}

# Takes GitHub's visibility of the state repo, or none for gh failing. Makes
# the checkout's remote https://github.com/example/state, which git fetches
# from the bare repo, and adopts an unlisted cask for all Macs, answering the
# review with its default.
adopt_on_github() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  export_author
  export STUB_BREW_UNLISTED_CASKS=firefox
  if [[ -n ${1:-} ]]; then export STUB_GH_VISIBILITY=$1; fi
  run_tty m y --after "Commit this and push it to" '' -- "$tool" resolve
}

test_triage_review_calls_out_a_public_repo_and_defaults_to_no() {
  adopt_on_github PUBLIC
  assert_contains "$STUB_LOG" "gh repo view github.com/example/state --json isEmpty,visibility"
  assert_order "$out" "Anyone can read it, and everything this pushes." \
    "Commit this and push it to https://github.com/example/state?" "❯ No" "declined at the review"
  [[ $(remote_commits) == 1 ]] || fail "it pushed"
}

test_triage_review_of_a_private_repo_defaults_to_yes() {
  adopt_on_github PRIVATE
  assert_status 0
  assert_order "$out" "Private repo, branch " "Commit this and push it to https://github.com/example/state?" "❯ Yes" "Changes applied"
  [[ $(remote_commits) == 2 ]] || fail "it did not push"
}

# The Enter typed right after the y that went ahead is dropped, so it does
# not take the review's yes before the review is read.
test_triage_review_is_not_answered_by_an_enter_typed_after_the_go_ahead() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export_author
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_GH_VISIBILITY=PRIVATE
  run_tty m y '' -- "$tool" resolve
  assert_order "$out" "✔ Go ahead" "Commit this and push it to https://github.com/example/state?" "❯ Yes"
  assert_not_contains "$out" "Changes applied"
  [[ $(remote_commits) == 1 ]] || fail "it pushed"
}

test_triage_review_defaults_to_no_when_gh_cannot_say() {
  adopt_on_github
  assert_order "$out" "Visibility unknown, so this defaults to no" "❯ No" "declined at the review"
  [[ $(remote_commits) == 1 ]] || fail "it pushed"
}

test_triage_review_off_github_defaults_to_no_and_calls_no_gh() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export_author
  export STUB_BREW_UNLISTED_CASKS=firefox
  run_tty m y --after "Commit this and push it to" '' -- "$tool" resolve
  assert_contains "$out" "Visibility unknown, so this defaults to no: $sandbox/state.git is not on github.com"
  assert_contains "$out" "declined at the review"
  assert_not_contains "$STUB_LOG" "gh "
}

test_triage_skips_an_entry_spanning_lines_and_stops_before_the_go_ahead_on_installing_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  : >"$STUB_LOG"
  run_tty r r -- "$tool" resolve
  assert_status 1
  assert_order "$out" "These can't be installed or upgraded on their own:" \
    'Formula wget needs to be installed — brew "wget" is not on a line of its own in Brewfile, which it needs to be installed or upgraded alone' \
    "Give each a line of its own in the Brewfile, or skip it" "stopped: no changes made"
  assert_not_contains "$out" "Go ahead?"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

# With every item skipped, the entry brew bundle can't be kept from stops
# nothing: Apply changes nothing on this Mac, so no brew bundle runs.
test_triage_with_every_item_skipped_runs_no_brew_bundle_even_for_an_entry_it_cannot_leave_out() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$out" "A restore would still change these"
  assert_not_contains "$out" "Go ahead?"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "brew install"
}

# Nothing to decide, and every item skipped, run no brew bundle or mise
# install.
test_triage_with_nothing_decided_runs_no_restore() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  run_tty -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
  export STUB_BREW_MISSING='Formula hello'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$out" "brew bundle"
  assert_not_contains "$out" "mise install"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
}

test_triage_stops_on_an_entry_one_brewfile_lists_on_a_single_line_and_the_other_across_lines() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "wget",\n  args: ["x"]\n' >"$(own_file Brewfile.local)"
  export STUB_BREW_MISSING='Formula wget'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r r -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "brew \"wget\" is not on a line of its own in $HOME/.config/macelium/Brewfile.local"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

# Takes the file's new content. Makes $EDITOR a stub that records its call
# and writes that content, as the operator would.
editor_writes() {
  cat >"$sandbox/bin/edit" <<'EOF'
#!/bin/bash
echo "edit $1" >>"$STUB_LOG"
printf '%s' "$NEW" >"$1"
EOF
  chmod +x "$sandbox/bin/edit"
  export EDITOR=edit NEW=$1
}

# An adopted entry brew bundle cannot be kept from gets its edit by hand
# after the go-ahead and before any restore, so brew bundle never installs it.
test_triage_offers_the_editor_on_adopting_a_missing_entry_that_spans_lines_before_any_restore() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export_author
  export STUB_BREW_MISSING='Formula wget'
  editor_writes $'brew "hello"\n'
  run_tty m y y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Ready to apply " "Not adopted: Formula wget needs to be installed" \
    "Open $state/Brewfile in your editor to make the change yourself?" "Ready to push to" "Changes applied"
  assert_contains "$STUB_LOG" "edit $state/Brewfile"
  [[ $(grep -c "^edit " "$STUB_LOG") == 1 ]] || fail "the editor ran more than once"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == 'brew "hello"' ]] || fail "pushed: $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile)"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%B HEAD) == *"brew:formula:wget"* ]] || fail "the commit does not name it"
}

test_triage_leaves_an_adopted_entry_undecided_and_updates_the_rest_when_its_editor_is_declined() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r m y n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Not adopted: Formula wget needs to be installed" "left undecided: Formula wget needs to be installed"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_contains "$STUB_LOG" "chezmoi apply"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
}

test_triage_publishes_an_adoption_as_edited_by_hand() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export_author
  export STUB_BREW_MISSING='Formula wget'
  editor_writes $'brew "hello"\nbrew "wget",\n  args: ["y"]\n'
  run_tty m y y y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == $'brew "hello"\nbrew "wget",\n  args: ["y"]' ]] ||
    fail "pushed: $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile)"
}

test_triage_edits_brewfile_local_directly_for_an_entry_adopted_for_this_mac_only() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "wget",\n  args: ["x"]\nbrew "jq"\n' >"$(own_file Brewfile.local)"
  export STUB_BREW_MISSING='Formula wget'
  editor_writes $'brew "jq"\n'
  run_tty l y y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "edit $(own_file Brewfile.local)"
  [[ $(cat "$(own_file Brewfile.local)") == 'brew "jq"' ]] || fail "Brewfile.local: $(cat "$(own_file Brewfile.local)")"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  assert_contains "$out" "Written on this machine only: $(own_file Brewfile.local)"
}

test_triage_saves_this_macs_edit_by_hand_when_the_state_repos_edit_is_declined() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "htop",\n  args: ["x"]\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "wget",\n  args: ["x"]\nbrew "jq"\n' >"$(own_file Brewfile.local)"
  export STUB_BREW_MISSING=$'Formula wget\nFormula htop'
  editor_writes $'brew "jq"\n'
  # htop for all Macs, its editor declined; wget for this Mac only, its
  # editor taken.
  run_tty m l y n y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Not adopted: Formula htop needs to be installed." "left undecided: Formula htop needs to be installed." \
    "Not removed: Formula wget needs to be installed."
  assert_not_contains "$out" "left undecided: Formula wget"
  [[ $(cat "$(own_file Brewfile.local)") == 'brew "jq"' ]] || fail "Brewfile.local: $(cat "$(own_file Brewfile.local)")"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
}

test_triage_does_not_offer_to_ignore_a_shared_entry_that_cannot_be_left_out() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  run_tty --after "↑↓ move" i r n -- "$tool" resolve
  assert_order "$out" "Install  r" "Remove from state  m" "Skip for now  s" "✔ Install"
  assert_not_contains "$out" "gnore"
  [[ ! -e $(own_file ignored) ]] || fail "it ignored it"
}

# With no item to decide on, only upgrades are left, and they wait for a
# choice, then the go-ahead.
test_triage_asks_before_upgrading_when_every_item_offers_only_skip() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  skip_only_items
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty --after "Upgrade it" s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "(skipped)" "✔ Skip for now" "No changes made."
  assert_order "$HOME/Library/Logs/macelium/resolve.log" "Homebrew upgrades (1): Skip for now" "Outcome: no changes made."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" " install"
  run_tty u y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Changes applied"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
}

# An Enter typed right after the letter that answered the last question is
# dropped, and Go ahead? opens with nothing highlighted, so a second Enter
# answers nothing, and nothing is written without a choice.
test_triage_go_ahead_has_no_default_so_a_stray_enter_answers_nothing() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r '' '' -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ Update this machine from state" "Go ahead?" "choose one first: ↑↓ or a letter" "No changes made."
  assert_not_contains "$out" "✔ Go ahead"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_contains "$HOME/Library/Logs/macelium/resolve.log" "Go ahead? no answer"
}

# The upgrades are listed a line each, with the versions brew outdated
# reports, a tap's formula by its short name with its tap after it, and the
# question is a menu that defaults to upgrading them all.
test_triage_lists_each_upgrade_with_its_versions() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_OUTDATED=$'Formula hello\nFormula stripe/stripe-cli/stripe\nCask zen'
  export STUB_BREW_OUTDATED_VERSIONS=$'formula hello 1.0 1.1\nformula stripe/stripe-cli/stripe 2.0 2.1'
  run_tty --after "Upgrade all 3" s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Homebrew upgrades (3)" "  Casks:" "  Formulae:" "    hello                        1.0 → 1.1" \
    "    stripe (stripe/stripe-cli)   2.0 → 2.1" "❯ Upgrade all 3  u" "Skip for now  s" "✔ Skip for now" "No changes made."
  grep -qx "    zen" "$out" || fail "zen, with no versions, is not named alone"
  assert_contains "$STUB_LOG" "brew outdated --json=v2"
}

# A Ctrl-C typed right after the letter that answered a question still
# interrupts macelium, before anything is written.
test_triage_interrupts_on_a_ctrl_c_typed_right_after_a_letter() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty --after "↑↓ move" r $'\x03' -- "$tool" resolve
  assert_status 130
  assert_contains "$out" "✔ Update this machine from state"
  assert_not_contains "$out" "Ready to apply"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_resolve_stops_before_anything_when_github_would_refuse_the_push() {
  local branch head api=repos/example/state
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  export_author
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_GH_VISIBILITY=PRIVATE
  branch=$(git -C "$state" symbolic-ref --short HEAD)
  github_api "$api" '{"archived": false, "permissions": {"admin": false, "push": true}}' \
    "$api/branches/$branch" "{\"name\": \"$branch\"}" \
    "$api/branches/$branch/protection" '{"required_pull_request_reviews": {}, "required_status_checks": {"contexts": ["ci"]}, "enforce_admins": {"enabled": false}}' \
    "$api/rules/branches/$branch" '[]'
  run_tty m y '' -- "$tool" resolve
  assert_status 1
  assert_order "$out" \
    "stopped: github.com/example/state won't accept macelium's pushes to $branch" \
    "  • $branch requires a pull request (branch protection)." \
    "    Fix: in the repo's Settings → Branches, edit $branch's rule and clear \"Require a pull request before merging\"." \
    "  • $branch requires status checks to pass (branch protection)." \
    "    Fix: in the repo's Settings → Branches, edit $branch's rule and clear \"Require status checks to pass before merging\"." \
    "Nothing was changed. Run \`macelium resolve\` again once that's fixed."
  assert_not_contains "$out" "Comparing this machine"
  head=$(git -C "$state" rev-list --count HEAD)
  [[ $head == 1 ]] || fail "the checkout has $head commits"
  [[ $(remote_commits) == 1 ]] || fail "it pushed"
  assert_contains "$HOME/Library/Logs/macelium/resolve.log" "Stopped: github.com/example/state won't accept macelium's pushes to $branch"
  assert_contains "$HOME/Library/Logs/macelium/resolve.log" "  • $branch requires a pull request (branch protection)."
}

test_resolve_says_nothing_of_a_push_check_that_cannot_run() {
  adopt_on_github PRIVATE
  assert_status 0
  assert_contains "$STUB_LOG" "gh api --hostname github.com repos/example/state"
  assert_not_contains "$out" "macelium's pushes"
  assert_contains "$out" "Changes applied"
}
