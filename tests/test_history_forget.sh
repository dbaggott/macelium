# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# macelium history on a terminal, and macelium history forget.

# past_run, changed, mac and the like, without the tests of the file they are
# in.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_history.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

older=2026-12-08-153012 newer=2026-12-09-101500

# Takes a run's name and a path from home, and prints where its copy is.
copy_of() { echo "$(replaced)/$1/files/$2"; }

# Two runs: the older with a copy of ~/.zshrc that holds a secret and one of
# ~/.vimrc that doesn't, the newer with a copy of the folder ~/.app, a file of
# which holds one.
runs_with_secrets() {
  past_run $older resolve "[$(changed .zshrc replace asked true), $(changed .vimrc replace asked true)]"
  past_run $newer resolve "[$(changed .app replace asked true)]"
  printf 'alias a=b\nexport DB_PASSWORD=hunter2\n' >"$(copy_of $older .zshrc)"
  rm "$(copy_of $newer .app)" && mkdir "$(copy_of $newer .app)"
  echo 'export API_PASSWORD=hunter3' >"$(copy_of $newer .app)/env"
  echo plain >"$(copy_of $newer .app)/plain"
}

test_forget_with_no_terminal_lists_the_secrets_masked_and_deletes_nothing() {
  runs_with_secrets
  run history forget
  assert_status 0
  assert_order "$out" "2 copies of 3 may hold secrets:" "~/.app  $newer  2 files in a folder" "env line 1" "~/.zshrc  $older" "line 2" \
    "To delete one: macelium history forget <path> <run>"
  assert_not_contains "$out" hunter
  assert_not_contains "$out" .vimrc
  [[ -e $(copy_of $older .zshrc) && -e $(copy_of $newer .app)/env ]] || fail "deleted a copy"
}

test_forget_deletes_the_copies_checked_once_sure() {
  runs_with_secrets
  # Unchecks the folder, the first.
  run_tty " " --after "Delete this copy for good?" d -- "$tool" history forget
  assert_status 0
  assert_contains "$out" "Deleted 1 copy."
  assert_not_contains "$out" hunter
  [[ ! -e $(copy_of $older .zshrc) && -e $(copy_of $older .vimrc) && -e $(copy_of $newer .app)/env ]] || fail "left: $(find "$(replaced)")"
  run history local "~/.zshrc"
  assert_contains "$out" "deleted"
  run history restore "~/.zshrc"
  assert_status 1
  assert_contains "$err" 'the copy of ~/.zshrc was deleted with `macelium history forget`'
}

test_forget_keeps_the_copies_on_enter_alone() {
  runs_with_secrets
  run_tty "" --after "Delete these 2 copies for good?" "" -- "$tool" history forget
  assert_status 0
  [[ -e $(copy_of $older .zshrc) && -e $(copy_of $newer .app)/env ]] || fail "deleted a copy"
}

test_forget_a_path_deletes_its_copies_from_every_run_or_the_one_named() {
  past_run $older resolve "[$(changed .a replace asked true), $(changed .b replace asked true)]"
  past_run $newer resolve "[$(changed .a replace asked true), $(changed .b replace asked true)]"
  echo mine >"$HOME/.a"
  run history forget "~/.a"
  assert_status 1
  assert_contains "$err" "needs a terminal to ask before deleting, or --yes"
  [[ -e $(copy_of $older .a) ]] || fail "deleted without asking"
  run history forget "~/.a" --yes
  assert_status 0
  assert_contains "$out" "Deleted 2 copies."
  assert_file .a mine
  run history forget "~/.b" $older --yes
  assert_status 0
  [[ ! -e $(copy_of $older .a) && ! -e $(copy_of $newer .a) && ! -e $(copy_of $older .b) && -e $(copy_of $newer .b) ]] || fail "left: $(find "$(replaced)")"
  run history forget "~/.b" $older --yes
  assert_status 1
  assert_contains "$err" "$older has no copy of ~/.b"
}

test_forget_refuses_part_of_a_folders_copy() {
  runs_with_secrets
  run history forget "~/.app/env" --yes
  assert_status 1
  assert_contains "$err" "~/.app/env is in the copy of ~/.app, which is deleted only whole: forget ~/.app instead"
  [[ -e $(copy_of $newer .app)/env ]] || fail "deleted part of it"
}

test_forget_all_deletes_every_copy_and_keeps_the_records() {
  runs_with_secrets
  # No record names this one.
  echo stray >"$(copy_of $older .stray)"
  run history forget --all --yes
  assert_status 0
  assert_contains "$out" "Deleted 4 copies."
  [[ -z $(find "$(replaced)" -path '*/files/*') ]] || fail "left: $(find "$(replaced)")"
  run history local
  assert_contains "$out" "$older"
  run history forget --all --yes
  assert_status 0
  assert_contains "$out" "macelium keeps no copies."
}

test_forget_refuses_yes_with_nothing_named() {
  runs_with_secrets
  run history forget --yes
  assert_status 1
  assert_contains "$err" "--yes needs a path or --all"
}

test_forget_scans_a_copy_whose_run_has_no_readable_record() {
  runs_with_secrets
  echo '{' >"$(replaced)/$older/run.json"
  run history forget
  assert_status 1
  assert_contains "$err" "could not read the record of $older"
  assert_contains "$out" "~/.zshrc  $older"
}

test_history_on_a_terminal_shows_a_change_and_restores_it() {
  mac home/dot_edited $'old\n'
  past_run $older resolve "[$(changed .edited replace asked true), $(changed .new create asked false)]"
  run_tty "" --after "Restore ~/.edited as it was before this" r --after "Restored ~/.edited" "$esc" -- "$tool" history
  assert_status 0
  assert_order "$out" "replaced   ~/.edited" "created    ~/.new" "Restoring would change what is there now" "-old" "+$older" "Restored ~/.edited as it was before resolve"
  assert_file .edited $older
  [[ $(newest .command) == "\"history restore ~/.edited $older\"" ]] || fail "the run: $(newest .)"
  [[ $(cat "$(copy_of "$(runs | tail -1)" .edited)") == old ]] || fail "no copy of what was there"
}

test_history_on_a_terminal_deletes_a_copy() {
  mac home/dot_edited $'old\n'
  past_run $older resolve "[$(changed .edited replace asked true)]"
  run_tty "" --after "Delete this copy" x --after "for good?" d --after "(copy deleted)" "$esc" -- "$tool" history
  assert_status 0
  [[ ! -e $(copy_of $older .edited) ]] || fail "the copy is there"
  assert_file .edited old
}

test_history_on_a_terminal_says_what_a_folders_restore_deletes() {
  mac home/dot_edited $'old\n'
  runs_with_secrets
  mkdir "$HOME/.app"
  echo plain >"$HOME/.app/plain"
  echo later >"$HOME/.app/later"
  run_tty "" --after "Back to the list" b --after "~/.vimrc" "$esc" -- "$tool" history
  assert_status 0
  assert_order "$out" "~/.app/env" "It isn't there now. It would come back:" "~/.app/later" "It would be deleted."
  assert_not_contains "$out" "~/.app/plain"
}

test_history_local_names_the_files_on_a_terminal_alone() {
  past_run $older resolve "[$(changed .a replace asked true), $(changed .b create asked false)]"
  run_tty -- "$tool" history local
  assert_order "$out" "$older  resolve  1 replaced · 1 created" "replaced   ~/.a" "created    ~/.b"
  run history local
  assert_not_contains "$out" "~/.a"
}

test_forget_a_path_says_when_a_folders_copy_still_holds_it() {
  runs_with_secrets
  past_run 2026-12-10-101500 resolve "[$(changed .app/env replace asked true)]"
  run history forget "~/.app/env" --yes
  assert_status 1
  assert_contains "$out" "Deleted 1 copy."
  assert_contains "$err" "another copy stays, in that of ~/.app, which is deleted only whole: forget ~/.app too"
  # And a folder's takes the copies of what is in it.
  past_run 2026-12-10-101500 resolve "[$(changed .app/env replace asked true)]"
  run history forget "~/.app" --yes
  assert_status 0
  assert_contains "$out" "Deleted 2 copies."
}

test_forget_refuses_an_empty_path() {
  past_run $older resolve "[$(changed .dir/a replace asked true)]"
  mkdir "$HOME/.dir"
  cd "$HOME/.dir" || fail "no ~/.dir"
  run history forget "" --yes
  assert_status 1
  assert_contains "$err" "no path given"
  [[ -e $(copy_of $older .dir/a) ]] || fail "deleted the working directory's copies"
}

test_history_local_on_a_terminal_lists_a_command_with_a_newline_on_a_line() {
  past_run $older 'history restore ~/.a\nb' "[$(changed .a replace asked true)]"
  run_tty -- "$tool" history local
  assert_status 0
  assert_order "$out" "$older  history restore ~/.a b  1 replaced" "replaced   ~/.a"
}

test_forget_finds_secrets_by_the_files_own_path() {
  past_run $older resolve "[$(changed .nuget/NuGet.Config replace asked true), $(changed .certs/me.p12 replace asked true), $(changed .kube/secret.yaml replace asked true)]"
  echo '<add key="ClearTextPassword" value="kX9vQ2mWz7Lp" />' >"$(copy_of $older .nuget/NuGet.Config)"
  printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: db\ndata:\n  dsn: cG9zdGdyZXM6Ly9tZTpodW50ZXIyQGRiLzE=\n' >"$(copy_of $older .kube/secret.yaml)"
  run history forget
  assert_status 0
  assert_contains "$out" "3 copies of 3 may hold secrets:"
  assert_contains "$out" "the whole file  pkcs12-file"
  assert_contains "$out" "nuget-config-password"
  assert_contains "$out" "kubernetes-secret-yaml"
  assert_not_contains "$out" kX9vQ2mWz7Lp
  assert_not_contains "$out" cG9zdGdyZXM6
  assert_not_contains "$out" "line 0"
}
