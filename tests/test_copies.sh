# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# resolve saves a copy of what it replaces or removes, with the real chezmoi.
# What saves them is in internal/history, whose tests cover the copies' own rules.

# mac, from_repo and the like, without test_write_files.sh's tests, which run
# from that file.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_write_files.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

replaced() { echo "$HOME/.local/state/macelium/history"; }

# Prints the one run's folder of copies.
copies() {
  local runs=("$(replaced)"/*)
  [[ ${#runs[@]} == 1 && -d ${runs[0]}/files ]] || fail "the runs' folders: ${runs[*]}"
  echo "${runs[0]}/files"
}

# Takes how the run's last line about copies starts.
assert_names_copies() {
  assert_contains "$out" "$1 in ~/.local/state/macelium/history/$(basename "$(dirname "$(copies)")")/files, for 30 days."
}

# Takes a path from home, and the mode and contents its copy has.
assert_copy() {
  local copy
  copy=$(copies)/$1
  [[ $(stat -f %Lp "$copy") == "$2" && $(cat "$copy") == "$3" ]] || fail "the copy of ~/$1: $(ls -l "$copy") $(cat "$copy")"
}

assert_private_folders() {
  local open
  open=$(find "$(replaced)" -type d ! -perm 700)
  [[ -z $open ]] || fail "not mode 700: $open"
}

assert_no_copies() {
  [[ -z $(find "$(replaced)" -path '*/files/*' 2>/dev/null) ]] || fail "saved: $(find "$(replaced)")"
  assert_not_contains "$out" "replaced or removed"
}

test_copies_of_files_removed_replaced_and_merged() {
  mac home/dot_edited $'old\n' home/dot_merged $'1\n2\n3\n4\n5\n'
  from_repo home/.chezmoiremove $'.own\n' home/dot_edited $'new\n' home/dot_merged $'1\n2\n3\n4\nfive\n'
  printf 'own\n' >"$HOME/.own"
  printf 'mine\n' >"$HOME/.edited"
  printf 'one\n2\n3\n4\n5\n' >"$HOME/.merged"
  chmod 640 "$HOME/.own"
  chmod 600 "$HOME/.edited"
  run_tty e r b r y y -- "$tool" resolve
  assert_status 0
  [[ ! -e $HOME/.own ]] || fail "~/.own is there"
  assert_file .edited new
  assert_file .merged $'one\n2\n3\n4\nfive'
  assert_copy .own 640 own
  assert_copy .edited 600 mine
  assert_copy .merged 644 $'one\n2\n3\n4\n5'
  assert_names_copies "Copies of 3 replaced or removed files are"
  assert_private_folders
}

test_copies_of_a_removed_symlink_and_folder() {
  mac
  from_repo home/.chezmoiremove $'.link\n.old\n'
  echo real >"$HOME/real"
  ln -s real "$HOME/.link"
  mkdir -p "$HOME/.old/sub"
  echo a >"$HOME/.old/sub/a"
  chmod 500 "$HOME/.old/sub"
  # chezmoi can't empty a folder of mode 500.
  echo '[[ $1 != apply ]] || chmod 700 "$HOME/.old/sub"' >"$sandbox/on-chezmoi"
  run_tty r r y -- "$tool" resolve
  assert_status 0
  [[ ! -L $HOME/.link && ! -e $HOME/.old ]] || fail "not removed: $(ls -A "$HOME")"
  [[ $(readlink "$(copies)/.link") == real ]] || fail "the copy of ~/.link is not a symlink"
  assert_file real real
  assert_copy .old/sub/a 644 a
  assert_names_copies "Copies of 2 replaced or removed files are"
  assert_private_folders
}

# A ~/.nvim that leads to a folder, where the state repo has a folder.
linked_folder() {
  mac
  from_repo home/dot_nvim/init.lua $'repo\n'
  mkdir -p "$HOME/dots/nvim"
  echo mine >"$HOME/dots/nvim/init.lua"
  ln -s dots/nvim "$HOME/.nvim"
}

test_copies_of_a_symlink_replaced_by_a_folder() {
  linked_folder
  run_tty r r y -- "$tool" resolve
  assert_status 0
  [[ $(readlink "$(copies)/.nvim") == dots/nvim ]] || fail "the copy of ~/.nvim is not the symlink"
  [[ ! -L $HOME/.nvim ]] || fail "~/.nvim is still a symlink"
  assert_file .nvim/init.lua repo
  assert_file dots/nvim/init.lua mine
  assert_names_copies "A copy of 1 replaced or removed file is"
}

# The file is found through the symlink, and is no longer at that path once the
# symlink is replaced.
test_copies_a_file_no_longer_tracked_behind_a_replaced_symlink_stays() {
  linked_folder
  echo old >"$HOME/dots/nvim/old.lua"
  from_repo .macelium-catalog $'removed ~/.nvim/old.lua\n'
  run_tty r r r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.nvim/old.lua · no longer tracked"
  [[ ! -L $HOME/.nvim && ! -e $HOME/.nvim/old.lua ]] || fail "~/.nvim: $(ls -la "$HOME/.nvim")"
  assert_file dots/nvim/old.lua old
}

# Makes every copy fail.
unwritable() {
  mkdir -p "$(replaced)"
  chmod 500 "$(replaced)"
}

test_copies_a_symlink_that_cannot_be_copied_stays_with_what_it_leads_to() {
  linked_folder
  unwritable
  run_tty r r y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "chezmoi apply ~/.nvim: no copy of it could be saved, so it is left as it is: "
  assert_contains "$out" "chezmoi apply ~/.nvim/init.lua: no copy of it could be saved, so it is left as it is: "
  [[ $(readlink "$HOME/.nvim") == dots/nvim ]] || fail "~/.nvim is not the symlink"
  assert_file dots/nvim/init.lua mine
}

test_copies_a_file_that_cannot_be_copied_stays_and_the_rest_go_on() {
  mac home/dot_edited $'old\n' .macelium-catalog $'removed ~/.foo\n'
  from_repo home/dot_edited $'new\n' home/dot_new $'new\n'
  echo mine >"$HOME/.edited"
  echo foo >"$HOME/.foo"
  unwritable
  run_tty r r r y -- "$tool" resolve
  assert_status 1
  assert_file .edited mine
  assert_file .foo foo
  assert_file .new new
  assert_contains "$out" "chezmoi apply ~/.edited: no copy of it could be saved, so it is left as it is: "
  assert_contains "$out" "Remove ~/.foo: no copy of it could be saved, so it is left as it is: "
  assert_not_contains "$out" "replaced or removed"
}

test_copies_of_a_file_no_longer_tracked() {
  mac .macelium-catalog $'removed ~/.foo\n'
  echo foo >"$HOME/.foo"
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ ! -e $HOME/.foo ]] || fail "~/.foo is there"
  assert_copy .foo 644 foo
}

test_copies_of_a_modify_file_updated_with_no_question() {
  pushing 'echo "shared = 2" >>home/.chezmoidata/more.toml' home/.chezmoidata/more.toml $'\n' \
    home/modify_dot_part $'{{- /* chezmoi:modify-template */ -}}\n{{ .chezmoi.stdin }}{{ if hasKey . "shared" }}shared{{ end }}'
  printf 'mine\n' >"$HOME/.part"
  [[ -z $(chezmoi status) ]] || fail "chezmoi status: $(chezmoi status)"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_file .part $'mine\nshared'
  assert_copy .part 644 mine
}

test_copies_nothing_of_a_file_added_as_it_is() {
  mac
  mkdir -p "$HOME/.config/mise"
  printf '[tools]\n' >"$HOME/.config/mise/config.toml"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  git -C "$state" cat-file -e HEAD:home/dot_config/mise/config.toml || fail "not added"
  assert_no_copies
}

test_copies_are_deleted_after_30_days_and_records_after_365() {
  mac
  local gone old new
  gone=$(date -v-366d +%Y-%m-%d-%H%M%S) old=$(date -v-31d +%Y-%m-%d-%H%M%S) new=$(date -v-29d +%Y-%m-%d-%H%M%S)
  for run in "$gone" "$old" "$new"; do
    mkdir -p "$(replaced)/$run/files"
    echo x >"$(replaced)/$run/files/.file"
    echo '{}' >"$(replaced)/$run/run.json"
  done
  mkdir "$(replaced)/mine"
  run_tty -- "$tool" resolve
  assert_status 0
  [[ $(ls "$(replaced)") == "$old"$'\n'"$new"$'\n'mine ]] || fail "left: $(ls "$(replaced)")"
  [[ ! -e $(replaced)/$old/files && -e $(replaced)/$old/run.json ]] || fail "$old holds: $(ls "$(replaced)/$old")"
  [[ -e $(replaced)/$new/files/.file ]] || fail "$new holds: $(ls "$(replaced)/$new")"
}

test_copies_a_target_inside_a_symlink_that_cannot_be_replaced_stays() {
  linked_folder
  chflags -h uchg "$HOME/.nvim"
  run_tty r r y -- "$tool" resolve
  chflags -h nouchg "$HOME/.nvim"
  assert_status 1
  assert_contains "$out" "chezmoi apply ~/.nvim/init.lua: it is inside ~/.nvim, which is left as it is, so it is too"
  [[ $(readlink "$HOME/.nvim") == dots/nvim ]] || fail "~/.nvim is not the symlink"
  assert_file dots/nvim/init.lua mine
  assert_no_copies
}

test_copies_none_of_a_file_chezmoi_fails_to_write() {
  mac home/dot_edited $'old\n'
  from_repo home/dot_edited $'new\n'
  echo mine >"$HOME/.edited"
  echo '[[ $1 != apply ]] || chflags uchg "$HOME/.edited"' >"$sandbox/on-chezmoi"
  run_tty r y -- "$tool" resolve
  chflags nouchg "$HOME/.edited"
  assert_status 1
  assert_file .edited mine
  assert_no_copies
}

test_copies_of_mises_config_when_a_tool_is_ignored_no_more() {
  real_mise
  mkdir -p "$HOME/.config/mise"
  printf '[settings]\ndisable_tools = ["node"]\n' >"$HOME/.config/mise/config.local.toml"
  # The space unchecks the row, and Enter confirms.
  run_tty " " -- "$tool" config ignored
  assert_status 0
  assert_copy .config/mise/config.local.toml 644 $'[settings]\ndisable_tools = ["node"]'
  assert_names_copies "A copy of 1 replaced or removed file is"
}

test_copies_of_chezmois_config_when_it_is_regenerated() {
  newer_config
  local before
  before=$(cat "$HOME/.config/chezmoi/chezmoi.toml")
  run_tty y --after "1 file differs." r y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(copies)/.config/chezmoi/chezmoi.toml") == "$before" ]] || fail "the copy: $(cat "$(copies)/.config/chezmoi/chezmoi.toml")"
  [[ ! -e $(copies)/.config/chezmoi/chezmoistate.boltdb ]] || fail "saved chezmoi's state"
}
