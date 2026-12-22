# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# A dotfile folder that is a symlink to a folder, with the real chezmoi: one
# item, adopted by copying the whole folder into the link's place, before
# anything in it is asked about or written.

# mac, from_repo and the like, without test_write_files.sh's tests, which run
# from that file.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_write_files.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

ghostty_note='~/.config/ghostty is a symlink to ~/dots/ghostty. Should macelium adopt it?'

# ~/.config/ghostty, a link to ~/dots/ghostty holding config and themes/mine,
# where the state repo has another version of config.
linked_ghostty() {
  mac
  from_repo home/dot_config/ghostty/config $'repo\n'
  mkdir -p "$HOME/dots/ghostty/themes"
  echo mine >"$HOME/dots/ghostty/config"
  echo theme >"$HOME/dots/ghostty/themes/mine"
  ln -s ../dots/ghostty "$HOME/.config/ghostty"
}

# What ~/dots/ghostty holds is as linked_ghostty made it.
assert_ghostty_checkout_unchanged() {
  assert_file dots/ghostty/config mine
  assert_file dots/ghostty/themes/mine theme
}

test_linked_folders_asks_the_folder_then_what_is_in_it() {
  linked_ghostty
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "a symlink to a folder (asked on its own)" "  ~/.config/ghostty/config   already on this machine" "── ~/.config/ghostty · a symlink to a folder"
  assert_order "$out" "Adopting it then asks about 1 item in it:" "~/.config/ghostty/config · already on this machine, differs from state" "+repo" "$ghostty_note"
  assert_contains "$out" "Adopting makes ~/.config/ghostty a real folder, a copy of everything in ~/dots/ghostty; ~/dots/ghostty stays, but no longer updates it."
  assert_not_contains "$out" "── ~/.config/ghostty/config"
  assert_not_contains "$out" "120755"
  [[ -L $HOME/.config/ghostty ]] || fail "skip replaced ~/.config/ghostty"

  run_tty r r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "$ghostty_note" "── ~/.config/ghostty/config · already on this machine, differs from state" "Adopt, as a real folder"
  [[ -d $HOME/.config/ghostty && ! -L $HOME/.config/ghostty ]] || fail "~/.config/ghostty is not a real folder"
  assert_file .config/ghostty/config repo
  assert_file .config/ghostty/themes/mine theme
  assert_ghostty_checkout_unchanged
  run diff
  assert_status 0

  run history restore "~/.config/ghostty"
  assert_status 0
  [[ $(readlink "$HOME/.config/ghostty") == ../dots/ghostty ]] || fail "history restore did not put the symlink back"
}

test_linked_folders_the_link_can_be_further_up() {
  mac
  from_repo home/dot_config/ghostty/config $'repo\n'
  mkdir -p "$HOME/dots"
  mv "$HOME/.config" "$HOME/dots/config"
  ln -s dots/config "$HOME/.config"
  mkdir -p "$HOME/.config/ghostty/themes"
  echo mine >"$HOME/.config/ghostty/config"
  echo theme >"$HOME/.config/ghostty/themes/mine"
  run_tty r r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.config is a symlink to ~/dots/config. Should macelium adopt it?"
  [[ -d $HOME/.config && ! -L $HOME/.config ]] || fail "~/.config is not a real folder"
  assert_file .config/ghostty/config repo
  assert_file .config/ghostty/themes/mine theme
  assert_file dots/config/ghostty/config mine
  run diff
  assert_status 0
}

test_linked_folders_all_equal_is_one_question() {
  mac
  from_repo home/dot_config/ghostty/config $'same\n'
  mkdir -p "$HOME/dots/ghostty"
  echo same >"$HOME/dots/ghostty/config"
  ln -s ../dots/ghostty "$HOME/.config/ghostty"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.config/ghostty · a symlink to a folder"
  assert_not_contains "$out" "Adopting it then asks about"
  [[ -L $HOME/.config/ghostty ]] || fail "skip replaced ~/.config/ghostty"
  run_tty s -- "$tool" resolve
  assert_contains "$out" "~/.config/ghostty · a symlink to a folder"

  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ -d $HOME/.config/ghostty && ! -L $HOME/.config/ghostty ]] || fail "~/.config/ghostty is not a real folder"
  assert_file .config/ghostty/config same
  run diff
  assert_status 0
}

test_linked_folders_ignore_leaves_the_link_and_all_in_it() {
  linked_ghostty
  run_tty i y -- "$tool" resolve
  assert_status 0
  [[ -L $HOME/.config/ghostty ]] || fail "ignore replaced ~/.config/ghostty"
  assert_ghostty_checkout_unchanged
  grep -qx $'folder:.config/ghostty\tfolder ~/.config/ghostty' "$HOME/.config/macelium/ignored" || fail "ignored: $(cat "$HOME/.config/macelium/ignored")"
  [[ $(cat "$HOME/.config/macelium/contract") == "contract 3" ]] || fail "the contract: $(cat "$HOME/.config/macelium/contract")"
  run diff
  assert_status 0
  echo again >>"$HOME/dots/ghostty/config"
  run diff
  assert_status 0

  # A real folder in its place is ignored too.
  rm "$HOME/.config/ghostty"
  cp -R "$HOME/dots/ghostty" "$HOME/.config/ghostty"
  run diff
  assert_status 0
}

test_linked_folders_a_mac_at_contract_2_is_read_and_not_raised() {
  linked_ghostty
  mkdir -p "$HOME/.config/macelium"
  printf 'contract 2\n' >"$HOME/.config/macelium/contract"
  printf 'files:.zsh/**\tfiles ~/.zsh/**\n' >"$HOME/.config/macelium/ignored"
  run diff
  assert_status 2
  assert_contains "$out" "~/.config/ghostty"
  [[ $(cat "$HOME/.config/macelium/contract") == "contract 2" ]] || fail "the contract: $(cat "$HOME/.config/macelium/contract")"
}

test_linked_folders_mac_contract3_fixture_is_read() {
  mac
  from_repo home/dot_config/nvim/init.lua $'repo\n'
  mkdir -p "$HOME/dots/nvim"
  echo mine >"$HOME/dots/nvim/init.lua"
  ln -s ../dots/nvim "$HOME/.config/nvim"
  cp -R "$root/tests/fixtures/mac-contract3/." "$HOME/.config/macelium/"
  run config
  assert_status 0
  assert_contains "$out" "ignored   12 on this machine"
  run diff
  assert_status 0
}

# ~/.config/nvim, a link to ~/dots/nvim, holding init.lua and lua, a link to
# ~/shared/lua holding plugins.lua, which the state repo has another version of.
linked_nvim() {
  mac
  from_repo home/dot_config/nvim/init.lua $'init\n' home/dot_config/nvim/lua/plugins.lua $'repo\n'
  mkdir -p "$HOME/dots/nvim" "$HOME/shared/lua"
  echo init >"$HOME/dots/nvim/init.lua"
  echo mine >"$HOME/shared/lua/plugins.lua"
  # Relative, so adopting nvim rewrites it to lead to the same folder.
  ln -s ../../shared/lua "$HOME/dots/nvim/lua"
  ln -s ../dots/nvim "$HOME/.config/nvim"
}

test_linked_folders_nested_ones_are_asked_in_turn() {
  linked_nvim
  # Skipping lua leaves it a link inside the real nvim.
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "~/.config/nvim is a symlink to ~/dots/nvim." "~/.config/nvim/lua is a symlink to ~/shared/lua."
  [[ -d $HOME/.config/nvim && ! -L $HOME/.config/nvim ]] || fail "~/.config/nvim is not a real folder"
  [[ -L $HOME/.config/nvim/lua && $(cd -P "$HOME/.config/nvim/lua" && pwd) == "$(cd -P "$HOME/shared/lua" && pwd)" ]] ||
    fail "~/.config/nvim/lua leads to $(readlink "$HOME/.config/nvim/lua")"
  assert_file shared/lua/plugins.lua mine

  run_tty r r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "~/.config/nvim/lua is a symlink to ~/shared/lua." "── ~/.config/nvim/lua/plugins.lua"
  [[ -d $HOME/.config/nvim/lua && ! -L $HOME/.config/nvim/lua ]] || fail "~/.config/nvim/lua is not a real folder"
  assert_file .config/nvim/lua/plugins.lua repo
  assert_file shared/lua/plugins.lua mine
  run diff
  assert_status 0
}

# Both adopted in one run: lua is copied with nvim, and a link in lua to nvim's
# init.lua leads to the copy.
test_linked_folders_nested_ones_adopted_together_are_one_copy() {
  linked_nvim
  ln -s ../../dots/nvim/init.lua "$HOME/shared/lua/init"
  run_tty r r r y -- "$tool" resolve
  assert_status 0
  [[ -d $HOME/.config/nvim/lua && ! -L $HOME/.config/nvim/lua ]] || fail "~/.config/nvim/lua is not a real folder"
  assert_file .config/nvim/lua/plugins.lua repo
  assert_file shared/lua/plugins.lua mine
  [[ $(readlink "$HOME/.config/nvim/lua/init") == ../init.lua ]] || fail "init leads to $(readlink "$HOME/.config/nvim/lua/init")"
  run diff
  assert_status 0
  run history restore "~/.config/nvim"
  assert_status 0
  [[ $(readlink "$HOME/.config/nvim") == ../dots/nvim ]] || fail "history restore did not put the symlink back"
}

test_linked_folders_adopted_with_all_in_it_skipped() {
  linked_ghostty
  run_tty r s y -- "$tool" resolve
  assert_status 0
  [[ -d $HOME/.config/ghostty && ! -L $HOME/.config/ghostty ]] || fail "~/.config/ghostty is not a real folder"
  assert_file .config/ghostty/config mine
  assert_file .config/ghostty/themes/mine theme
  assert_ghostty_checkout_unchanged
}

test_linked_folders_a_dropped_file_is_removed_from_the_copy_alone() {
  linked_ghostty
  echo old >"$HOME/dots/ghostty/old"
  synced .config/ghostty/old
  run_tty r s r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.config/ghostty/old · no longer in state"
  [[ ! -e $HOME/.config/ghostty/old ]] || fail "~/.config/ghostty/old is there"
  assert_file .config/ghostty/themes/mine theme
  assert_file dots/ghostty/old old
}

test_linked_folders_nothing_is_written_through_a_link_no_one_adopted() {
  pushing 'echo new >home/dot_config/ghostty/config' home/dot_config/ghostty/config $'same\n'
  mkdir -p "$HOME/dots"
  mv "$HOME/.config/ghostty" "$HOME/dots/ghostty"
  ln -s ../dots/ghostty "$HOME/.config/ghostty"
  run_tty s m y y -- "$tool" resolve
  assert_status 0
  [[ $(readlink "$HOME/.config/ghostty") == ../dots/ghostty ]] || fail "~/.config/ghostty is not the symlink"
  assert_file dots/ghostty/config same
}

test_linked_folders_keep_each_folder_mode_and_relink() {
  linked_ghostty
  mkdir -p "$HOME/dots/ghostty/open" "$HOME/dots/ghostty/private" "$HOME/dots/ghostty/readonly"
  chmod 755 "$HOME/dots/ghostty/open"
  chmod 700 "$HOME/dots/ghostty/private"
  # As a folder in /nix/store is: its copy gets its owner's access.
  chmod 555 "$HOME/dots/ghostty/readonly"
  echo outside >"$HOME/dots/outside"
  ln -s ../outside "$HOME/dots/ghostty/out"
  ln -s themes/mine "$HOME/dots/ghostty/in"
  ln -s "$(cd -P "$HOME" && pwd)/dots/ghostty/themes/mine" "$HOME/dots/ghostty/absolute"
  run_tty r r y -- "$tool" resolve
  assert_status 0
  chmod 755 "$HOME/dots/ghostty/readonly"
  [[ $(stat -f %Lp "$HOME/.config/ghostty/open") == 755 && $(stat -f %Lp "$HOME/.config/ghostty/private") == 700 &&
    $(stat -f %Lp "$HOME/.config/ghostty/readonly") == 755 ]] ||
    fail "modes: $(ls -l "$HOME/.config/ghostty")"
  [[ $(readlink "$HOME/.config/ghostty/in") == themes/mine ]] || fail "in leads to $(readlink "$HOME/.config/ghostty/in")"
  [[ $(readlink "$HOME/.config/ghostty/absolute") == themes/mine ]] || fail "absolute leads to $(readlink "$HOME/.config/ghostty/absolute")"
  [[ $(cat "$HOME/.config/ghostty/out") == outside && $(readlink "$HOME/.config/ghostty/out") == /* ]] ||
    fail "out leads to $(readlink "$HOME/.config/ghostty/out")"
}

test_linked_folders_a_pattern_finds_the_files_of_one() {
  mac
  mkdir -p "$HOME/dots/nvim/lua"
  echo init >"$HOME/dots/nvim/init.lua"
  echo plug >"$HOME/dots/nvim/lua/plugins.lua"
  ln -s ../dots/nvim "$HOME/.config/nvim"
  run config catalog add '~/.config/nvim/**'
  assert_status 0
  assert_contains "$out" "~/.config/nvim/init.lua"
  assert_not_contains "$out" "matches no file"
  run diff
  assert_status 2
  assert_contains "$out" "~/.config/nvim   a symlink to a folder"
  assert_contains "$out" "~/.config/nvim/init.lua"
  assert_contains "$out" "~/.config/nvim/lua/plugins.lua"
  run_tty r m m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.config/nvim is a symlink to ~/dots/nvim. Should macelium adopt it?"
  [[ -d $HOME/.config/nvim && ! -L $HOME/.config/nvim ]] || fail "~/.config/nvim is not a real folder"
  [[ -e $state/home/dot_config/nvim/init.lua && -e $state/home/dot_config/nvim/lua/plugins.lua ]] || fail "not added: $(find "$state/home")"
  run diff
  assert_status 0
}
