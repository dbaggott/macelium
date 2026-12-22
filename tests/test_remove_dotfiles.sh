# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, tool, sandbox, state and out
# shellcheck disable=SC2088,SC2016 # a ~ or ` in quotes is text macelium prints, and a $ is for a stub to expand
# Removing a file this Mac lacks from the state repo in resolve, with the real
# chezmoi.

# Takes the state repo's files, as mac does.
removing() {
  # shellcheck source=/dev/null
  source "$root/tests/test_write_files.sh"
  mac "$@"
}

# Fails unless diff finds nothing and nothing in the checkout is uncommitted.
assert_clean() {
  run diff
  assert_status 0
  assert_committed
}

assert_committed() {
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "uncommitted: $(git -C "$state" status --porcelain)"
}

# Takes the paths the last commit deletes, which is all it does.
assert_deleted() {
  local changed
  changed=$(git -C "$state" show --format= --name-status HEAD)
  [[ $changed == "$(printf 'D\t%s\n' "$@")" ]] || fail "the last commit: $changed"
}

# Takes a path from the source directory home/.
assert_no_source() {
  [[ ! -e $state/home/$1 ]] || fail "home/$1 is still there"
}

test_remove_dotfile_deletes_a_plain_files_source() {
  removing home/dot_dir/keep $'x\n' home/dot_dir/a/b/file $'x\n'
  rm "$HOME/.dir/a/b/file"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.dir/a/b/file · deleted on this machine" "Add to this machine  r" "Remove from state  m" "Ignore on this machine  i" "Skip for now  s" \
    "── Ready to apply" "Remove from state"
  assert_deleted home/dot_dir/a/b/file
  assert_no_source dot_dir/a
  [[ -e $state/home/dot_dir/keep ]] || fail "deleted the folder of another file"
  assert_clean
}

test_remove_dotfile_deletes_a_templates_source() {
  removing home/dot_dir/file.tmpl $'{{ .git_name }}\n'
  rm "$HOME/.dir/file"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_deleted home/dot_dir/file.tmpl
  assert_no_source dot_dir
  assert_clean
}

test_remove_dotfile_deletes_a_modify_script() {
  removing home/dot_dir/modify_file $'#!/bin/sh\necho x\n'
  rm "$HOME/.dir/file"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_deleted home/dot_dir/modify_file
  assert_no_source dot_dir
  assert_clean
}

test_remove_dotfile_keeps_a_source_folder_that_holds_anything_else() {
  removing home/dot_dir/.keep '' home/dot_dir/file $'x\n'
  rm "$HOME/.dir/file"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_deleted home/dot_dir/file
  [[ -e $state/home/dot_dir/.keep ]] || fail "deleted .keep"
  assert_clean
}

test_remove_dotfile_is_not_offered_for_a_create_source() {
  removing home/create_dot_file $'x\n'
  rm "$HOME/.file"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.file · deleted on this machine"
  assert_not_contains "$out" "Remove from state"
}

test_remove_dotfile_is_not_offered_for_a_source_outside_the_checkout() {
  removing home/dot_file $'x\n'
  # git names the checkout by its own path, and chezmoi the source by the link's.
  ln -s "$state" "$sandbox/link"
  printf 'sourceDir = "%s"\n' "$sandbox/link" >"$HOME/.config/chezmoi/chezmoi.toml"
  rm "$HOME/.file"
  [[ $(chezmoi source-path "$HOME/.file") == "$sandbox/link/home/dot_file" ]] || fail "source: $(chezmoi source-path "$HOME/.file")"
  run_tty s -- "$tool" resolve
  assert_contains "$out" "── ~/.file · deleted on this machine"
  assert_not_contains "$out" "Remove from state"
}

# Declining the commit could not put it back.
test_remove_dotfile_is_not_offered_for_a_source_git_ignores() {
  removing .gitignore $'dot_file\n'
  echo x >"$state/home/dot_file"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.file · new in state"
  assert_not_contains "$out" "Remove from state"
}

# Takes what the warning says failed. A file is still added back.
warns_of_failed_lookup() {
  run_tty s -- "$tool" resolve
  assert_contains "$out" "could not look up which files can be removed from the state repo, so resolve does not offer it: $1"
  assert_not_contains "$out" "Remove from state"
  run diff
  assert_status 2
  assert_contains "$err" "could not look up which files can be removed from the state repo, so resolve does not offer it: $1"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "could not look up"
  assert_file .file x
}

test_remove_dotfile_warns_when_chezmoi_cannot_name_the_sources() {
  removing home/dot_file $'x\n'
  rm "$HOME/.file"
  echo '[[ $* != *--path-style=all ]] || { echo "no such style" >&2; exit 1; }' >"$sandbox/on-chezmoi"
  warns_of_failed_lookup '`chezmoi managed --path-style=all` exited 1:'
  assert_contains "$out" "no such style"
}

test_remove_dotfile_warns_when_git_cannot_list_the_sources() {
  removing home/dot_file $'x\n'
  rm "$HOME/.file"
  printf '#!/bin/bash\n[[ " $* " != *" ls-tree "* ]] || { echo "no tree" >&2; exit 1; }\nexec "%s" "$@"\n' "$(command -v git)" >"$sandbox/bin/git"
  chmod +x "$sandbox/bin/git"
  hash -r
  warns_of_failed_lookup '`git ls-tree` exited 1:'
  assert_contains "$out" "no tree"
}

# chezmoi source-path names the state repo's own README.md for the archive's.
test_remove_dotfile_is_not_offered_for_a_file_in_an_external() {
  mkdir -p "$sandbox/archive/nest"
  echo theirs >"$sandbox/archive/nest/README.md"
  tar -C "$sandbox/archive" -czf "$sandbox/archive.tgz" nest
  removing home/README.md $'ours\n' home/.chezmoiignore $'README.md\n' \
    home/.chezmoiexternal.toml $'[".ext"]\ntype = "archive"\nurl = "file://'"$sandbox"$'/archive.tgz"\n'
  rm "$HOME/.ext/nest/README.md"
  [[ $(chezmoi source-path "$HOME/.ext/nest/README.md") == "$state/home/README.md" ]] || fail "source: $(chezmoi source-path "$HOME/.ext/nest/README.md")"
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.ext/nest/README.md · deleted on this machine"
  assert_not_contains "$out" "Remove from state"
}

# A folder of two files, deleted on this Mac.
deleted_folder() {
  removing home/dot_dir/one $'1\n' home/dot_dir/two $'2\n'
  rm -r "$HOME/.dir"
}

test_remove_dotfile_asks_about_a_deleted_folders_files_alone() {
  deleted_folder
  run_tty e m m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "In state, not on this machine (2)" "Add both to this machine  r" "Ignore both on this machine  i"
  assert_not_contains "$out" "Remove both"
  assert_not_contains "$out" "chezmoi apply"
  assert_deleted home/dot_dir/one home/dot_dir/two
  assert_no_source dot_dir
  [[ ! -e $HOME/.dir ]] || fail "~/.dir came back"
  assert_clean
}

test_remove_dotfile_brings_a_folder_back_with_the_file_added_back() {
  deleted_folder
  run_tty e m r y y -- "$tool" resolve
  assert_status 0
  assert_deleted home/dot_dir/one
  [[ $(ls "$HOME/.dir") == two ]] || fail "~/.dir: $(ls "$HOME/.dir")"
  assert_clean
}

test_remove_dotfile_leaves_out_the_folder_of_skipped_or_ignored_files() {
  deleted_folder
  # Something to apply, so that the files are written.
  from_repo home/dot_new $'new\n'
  run_tty e s i r y -- "$tool" resolve
  assert_status 0
  assert_file .new new
  [[ ! -e $HOME/.dir ]] || fail "made ~/.dir"
}

test_remove_dotfile_still_asks_about_a_folder_with_no_files() {
  removing home/dot_dir/.keep ''
  rmdir "$HOME/.dir"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.dir · deleted on this machine"
  assert_not_contains "$out" "Remove from state"
  [[ -d $HOME/.dir ]] || fail "~/.dir is not back"
  assert_clean
}

test_remove_dotfile_declining_the_commit_puts_the_source_back() {
  deleted_folder
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty e m m y n -- "$tool" resolve
  assert_status 1
  [[ $(git -C "$state" rev-parse HEAD) == "$head" ]] || fail "committed"
  [[ $(ls "$state/home/dot_dir") == $'one\ntwo' ]] || fail "home/dot_dir: $(ls "$state/home/dot_dir")"
  assert_committed
}

test_remove_dotfile_leaves_an_apps_file_its_own_choices() {
  removing home/dot_dir/file $'x\n' apps/one/targets $'~/.dir/file\n' apps/one/adopt $'true\n'
  rm -r "$HOME/.dir"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "Remove from state"
  assert_file .dir/file x
  assert_clean
}
