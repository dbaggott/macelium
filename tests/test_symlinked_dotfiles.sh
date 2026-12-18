# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out, err and status
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# Symlinked dotfiles, read as the files they lead to and adopted as regular
# files by any choice but Ignore or Skip, with the real chezmoi.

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
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. Should macelium adopt it?"
  assert_not_contains "$out" "/nix/store"
  [[ -L $HOME/.vimrc ]] || fail "skip replaced ~/.vimrc"

  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. Should macelium adopt it?"
  [[ -f $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc is still a symlink"
  assert_file .vimrc "set nu"
  assert_file dotfiles/vimrc "set nonu"
  assert_clean

  # Update state repo from this Mac.
  home_file dotfiles/vimrc $'set rnu\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. Should macelium adopt it?"
  [[ -f $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc is still a symlink after share"
  assert_file .vimrc "set rnu"
  assert_file dotfiles/vimrc "set rnu"
  [[ $(in_repo home/dot_vimrc) == "set rnu" ]] || fail "state repo: $(in_repo home/dot_vimrc)"
  assert_clean
}

test_symlinked_equal_file_is_asked_about_until_adopted() {
  sym_mac home/dot_vimrc $'set nu\n'
  home_file dotfiles/vimrc $'set nu\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  run diff
  assert_status 2

  # Skip leaves the link, and the next run asks again.
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. Should macelium adopt it?"
  assert_contains "$out" "Adopting makes ~/.vimrc a regular file; ~/dotfiles/vimrc stays, but no longer updates it."
  assert_not_contains "$out" "-dotfiles/vimrc"
  [[ $(readlink "$HOME/.vimrc") == dotfiles/vimrc ]] || fail "skip replaced the link"

  # Updating this Mac adopts it, and then it matches.
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ -f $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc is still a symlink"
  assert_file .vimrc "set nu"
  assert_file dotfiles/vimrc "set nu"
  assert_diff_is_clean

  # An install script that puts the link back is asked about again.
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. Should macelium adopt it?"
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
  assert_contains "$out" "~/.zshrc.local is a symlink to ~/dotfiles/zshrc.local. Keeping lines there adopts it too."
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

test_symlinked_template_file_is_adopted_or_edited_without_still_differs() {
  # Equal output from the start: updating this Mac adopts it.
  sym_mac home/dot_greeting.tmpl $'hello {{ "world" }}\n'
  home_file dotfiles/greeting $'hello world\n'
  ln -sf dotfiles/greeting "$HOME/.greeting"
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ -f $HOME/.greeting && ! -L $HOME/.greeting ]] || fail "~/.greeting is still a symlink"
  assert_diff_is_clean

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
  assert_contains "$out" "1 is a symlink: any choice but Ignore or Skip adopts it, putting a regular file in its place."
  [[ -f $HOME/.config/app/two.conf && ! -L $HOME/.config/app/two.conf ]] || fail "two.conf still a symlink"
  assert_file dotfiles/two.conf "two=2"
  [[ $(in_repo home/dot_config/app/one.conf) == "one=1" ]] || fail "state repo lacks one.conf"
  [[ $(in_repo home/dot_config/app/two.conf) == "two=2" ]] || fail "state repo lacks two.conf"
  assert_clean
}

test_symlinked_dropped_file_removal_deletes_the_link_alone() {
  sym_mac home/dot_vimrc $'set nu\n'
  home_file dotfiles/vimrc $'set nu\n'
  ln -sf dotfiles/vimrc "$HOME/.vimrc"
  gone_from_repo home/dot_vimrc
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to ~/dotfiles/vimrc. Removing it deletes the link; ~/dotfiles/vimrc stays."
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

  run_tty s m y y -- "$tool" resolve
  assert_status 0
  [[ $(readlink "$HOME/.a") == dotfiles/a ]] || fail "undecided symlink ~/.a was replaced"
  assert_file dotfiles/a "one"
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

# A test folder of read-only files stands in for /nix/store.
nix_store_file() {
  export MACELIUM_HARNESS_NIX_STORE=$sandbox/nix-store
  mkdir -p "$MACELIUM_HARNESS_NIX_STORE/abc-hm"
  printf '%s' "$2" >"$MACELIUM_HARNESS_NIX_STORE/abc-hm/$1"
  chmod 444 "$MACELIUM_HARNESS_NIX_STORE/abc-hm/$1"
}

home_manager_line="It leads into /nix/store. If home-manager still manages it, its next switch fails, or moves the file aside, until you remove it from your home-manager configuration."

assert_writable_file() {
  [[ -f $HOME/$1 && ! -L $HOME/$1 && -w $HOME/$1 ]] || fail "~/$1 is not a regular file its owner can write"
}

test_new_symlink_into_nix_store_is_added_as_a_writable_file() {
  sym_new_mac
  nix_store_file zshrc $'hm=1\n'
  ln -s "$MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc" "$HOME/.zshrc"

  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.zshrc is a symlink to $MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc. Should macelium adopt it?"
  assert_contains "$out" "$home_manager_line"
  assert_writable_file .zshrc
  [[ $(in_repo home/dot_zshrc) == hm=1* ]] || fail "state repo lacks dot_zshrc"
  [[ -z $(git --git-dir="$sandbox/state.git" ls-tree -r --name-only HEAD | grep readonly_) ]] || fail "state repo has a readonly_ source"
  [[ $(cat "$MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc") == hm=1 ]] || fail "the store file changed"
  assert_mode "$MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc" 444
}

test_managed_symlink_into_nix_store_is_adopted_by_either_update() {
  sym_mac home/dot_vimrc $'set nu\n'
  nix_store_file vimrc $'set nonu\n'
  ln -sf "$MACELIUM_HARNESS_NIX_STORE/abc-hm/vimrc" "$HOME/.vimrc"

  # Update this Mac.
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "$home_manager_line"
  assert_writable_file .vimrc
  assert_file .vimrc "set nu"
  assert_clean

  # Update state.
  nix_store_file vimrc2 $'set rnu\n'
  ln -sf "$MACELIUM_HARNESS_NIX_STORE/abc-hm/vimrc2" "$HOME/.vimrc"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_writable_file .vimrc
  assert_file .vimrc "set rnu"
  [[ $(in_repo home/dot_vimrc) == "set rnu" ]] || fail "state repo: $(in_repo home/dot_vimrc)"
  [[ -z $(git --git-dir="$sandbox/state.git" ls-tree -r --name-only HEAD | grep readonly_) ]] || fail "state repo has a readonly_ source"
  assert_clean
}

test_dropped_symlink_into_nix_store_removal_deletes_the_link_alone() {
  nix_store_file vimrc $'set nu\n'
  sym_mac home/dot_vimrc $'set nu\n'
  ln -sf "$MACELIUM_HARNESS_NIX_STORE/abc-hm/vimrc" "$HOME/.vimrc"
  gone_from_repo home/dot_vimrc
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.vimrc is a symlink to $MACELIUM_HARNESS_NIX_STORE/abc-hm/vimrc. Removing it deletes the link"
  assert_not_contains "$out" "$home_manager_line"
  [[ ! -e $HOME/.vimrc && ! -L $HOME/.vimrc ]] || fail "~/.vimrc still exists"
  [[ $(cat "$MACELIUM_HARNESS_NIX_STORE/abc-hm/vimrc") == "set nu" ]] || fail "the store file changed"
}

test_catalog_pattern_counts_symlinks_into_nix_store_among_those_adopted() {
  sym_new_mac macelium.conf $'contract 3\n' .macelium-catalog $'added ~/.config/app/*.conf\n'
  home_file .config/app/one.conf $'one=1\n'
  nix_store_file two.conf $'two=2\n'
  nix_store_file three.conf $'three=3\n'
  home_file dotfiles/four.conf $'four=4\n'
  ln -s "$MACELIUM_HARNESS_NIX_STORE/abc-hm/two.conf" "$HOME/.config/app/two.conf"
  ln -s "$MACELIUM_HARNESS_NIX_STORE/abc-hm/three.conf" "$HOME/.config/app/three.conf"
  ln -s ../../dotfiles/four.conf "$HOME/.config/app/four.conf"

  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "3 are symlinks: any choice but Ignore or Skip adopts them, putting regular files in their place."
  assert_contains "$out" "2 of them lead into /nix/store. If home-manager still manages them, its next switch fails, or moves the files aside, until you remove them from your home-manager configuration."
  assert_writable_file .config/app/two.conf
  assert_writable_file .config/app/three.conf
  [[ $(in_repo home/dot_config/app/two.conf) == "two=2" ]] || fail "state repo lacks two.conf"
  assert_clean
}

test_local_file_linked_into_nix_store_is_adopted_with_the_home_manager_line() {
  sym_mac home/dot_zshrc $'a=1\nsource ~/.zshrc.local\n'
  unsynced .zshrc
  home_file dotfiles/zshrc $'a=old\nexport DB_PASSWORD=hunter2\n'
  ln -sf dotfiles/zshrc "$HOME/.zshrc"
  nix_store_file zshrc.local $'export HM=1\n'
  ln -sf "$MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc.local" "$HOME/.zshrc.local"

  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.zshrc.local is a symlink to $MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc.local. Keeping lines there adopts it too."
  assert_contains "$out" "$home_manager_line"
  assert_writable_file .zshrc.local
  assert_mode "$HOME/.zshrc.local" 600
  assert_file .zshrc.local $'export HM=1\nexport DB_PASSWORD=hunter2'
  [[ $(cat "$MACELIUM_HARNESS_NIX_STORE/abc-hm/zshrc.local") == "export HM=1" ]] || fail "the store file changed"
}
