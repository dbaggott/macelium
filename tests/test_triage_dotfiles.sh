# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, tool, sandbox, state and out
# Triage's dotfile resolutions: what a target offers depends on its source.
# A plain file is adopted for all Macs with chezmoi re-add, a template or a
# modify_ script by an edit of its source, and ~/.zshrc or ~/.gitconfig for
# this Mac only by moving its added lines into the .local companion.

export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

# Takes a target relative to $HOME, its source relative to home/, the
# source's content and the target's. Makes a state repo whose chezmoi
# source is home/, holding the source, and the target, which chezmoi status
# lists as modified.
dotfile() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' "home/$2" "$3"
  mkdir -p "$(dirname "$HOME/$1")"
  printf '%s' "$4" >"$HOME/$1"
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

test_triage_dotfiles_adopts_a_plain_file_for_all_macs_with_re_add_in_one_commit() {
  dotfile .config/app/plain dot_config/app/plain $'shared\n' $'shared\nmine\n'
  export_author
  local before
  before=$(remote_commits)
  run_tty e 2 y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1) Use the repo's version" "2) Keep this Mac's version, and put it in the repo for all Macs" \
    "Put in the repo, all Macs   ~/.config/app/plain   (commits to state)" "Apply complete"
  assert_not_contains "$out" "on this Mac only"
  assert_contains "$STUB_LOG" "chezmoi --source $state/home re-add $HOME/.config/app/plain"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  local files
  files=$(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)
  [[ $files == home/dot_config/app/plain ]] || fail "the commit holds: $files"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain) == $'shared\nmine' ]] ||
    fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/app/plain)"
}

test_triage_dotfiles_adopts_a_template_for_all_macs_by_editing_its_source_then_re_checking() {
  dotfile .config/app/greeting dot_config/app/greeting.tmpl $'{{ .greeting }}\n' $'hi there\n'
  export_author
  editor_stub
  run_tty e 2 y y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Apply complete"
  [[ $(cat "$sandbox/edited") == "$state/home/dot_config/app/greeting.tmpl" ]] || fail "the editor got: $(cat "$sandbox/edited")"
  assert_contains "$STUB_LOG" "chezmoi --source $state/home status $HOME/.config/app/greeting"
  assert_not_contains "$STUB_LOG" "re-add"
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
  run_tty e 2 y y n -- "$tool" apply
  assert_status 0
  [[ $(grep -c . "$sandbox/edited") == 2 ]] || fail "the editor ran: $(cat "$sandbox/edited")"
  assert_contains "$out" "$HOME/.config/app/merged still differs from its edited source (MM .config/app/merged). Edit it again? [Y/n]"
  assert_order "$out" "Not adopted: MM .config/app/merged" "$HOME/.config/app/merged still differs from its edited source." \
    "Nothing to commit: no adoption for all Macs was written." "Apply complete"
  [[ $(remote_commits) == "$before" ]] || fail "it committed"
}

test_triage_dotfiles_moves_lines_a_zshrc_adds_to_its_local_companion_for_this_mac_only() {
  dotfile .zshrc dot_zshrc $'shared\nsource ~/.zshrc.local\n' $'shared\nexport A=1\nsource ~/.zshrc.local\nexport B=2\n'
  local before
  before=$(git -C "$state" rev-parse HEAD)
  run_tty e 3 y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1) Use the repo's version" "2) Keep this Mac's version, and put it in the repo for all Macs" \
    "3) Keep this Mac's version on this Mac only" "Keep on this Mac only   ~/.zshrc" "Apply complete"
  [[ $(cat "$HOME/.zshrc.local") == $'export A=1\nexport B=2' ]] || fail ".zshrc.local: $(cat "$HOME/.zshrc.local")"
  [[ $(stat -f %Lp "$HOME/.zshrc.local") == 600 ]] || fail "mode $(stat -f %Lp "$HOME/.zshrc.local")"
  assert_contains "$STUB_LOG" "chezmoi apply --force $HOME/.zshrc"
  [[ $(cat "$state/home/dot_zshrc") == $'shared\nsource ~/.zshrc.local' ]] || fail "the source changed: $(cat "$state/home/dot_zshrc")"
  [[ $(git -C "$state" rev-parse HEAD) == "$before" ]] || fail "it committed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
}

test_triage_dotfiles_keeps_a_gitconfig_line_in_its_section_when_moving_it_to_the_local_companion() {
  dotfile .gitconfig dot_gitconfig $'[user]\n\tname = Me\n[include]\n\tpath = ~/.gitconfig.local\n' \
    $'[user]\n\tname = Me\n\temail = me@example.com\n[include]\n\tpath = ~/.gitconfig.local\n'
  printf '[core]\n' >"$HOME/.gitconfig.local"
  chmod 644 "$HOME/.gitconfig.local"
  run_tty e 3 y -- "$tool" apply
  assert_status 0
  [[ $(cat "$HOME/.gitconfig.local") == $'[core]\n[user]\n\temail = me@example.com' ]] || fail ".gitconfig.local: $(cat "$HOME/.gitconfig.local")"
  [[ $(stat -f %Lp "$HOME/.gitconfig.local") == 644 ]] || fail "it changed the mode of a file it did not create"
}

test_triage_dotfiles_offers_no_adoption_for_this_mac_only_when_a_line_was_removed() {
  dotfile .zshrc dot_zshrc $'shared\nsource ~/.zshrc.local\n' $'shared\nexport A=1\n'
  run_tty e 3 -- "$tool" apply
  assert_order "$out" "1) Use the repo's version" "2) Keep this Mac's version, and put it in the repo for all Macs" "3) Skip for now" \
    "No changes made."
  assert_not_contains "$out" "on this Mac only"
}

test_triage_dotfiles_offers_no_adoption_for_this_mac_only_when_the_source_does_not_read_the_companion() {
  dotfile .zshrc dot_zshrc $'shared\n' $'shared\nexport A=1\n'
  run_tty e 3 -- "$tool" apply
  assert_order "$out" "1) Use the repo's version" "2) Keep this Mac's version, and put it in the repo for all Macs" "3) Skip for now" \
    "No changes made."
  assert_not_contains "$out" "on this Mac only"
}

test_triage_dotfiles_offers_only_restore_and_skip_for_what_adopting_cannot_write() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' \
    home/encrypted_dot_secret.age x home/run_setup.sh $'#!/bin/sh\n' home/dot_old x
  export STUB_CHEZMOI_STATUS=$'MM .secret\nMM .external\n R setup.sh\nMD .old\nwarning: config file template has changed, run chezmoi init to regenerate config file\n'
  # The external's source path names no file, as chezmoi's does.
  export STUB_CHEZMOI_SOURCES=$'.secret\tencrypted_dot_secret.age\n.external\tdot_external\nsetup.sh\trun_setup.sh\n.old\tdot_old'
  run_tty e 2 2 2 2 2 -- "$tool" apply
  assert_status 0
  [[ $(grep -c "1) Use the repo's version" "$out") == 5 ]] || fail "$(grep -c "1) Use the repo's version" "$out") items offer it first"
  [[ $(grep -c "2) Skip for now" "$out") == 5 ]] || fail "$(grep -c "2) Skip for now" "$out") items offer Skip second"
  assert_not_contains "$out" "Keep this Mac's version"
}

test_triage_dotfiles_asks_about_a_stale_config_on_its_own_and_restores_it_with_chezmoi_init() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' M .zshrc\nwarning: config file template has changed, run chezmoi init to regenerate config file\n'
  run_tty r 1 y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1.   ~/.zshrc           changed in the repo" "2.   chezmoi's config   from an older config template (asked on its own)" "r  Use the repo's version of 1, and go through the other 1" \
    "1 of 1 · chezmoi's config · from an older config template" "rendered from an older config template → the config template as it is" \
    "1) Use the repo's version" "2) Skip for now" "Choose 1–2 [2]:" "Ready to apply" "Use the repo's version   ~/.zshrc" "                         chezmoi's config" \
    "Go ahead? [Y/n]" "Apply complete"
  assert_order "$STUB_LOG" "chezmoi init" "chezmoi apply --force"
}

test_triage_dotfiles_the_example_has_a_plain_dotfile_the_contract_1_fixture_does_not() {
  [[ -f $root/example/home/dot_config/macelium-example/plain ]] || fail "example/ has no plain dotfile"
  [[ ! -e $root/tests/fixtures/contract1-example/home/dot_config/macelium-example/plain ]] || fail "the contract 1 fixture changed"
}
