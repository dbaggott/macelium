# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# Triage in apply: it goes through a section per component, each asking
# whether to update this Mac from the state repo for its items, decide each
# separately or skip them, and asks about every undecided item on its own;
# then it asks about the upgrades, shows what is ready to apply and asks once
# to go ahead, then writes this Mac's overlays, restores the items chosen to
# update this Mac, and commits the adoptions for all Macs in one change set.

# The chezmoi data that names the adoption commit's author.
export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

# Prints the number of commits the bare remote has.
remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

overlay() {
  echo "$HOME/.config/macelium/$1"
}

# Makes items that offer only Skip: the guard hooks, with core.hooksPath set
# in git's global config, where macelium writes none.
skip_only_items() {
  mkdir -p "$HOME/hooks"
  git config --global core.hooksPath "$HOME/hooks"
}

# An item's question has no default: an empty answer chooses nothing. A
# section of unlisted entries, none of them restorable, offers to adopt
# them all.
test_triage_using_the_repos_version_never_uninstalls_and_asks_about_an_unlisted_entry_with_no_default() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_UNLISTED=extra
  run_tty r e --after "1 of 1 · Homebrew" '' s y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 file differs · 1 Homebrew item differs" "── Files (1) " "1.   ~/.zshrc   changed in state" \
    "Update this file on this Mac from state  r" "Decide each separately  e" "Skip for now  s" "↑↓ move · enter or letter to choose · esc quit" \
    "── Homebrew (1) " "1.   formula extra" "Add this Homebrew item to state  m" \
    "1 of 1 · Homebrew" "installed → not listed" "Update this Mac from state (removes it)  r" \
    "Add this package to state  m" "Add this package to Brewfile.local (this Mac only)  l" \
    "Skip for now  s" "choose one first: ↑↓ or a letter" "✔ Skip for now" \
    "── Ready to apply " "Update this Mac from state" "    ~/.zshrc" "Skip for now" "brew: formula extra" "Go ahead?" "Apply complete"
  assert_not_contains "$out" "Ignore"
  assert_contains "$STUB_LOG" "chezmoi apply --force"
  assert_not_contains "$STUB_LOG" "brew uninstall"
}

test_triage_restores_an_unlisted_entry_only_when_chosen_on_its_own() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=extra STUB_BREW_UNLISTED_CASKS=firefox
  run_tty e r r y -- "$tool" apply
  assert_status 0
  assert_order "$STUB_LOG" "brew bundle --file=-" "brew uninstall --cask firefox"
  assert_contains "$STUB_LOG" "brew uninstall extra"
}

test_triage_adopts_an_unlisted_cask_for_all_macs_in_one_commit() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'# Browsers\ncask "chrome" # work\n\n# Tools\nbrew "hello"\n'
  export_author
  export STUB_BREW_UNLISTED_CASKS=firefox
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Ready to apply" "Add to state" "brew: cask firefox"
  assert_contains "$out" "Apply complete"
  [[ $(cat "$state/Brewfile") == $'# Browsers\ncask "chrome" # work\ncask "firefox"\n\n# Tools\nbrew "hello"' ]] ||
    fail "Brewfile: $(cat "$state/Brewfile")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  local diff
  diff=$(git --git-dir="$sandbox/state.git" show --format= --unified=0 HEAD | grep '^[-+][^-+]')
  [[ $diff == '+cask "firefox"' ]] || fail "the commit's diff: $diff"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%B HEAD) == "macelium: adopt 1 change from $(hostname -s)"$'\n\nbrew:cask:firefox' ]] ||
    fail "message: $(git --git-dir="$sandbox/state.git" log -1 --format=%B HEAD)"
  assert_not_contains "$STUB_LOG" "brew uninstall"
}

test_triage_adopts_a_formula_from_an_unlisted_third_party_tap_with_its_tap_first() {
  make_state macelium.conf $'contract 1\n' Brewfile $'tap "other/tap"\nbrew "hello"\n'
  export_author
  export STUB_BREW_UNLISTED=some/tap/tool
  run_tty m y y -- "$tool" apply
  assert_status 0
  [[ $(cat "$state/Brewfile") == $'tap "other/tap"\ntap "some/tap"\nbrew "hello"\nbrew "some/tap/tool", trusted: true' ]] ||
    fail "Brewfile: $(cat "$state/Brewfile")"
}

test_triage_adopts_an_unlisted_entry_for_this_mac_only_with_no_commit() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED_CASKS=firefox
  local before
  before=$(git -C "$state" rev-parse HEAD)
  run_tty e l y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(overlay Brewfile.local)") == 'cask "firefox"' ]] || fail "Brewfile.local: $(cat "$(overlay Brewfile.local)")"
  [[ $(stat -f %Lp "$(overlay Brewfile.local)") == 600 ]] || fail "mode $(stat -f %Lp "$(overlay Brewfile.local)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$before" ]] || fail "it committed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
  assert_order "$out" "── Ready to apply" "Add to this Mac only" "brew: cask firefox" "Written on this Mac only: $(overlay Brewfile.local)"
}

# A missing entry is never in the section's adoption, which would remove
# its declaration for every Mac.
test_triage_offers_no_section_adoption_of_missing_entries() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\nbrew "jq"\n'
  export STUB_BREW_MISSING=$'Formula wget\nFormula jq'
  run_tty s y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Homebrew (2)" "Update all 2 Homebrew items on this Mac from state  r" "Decide each separately  e" "✔ Skip for now"
  assert_not_contains "$out" "Remove"
  assert_not_contains "$out" "Ignore"
}

# The section's adoption covers what it can and goes through the rest one
# at a time: here an unlisted entry is adopted, and the missing one asked
# about on its own.
test_triage_adopts_a_section_for_all_macs_and_goes_through_the_rest() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  export STUB_BREW_MISSING='Formula wget' STUB_BREW_UNLISTED=extra
  run_tty m s n -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Homebrew (2)" "Update 1 Homebrew item on this Mac from state, and go through the other" \
    "Add 1 Homebrew item to state, and go through the other" "✔ Add 1 Homebrew item to state" \
    "── 1 of 1 · Homebrew" "not installed → listed" "✔ Skip for now" \
    "Add to state" "brew: formula extra" "Skip for now" "brew: Formula wget" "✔ Stop, change nothing" "No changes made."
  assert_not_contains "$out" "(asked on its own)"
}

# Arrow keys answer each kind of question, all typed ahead in one write:
# from nothing highlighted Up reaches the last choice, Down the first, and
# from a default each moves one away.
test_triage_answers_each_kind_of_question_with_arrow_keys() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED='Formula hello'
  run_tty "$up$up" "$down" "$down$down$down" "$up$up" -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Files (1)" "✔ Decide each separately" "── 1 of 1 · ~/.zshrc" "✔ Update this Mac from state" \
    "── Homebrew upgrades (1)" "❯ Skip for now" "✔ Upgrade it" "Upgrade 1 Homebrew package" "❯ Stop, change nothing" "✔ Go ahead" "Apply complete"
  assert_contains "$STUB_LOG" "chezmoi apply --force"
}

test_triage_adopts_a_missing_entry_for_this_mac_only_by_ignoring_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  export STUB_BREW_MISSING='Formula wget'
  run_tty e i y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Update this Mac from state  r" "Remove this package from state  m" "Ignore this package on this Mac  i" "Skip for now  s" \
    "── Ready to apply" "Ignore on this Mac" "brew: Formula wget"
  assert_not_contains "$out" "Warning:"
  [[ $(cat "$(overlay ignored)") == $'brew:wget\tformula wget' ]] || fail "ignored: $(cat "$(overlay ignored)")"
  [[ $(stat -f %Lp "$(overlay ignored)") == 600 ]] || fail "mode $(stat -f %Lp "$(overlay ignored)")"
  # What a state repo's script that runs brew bundle would skip.
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=wget"
  [[ $(brew_bundle_stdin 1) != *wget* ]] || fail "brew bundle read wget: $(brew_bundle_stdin 1)"
}

test_triage_adopts_a_missing_entry_from_brewfile_local_for_this_mac_only_by_deleting_it_there() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$HOME/.config/macelium"
  printf '# mine\nbrew "tree"\nbrew "jq"\n' >"$(overlay Brewfile.local)"
  export STUB_BREW_MISSING='Formula tree'
  run_tty e l y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Update this Mac from state  r" "Remove this package from Brewfile.local  l" "Skip for now  s" \
    "── Ready to apply" "Remove from Brewfile.local" "brew: Formula tree"
  assert_not_contains "$out" "Ignore"
  [[ $(cat "$(overlay Brewfile.local)") == $'# mine\nbrew "jq"' ]] || fail "Brewfile.local: $(cat "$(overlay Brewfile.local)")"
  [[ ! -e $(overlay ignored) ]] || fail "it ignored it"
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
  run_tty e m y y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Not adopted: Formula wget needs to be installed." "Brewfile: its line 3 is inside a Ruby block, so macelium won't edit it line by line." \
    "Open $state/Brewfile in your editor to make the change yourself?" "Apply complete"
  assert_contains "$STUB_LOG" "edit $state/Brewfile"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == 'brew "hello"' ]] || fail "pushed: $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile)"
}

test_triage_leaves_a_refused_entry_alone_when_the_editor_is_declined() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nif OS.mac?\n  brew "wget"\nend\n'
  export_author
  export STUB_BREW_MISSING='Formula wget'
  local before
  before=$(remote_commits)
  run_tty e m y n -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Brewfile: its line 3 is inside a Ruby block"
  assert_contains "$out" "Nothing to commit"
  [[ $(remote_commits) == "$before" ]] || fail "it pushed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
}

test_triage_installs_only_the_missing_entries_chosen_restore() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  export STUB_BREW_MISSING=$'Formula hello\nFormula wget'
  run_tty e r s y -- "$tool" apply
  assert_status 0
  local read
  read=$(brew_bundle_stdin 1)
  [[ $read == *'brew "hello"'* && $read != *wget* ]] || fail "brew bundle read: $read"
}

test_triage_leaves_a_skipped_missing_entry_of_brewfile_local_out_of_its_step() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "tree"\nbrew "jq"\n' >"$(overlay Brewfile.local)"
  export STUB_BREW_MISSING='Formula tree'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r e s y -- "$tool" apply
  assert_status 0
  [[ $(brew_bundle_stdin 2) == 'brew "jq"' ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 2)"
  [[ $(cat "$(overlay Brewfile.local)") == $'brew "tree"\nbrew "jq"' ]] || fail "Brewfile.local changed"
}

test_triage_restores_only_the_dotfiles_and_settings_chosen() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.triage one string a\nsetting com.example.triage two string b\nrestart_on_change com.example.triage TriageApp\n'
  export STUB_CHEZMOI_STATUS=$' M .a\n M .b\n'
  run_tty e s r e s r y -- "$tool" apply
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
  run plan
  local planned ran
  planned=$(sort "$STUB_LOG")
  : >"$STUB_LOG"
  run_tty e r e m i n -- "$tool" apply
  assert_status 0
  assert_contains "$out" "No changes made."
  ran=$(sort "$STUB_LOG")
  [[ $ran == "$planned" ]] || fail "ran: $(diff <(echo "$planned") <(echo "$ran"))"
  [[ ! -e $(overlay Brewfile.local) && ! -e $(overlay ignored) ]] || fail "it wrote an overlay"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
}

test_triage_shows_a_skipped_item_at_the_next_plan() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED_CASKS=firefox
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r s y -- "$tool" apply
  assert_status 0
  run plan
  assert_status 2
  assert_contains "$out" "cask firefox"
}

test_triage_commits_nothing_on_a_secret_and_keeps_the_overlay_writes() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export_author
  export STUB_BREW_UNLISTED=extra STUB_BREW_UNLISTED_CASKS=firefox
  export STUB_GITLEAKS_FINDS=1
  local head remote
  head=$(git -C "$state" rev-parse HEAD) remote=$(remote_commits)
  # firefox for this Mac, extra for all; then the review, then the first
  # remedy.
  run_tty e l m y y "$down" -- "$tool" apply
  assert_status 1
  assert_contains "$out" "Finding:     export API_TOKEN=REDACTED"
  assert_order "$out" "Kept on this Mac, as chosen: $(overlay Brewfile.local)" "macelium apply: stopped: nothing was committed"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && $(remote_commits) == "$remote" ]] || fail "it committed or pushed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the Brewfile edit stayed: $(git -C "$state" status --porcelain)"
  [[ $(cat "$(overlay Brewfile.local)") == 'cask "firefox"' ]] || fail "Brewfile.local: $(cat "$(overlay Brewfile.local)")"
}

test_triage_offers_this_mac_only_when_a_secret_is_to_move_to_the_overlay() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export_author
  export STUB_BREW_UNLISTED=extra
  export STUB_GITLEAKS_FINDS=1
  run_tty m y y "$down$down" y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "Adopt brew: formula extra for this Mac only instead?"
  assert_order "$HOME/Library/Logs/macelium-apply.log" "Adopt for this Mac only instead? brew brew:formula:extra: yes" "Stopped: nothing was committed"
  [[ $(cat "$(overlay Brewfile.local)") == 'brew "extra"' ]] || fail "Brewfile.local: $(cat "$(overlay Brewfile.local)")"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the Brewfile edit stayed"
}

# R23: plan --notify writes nothing macelium writes but the remote-tracking
# refs its fetch updates and the state directory's last-check, the time of
# the last check, which only its own schedule reads: not the state repo's
# working tree, index, local branches, HEAD, config or hooks, any overlay
# file, the rest of the state directory or the apply log.
test_plan_notify_changes_nothing_macelium_writes() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' \
    macos.sh $'setting com.example.notify greeting string hello\n' \
    apps/one/after-apply $'echo ran\n'
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_BREW_MISSING='Formula hello'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  mkdir -p "$HOME/.config/macelium" "$HOME/.local/state/macelium"
  printf 'brew "tree"\n' >"$(overlay Brewfile.local)"
  printf '' >"$(overlay ignored)"
  printf 'setting com.example.notify other string x\n' >"$(overlay macos.local.sh)"
  echo old >"$HOME/.local/state/macelium/apps-hooks.sha"
  local old_check
  old_check=$(date -u -v-3d +%Y-%m-%dT%H:%M:%SZ)
  echo "$old_check" >"$HOME/.local/state/macelium/last-check"
  mkdir -p "$HOME/Library/Logs"
  echo earlier >"$HOME/Library/Logs/macelium-apply.log"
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
    find "$hooks" "$HOME/.config/macelium" "$HOME/.local/state/macelium" "$HOME/Library/Logs" -mindepth 1 ! -name last-check | sort | xargs ls -ld
    find "$hooks" "$HOME/.config/macelium" "$HOME/.local/state/macelium" "$HOME/Library/Logs" -type f ! -name last-check | sort | xargs cat
    find "$state" -path "$state/.git" -prune -o -type f -print | sort | xargs shasum
  }
  local before
  before=$(snapshot)
  run plan --notify
  assert_status 2
  assert_contains "$out" " guard=drift notified="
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
  run_tty --after "↑↓ move" t '' r y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Update this file on this Mac from state  r" "choose one first: ↑↓ or a letter" \
    "✔ Update this file on this Mac from state" "Apply complete"
}

test_triage_asks_a_sections_question_again_on_an_answer_it_does_not_know_then_asks_about_the_upgrades() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty --after "↑↓ move" x '' r u y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 file differs · 1 Homebrew upgrade" "choose one first: ↑↓ or a letter" "✔ Update this file on this Mac from state" \
    "── Homebrew upgrades (1) " "Formulae:" "    hello" "✔ Upgrade it" \
    "Update this Mac from state" "    ~/.zshrc" "Upgrade 1 Homebrew package" "Go ahead?" "Apply complete"
  assert_order "$HOME/Library/Logs/macelium-apply.log" "Decisions:" "Homebrew upgrades (1): Upgrade it" "brew brew:formula:hello" "Go ahead? yes"
  assert_not_contains "$out" "upgrades run with"
}

test_triage_lists_items_with_nothing_to_choose_without_asking_and_still_asks_the_go_ahead() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  skip_only_items
  run_tty r y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Guard hooks (2) " "(skipped)" "── Ready to apply " \
    "Update this Mac from state" "    ~/.zshrc" "Skip for now" "Go ahead?" "Apply complete"
  [[ $(grep -c "✔" "$out") == 2 ]] || fail "asked about the guard hooks"
}

# Takes GitHub's visibility of the state repo, or none for gh failing. Makes
# the checkout's remote https://github.com/example/state, which git fetches
# from the bare repo, and adopts an unlisted cask for all Macs, answering the
# review with its default.
adopt_on_github() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  export_author
  export STUB_BREW_UNLISTED_CASKS=firefox
  if [[ -n ${1:-} ]]; then export STUB_GH_VISIBILITY=$1; fi
  run_tty m y --after "Commit this and push it to" '' -- "$tool" apply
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
  assert_order "$out" "Private repo, branch " "Commit this and push it to https://github.com/example/state?" "❯ Yes" "Apply complete"
  [[ $(remote_commits) == 2 ]] || fail "it did not push"
}

# The Enter typed right after the y that went ahead is dropped, so it does
# not take the review's yes before the review is read.
test_triage_review_is_not_answered_by_an_enter_typed_after_the_go_ahead() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export_author
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_GH_VISIBILITY=PRIVATE
  run_tty m y '' -- "$tool" apply
  assert_order "$out" "✔ Go ahead" "Commit this and push it to https://github.com/example/state?" "❯ Yes"
  assert_not_contains "$out" "Apply complete"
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
  run_tty m y --after "Commit this and push it to" '' -- "$tool" apply
  assert_contains "$out" "Visibility unknown, so this defaults to no: $sandbox/state.git is not on github.com"
  assert_contains "$out" "declined at the review"
  assert_not_contains "$STUB_LOG" "gh "
}

test_triage_stops_before_the_go_ahead_on_a_skipped_entry_it_cannot_leave_out() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r e s -- "$tool" apply
  assert_status 1
  assert_order "$out" "A restore would still change these, which were skipped, or adopted with no edit that can stop it:" \
    'Formula wget needs to be installed — brew "wget" is not on a single line of its own in the Brewfile or Brewfile.local' \
    "macelium apply: stopped: no changes made"
  assert_not_contains "$out" "Go ahead?"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

test_triage_stops_on_an_entry_one_brewfile_lists_on_a_single_line_and_the_other_across_lines() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "wget",\n  args: ["x"]\n' >"$(overlay Brewfile.local)"
  export STUB_BREW_MISSING='Formula wget'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r e s -- "$tool" apply
  assert_status 1
  assert_contains "$out" 'brew "wget" is not on a single line of its own'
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
  run_tty e m y y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Ready to apply " "Not adopted: Formula wget needs to be installed" \
    "Open $state/Brewfile in your editor to make the change yourself?" "==> brew bundle" "Ready to push to" "Apply complete"
  assert_order "$STUB_LOG" "edit $state/Brewfile" "brew bundle --file=-"
  [[ $(grep -c "^edit " "$STUB_LOG") == 1 ]] || fail "the editor ran more than once"
  [[ $(brew_bundle_stdin 1) != *wget* ]] || fail "brew bundle read wget: $(brew_bundle_stdin 1)"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == 'brew "hello"' ]] || fail "pushed: $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile)"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%B HEAD) == *"brew:formula:wget"* ]] || fail "the commit does not name it"
}

test_triage_stops_with_no_restore_when_the_editor_is_declined_for_an_adopted_entry() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r e m y n -- "$tool" apply
  assert_status 1
  assert_order "$out" "brew bundle would still install these, which were adopted, so nothing is restored and this Mac's files are as they were:" \
    'installed — brew "wget" is not on a single line of its own' "macelium apply: stopped: no changes restored"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
}

test_triage_stops_when_the_edit_still_leaves_an_adopted_entry_spanning_lines() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  editor_writes $'brew "hello"\nbrew "wget",\n  args: ["y"]\n'
  run_tty e m y y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "stopped: no changes restored"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the edit was not reverted: $(git -C "$state" status --porcelain)"
}

test_triage_edits_brewfile_local_directly_for_an_entry_adopted_for_this_mac_only() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "wget",\n  args: ["x"]\nbrew "jq"\n' >"$(overlay Brewfile.local)"
  export STUB_BREW_MISSING='Formula wget'
  editor_writes $'brew "jq"\n'
  run_tty e l y y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "edit $(overlay Brewfile.local)"
  [[ $(cat "$(overlay Brewfile.local)") == 'brew "jq"' ]] || fail "Brewfile.local: $(cat "$(overlay Brewfile.local)")"
  [[ $(brew_bundle_stdin 2) == 'brew "jq"' ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 2)"
  assert_contains "$out" "Written on this Mac only: $(overlay Brewfile.local)"
}

test_triage_puts_back_brewfile_local_when_a_later_edit_is_declined() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "htop",\n  args: ["x"]\n'
  mkdir -p "$HOME/.config/macelium"
  printf 'brew "wget",\n  args: ["x"]\nbrew "jq"\n' >"$(overlay Brewfile.local)"
  export STUB_BREW_MISSING=$'Formula wget\nFormula htop'
  editor_writes $'brew "jq"\n'
  # wget for this Mac only, edited; htop for all Macs, its editor declined.
  run_tty e l m y y n -- "$tool" apply
  assert_status 1
  assert_contains "$out" "so nothing is restored and this Mac's files are as they were"
  assert_not_contains "$out" "Kept on this Mac"
  [[ $(cat "$(overlay Brewfile.local)") == $'brew "wget",\n  args: ["x"]\nbrew "jq"' ]] || fail "Brewfile.local: $(cat "$(overlay Brewfile.local)")"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

# An entry of the state repo's Brewfile is ignored by leaving out its line,
# which only an edit for every Mac could make possible here: apply stops
# before the go-ahead, never offering the editor.
test_triage_stops_before_the_go_ahead_on_a_shared_entry_adopted_for_this_mac_only_that_cannot_be_left_out() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "wget",\n  args: ["x"]\n'
  export STUB_BREW_MISSING='Formula wget'
  run_tty e i -- "$tool" apply
  assert_status 1
  assert_order "$out" "which were skipped, or adopted with no edit that can stop it:" \
    'installed — brew "wget" is not on a single line of its own' "macelium apply: stopped: no changes made"
  assert_not_contains "$out" "Go ahead?"
  assert_not_contains "$out" "in your editor"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  [[ ! -e $(overlay ignored) ]] || fail "it ignored it"
}

# With no item to decide on, only upgrades are left, and they wait for a
# choice, then the go-ahead.
test_triage_asks_before_upgrading_when_every_item_offers_only_skip() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  skip_only_items
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty --after "Upgrade it" s -- "$tool" apply
  assert_status 0
  assert_order "$out" "(skipped)" "✔ Skip for now" "No changes made."
  assert_order "$HOME/Library/Logs/macelium-apply.log" "Homebrew upgrades (1): Skip for now" "Outcome: no changes made."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "install"
  run_tty u y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Apply complete"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
}

# An Enter typed right after the letter that answered the last question is
# dropped, and Go ahead? opens with nothing highlighted, so a second Enter
# answers nothing, and nothing is written without a choice.
test_triage_go_ahead_has_no_default_so_a_stray_enter_answers_nothing() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r '' '' -- "$tool" apply
  assert_status 0
  assert_order "$out" "✔ Update this file on this Mac from state" "Go ahead?" "choose one first: ↑↓ or a letter" "No changes made."
  assert_not_contains "$out" "✔ Go ahead"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_contains "$HOME/Library/Logs/macelium-apply.log" "Go ahead? no answer"
}

# The upgrades are listed a line each, with the versions brew outdated
# reports, a tap's formula by its short name with its tap after it, and the
# question is a menu that defaults to upgrading them all.
test_triage_lists_each_upgrade_with_its_versions() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_OUTDATED=$'Formula hello\nFormula stripe/stripe-cli/stripe\nCask zen'
  export STUB_BREW_OUTDATED_VERSIONS=$'formula hello 1.0 1.1\nformula stripe/stripe-cli/stripe 2.0 2.1'
  run_tty --after "Upgrade all 3" s -- "$tool" apply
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
  run_tty --after "Decide each separately" r $'\x03' -- "$tool" apply
  assert_status 130
  assert_contains "$out" "✔ Update this file on this Mac from state"
  assert_not_contains "$out" "Ready to apply"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_apply_stops_before_anything_when_github_would_refuse_the_push() {
  local branch head api=repos/example/state
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  export_author
  export STUB_BREW_UNLISTED_CASKS=firefox STUB_GH_VISIBILITY=PRIVATE
  branch=$(git -C "$state" symbolic-ref --short HEAD)
  github_api "$api" '{"archived": false, "permissions": {"admin": false, "push": true}}' \
    "$api/branches/$branch" "{\"name\": \"$branch\"}" \
    "$api/branches/$branch/protection" '{"required_pull_request_reviews": {}, "required_status_checks": {"contexts": ["ci"]}, "enforce_admins": {"enabled": false}}' \
    "$api/rules/branches/$branch" '[]'
  run_tty m y '' -- "$tool" apply
  assert_status 1
  assert_order "$out" \
    "macelium apply: stopped: github.com/example/state won't accept macelium's pushes to $branch" \
    "  • $branch requires a pull request (branch protection)." \
    "    Fix: in the repo's Settings → Branches, edit $branch's rule and clear \"Require a pull request before merging\"." \
    "  • $branch requires status checks to pass (branch protection)." \
    "    Fix: in the repo's Settings → Branches, edit $branch's rule and clear \"Require status checks to pass before merging\"." \
    "Nothing was changed. Fix the repo, then run macelium apply again."
  assert_not_contains "$out" "Comparing this machine"
  head=$(git -C "$state" rev-list --count HEAD)
  [[ $head == 1 ]] || fail "the checkout has $head commits"
  [[ $(remote_commits) == 1 ]] || fail "it pushed"
  assert_contains "$HOME/Library/Logs/macelium-apply.log" "Stopped: github.com/example/state won't accept macelium's pushes to $branch"
  assert_contains "$HOME/Library/Logs/macelium-apply.log" "  • $branch requires a pull request (branch protection)."
}

test_apply_says_nothing_of_a_push_check_that_cannot_run() {
  adopt_on_github PRIVATE
  assert_status 0
  assert_contains "$STUB_LOG" "gh api --hostname github.com repos/example/state"
  assert_not_contains "$out" "macelium's pushes"
  assert_contains "$out" "Apply complete"
}
