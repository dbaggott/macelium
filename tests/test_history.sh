# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# Each run's record of what it changed, macelium history and macelium restore,
# with the real chezmoi and mise. The record's own rules are internal/history's
# tests.

# mac, from_repo, linked_folder and the like, without the tests of the files
# they are in.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_copies.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

# Prints the runs' folders, oldest first, a line each.
runs() { ls "$(replaced)"; }

# Takes a jq filter, and prints what it makes of the newest run's record.
newest() { jq -c "$1" "$(replaced)/$(runs | tail -1)/run.json"; }

# Takes a path from home, and prints the newest run's entry for it, as
# "<effect> <why> <outcome> <copy>[ <reason>]".
entry() {
  newest ".entries[] | select(.path == \"$1\") | [.effect, .why, .outcome, (.copy | tostring), .reason // empty] | join(\" \")" | tr -d '"'
}

assert_entry() {
  local got
  got=$(entry "$1")
  [[ $got == "$2" ]] || fail "the entry for ~/$1 is '$got', not '$2': $(newest .)"
}

test_history_records_a_replace_a_remove_and_a_create() {
  mac home/dot_edited $'old\n' home/dot_foo $'foo\n'
  from_repo home/dot_edited $'new\n' home/dot_new $'new\n'
  gone_from_repo home/dot_foo
  echo mine >"$HOME/.edited"
  run_tty r r r y -- "$tool" resolve
  assert_status 0
  assert_entry .edited "replace asked changed true"
  assert_entry .foo "remove asked changed true"
  assert_entry .new "create asked changed false"
  [[ $(newest '[.command, .status.state, (.ended != null), (.repo.before | length)]') == '["resolve","finished",true,40]' ]] || fail "the run: $(newest .)"
  assert_contains "$out" '(Run `macelium history` to see or recover replaced files.)'
}

test_history_records_a_file_updated_with_no_question_as_followed() {
  pushing 'echo "shared = 2" >>home/.chezmoidata/more.toml' home/.chezmoidata/more.toml $'\n' \
    home/modify_dot_part $'{{- /* chezmoi:modify-template */ -}}\n{{ .chezmoi.stdin }}{{ if hasKey . "shared" }}shared{{ end }}'
  printf 'mine\n' >"$HOME/.part"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_entry .part "replace followed changed true"
  [[ $(newest '.repo.after | length') == 40 && $(newest .repo.after) != $(newest .repo.before) ]] || fail "the repo: $(newest .repo)"
}

test_history_records_a_failed_apply_as_left_with_its_reason() {
  mac home/dot_edited $'old\n'
  from_repo home/dot_edited $'new\n'
  echo mine >"$HOME/.edited"
  echo '[[ $1 != apply ]] || chflags uchg "$HOME/.edited"' >"$sandbox/on-chezmoi"
  run_tty r y -- "$tool" resolve
  chflags nouchg "$HOME/.edited"
  assert_status 1
  assert_entry .edited "replace asked left false chezmoi apply failed"
  [[ $(newest '.status | [.state, .failed[0]]') == '["failed","chezmoi apply ~/.edited"]' ]] || fail "the run: $(newest .)"
  run history local
  assert_contains "$out" "resolve  nothing changed   failed"
}

test_history_records_a_failed_apply_of_a_new_file_in_a_new_folder() {
  mac
  from_repo home/dot_newtool/config $'new\n'
  # The folder is made, and then nothing can be written in it.
  echo '[[ $1 != apply ]] || { mkdir "$HOME/.newtool" && chflags uchg "$HOME/.newtool"; }' >"$sandbox/on-chezmoi"
  run_tty r y -- "$tool" resolve
  chflags nouchg "$HOME/.newtool"
  assert_status 1
  assert_entry .newtool "create followed changed false"
  assert_entry .newtool/config "create asked left false chezmoi apply failed"
}

test_history_a_run_that_only_creates_has_a_record_and_no_copies() {
  mac
  from_repo home/dot_new $'new\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_entry .new "create asked changed false"
  [[ ! -e $(replaced)/$(runs)/files ]] || fail "made files/: $(ls -R "$(replaced)")"
}

test_history_a_killed_run_leaves_a_pending_entry_and_shows_as_interrupted() {
  mac home/dot_edited $'old\n'
  from_repo home/dot_edited $'new\n'
  echo mine >"$HOME/.edited"
  # Killed after the copy, before chezmoi changes the file. The stub exits too:
  # left to run on, it races the terminal's hangup to write the file.
  echo '[[ $1 != apply ]] || { kill -9 $PPID; exit 137; }' >"$sandbox/on-chezmoi"
  run_tty r y -- "$tool" resolve
  assert_file .edited mine
  assert_entry .edited "replace asked pending true"
  [[ $(newest .ended) == null ]] || fail "the run ended: $(newest .)"
  run history local
  assert_contains "$out" "resolve  nothing changed   interrupted"
}

test_history_unignoring_a_mise_tool_records_an_edit_by_mise() {
  real_mise
  mkdir -p "$HOME/.config/mise"
  printf '[settings]\ndisable_tools = ["node"]\n' >"$HOME/.config/mise/config.local.toml"
  run_tty " " -- "$tool" config ignored
  assert_status 0
  [[ $(newest '[.command, .entries[0].path, .entries[0].effect, .entries[0].by, .entries[0].why]') == '["config ignored",".config/mise/config.local.toml","edit","mise","asked"]' ]] || fail "the run: $(newest .)"
}

# Takes a run's name, its command and its entries as JSON, and writes its
# record, started when its name says or at $started, with a copy of each path
# whose entry has one, holding "<run>".
past_run() {
  local folder at
  folder=$(replaced)/$1
  mkdir -p "$folder"
  at=${started:-$(date -j -f %Y-%m-%d-%H%M%S "$1" +%Y-%m-%dT%H:%M:%S%z | sed -E 's/([0-9]{2})$/:\1/')}
  printf '{"command": "%s", "version": "1.0.0", "started": "%s", "ended": "%s", "entries": %s}\n' "$2" "$at" "$at" "$3" >"$folder/run.json"
  for path in $(jq -r '.[] | select(.copy) | .path' <<<"$3"); do
    mkdir -p "$(dirname "$folder/files/$path")"
    echo "$1" >"$folder/files/$path"
  done
}

changed() { printf '{"path": "%s", "effect": "%s", "by": "dotfiles", "why": "%s", "outcome": "changed", "copy": %s}' "$@"; }

test_history_lists_runs_newest_first_with_their_counts() {
  past_run 2026-11-02-184033 resolve "[$(changed .a replace asked true), $(changed .b replace followed true), $(changed .c remove asked true), $(changed .d create followed false)]"
  past_run 2026-12-08-091205 "config ignored" "[$(changed .config/macelium/ignored edit asked true)]"
  run history local
  assert_status 0
  [[ $(cat "$out") == $'RUN                COMMAND         CHANGED\n2026-12-08-091205  config ignored  1 edited\n2026-11-02-184033  resolve         2 replaced · 1 removed · 1 created' ]] || fail "printed: $(cat "$out")"
}

test_history_of_a_path_lists_its_entries_including_inside_a_replaced_symlink() {
  linked_folder
  run_tty r r y -- "$tool" resolve
  assert_status 0
  past_run 2026-10-01-110244 resolve "[$(changed .nvim/init.lua replace followed true)]"
  rm -rf "$(replaced)/2026-10-01-110244/files"
  run history local "~/.nvim/init.lua"
  assert_status 0
  [[ $(sed -n 1p "$out") == "RUN                COMMAND  CHANGE    DECIDED BY  COPY" ]] || fail "printed: $(cat "$out")"
  [[ $(sed -n 2p "$out") == "$(runs | tail -1)  resolve  replaced  you         inside ~/.nvim (symlink)" ]] || fail "printed: $(cat "$out")"
  [[ $(sed -n 3p "$out") == "2026-10-01-110244  resolve  replaced  macelium    expired" ]] || fail "printed: $(cat "$out")"
}

test_history_restore_puts_back_a_file_a_symlink_and_a_folder() {
  mac home/dot_edited $'old\n'
  past_run 2026-12-08-153012 resolve "[$(changed .edited replace asked true), $(changed .link replace asked true), $(changed .dir replace asked true)]"
  local files
  files=$(replaced)/2026-12-08-153012/files
  chmod 640 "$files/.edited"
  rm "$files/.link" && ln -s elsewhere "$files/.link"
  rm "$files/.dir" && mkdir -p "$files/.dir/sub" && echo a >"$files/.dir/sub/a"
  echo now >"$HOME/.link"
  run history restore "~/.edited"
  assert_status 0
  assert_contains "$out" "Restored ~/.edited as it was before resolve on 2026-12-08 15:30."
  assert_not_contains "$out" "macelium history"
  assert_file .edited 2026-12-08-153012
  [[ $(stat -f %Lp "$HOME/.edited") == 640 ]] || fail "~/.edited: $(ls -l "$HOME/.edited")"
  # Saved first, as a run of its own.
  assert_entry .edited "replace asked changed true"
  [[ $(newest .command) == '"history restore ~/.edited"' ]] || fail "the run: $(newest .)"
  [[ $(cat "$(replaced)/$(runs | tail -1)/files/.edited") == old ]] || fail "the copy of what was there"
  run history restore "$HOME/.link" 2026-12-08-153012
  assert_status 0
  [[ $(newest .command) == '"history restore ~/.link 2026-12-08-153012"' ]] || fail "the run: $(newest .)"
  [[ $(readlink "$HOME/.link") == elsewhere ]] || fail "~/.link is not the symlink"
  (cd "$HOME" && "$tool" history restore .dir/sub/a >/dev/null) || fail "restore from a folder"
  [[ $(newest .command) == '"history restore ~/.dir/sub/a"' ]] || fail "the run: $(newest .)"
  assert_file .dir/sub/a a
  run history restore "~/.dir"
  assert_status 0
  assert_file .dir/sub/a a
  # A restore's own copy is put back only when the run is named.
  run history restore "~/.edited"
  assert_file .edited 2026-12-08-153012
}

test_history_the_next_resolve_shows_a_restored_dotfile_as_edited() {
  mac home/dot_edited $'old\n'
  past_run 2026-12-08-153012 resolve "[$(changed .edited replace asked true)]"
  run history restore "~/.edited"
  assert_status 0
  run diff
  assert_contains "$out" "~/.edited   edited on this machine"
}

test_history_restore_refuses_a_path_inside_a_saved_symlink() {
  past_run 2026-12-08-153012 resolve "[$(changed .nvim replace asked true)]"
  rm "$(replaced)/2026-12-08-153012/files/.nvim"
  ln -s dots/nvim "$(replaced)/2026-12-08-153012/files/.nvim"
  run history restore "~/.nvim/init.lua"
  assert_status 1
  assert_contains "$err" "~/.nvim was a symlink in 2026-12-08-153012, so its copy holds the symlink and not ~/.nvim/init.lua: restore ~/.nvim instead"
}

test_history_restore_refuses_a_path_that_leads_into_the_checkout() {
  mac home/dot_edited $'old\n'
  past_run 2026-12-08-153012 resolve "[$(changed .linked/dot_edited replace asked true)]"
  ln -s "$state/home" "$HOME/.linked"
  run history restore "~/.linked/dot_edited"
  assert_status 1
  assert_contains "$err" "which is in the state repo's checkout"
  [[ $(cat "$state/home/dot_edited") == old ]] || fail "changed the checkout"
}

test_history_restore_refuses_a_path_through_a_missing_folder_into_the_checkout() {
  mac home/dot_edited $'old\n'
  past_run 2026-12-08-153012 resolve "[$(changed .linked/sub/dot_edited replace asked true)]"
  ln -s "$state/home" "$HOME/.linked"
  run history restore "~/.linked/sub/dot_edited"
  assert_status 1
  assert_contains "$err" "which is in the state repo's checkout"
  [[ ! -e $state/home/sub ]] || fail "wrote into the checkout"
}

test_history_restore_refuses_an_expired_copy() {
  past_run 2026-12-08-153012 resolve "[$(changed .edited replace asked true)]"
  rm -rf "$(replaced)/2026-12-08-153012/files"
  run history restore "~/.edited"
  assert_status 1
  assert_contains "$err" "the copy of ~/.edited expired: copies are kept for 180 days (macelium config get history-days)"
}

test_history_lists_runs_in_the_order_they_started_whatever_their_names() {
  # Named after the clocks fell back an hour, and started after the other.
  started=2026-11-01T01:30:00-08:00 past_run 2026-11-01-013000 resolve "[$(changed .a replace asked true)]"
  started=2026-11-01T01:45:00-07:00 past_run 2026-11-01-014500 resolve "[$(changed .b replace asked true)]"
  run history local
  [[ $(sed -n 2p "$out") == "2026-11-01-013000"* ]] || fail "printed: $(cat "$out")"
}

test_history_alone_lists_its_commands() {
  run history
  assert_status 0
  assert_contains "$out" "Usage: macelium history <command>"
  assert_contains "$out" "  restore  Put back a file macelium changed"
}

test_history_of_a_path_with_no_record_suggests_the_closest_recorded_ones() {
  past_run 2026-12-08-153012 resolve "[$(changed .zshrc replace asked true), $(changed .config/git/config edit asked true)]"
  run history local "~/.zshr"
  assert_status 0
  [[ $(cat "$out") == $'~/.zshr doesn\'t exist, and macelium has no record of changing it.\nDid you mean ~/.zshrc?\nRun `macelium history local` to list every run.' ]] || fail "printed: $(cat "$out")"
  touch "$HOME/.asdf"
  run history local "~/.asdf"
  [[ $(cat "$out") == $'macelium has no record of changing ~/.asdf.\nRun `macelium history local` to list every run.' ]] || fail "printed: $(cat "$out")"
  run history restore "~/.zshr"
  assert_status 1
  assert_contains "$err" "macelium history restore: ~/.zshr doesn't exist, and macelium has no record of changing it."
  assert_contains "$err" "Did you mean ~/.zshrc?"
}

test_history_restore_skips_a_restore_recorded_by_the_old_command() {
  mac home/dot_edited $'old\n'
  past_run 2026-12-08-153012 resolve "[$(changed .edited replace asked true)]"
  past_run 2026-12-09-101500 "restore ~/.edited" '[{"path": ".edited", "effect": "replace", "by": "restore", "why": "asked", "outcome": "changed", "copy": true}]'
  run history restore "~/.edited"
  assert_status 0
  assert_file .edited 2026-12-08-153012
}

# Prints the name of a run started days ago.
days_ago() { date -v-"$1"d +%Y-%m-%d-%H%M%S; }

test_history_days_keeps_copies_and_records_that_long() {
  mkdir -p "$HOME/.config/macelium"
  echo "history-days 400" >"$HOME/.config/macelium/config"
  local kept gone
  kept=$(days_ago 380) gone=$(days_ago 402)
  past_run "$kept" resolve "[$(changed .a replace asked true)]"
  past_run "$gone" resolve "[$(changed .b replace asked true)]"
  # A run's first entry prunes.
  run config set schedule every 2h
  assert_status 0
  [[ -e $(replaced)/$kept/files/.a ]] || fail "a copy 380 days old was deleted"
  [[ ! -e $(replaced)/$gone ]] || fail "a run 402 days old was kept"

  rm -rf "$(replaced)/$kept/files"
  run history restore "~/.a"
  assert_status 1
  assert_contains "$err" "the copy of ~/.a expired: copies are kept for 400 days (macelium config get history-days)"
}

test_history_days_deletes_no_copy_when_this_macs_history_days_line_is_bad() {
  mkdir -p "$HOME/.config/macelium"
  echo "history-days 400d" >"$HOME/.config/macelium/config"
  local old
  old=$(days_ago 200)
  past_run "$old" resolve "[$(changed .a replace asked true)]"
  run config set schedule every 2h
  assert_status 0
  [[ -e $(replaced)/$old/files/.a ]] || fail "a copy 200 days old was deleted"
}

test_history_restore_deletes_no_copy_when_the_state_repos_history_days_cannot_be_read() {
  make_state macelium.conf $'contract 4\nhistory-days 400\n'
  chezmoi_config "$state"
  local old
  old=$(days_ago 200)
  past_run "$old" resolve "[$(changed .a replace asked true)]"
  echo now >"$HOME/.a"
  run history restore "~/.a"
  assert_status 0
  [[ -e $(replaced)/$old/files/.a ]] || fail "a copy 200 days old was deleted"
}

# Makes ~/.zshrc a symlink to ~/dotfiles/zshrc, holding "now", and a run
# whose entry and copy are recorded at the file the symlink leads to, as a
# write through it records them.
zshrc_through_a_symlink() {
  mac
  mkdir -p "$HOME/dotfiles"
  echo now >"$HOME/dotfiles/zshrc"
  ln -s dotfiles/zshrc "$HOME/.zshrc"
  past_run 2026-12-08-153012 resolve "[$(changed dotfiles/zshrc replace asked true)]"
}

test_history_of_a_symlink_lists_the_changes_to_the_file_it_leads_to() {
  zshrc_through_a_symlink
  run history local "~/.zshrc"
  assert_status 0
  [[ $(cat "$out") == $'RUN                COMMAND  CHANGE    DECIDED BY  COPY\n2026-12-08-153012  resolve  replaced  you         kept' ]] || fail "printed: $(cat "$out")"
  local through
  through=$(cat "$out")
  run history local "~/dotfiles/zshrc"
  [[ $(cat "$out") == "$through" ]] || fail "printed: $(cat "$out")"
}

test_history_restore_through_a_symlink_puts_back_the_file_it_leads_to() {
  zshrc_through_a_symlink
  run history restore "~/.zshrc" 2026-12-08-153012
  assert_status 0
  assert_contains "$out" "Restored ~/.zshrc as it was before resolve on 2026-12-08 15:30."
  [[ $(readlink "$HOME/.zshrc") == dotfiles/zshrc ]] || fail "~/.zshrc is not the symlink: $(ls -l "$HOME/.zshrc")"
  assert_file dotfiles/zshrc 2026-12-08-153012
  # The restore is recorded at the file, and undone by the symlink's path.
  assert_entry dotfiles/zshrc "replace asked changed true"
  local restore
  restore=$(runs | tail -1)
  run history local "~/.zshrc"
  [[ $(sed -n 2p "$out") == "$restore  history restore ~/.zshrc 2026-12-08-153012  replaced  you"* ]] || fail "printed: $(cat "$out")"
  run history restore "~/.zshrc" "$restore"
  assert_status 0
  [[ -L $HOME/.zshrc ]] || fail "~/.zshrc is not the symlink"
  assert_file dotfiles/zshrc now
}

test_history_restore_through_a_symlink_to_a_folder_leaves_the_symlink() {
  mac
  mkdir -p "$HOME/dotfiles/nvim"
  echo now >"$HOME/dotfiles/nvim/init.lua"
  ln -s dotfiles/nvim "$HOME/.nvim"
  past_run 2026-12-08-153012 resolve "[$(changed dotfiles/nvim replace asked true)]"
  local files
  files=$(replaced)/2026-12-08-153012/files/dotfiles
  rm "$files/nvim" && mkdir "$files/nvim" && echo saved >"$files/nvim/init.lua"
  run history restore "~/.nvim" 2026-12-08-153012
  assert_status 0
  [[ $(readlink "$HOME/.nvim") == dotfiles/nvim ]] || fail "~/.nvim is not the symlink: $(ls -l "$HOME/.nvim")"
  assert_file dotfiles/nvim/init.lua saved
}

test_history_of_a_symlink_lists_a_run_by_the_symlinks_own_entry_first() {
  zshrc_through_a_symlink
  # One run made the symlink and wrote the file it leads to.
  past_run 2026-12-09-101500 resolve "[$(changed .zshrc create followed false), $(changed dotfiles/zshrc replace asked true)]"
  run history local "~/.zshrc"
  [[ $(sed -n 2p "$out") == "2026-12-09-101500  resolve  created   macelium    none" ]] || fail "printed: $(cat "$out")"
}
