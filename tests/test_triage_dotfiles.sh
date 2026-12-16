# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, tool, sandbox, state and out
# Triage's dotfile resolutions: what a target offers depends on its source.
# A template or a modify_ script is adopted for all Macs by an edit of its
# source, and ~/.zshrc or ~/.gitconfig for this Mac only by moving its added
# lines into the .local companion. test_share_edits.sh adopts a plain file, with
# the real chezmoi.

export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

# Takes a target relative to $HOME, its source relative to home/, the
# source's content and the target's. Makes a state repo whose chezmoi
# source is home/, holding the source, and the target, which chezmoi status
# lists as modified, and was edited since it was synced with what chezmoi cat
# renders now.
dotfile() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' "home/$2" "$3"
  mkdir -p "$(dirname "$HOME/$1")"
  printf '%s' "$4" >"$HOME/$1"
  synced "$1" $'rendered from the source\n'
  export STUB_CHEZMOI_STATUS="MM $1"$'\n' STUB_CHEZMOI_SOURCES="$1"$'\t'"$2"
}

# An $EDITOR that records the path it was given and adds a line to it.
editor_stub() {
  cat >"$sandbox/bin/editor" <<EOF
#!/bin/bash
echo "\$1" >>"$sandbox/edited"
echo edited >>"\$1"
EOF
  chmod +x "$sandbox/bin/editor"
  export EDITOR=$sandbox/bin/editor
}

test_triage_dotfiles_adopts_a_template_for_all_macs_by_editing_its_source_then_re_checking() {
  dotfile .config/app/greeting dot_config/app/greeting.tmpl $'{{ .greeting }}\n' $'hi there\n'
  export_author
  editor_stub
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Changes applied"
  [[ $(cat "$sandbox/edited") == "$state/home/dot_config/app/greeting.tmpl" ]] || fail "the editor got: $(cat "$sandbox/edited")"
  assert_contains "$STUB_LOG" "chezmoi --source $state/home status $HOME/.config/app/greeting"
  assert_not_contains "$STUB_LOG" "chezmoi add"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == home/dot_config/app/greeting.tmpl ]] ||
    fail "the commit holds: $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)"
}

test_triage_dotfiles_offers_to_edit_a_modify_script_again_while_its_target_still_differs() {
  dotfile .config/app/merged dot_config/app/modify_merged $'#!/bin/sh\ncat\n' $'mine\n'
  export_author
  editor_stub
  export STUB_CHEZMOI_RECHECK='MM .config/app/merged'
  local before
  before=$(remote_commits)
  run_tty m y y n -- "$tool" resolve
  assert_status 0
  [[ $(grep -c . "$sandbox/edited") == 2 ]] || fail "the editor ran: $(cat "$sandbox/edited")"
  assert_contains "$out" "$HOME/.config/app/merged still differs from its edited source (MM .config/app/merged). Edit it again? No undoes this edit and leaves $HOME/.config/app/merged for the next run."
  assert_order "$out" "Not adopted: MM .config/app/merged" "$HOME/.config/app/merged still differs from its edited source, and its edit was undone." \
    "left undecided: MM .config/app/merged"
  assert_not_contains "$out" "stopped"
  assert_not_contains "$out" "Nothing to commit"
  [[ $(remote_commits) == "$before" ]] || fail "it committed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout: $(git -C "$state" status --porcelain)"
}

test_triage_dotfiles_moves_lines_a_zshrc_adds_to_its_local_companion_for_this_mac_only() {
  dotfile .zshrc dot_zshrc $'shared\nsource ~/.zshrc.local\n' $'shared\nexport A=1\nsource ~/.zshrc.local\nexport B=2\n'
  local before
  before=$(git -C "$state" rev-parse HEAD)
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Update state from this Mac  m" \
    "Move this Mac's added lines to ~/.zshrc.local  l" "Keep on this Mac only" "    ~/.zshrc" "Changes applied"
  [[ $(cat "$HOME/.zshrc.local") == $'export A=1\nexport B=2' ]] || fail ".zshrc.local: $(cat "$HOME/.zshrc.local")"
  [[ $(stat -f %Lp "$HOME/.zshrc.local") == 600 ]] || fail "mode $(stat -f %Lp "$HOME/.zshrc.local")"
  assert_contains "$STUB_LOG" "chezmoi apply --force --recursive=false $HOME/.zshrc"
  [[ $(cat "$state/home/dot_zshrc") == $'shared\nsource ~/.zshrc.local' ]] || fail "the source changed: $(cat "$state/home/dot_zshrc")"
  [[ $(git -C "$state" rev-parse HEAD) == "$before" ]] || fail "it committed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
}

test_triage_dotfiles_keeps_a_gitconfig_line_in_its_section_when_moving_it_to_the_local_companion() {
  dotfile .gitconfig dot_gitconfig $'[user]\n\tname = Me\n[include]\n\tpath = ~/.gitconfig.local\n' \
    $'[user]\n\tname = Me\n\temail = me@example.com\n[include]\n\tpath = ~/.gitconfig.local\n'
  printf '[core]\n' >"$HOME/.gitconfig.local"
  chmod 644 "$HOME/.gitconfig.local"
  run_tty l y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.gitconfig.local") == $'[core]\n[user]\n\temail = me@example.com' ]] || fail ".gitconfig.local: $(cat "$HOME/.gitconfig.local")"
  [[ $(stat -f %Lp "$HOME/.gitconfig.local") == 644 ]] || fail "it changed the mode of a file it did not create"
}

test_triage_dotfiles_offers_no_adoption_for_this_mac_only_when_a_line_was_removed() {
  dotfile .zshrc dot_zshrc $'shared\nsource ~/.zshrc.local\n' $'shared\nexport A=1\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "Update state from this Mac  m" "Skip for now  s" \
    "No changes made."
  assert_not_contains "$out" "added lines"
}

test_triage_dotfiles_offers_no_adoption_for_this_mac_only_when_the_source_does_not_read_the_companion() {
  dotfile .zshrc dot_zshrc $'shared\n' $'shared\nexport A=1\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "Update state from this Mac  m" "Skip for now  s" \
    "No changes made."
  assert_not_contains "$out" "added lines"
}

test_triage_dotfiles_offers_only_restore_and_skip_for_what_adopting_cannot_write() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' \
    home/encrypted_dot_secret.age x home/run_setup.sh $'#!/bin/sh\n' home/dot_old x
  export STUB_CHEZMOI_STATUS=$'MM .secret\nMM .external\n R setup.sh\nMD .old\n'
  # The external's source path names no file, as chezmoi's does.
  export STUB_CHEZMOI_SOURCES=$'.secret\tencrypted_dot_secret.age\n.external\tdot_external\nsetup.sh\trun_setup.sh\n.old\tdot_old'
  run_tty e s s s s -- "$tool" resolve
  assert_status 0
  local offers
  offers=$(grep -A1 -xE "    (Update this Mac from state|Remove from this Mac|Run it)  r" "$out" | grep -cx "    Skip for now  s")
  [[ $offers == 4 ]] || fail "$offers items offer the repo's version, then Skip"
  assert_not_contains "$out" "Keep on this Mac only"
}

test_triage_dotfiles_warns_when_removing_a_file_edited_here_loses_the_edits() {
  make_state macelium.conf $'contract 1\n'
  echo mine >"$HOME/.old"
  synced .old x
  export STUB_CHEZMOI_STATUS=$'MD .old\n'
  run_tty r n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Ready to apply" "Remove from this Mac" "    ~/.old ⚠ loses edits on this Mac"
}

# An edit made here that can't go to the state repo is still this Mac's change,
# which no answer for the group undoes when the state repo changed another file.
test_triage_dotfiles_asks_about_an_edit_that_cannot_be_shared() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/encrypted_dot_secret.age x
  echo mine >"$HOME/.secret"
  synced .secret $'rendered from the source\n'
  export STUB_CHEZMOI_STATUS=$'MM .secret\n M .vimrc\n' STUB_CHEZMOI_SOURCES=$'.secret\tencrypted_dot_secret.age'
  run_tty k s n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Different on this Mac (2)" "Update 1 on this Mac from state, then ask about the other 1  k" "Decide each  e" \
    "── ~/.secret · edited on this Mac" "✔ Skip for now" "── Ready to apply" "Update this Mac from state" "    ~/.vimrc"
  assert_not_contains "$out" "Update both"
}

test_triage_dotfiles_offers_chezmoi_init_for_a_stale_config_before_comparing() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' M .zshrc\nwarning: config file template has changed, run chezmoi init to regenerate config file\n'
  run_tty y r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Regenerate chezmoi's config?" "STUB chezmoi init" "1 file differs." "── ~/.zshrc · changed in state" "Go ahead?" "Changes applied"
  assert_order "$STUB_LOG" "chezmoi init" "chezmoi apply --force"
}

test_triage_dotfiles_the_example_has_a_plain_dotfile_the_contract_1_fixture_does_not() {
  [[ -f $root/example/home/dot_config/macelium-example/plain ]] || fail "example/ has no plain dotfile"
  [[ ! -e $root/tests/fixtures/contract1-example/home/dot_config/macelium-example/plain ]] || fail "the contract 1 fixture changed"
}

# A file's counts are the changes of the side its status names: this Mac's
# the inverse of chezmoi diff, which shows what chezmoi apply would do to
# this Mac, and the repo's the diff as it is. A file edited on both sides
# without a last-synced copy, and a status naming both columns, get none.
test_triage_dotfiles_counts_the_changes_of_the_side_that_changed() {
  dotfile .config/app/plain dot_config/app/plain $'one\ntwo\n' $'one\nTWO\n'
  synced .config/app/plain 'never committed'
  export STUB_CHEZMOI_STATUS=$'MM .zshrc\n M .vimrc\nMD .gone\nMM .config/app/plain\n'
  echo x >"$state/home/dot_zshrc.tmpl"
  STUB_CHEZMOI_SOURCES+=$'\n.zshrc\tdot_zshrc.tmpl'
  echo mine | tee "$HOME/.zshrc" >"$HOME/.gone"
  synced .zshrc $'rendered from the source\n'
  synced .gone x
  local diff
  diff=$'diff --git a/.zshrc b/.zshrc\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1,3 +1 @@\n-a\n-b\n-c\n+d\n'
  diff+=$'diff --git a/.vimrc b/.vimrc\n--- a/.vimrc\n+++ b/.vimrc\n@@ -1 +1,2 @@\n-set number\n+set nonumber\n+set ruler\n'
  diff+=$'diff --git a/.gone b/.gone\ndeleted file mode 100644\n--- a/.gone\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-x\n-y\n'
  diff+=$'diff --git a/.config/app/plain b/.config/app/plain\n--- a/.config/app/plain\n+++ b/.config/app/plain\n@@ -2 +2 @@\n-TWO\n+two\n'
  export STUB_CHEZMOI_DIFF=$diff
  run diff
  assert_status 2
  grep -qE '^  1\.   ~/\.zshrc +edited on this Mac +this Mac \+3 −1$' "$out" || fail "this Mac's side is not counted inverted"
  grep -qE '^  2\.   ~/\.vimrc +changed in state +state \+2 −1$' "$out" || fail "the repo's side is not counted as the diff"
  grep -qE '^  3\.   ~/\.gone +edited since it was last synced, to be removed$' "$out" || fail "a status naming both columns has counts"
  grep -qE '^  4\.   ~/\.config/app/plain +⚠ edited on both sides +no last-synced copy$' "$out" ||
    fail "a file edited on both sides without a base does not say so"
  assert_not_contains "$out" "updating this Mac"
}

# A file edited on both sides is marked in its section's list and on its
# own screen, a bulk choice says whose edits it loses, and so does the
# go-ahead summary for each such file whose edits on this Mac it loses.
# Only the ⚠ is yellow.
test_triage_dotfiles_warns_about_a_file_edited_on_both_sides() {
  dotfile .config/app/plain dot_config/app/plain $'shared\n' $'shared\nmine\n'
  # What was last synced of the file is not what chezmoi renders now.
  synced .config/app/plain 'never committed'
  run_tty m n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Files ─" "── ~/.config/app/plain · ⚠ edited on both sides" "Update this Mac from state  r" "Update state from this Mac  m" \
    "── Ready to apply" "Update state from this Mac" "    ~/.config/app/plain" \
    "✔ Stop, change nothing"
  # Edits lost in state go unmentioned, since its history keeps them.
  assert_not_contains "$out" "loses edits"
  assert_not_contains "$sandbox/typescript" $'\033[33m~/.config/app/plain'
  assert_not_contains "$sandbox/typescript" $'\033[33medited on both sides'

  run_tty r n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.config/app/plain · ⚠ edited on both sides" "✔ Update this Mac from state" \
    "Update this Mac from state" "    ~/.config/app/plain ⚠ loses edits on this Mac" "✔ Stop, change nothing"
  assert_contains "$sandbox/typescript" $'~/.config/app/plain \033[1m\033[33m⚠\033[0m loses edits on this Mac'
  assert_contains "$sandbox/typescript" $'\033[1m── ~/.config/app/plain · \033[1m\033[33m⚠\033[0m\033[1m edited on both sides'

  assert_not_contains "$STUB_LOG" "chezmoi add"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

# Takes target paths relative to $HOME. Records each one's contents now as
# last synced.
record_written() {
  local target
  for target in "$@"; do
    synced "$target"
  done
}

bases=.local/state/macelium/dotfile-bases

# Takes the source's path under the checkout's home/ and its new content.
# Commits and pushes it, as a change from another Mac would land.
repo_edit() {
  printf '%s' "$2" >"$state/home/$1"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -am "edit $1"
  git -C "$state" push -q 2>/dev/null
}

synced=$'one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\n'

# Takes the target relative to $HOME and its source relative to home/. Makes
# the state repo and the target both what was last synced, and has chezmoi
# status list the target as edited on this Mac. No check runs.
synced_dotfile() {
  dotfile "$1" "$2" "$synced" "$synced"
  record_written "$1"
}

# A check finds the base with nothing saved beforehand, saves nothing
# itself, and removes the copies an older macelium saved.
test_triage_dotfiles_a_check_saves_no_base_and_removes_those_saved_before() {
  synced_dotfile .config/app/plain dot_config/app/plain
  printf 'one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n' >"$HOME/.config/app/plain"
  repo_edit dot_config/app/plain $'one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\n'
  mkdir -p "$HOME/$bases/.config/app" "$sandbox/tmp"
  printf 'old\n' >"$HOME/$bases/.config/app/plain"
  TMPDIR=$sandbox/tmp run diff
  assert_status 2
  assert_contains "$out" "this Mac +1 −1 · state +1 −1"
  [[ ! -e $HOME/$bases ]] || fail "dotfile-bases/ is still there"
  [[ -z $(find "$sandbox/tmp" -name 'macelium-base-*') ]] || fail "a temporary base is left: $(find "$sandbox/tmp")"
  TMPDIR=$sandbox/tmp run_due_check
  [[ ! -e $HOME/$bases ]] || fail "scheduled-check saved a base"
}

test_triage_dotfiles_merges_both_sides_edits_that_do_not_overlap() {
  synced_dotfile .config/app/plain dot_config/app/plain
  printf 'one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n' >"$HOME/.config/app/plain"
  repo_edit dot_config/app/plain $'one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\nnine\n'
  export STUB_CHEZMOI_DIFF=$'diff --git a/.config/app/plain b/.config/app/plain\n--- a/.config/app/plain\n+++ b/.config/app/plain\n@@ -2 +2 @@\n-TWO\n+two\n'
  export_author
  export STUB_CHEZMOI_APPLY_COPIES=1
  local before
  before=$(remote_commits)
  run_tty c b y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Different on this Mac (1)" "── ~/.config/app/plain · ⚠ edited on both sides" \
    "Changed on this Mac" "-two" "+TWO" "Changed in state" "-seven" "+SEVEN" "+nine" \
    "Merge both, and save the result in state  b" "Compare the two copies  c" "- only on this Mac   + only in state" "✔ Merge both, and save the result in state" \
    "── Ready to apply" "Merge both (commits to state)" "    ~/.config/app/plain" \
    "==> chezmoi apply" "Changes applied"
  assert_not_contains "$out" "Edits overlap"
  local merged=$'one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\nnine'
  [[ $(cat "$HOME/.config/app/plain") == "$merged" ]] || fail "this Mac's file: $(cat "$HOME/.config/app/plain")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain) == "$merged" ]] ||
    fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain)"
}

test_triage_dotfiles_offers_no_merge_when_both_sides_edits_overlap() {
  synced_dotfile .config/app/plain dot_config/app/plain
  printf 'one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n' >"$HOME/.config/app/plain"
  repo_edit dot_config/app/plain $'one\ntheirs\nthree\nfour\nfive\nsix\nseven\neight\n'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Changed on this Mac" "Changed in state" \
    "Edits overlap; choose one side." "Update this Mac from state  r" "Skip for now  s"
  assert_not_contains "$out" "Merge both"
  [[ $(cat "$HOME/.config/app/plain") == $'one\nmine\nthree\nfour\nfive\nsix\nseven\neight' ]] || fail "this Mac's file changed"
}

test_triage_dotfiles_falls_back_to_whole_file_choices_when_no_version_is_what_chezmoi_wrote() {
  synced_dotfile .config/app/plain dot_config/app/plain
  printf 'one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n' >"$HOME/.config/app/plain"
  repo_edit dot_config/app/plain $'one\ntwo\nthree\nfour\nfive\nsix\nSEVEN\neight\n'
  # It was synced with contents that were never committed.
  synced .config/app/plain 'never committed'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.config/app/plain · ⚠ edited on both sides"
  assert_not_contains "$out" "Merge both"
  assert_not_contains "$out" "Changed on this Mac"
}

test_triage_dotfiles_falls_back_to_whole_file_choices_with_no_base() {
  dotfile .config/app/plain dot_config/app/plain $'one\ntwo\nSEVEN\n' $'one\nTWO\nseven\n'
  synced .config/app/plain 'never committed'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.config/app/plain · ⚠ edited on both sides"
  assert_not_contains "$out" "Merge both"
  assert_not_contains "$out" "Changed on this Mac"
}

# Takes a source that is not a plain file, relative to home/. Its history
# holds what the sync record has, which would be a plain file's base.
assert_whole_file_choices() {
  dotfile .config/app/greeting "$1" "$synced" "$synced"
  record_written .config/app/greeting
  printf 'mine\n' >"$HOME/.config/app/greeting"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.config/app/greeting · ⚠ edited on both sides"
  assert_not_contains "$out" "Merge both"
  assert_not_contains "$out" "Changed on this Mac"
}

test_triage_dotfiles_falls_back_to_whole_file_choices_for_a_template() {
  assert_whole_file_choices dot_config/app/greeting.tmpl
}

test_triage_dotfiles_falls_back_to_whole_file_choices_for_a_modify_script() {
  assert_whole_file_choices dot_config/app/modify_greeting
}

# A merge that is the state repo's version as it is commits nothing, and
# leaves this Mac with both sides' edits.
test_triage_dotfiles_keeps_a_merge_that_is_the_state_repos_version() {
  synced_dotfile .config/app/plain dot_config/app/plain
  printf 'one\nTWO\nthree\nfour\nfive\nsix\nseven\neight\n' >"$HOME/.config/app/plain"
  repo_edit dot_config/app/plain $'one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\n'
  export_author
  export STUB_CHEZMOI_APPLY_COPIES=1
  local before
  before=$(remote_commits)
  run_tty b y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ Merge both, and save the result in state" "Nothing to commit: state already has these changes." "Changes applied"
  [[ $(cat "$HOME/.config/app/plain") == $'one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight' ]] || fail "this Mac's file: $(cat "$HOME/.config/app/plain")"
  [[ $(remote_commits) == "$before" ]] || fail "it committed"
}

