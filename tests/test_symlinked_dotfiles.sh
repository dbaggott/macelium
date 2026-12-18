# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out, err and status
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# Symlinked dotfiles treated as the regular files they lead to, with the real chezmoi.

assert_diff_is_clean() {
  run diff
  assert_status 0
}

assert_file() {
  [[ $(cat "$HOME/$1") == "$2" ]] || fail "~/$1: $(cat "$HOME/$1")"
}

sym_new_mac() {
  # shellcheck source=/dev/null
  source "$root/tests/test_new_dotfiles.sh"
  new_mac "$@"
}

sym_mac() {
  # shellcheck source=/dev/null
  source "$root/tests/test_new_dotfiles.sh"
  # shellcheck source=/dev/null
  source "$root/tests/test_write_files.sh"
  mac "$@"
}

# Linked new file: restore via history, Ignore, Skip, mode 640, linked folder.
test_symlinked_new_file_restore_ignore_skip_and_mode_640() {
  sym_new_mac
  home_file dotfiles/zshrc $'a=1\n'
  ln -s dotfiles/zshrc "$HOME/.zshrc"
  home_file dotfiles/badmode $'[core]\n\teditor = vim\n'
  chmod 640 "$HOME/dotfiles/badmode"
  ln -s dotfiles/badmode "$HOME/.gitconfig"
  mkdir -p "$HOME/dotfiles/dir"
  home_file dotfiles/dir/config $'x = 1\n'
  ln -s ../dotfiles/dir "$HOME/.config/ghostty"

  # Skip leaves the links; badmode is refused naming ~/.gitconfig; linked folder is refused.
  run_tty s s s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Other users would get more access to ~/.gitconfig than its mode, 640, gives them. Make it 600 or 644 first."
  assert_contains "$out" "~/.config/ghostty is a symlink, which chezmoi would replace with a copy."
  [[ -L $HOME/.zshrc ]] || fail "skip replaced ~/.zshrc"

  # Ignore leaves the link and stops asking about it.
  run_tty s s i y -- "$tool" resolve
  assert_status 0
  [[ -L $HOME/.zshrc ]] || fail "ignore replaced ~/.zshrc"

  # Unignore, then add ~/.zshrc and restore the symlink via macelium history.
  : >"$HOME/.config/macelium/ignored"
  run_tty s s m y y -- "$tool" resolve
  assert_status 0
  [[ -f $HOME/.zshrc && ! -L $HOME/.zshrc ]] || fail "~/.zshrc is not a regular file"
  assert_file dotfiles/zshrc a=1

  run history restore "~/.zshrc"
  assert_status 0
  [[ $(readlink "$HOME/.zshrc") == dotfiles/zshrc ]] || fail "history restore did not put symlink back"
}

test_symlinked_managed_file_diff_and_update_either_side() {
  # Update this Mac from state repo.
  sym_mac home/dot_vimrc $'set nu\n'
  home_file dotfiles/vimrc $'set nonu\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc · edited on this Mac"
  assert_contains "$out" "-set nu"
  assert_contains "$out" "+set nonu"
  assert_not_contains "$out" "120755"
  assert_not_contains "$out" "-dotfiles/vimrc"
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. macelium will put a regular file here instead."
  [[ -L $HOME/.vimrc ]] || fail "skip replaced ~/.vimrc"

  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. macelium will put a regular file here instead."
  [[ -f $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc is still a symlink"
  assert_file .vimrc "set nu"
  assert_file dotfiles/vimrc "set nonu"
  assert_clean

  # Update state repo from this Mac.
  home_file dotfiles/vimrc $'set rnu\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. macelium will put a regular file here instead."
  [[ -f $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc is still a symlink after share"
  assert_file .vimrc "set rnu"
  assert_file dotfiles/vimrc "set rnu"
  [[ $(in_repo home/dot_vimrc) == "set rnu" ]] || fail "state repo: $(in_repo home/dot_vimrc)"
  assert_clean
}

test_symlinked_equal_file_is_clean_synced_and_detects_later_repo_change() {
  sym_mac home/dot_vimrc $'set nu\n'
  unsynced .vimrc
  home_file dotfiles/vimrc $'set nu\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  assert_diff_is_clean
  run_tty -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
  [[ $(readlink "$HOME/.vimrc") == dotfiles/vimrc ]] || fail "equal link was replaced"

  # The sync record has the file's hash, not the link's.
  local want
  want="$(stat -f %Lp "$HOME/dotfiles/vimrc"):$(shasum -a 256 <"$HOME/dotfiles/vimrc" | cut -d ' ' -f 1)"
  [[ $(awk -F '\t' -v p="$HOME/.vimrc" '$3 == p { print $2 }' "$HOME/.local/state/macelium/sync-record") == "$want" ]] ||
    fail "sync record: $(grep -F "$HOME/.vimrc" "$HOME/.local/state/macelium/sync-record")"

  # After an install script puts the link back, diff is still clean and resolve asks nothing.
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  assert_diff_is_clean
  run_tty -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."

  # A later change in the state repo is asked about as changed in state, with the note.
  from_repo home/dot_vimrc $'set rnu\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc · changed in state"
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. macelium will put a regular file here instead."
  [[ -f $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc not replaced on repo change"
  assert_file .vimrc "set rnu"
  assert_file dotfiles/vimrc "set nu"
}

test_symlinked_zshrc_and_gitconfig_keep_secrets_and_identity_in_local_files() {
  sym_mac home/dot_zshrc $'a=1\nsource ~/.zshrc.local\n' \
    home/dot_gitconfig $'[user]\n\tname = Repo Name\n\temail = repo@example.com\n[include]\n\tpath = ~/.gitconfig.local\n'
  unsynced .zshrc
  unsynced .gitconfig

  home_file dotfiles/zshrc $'a=old\nexport DB_PASSWORD=hunter2\n'
  ln -sf dotfiles/zshrc "$HOME/.zshrc"
  # ~/.zshrc.local is itself a symlink to ~/dotfiles/zshrc.local.
  home_file dotfiles/zshrc.local $'export EXISTING=1\n'
  ln -sf dotfiles/zshrc.local "$HOME/.zshrc.local"

  home_file dotfiles/gitconfig $'[user]\n\tname = My Name\n\temail = me@example.com\n'
  ln -sf dotfiles/gitconfig "$HOME/.gitconfig"

  run_tty r r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.zshrc.local is a symlink to ~/dotfiles/zshrc.local. macelium will put a regular file there instead."
  [[ -f $HOME/.zshrc && ! -L $HOME/.zshrc ]] || fail "~/.zshrc still a symlink"
  [[ -f $HOME/.zshrc.local && ! -L $HOME/.zshrc.local ]] || fail "~/.zshrc.local still a symlink"
  assert_mode "$HOME/.zshrc.local" 600
  assert_file .zshrc.local $'export EXISTING=1\nexport DB_PASSWORD=hunter2'
  assert_file dotfiles/zshrc.local "export EXISTING=1"
  assert_file dotfiles/zshrc $'a=old\nexport DB_PASSWORD=hunter2'

  [[ -f $HOME/.gitconfig && ! -L $HOME/.gitconfig ]] || fail "~/.gitconfig still a symlink"
  assert_contains "$HOME/.gitconfig.local" "email = me@example.com"
  assert_file dotfiles/gitconfig $'[user]\n\tname = My Name\n\temail = me@example.com'
  assert_clean
}

test_symlinked_template_file_matches_or_edits_without_still_differs() {
  # Equal output from the start is no difference.
  sym_mac home/dot_greeting.tmpl $'hello {{ "world" }}\n'
  home_file dotfiles/greeting $'hello world\n'
  ln -sf dotfiles/greeting "$HOME/.greeting"
  assert_diff_is_clean
  run_tty -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
  [[ $(readlink "$HOME/.greeting") == dotfiles/greeting ]] || fail "equal template link was replaced"

  # Differing template: editing the template to match leaves a regular file without "still differs".
  home_file dotfiles/greeting $'hello mac\n'
  ln -sf dotfiles/greeting "$HOME/.greeting"
  printf '#!/bin/sh\nprintf "hello mac\\n" > "$1"\n' >"$sandbox/bin/fake-editor"
  chmod +x "$sandbox/bin/fake-editor"
  EDITOR="$sandbox/bin/fake-editor" run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "still differs"
  [[ -f $HOME/.greeting && ! -L $HOME/.greeting ]] || fail "~/.greeting is still a symlink"
  assert_file .greeting "hello mac"
  assert_file dotfiles/greeting "hello mac"
  assert_clean
}

test_symlinked_catalog_pattern_finds_and_adds_linked_file() {
  sym_new_mac macelium.conf $'contract 3\n' .macelium-catalog $'added ~/.config/app/*.conf\n'
  home_file .config/app/one.conf $'one=1\n'
  home_file dotfiles/two.conf $'two=2\n'
  ln -s ../../dotfiles/two.conf "$HOME/.config/app/two.conf"

  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "1 is a symlink that a regular file will replace."
  [[ -f $HOME/.config/app/two.conf && ! -L $HOME/.config/app/two.conf ]] || fail "two.conf still a symlink"
  assert_file dotfiles/two.conf "two=2"
  [[ $(in_repo home/dot_config/app/one.conf) == "one=1" ]] || fail "state repo lacks one.conf"
  [[ $(in_repo home/dot_config/app/two.conf) == "two=2" ]] || fail "state repo lacks two.conf"
  assert_clean
}

test_symlinked_dropped_equal_file_offers_add_back_or_removes_link_alone() {
  sym_mac home/dot_vimrc $'set nu\n'
  home_file dotfiles/vimrc $'set nu\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"

  gone_from_repo home/dot_vimrc
  # Adding it back commits the file and leaves a regular file here.
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Add back to state  m"
  assert_contains "$out" "Removing it deletes the symlink, and adding it back puts a regular file here instead."
  [[ -f $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc is still a symlink after add back"
  assert_file .vimrc "set nu"
  assert_file dotfiles/vimrc "set nu"
  [[ $(in_repo home/dot_vimrc) == "set nu" ]] || fail "state repo lacks ~/.vimrc"
  assert_clean

  # Once dropped again, removing it deletes the link alone.
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  gone_from_repo home/dot_vimrc
  run_tty '' y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Removing it deletes the symlink"
  [[ ! -e $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc still exists"
  assert_file dotfiles/vimrc "set nu"
}

test_symlinked_undecided_file_whose_source_changes_in_run_is_left_alone() {
  sym_mac home/dot_a $'one\n' home/dot_other $'old\n'
  home_file dotfiles/a $'one\n'
  ln -sf dotfiles/a "$HOME/.a"
  # dot_a matched at Check; change dot_a in the checkout while another file's push lands.
  home_file .aerospace.toml $'x\n'
  on_push "printf 'two\n' > '$state/home/dot_a'"

  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(readlink "$HOME/.a") == dotfiles/a ]] || fail "undecided symlink ~/.a was replaced"
  assert_file dotfiles/a "one"
}

test_symlinked_mode_only_difference_is_detected() {
  sym_mac home/dot_vimrc $'set nu\n'
  home_file dotfiles/vimrc $'set nu\n'
  chmod 600 "$HOME/dotfiles/vimrc"
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  run diff
  assert_status 2
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "old mode 100644"
  assert_contains "$out" "new mode 100600"
}

test_symlinked_edited_since_check_leaves_target_as_is() {
  # 1. Edit through the link while go-ahead waits.
  sym_mac home/dot_vimrc $'repo\n'
  home_file dotfiles/vimrc $'mine\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  home_file .aerospace.toml $'x\n'
  on_push "echo edited > '$HOME/dotfiles/vimrc'"
  run_tty r m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "it was edited while resolve ran, so it is left as it is"
  [[ $(readlink "$HOME/.vimrc") == dotfiles/vimrc ]] || fail "~/.vimrc was replaced despite edit through link"
  assert_file dotfiles/vimrc "edited"

  # 2. Repoint link elsewhere while go-ahead waits.
  rm -f "$sandbox/state.git/hooks/pre-receive"
  home_file dotfiles/vimrc2 $'mine\n'
  home_file .bashrc $'x\n'
  on_push "ln -sf dotfiles/vimrc2 '$HOME/.vimrc'"
  run_tty r m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "it was edited while resolve ran, so it is left as it is"
  [[ $(readlink "$HOME/.vimrc") == dotfiles/vimrc2 ]] || fail "~/.vimrc was replaced despite repointing"
}

test_symlink_into_nix_store_offers_only_ignore_and_skip() {
  export MACELIUM_HARNESS_NIX_STORE=$sandbox/nix-store
  mkdir -p "$MACELIUM_HARNESS_NIX_STORE/abc-hm"
  printf 'hm=1\n' >"$MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc"
  printf 'hm=2\n' >"$MACELIUM_HARNESS_NIX_STORE/abc-hm/vimrc"

  # New file into /nix/store (via an indirect hop).
  mkdir -p "$HOME/.nix-profile"
  ln -s "$MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc" "$HOME/.nix-profile/zshrc"
  ln -s .nix-profile/zshrc "$HOME/.zshrc"

  # Known file in state repo, linked into /nix/store.
  sym_new_mac home/dot_vimrc $'repo\n'
  ln -s "$MACELIUM_HARNESS_NIX_STORE/abc-hm/vimrc" "$HOME/.vimrc"

  run_tty s s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.zshrc is a symlink into /nix/store, which another tool, such as home-manager, manages."
  assert_contains "$out" "~/.vimrc is a symlink into /nix/store, which another tool, such as home-manager, manages."
  assert_contains "$out" "Ignore on this Mac  i"
  assert_contains "$out" "Skip for now  s"
  assert_not_contains "$out" "Add to state"
  assert_not_contains "$out" "Update this Mac"
  assert_not_contains "$out" "Update state"
  assert_not_contains "$out" "Merge"
  assert_not_contains "$out" "Keep on this Mac only"
  [[ -L $HOME/.zshrc && -L $HOME/.vimrc ]] || fail "nix store links were modified"
}
