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
  assert_order "$out" "Update state from this machine  m" \
    "Move this machine's added lines to ~/.zshrc.local  l" "Keep on this machine only" "    ~/.zshrc" "Changes applied"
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
  assert_order "$out" "Update state from this machine  m" "Skip for now  s" \
    "No changes made."
  assert_not_contains "$out" "added lines"
}

test_triage_dotfiles_offers_no_adoption_for_this_mac_only_when_the_source_does_not_read_the_companion() {
  dotfile .zshrc dot_zshrc $'shared\n' $'shared\nexport A=1\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "Update state from this machine  m" "Skip for now  s" \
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
  offers=$(grep -A1 -xE "    (Update this machine from state|Remove from this machine|Run it)  r" "$out" | grep -cx "    Skip for now  s")
  [[ $offers == 4 ]] || fail "$offers items offer the repo's version, then Skip"
  assert_not_contains "$out" "Keep on this machine only"
}

test_triage_dotfiles_warns_when_removing_a_file_edited_here_loses_the_edits() {
  make_state macelium.conf $'contract 1\n'
  echo mine >"$HOME/.old"
  synced .old x
  export STUB_CHEZMOI_STATUS=$'MD .old\n'
  run_tty r n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Ready to apply" "Remove from this machine" "    ~/.old ⚠ loses edits on this machine"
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
  assert_order "$out" "Different on this machine (2)" "Update ~/.vimrc from state, then decide ~/.secret  k" "Decide each  e" \
    "── ~/.secret · edited on this machine" "✔ Skip for now" "── Ready to apply" "Update this machine from state" "    ~/.vimrc"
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
  grep -qE '^  1\.   ~/\.zshrc +edited on this machine +this machine \+3 −1$' "$out" || fail "this machine's side is not counted inverted"
  grep -qE '^  2\.   ~/\.vimrc +changed in state +state \+2 −1$' "$out" || fail "the repo's side is not counted as the diff"
  grep -qE '^  3\.   ~/\.gone +edited since it was last synced, to be removed$' "$out" || fail "a status naming both columns has counts"
  grep -qE '^  4\.   ~/\.config/app/plain +⚠ edited on both sides +no last-synced copy$' "$out" ||
    fail "a file edited on both sides without a base does not say so"
  assert_not_contains "$out" "updating this machine"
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
  assert_order "$out" "── Files ─" "── ~/.config/app/plain · ⚠ edited on both sides" "Update this machine from state  r" "Update state from this machine  m" \
    "── Ready to apply" "Update state from this machine" "    ~/.config/app/plain" \
    "✔ Stop, change nothing"
  # Edits lost in state go unmentioned, since its history keeps them.
  assert_not_contains "$out" "loses edits"
  assert_not_contains "$sandbox/typescript" $'\033[33m~/.config/app/plain'
  assert_not_contains "$sandbox/typescript" $'\033[33medited on both sides'

  run_tty r n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.config/app/plain · ⚠ edited on both sides" "✔ Update this machine from state" \
    "Update this machine from state" "    ~/.config/app/plain ⚠ loses edits on this machine" "✔ Stop, change nothing"
  assert_contains "$sandbox/typescript" $'~/.config/app/plain \033[1m\033[33m⚠\033[0m loses edits on this machine'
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
  assert_contains "$out" "this machine +1 −1 · state +1 −1"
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
  run_tty b --after "Complete merge" "" y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Different on this machine (1)" "── ~/.config/app/plain · ⚠ edited on both sides" \
    "Changed on this machine" "-two" "+TWO" "Changed in state" "-seven" "+SEVEN" "+nine" \
    "Merge…  b" "✔ Merge…" "The edits on both sides combine with no conflict." \
    "Changes to this machine's copy" "+SEVEN" "+nine" "Changes to state's copy" "+TWO" \
    "✔ Complete merge" \
    "── Ready to apply" "Merge (commits to state)" "    ~/.config/app/plain" \
    "==> chezmoi apply" "Changes applied"
  assert_not_contains "$out" "conflict:"
  assert_not_contains "$out" "Compare the two copies"
  local merged=$'one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight\nnine'
  [[ $(cat "$HOME/.config/app/plain") == "$merged" ]] || fail "this machine's file: $(cat "$HOME/.config/app/plain")"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain) == "$merged" ]] ||
    fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain)"
}

# Makes ~/.config/app/plain and its source each edit its second line since
# the last sync, which conflict, and its source its seventh, which combines.
conflicting_edits() {
  synced_dotfile .config/app/plain dot_config/app/plain
  printf 'one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n' >"$HOME/.config/app/plain"
  repo_edit dot_config/app/plain $'one\ntheirs\nthree\nfour\nfive\nsix\nSEVEN\neight\n'
  export_author
  export STUB_CHEZMOI_APPLY_COPIES=1
}

# Takes what the merged file holds, without its last newline. Fails unless
# this Mac's file and the state repo's source hold it.
assert_merged() {
  [[ $(cat "$HOME/.config/app/plain") == "$1" ]] || fail "this machine's file: $(cat "$HOME/.config/app/plain")"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain) == "$1" ]] ||
    fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain)"
}

# Takes what to save, and a command to run too. Makes an $EDITOR that copies
# the file it is given to $sandbox/edited, saves that in it, and runs the
# command.
saving_editor() {
  # shellcheck disable=SC2016 # the editor's own $1
  printf '#!/bin/bash\ncp "$1" %q\nprintf %%s %q >"$1"\n%s\n' "$sandbox/edited" "$1" "${2:-}" >"$sandbox/bin/editor"
  chmod +x "$sandbox/bin/editor"
  export EDITOR=$sandbox/bin/editor
}

test_triage_dotfiles_resolves_a_conflict_with_this_macs_lines() {
  conflicting_edits
  run_tty b m --after "Complete merge" "" y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Changed on this machine" "Changed in state" "1 edit conflicts." "Merge…  b" "✔ Merge…" \
    "Conflict 1 of 1" "one" "This machine" "mine" "state" "theirs" "three" \
    "Keep this machine's lines  m" "Keep state's lines  r" "Keep both, this machine's first  b" "Edit them in your editor  e" "esc back" \
    "✔ Keep this machine's lines" "Changes to this machine's copy" "+SEVEN" "Changes to state's copy" "+mine" \
    "✔ Complete merge" "Merge (commits to state)" "Changes applied"
  assert_merged $'one\nmine\nthree\nfour\nfive\nsix\nSEVEN\neight'
}

test_triage_dotfiles_resolves_a_conflict_with_the_state_repos_lines() {
  conflicting_edits
  run_tty b r --after "Complete merge" "" y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Nothing to commit: state already has these changes."
  assert_merged $'one\ntheirs\nthree\nfour\nfive\nsix\nSEVEN\neight'
}

test_triage_dotfiles_resolves_a_conflict_with_both_sides_lines() {
  conflicting_edits
  run_tty b b --after "Complete merge" "" y y -- "$tool" resolve
  assert_status 0
  assert_merged $'one\nmine\ntheirs\nthree\nfour\nfive\nsix\nSEVEN\neight'
}

# The conflict alone goes to the editor, with its markers, and what is saved
# takes its place.
test_triage_dotfiles_resolves_a_conflict_in_the_editor() {
  conflicting_edits
  saving_editor $'resolved\n'
  run_tty b e --after "Complete merge" "" y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$sandbox/edited") == $'<<<<<<< this machine\nmine\n=======\ntheirs\n>>>>>>> state' ]] || fail "the editor got: $(cat "$sandbox/edited")"
  assert_merged $'one\nresolved\nthree\nfour\nfive\nsix\nSEVEN\neight'
}

# Lines saved without a newline at their end still end before the next line.
test_triage_dotfiles_ends_a_conflicts_lines_saved_without_a_newline() {
  conflicting_edits
  saving_editor resolved
  run_tty b e --after "Complete merge" "" y y -- "$tool" resolve
  assert_status 0
  assert_merged $'one\nresolved\nthree\nfour\nfive\nsix\nSEVEN\neight'
}

# Esc from a conflict, or from the result, goes back to the file's choices,
# with nothing written.
test_triage_dotfiles_goes_back_from_a_merge_with_nothing_written() {
  conflicting_edits
  local before keys screen
  before=$(remote_commits)
  for keys in b "b m"; do
    screen="Keep both, this machine's first"
    [[ $keys == b ]] || screen="Complete merge"
    # The Esc waits for the screen it leaves, so that it is read before the
    # end of the answers arrives a second later: a key that follows an Esc
    # at once makes the two an escape sequence.
    # shellcheck disable=SC2086 # a key a word
    run_tty --after "esc quit" $keys --after "$screen" "$esc" -- "$tool" resolve
    [[ $(grep -c "Merge…  b" "$out") == 2 ]] || fail "$keys: the file's choices were shown $(grep -c "Merge…  b" "$out") times"
    [[ $(cat "$HOME/.config/app/plain") == $'one\nmine\nthree\nfour\nfive\nsix\nseven\neight' ]] || fail "$keys: this machine's file changed"
    [[ $(remote_commits) == "$before" ]] || fail "$keys: it committed"
  done
}

# A result of blank space alone can't be accepted.
test_triage_dotfiles_accepts_no_merge_of_only_blank_space() {
  conflicting_edits
  saving_editor $'\n'
  run_tty b m --after "Complete merge" e -- "$tool" resolve
  assert_order "$out" "✔ Edit the result in your editor" "The result holds only blank space, which chezmoi doesn't keep."
  [[ $(grep -c "Complete merge" "$out") == 1 ]] || fail "the blank result could be saved"
}

# A line that looks like a secret, new to the state repo in the merged
# result, is shown, and saved only once confirmed, with its fingerprint in
# .gitleaksignore at its line in the result.
test_triage_dotfiles_confirms_a_secret_a_merge_adds() {
  conflicting_edits
  local token
  token=ghp_aB3$(openssl rand -hex 40 | cut -c 1-33)
  printf 'one\nexport GITHUB_TOKEN=%s\nthree\nfour\nfive\nsix\nseven\neight\n' "$token" >"$HOME/.config/app/plain"
  run_tty b m --after "Complete merge" "" a y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ Complete merge" "⚠ This line looks like a secret:" "export GITHUB_TOKEN=…" \
    "Complete merge, including that line  a" "✔ Complete merge, including that line" "Changes applied"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:.gitleaksignore) == home/dot_config/app/plain:github-pat:2 ]] ||
    fail ".gitleaksignore: $(git --git-dir="$sandbox/state.git" show HEAD:.gitleaksignore)"
  assert_contains <(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain) "$token"
}

# Without a last-synced copy, each difference is a conflict of its own.
test_triage_dotfiles_merges_each_difference_with_no_base() {
  dotfile .config/app/plain dot_config/app/plain $'one\ntwo\nthree\nfour\nFIVE\n' $'ONE\ntwo\nthree\nfour\nfive\n'
  synced .config/app/plain 'never committed'
  export_author
  export STUB_CHEZMOI_APPLY_COPIES=1
  run_tty b m r --after "Complete merge" "" y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.config/app/plain · ⚠ edited on both sides" "2 edits conflict." \
    "With no last-synced copy, each difference is a conflict: 2 conflicts to resolve." "Conflict 1 of 2" "Conflict 2 of 2"
  assert_not_contains "$out" "Changed on this machine"
  assert_merged $'ONE\ntwo\nthree\nfour\nFIVE'
}

# Two files edited here: ~/.config/app/plain also in the state repo, which
# conflicts, and ~/.config/app/other on this Mac alone.
two_edited_files() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/dot_config/app/plain "$synced" home/dot_config/app/other "$synced"
  mkdir -p "$HOME/.config/app"
  printf '%s' "$synced" >"$HOME/.config/app/plain"
  printf '%s' "$synced" >"$HOME/.config/app/other"
  record_written .config/app/plain .config/app/other
  export STUB_CHEZMOI_STATUS=$'MM .config/app/other\nMM .config/app/plain\n' \
    STUB_CHEZMOI_SOURCES=$'.config/app/other\tdot_config/app/other\n.config/app/plain\tdot_config/app/plain'
  printf 'one\nmine\nthree\nfour\nfive\nsix\nseven\neight\n' >"$HOME/.config/app/plain"
  printf '%snine\n' "$synced" >"$HOME/.config/app/other"
  repo_edit dot_config/app/plain $'one\ntheirs\nthree\nfour\nfive\nsix\nseven\neight\n'
  export_author
  export STUB_CHEZMOI_APPLY_COPIES=1
}

# A merge whose side changed after it was decided is left out, as failed, and
# the run's other decisions are committed and applied. Takes the command the
# editor also runs, which changes a side.
assert_merge_left_out_when() {
  two_edited_files
  saving_editor $'resolved\n' "$1"
  run_tty e m b e --after "Complete merge" "" y y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "Not adopted: MM .config/app/plain" "Failed (1)" "Adopt ~/.config/app/plain" "Everything else is done."
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/other) == "${synced}nine" ]] ||
    fail "other's source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/other)"
  assert_not_contains <(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain) resolved
}

test_triage_dotfiles_leaves_out_a_merge_whose_file_changed_since() {
  assert_merge_left_out_when "echo later >>'$HOME/.config/app/plain'"
  [[ $(tail -n 1 "$HOME/.config/app/plain") == later ]] || fail "this machine's file: $(cat "$HOME/.config/app/plain")"
}

test_triage_dotfiles_leaves_out_a_merge_whose_source_changed_since() {
  assert_merge_left_out_when "echo later >>'$sandbox/state/home/dot_config/app/plain' && git -C '$sandbox/state' -c user.name=t -c user.email=t@example.com commit -qam later"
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
  assert_not_contains "$out" "Merge…"
  assert_not_contains "$out" "Changed on this machine"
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
  run_tty b --after "Complete merge" "" y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ Complete merge" "Nothing to commit: state already has these changes." "Changes applied"
  [[ $(cat "$HOME/.config/app/plain") == $'one\nTWO\nthree\nfour\nfive\nsix\nSEVEN\neight' ]] || fail "this machine's file: $(cat "$HOME/.config/app/plain")"
  [[ $(remote_commits) == "$before" ]] || fail "it committed"
}

