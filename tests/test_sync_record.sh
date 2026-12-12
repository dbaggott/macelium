# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or ` in quotes is text macelium prints
# macelium's sync record, with two homes sharing one bare state repo and the
# real chezmoi: what each home last synced, and the files the other drops.

# mac, from_repo, gone_from_repo and assert_file, without the tests of the file
# they are in.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_write_files.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

record_file() { echo "$HOME/.local/state/macelium/sync-record"; }

# Takes a path from the home directory, and prints its entry in this home's
# record, as "<commit> <hash>", or nothing.
entry_of() { awk -F '\t' -v p="$HOME/$1" '$3 == p { print $1, $2 }' "$(record_file)"; }

# Takes a path from the home directory, and prints the entry the file has now
# at the state repo's HEAD.
synced_now() { echo "$(git -C "$state" rev-parse HEAD) $(stat -f %Lp "$HOME/$1"):$(shasum -a 256 <"$HOME/$1" | cut -d ' ' -f 1)"; }

on_a() {
  export HOME=$sandbox/home
  state=$sandbox/state
}

on_b() {
  export HOME=$sandbox/b/home
  state=$sandbox/b/state
}

# Takes the state repo's files, as mac does. Connects home A to it, then home
# B, a clone of the same bare repo, each as last synced, and goes on as A.
two_homes() {
  mac home/dot_tigrc $'set tab-size = 4\n' home/dot_kept $'kept\n' "$@"
  on_b
  mkdir -p "$HOME"
  git clone -q "$sandbox/state.git" "$state"
  "$harness" __install-guard "$state" >/dev/null
  chezmoi init --source "$state" || fail "chezmoi init failed"
  chezmoi apply --force || fail "chezmoi apply failed"
  "$harness" __record-sync || fail "recording the sync failed"
  on_a
}

# Home A removes ~/.tigrc from the state repo, by deleting it and choosing to
# remove it there.
a_removes_tigrc() {
  on_a
  rm "$HOME/.tigrc"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.tigrc · deleted on this Mac"
  git --git-dir="$sandbox/state.git" cat-file -e HEAD:home/dot_tigrc 2>/dev/null && fail "the state repo has it"
  [[ -z $(entry_of .tigrc) ]] || fail "A keeps an entry: $(entry_of .tigrc)"
}

test_sync_record_a_file_one_home_removes_is_removed_from_the_other_by_default() {
  two_homes
  a_removes_tigrc
  on_b
  # diff does not pull.
  git -C "$state" pull -q
  run diff
  assert_status 2
  assert_contains "$out" "~/.tigrc   no longer in state"
  # Enter takes the default.
  run_tty '' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.tigrc · no longer in state" "  │ set tab-size = 4" "❯ Remove from this Mac  r" "==> Removing ~/.tigrc" "Changes applied"
  [[ ! -e $HOME/.tigrc ]] || fail "B still has ~/.tigrc"
  [[ -z $(entry_of .tigrc) ]] || fail "B keeps an entry: $(entry_of .tigrc)"
  assert_file .kept kept
  run diff
  assert_status 0
}

test_sync_record_a_dropped_file_edited_here_shows_its_edits_with_no_default() {
  two_homes
  a_removes_tigrc
  on_b
  # diff does not pull.
  git -C "$state" pull -q
  echo 'set line-graphics = utf-8' >>"$HOME/.tigrc"
  # Enter chooses nothing, so the question is asked again, and s skips.
  run_tty '' s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.tigrc · no longer in state" "  Changed on this Mac since it was last synced" "+set line-graphics = utf-8" \
    "    Remove from this Mac  r" "    Add back to state  m" "No changes made."
  assert_not_contains "$out" "❯ Remove from this Mac"
  assert_file .tigrc $'set tab-size = 4\nset line-graphics = utf-8'
}

# A change of mode here is an edit here (259-D3), which the screen names.
test_sync_record_a_dropped_file_whose_mode_changed_here_says_so_with_no_default() {
  two_homes
  a_removes_tigrc
  on_b
  # diff does not pull.
  git -C "$state" pull -q
  chmod 600 "$HOME/.tigrc"
  run_tty '' s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.tigrc · no longer in state" "  Its permissions changed on this Mac since it was last synced" "  │ set tab-size = 4" \
    "    Remove from this Mac  r" "No changes made."
  assert_not_contains "$out" "❯ Remove from this Mac"
}

# An ignore is not a sync: the file keeps its entry, so once the other home
# removes it, it is dropped and ignored, with nothing offered, and dropped once
# the ignore ends (257-D1).
test_sync_record_a_file_ignored_here_and_removed_there_is_dropped_once_the_ignore_ends() {
  two_homes
  on_b
  mkdir -p "$HOME/.config/macelium"
  echo 'file:.tigrc' >"$HOME/.config/macelium/ignored"
  a_removes_tigrc
  on_b
  # diff does not pull.
  git -C "$state" pull -q
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "── ~/.tigrc"
  assert_not_contains "$out" "Not in state"
  [[ -n $(entry_of .tigrc) ]] || fail "B lost its entry"
  : >"$HOME/.config/macelium/ignored"
  run diff
  assert_status 2
  assert_contains "$out" "~/.tigrc   no longer in state"
  assert_not_contains "$out" "Not in state"
}

# What resolve writes and adopts is recorded at the commit it published, with
# what was written. A file it could not write keeps its entry.
test_sync_record_records_what_resolve_writes_and_adopts_at_the_published_commit() {
  two_homes home/dot_edited $'old\n' home/dot_stuck $'old\n'
  local stuck
  stuck=$(entry_of .stuck)
  echo mine >"$HOME/.kept"
  from_repo home/dot_edited $'new\n' home/dot_stuck $'new\n'
  echo '[[ $1 != apply ]] || chflags uchg "$HOME/.stuck"' >"$sandbox/on-chezmoi"
  run_tty e r m r y y -- "$tool" resolve
  chflags nouchg "$HOME/.stuck"
  assert_status 1
  git -C "$state" pull -q 2>/dev/null
  [[ $(git -C "$state" rev-parse HEAD) == $(git --git-dir="$sandbox/state.git" rev-parse HEAD) ]] || fail "the checkout is not at the published commit"
  assert_file .edited new
  assert_file .kept mine
  [[ $(entry_of .edited) == "$(synced_now .edited)" ]] || fail "~/.edited: $(entry_of .edited)"
  [[ $(entry_of .kept) == "$(synced_now .kept)" ]] || fail "~/.kept: $(entry_of .kept)"
  [[ $(entry_of .stuck) == "$stuck" ]] || fail "~/.stuck: $(entry_of .stuck), was $stuck"
  # The record is macelium's own: chezmoi's state is neither read nor written.
  assert_not_contains "$STUB_LOG" "chezmoi state"
}

# diff, and a resolve stopped before the go-ahead, write nothing to the record.
test_sync_record_is_not_written_before_the_go_ahead() {
  two_homes
  echo mine >"$HOME/.kept"
  from_repo home/dot_tigrc $'set tab-size = 2\n'
  local before
  before=$(cat "$(record_file)")
  run diff
  assert_status 2
  run_tty r n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes made."
  [[ $(cat "$(record_file)") == "$before" ]] || fail "the record changed: $(cat "$(record_file)")"
}

# A file deleted here by hand while the state repo still gives it keeps its
# entry, and removing it from the state repo says what changed there since.
test_sync_record_a_file_deleted_here_keeps_its_entry_and_warns_of_changes_there() {
  two_homes
  local before
  before=$(entry_of .tigrc)
  rm "$HOME/.tigrc"
  from_repo home/dot_tigrc $'set tab-size = 2\n'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.tigrc · ⚠ deleted on this Mac; state's copy changed since it was last synced" "Remove from state  m"
  [[ $(entry_of .tigrc) == "$before" ]] || fail "the entry: $(entry_of .tigrc)"
}

# A removed catalog line is read as not in the catalog: a file it names that
# was synced here and dropped is offered only as dropped.
test_sync_record_a_dropped_file_a_removed_catalog_line_names_is_only_dropped() {
  two_homes .macelium-catalog $'removed ~/.tigrc\n'
  a_removes_tigrc
  on_b
  # diff does not pull.
  git -C "$state" pull -q
  run diff
  assert_status 2
  [[ $(grep -c '\.tigrc' "$out") == 1 ]] || fail "~/.tigrc is listed other than once"
  assert_contains "$out" "~/.tigrc   no longer in state"
}

# With the record lost, a dropped file looks new, a file edited on both sides
# can't be merged, and the next run that reaches Apply records every file
# that matches (R7).
test_sync_record_falls_back_without_a_record_and_the_next_apply_rebuilds_it() {
  two_homes home/dot_merged $'one\ntwo\nthree\nfour\nfive\n'
  a_removes_tigrc
  from_repo home/dot_merged $'one\ntwo\nthree\nfour\nFIVE\n'
  on_b
  git -C "$state" pull -q
  printf 'ONE\ntwo\nthree\nfour\nfive\n' >"$HOME/.merged"
  rm "$(record_file)"
  run diff
  assert_status 2
  grep -qE '~/\.tigrc +Not in state' "$out" || fail "~/.tigrc does not look new"
  grep -qE '~/\.merged +already on this Mac, differs from state' "$out" || fail "~/.merged is not this Mac's own"
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "Merge both"
  assert_file .merged $'one\ntwo\nthree\nfour\nFIVE'
  [[ $(entry_of .merged) == "$(synced_now .merged)" ]] || fail "~/.merged: $(entry_of .merged)"
  [[ $(entry_of .kept) == "$(synced_now .kept)" ]] || fail "~/.kept: $(entry_of .kept)"
  [[ -z $(entry_of .tigrc) ]] || fail "~/.tigrc: $(entry_of .tigrc)"
}

# A run with nothing to decide writes no record, even where there is none
# (259-D2).
test_sync_record_is_not_written_by_a_run_with_nothing_to_decide() {
  two_homes
  rm "$(record_file)"
  run_tty -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes."
  [[ ! -e $(record_file) ]] || fail "the record was written: $(cat "$(record_file)")"
}

# Takes a state repo's name. Makes one beside the first, with its files but
# ~/.tigrc, and its own history.
other_repo() {
  local other=$sandbox/$1
  git init -q --bare -b main "$other.git"
  cp -R "$state" "$other"
  rm -rf "$other/.git" "$other/home/dot_tigrc"
  git -C "$other" init -q -b main
  git -C "$other" remote add origin "$other.git"
  git -C "$other" add -A
  git -C "$other" -c user.name=test -c user.email=test@example.com commit -q -m "$1"
  git -C "$other" push -q -u origin HEAD 2>/dev/null
  "$harness" __install-guard "$other" >/dev/null
}

# An entry counts only while its commit is reachable from the checkout's HEAD
# (259-D5): set up from another state repo, a file only the first gave this
# Mac is not dropped from the second.
test_sync_record_reads_another_state_repos_entries_as_none_after_setup() {
  mac home/dot_tigrc $'set tab-size = 4\n' home/dot_kept $'kept\n'
  other_repo second
  [[ -n $(entry_of .tigrc) ]] || fail "the first repo's ~/.tigrc has no entry"
  run_tty --after "Skip for now" s -- "$harness" __bootstrap "$sandbox/second"
  assert_status 0
  assert_contains "$out" "── ~/.tigrc · Not in second"
  assert_not_contains "$out" "no longer in"
  assert_file .tigrc 'set tab-size = 4'
}

# The same, with chezmoi pointed at the other state repo by hand.
test_sync_record_reads_another_state_repos_entries_as_none_after_a_hand_run_chezmoi_init() {
  mac home/dot_tigrc $'set tab-size = 4\n' home/dot_kept $'kept\n'
  other_repo second
  chezmoi init --source "$sandbox/second" || fail "chezmoi init failed"
  run diff
  assert_status 2
  grep -qE '~/\.tigrc +Not in second' "$out" || fail "~/.tigrc is not new"
  assert_not_contains "$out" "no longer in"
}

# An entry whose commit a rewritten history left unreachable is no entry, though
# git keeps the commit until it collects it.
test_sync_record_reads_an_entry_of_a_rewritten_history_as_none() {
  mac home/dot_tigrc $'set tab-size = 4\n' home/dot_kept $'kept\n'
  local synced
  synced=$(git -C "$state" rev-parse HEAD)
  git -C "$state" rm -q home/dot_tigrc
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --amend -m rewritten
  git -C "$state" push -q -f 2>/dev/null
  git -C "$state" cat-file -e "$synced" || fail "git no longer has the synced commit"
  run diff
  assert_status 2
  grep -qE '~/\.tigrc +Not in state' "$out" || fail "~/.tigrc is not new"
  assert_not_contains "$out" "no longer in"
}
