# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# resolve writes every file in one step, before any script, with the real
# chezmoi.

# Takes the state repo's files after its manifest. Connects this Mac to it, as
# last synced. Every chezmoi call is logged, after running
# $sandbox/on-chezmoi, when there is one, with the call's arguments. What
# $sandbox/after-chezmoi holds runs after the call instead.
mac() {
  rm "$sandbox/bin/chezmoi"
  local run_real
  run_real=$(real_chezmoi)
  printf '#!/bin/bash\necho "chezmoi $*" >>"$STUB_LOG"\n[[ ! -e "%s/on-chezmoi" ]] || . "%s/on-chezmoi"\n%s\nstatus=$?\n[[ ! -e "%s/after-chezmoi" ]] || . "%s/after-chezmoi"\nexit $status\n' "$sandbox" "$sandbox" "$run_real" "$sandbox" "$sandbox" >"$sandbox/bin/chezmoi"
  chmod +x "$sandbox/bin/chezmoi"
  hash -r
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' \
    home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n' \
    home/.chezmoidata.toml $'git_name = "Test"\ngit_email = "test@example.com"\n' "$@"
  chezmoi init --source "$state" || fail "chezmoi init failed"
  chezmoi apply --force || fail "chezmoi apply failed"
  "$harness" __record-sync || fail "recording the sync failed"
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
}

# Takes pairs of a state repo file and its content, pushed as from another Mac.
from_repo() {
  while (($#)); do
    mkdir -p "$(dirname "$state/$1")"
    printf '%s' "$2" >"$state/$1"
    shift 2
  done
  git -C "$state" add -A
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m theirs
  git -C "$state" push -q 2>/dev/null
}

# Takes state repo files. Deletes them and pushes, as another Mac would.
gone_from_repo() {
  git -C "$state" rm -q "$@"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m gone
  git -C "$state" push -q 2>/dev/null
}

# Takes bash to run as the push lands, which is after everything was shown and
# before this Mac's records are written.
on_push() {
  printf '#!/bin/bash\n%s\n' "$1" >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
}

# Takes bash to run once, after ~/.zshrc.local has "moved", and before the
# files are compared with what was shown.
after_copy() {
  printf 'if [[ $1 == managed && ! -e "%s/once" ]] && grep -q moved "$HOME/.zshrc.local" 2>/dev/null; then touch "%s/once"\n%s\nfi\n' "$sandbox" "$sandbox" "$1" >"$sandbox/on-chezmoi"
}

assert_file() {
  [[ $(cat "$HOME/$1") == "$2" ]] || fail "~/$1: $(cat "$HOME/$1")"
}

applies() { grep '^chezmoi apply' "$STUB_LOG"; }

loads_local='[[ -r ~/.zshrc.local ]] && source ~/.zshrc.local'

# A file for each way its content is decided: ~/.pushed, which the push
# changes, ~/.taken and ~/.new/file from the repo, ~/.zshrc, whose line moves,
# ~/.config/mise/config.toml, which is added, ~/.merged, and ~/.appfile, an
# app's. A script and a package come after them.
each_way() {
  mac Brewfile $'brew "hello"\n' home/dot_pushed $'one\n' home/dot_taken $'old\n' home/dot_zshrc "$loads_local"$'\n' \
    home/dot_merged $'1\n2\n3\n4\n5\n' home/dot_appfile $'old\n' \
    apps/one/targets $'~/.appfile\n' \
    apps/one/check $'grep -q two home/dot_pushed || { printf "k\\tk\\n"; exit 2; }\n' \
    apps/one/adopt $'echo two >home/dot_pushed\n'
  from_repo home/dot_taken $'new\n' home/dot_merged $'1\n2\n3\n4\nfive\n' home/dot_appfile $'new\n' home/dot_new/file $'new\n' \
    home/run_once_script.sh $'#!/bin/sh\necho "script ran" >>"$STUB_LOG"\n'
  printf 'one\n2\n3\n4\n5\n' >"$HOME/.merged"
  printf 'moved=1\n' >>"$HOME/.zshrc"
  mkdir -p "$HOME/.config/mise"
  printf '[tools]\n' >"$HOME/.config/mise/config.toml"
  export STUB_BREW_MISSING='Formula hello'
  : >"$STUB_LOG"
}

# Resolves each_way's files as it says, then its package, its app's items and
# its script.
resolve_each_way() {
  run_tty r e b --after "Complete merge" "" r l m r r m r y y -- "$tool" resolve
}

test_write_files_writes_every_file_with_one_apply_before_any_script() {
  each_way
  resolve_each_way
  assert_status 0
  [[ $(applies | grep -c keep-going) == 1 && $(applies | wc -l) -eq 2 ]] || fail "applied: $(applies)"
  assert_order "$STUB_LOG" "chezmoi apply --force --keep-going --recursive=false" "script ran" "brew bundle --file=-"
  assert_file .pushed two
  assert_file .taken new
  assert_file .new/file new
  assert_file .zshrc "$loads_local"
  assert_file .zshrc.local moved=1
  assert_file .merged $'one\n2\n3\n4\nfive'
  assert_file .appfile new
  [[ -z $(chezmoi status) ]] || fail "chezmoi status: $(chezmoi status)"
}

test_write_files_leaves_each_file_edited_after_it_was_shown() {
  each_way
  local file files=(.pushed .taken .zshrc .config/mise/config.toml .merged .appfile)
  on_push 'cd "$HOME" && for f in '"${files[*]}"'; do echo edit >>"$f"; done'
  resolve_each_way
  assert_status 1
  for file in "${files[@]}"; do
    [[ $(tail -n 1 "$HOME/$file") == edit ]] || fail "~/$file: $(cat "$HOME/$file")"
    assert_contains "$out" "chezmoi apply ~/$file: it was edited while resolve ran, so it is left as it is"
    ! compgen -G "$HOME/.local/state/macelium/history/*/files/$file" >/dev/null || fail "kept a copy of ~/$file"
  done
  assert_file .new/file new
  assert_contains "$HOME/.zshrc" moved=1
  [[ ! -e $HOME/.zshrc.local ]] || fail "copied the lines of an edited file"
  assert_order "$STUB_LOG" "script ran" "brew bundle --file=-"
}

test_write_files_a_file_already_as_it_is_to_be_is_not_an_edit() {
  each_way
  on_push 'cd "$HOME" && echo new >.taken && printf "one\n2\n3\n4\nfive\n" >.merged'
  resolve_each_way
  assert_status 0
  [[ -z $(chezmoi status) ]] || fail "chezmoi status: $(chezmoi status)"
}

# A ~/.zshrc that adds a line to the state repo's.
adds_a_line() {
  mac home/dot_zshrc "$loads_local"$'\n' home/dot_other $'old\n'
  printf 'moved=1\n' >>"$HOME/.zshrc"
  : >"$STUB_LOG"
}

test_write_files_keeps_moved_lines_when_a_script_rewrites_the_file() {
  adds_a_line
  from_repo home/run_once_rewrite.sh $'#!/bin/sh\necho rewritten >~/.zshrc\n'
  run_tty l r y -- "$tool" resolve
  assert_status 0
  assert_file .zshrc rewritten
  assert_file .zshrc.local moved=1
}

test_write_files_finishes_a_move_whose_file_could_not_be_written() {
  adds_a_line
  trap 'chflags nouchg "$HOME/.zshrc"; rm -rf "$sandbox"' EXIT
  chflags uchg "$HOME/.zshrc"
  after_copy 'echo theirs=1 >>"$HOME/.zshrc.local"'
  run_tty l y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "chezmoi apply ~/.zshrc: it failed"
  assert_file .zshrc "$loads_local"$'\nmoved=1'
  assert_file .zshrc.local $'moved=1\ntheirs=1'
  chflags nouchg "$HOME/.zshrc"
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_file .zshrc "$loads_local"
  assert_file .zshrc.local $'moved=1\ntheirs=1'
}

test_write_files_keeps_an_edit_made_after_the_lines_were_copied() {
  adds_a_line
  after_copy 'echo edit >>"$HOME/.zshrc"'
  run_tty l y -- "$tool" resolve
  assert_status 1
  assert_file .zshrc "$loads_local"$'\nmoved=1\nedit'
  assert_file .zshrc.local moved=1
}

# The state repo's version replaces a ~/.zshrc chezmoi never wrote.
test_write_files_copies_no_secret_out_of_a_replaced_file_edited_since() {
  mac
  from_repo home/dot_zshrc "$loads_local"$'\n'
  printf 'export DB_PASSWORD=hunter2\n' >"$HOME/.zshrc"
  mkdir -p "$HOME/.config/mise"
  printf '[tools]\n' >"$HOME/.config/mise/config.toml"
  on_push 'echo edit >>"$HOME/.zshrc"'
  run_tty r m y y -- "$tool" resolve
  assert_status 1
  assert_file .zshrc $'export DB_PASSWORD=hunter2\nedit'
  [[ ! -e $HOME/.zshrc.local ]] || fail "copied: $(cat "$HOME/.zshrc.local")"
}

test_write_files_writes_no_skipped_or_ignored_file_in_a_folder_it_writes() {
  mac
  from_repo home/private_dot_dir/skipped $'new\n' home/private_dot_dir/ignored $'new\n' home/private_dot_dir/file $'new\n'
  mkdir -p "$HOME/.config/macelium"
  echo 'file:.dir/ignored' >"$HOME/.config/macelium/ignored"
  # file, then skipped.
  run_tty e r s y -- "$tool" resolve
  assert_status 0
  [[ $(ls "$HOME/.dir") == file ]] || fail "wrote: $(ls "$HOME/.dir")"
  # Every other file.
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ $(ls "$HOME/.dir") == $'file\nskipped' ]] || fail "wrote: $(ls "$HOME/.dir")"
}

test_write_files_holds_the_hooks_that_need_a_file_that_failed() {
  mac home/dot_appfile $'old\n' config $'x\n' apps/one/targets $'~/.appfile\n' apps/one/adopt $'true\n' apps/two/watches $'config\n' \
    apps/one/after-apply $'echo "one hook ran" >>"$STUB_LOG"\n' apps/two/after-apply $'echo "two hook ran" >>"$STUB_LOG"\n' \
    apps/three/after-apply $'echo "three hook ran" >>"$STUB_LOG"\n'
  from_repo home/dot_appfile $'new\n'
  trap 'chflags nouchg "$HOME/.appfile"; rm -rf "$sandbox"' EXIT
  chflags uchg "$HOME/.appfile"
  run_tty r r y -- "$tool" resolve
  assert_status 1
  assert_contains "$STUB_LOG" "three hook ran"
  assert_not_contains "$STUB_LOG" "one hook ran"
  assert_not_contains "$STUB_LOG" "two hook ran"
  chflags nouchg "$HOME/.appfile"
  run_tty r r y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" "one hook ran" "two hook ran"
}

test_write_files_runs_a_script_the_push_changed_after_the_files() {
  mac home/dot_pushed $'one\n' home/run_onchange_script.sh $'#!/bin/sh\n' \
    apps/one/check $'grep -q two home/dot_pushed || { printf "k\\tk\\n"; exit 2; }\n' \
    apps/one/adopt $'echo two >home/dot_pushed\nprintf "#!/bin/sh\\necho script saw \\$(cat ~/.pushed) >>\\"\\$STUB_LOG\\"\\n" >home/run_onchange_script.sh\n'
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "script saw two"
}

test_write_files_holds_the_hooks_that_watch_a_file_when_a_pushed_script_fails() {
  mac config $'one\n' home/run_onchange_script.sh $'#!/bin/sh\n' \
    apps/one/check $'grep -q two config || { printf "k\\tk\\n"; exit 2; }\n' \
    apps/one/adopt $'echo two >config\nprintf "#!/bin/sh\\nexit 1\\n" >home/run_onchange_script.sh\n' \
    apps/two/watches $'config\n' apps/two/after-apply $'echo "two hook ran" >>"$STUB_LOG"\n'
  run_tty s r y -- "$tool" resolve
  assert_status 0
  : >"$STUB_LOG"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "  ~/script.sh: "
  assert_not_contains "$STUB_LOG" "two hook ran"
}

# As macelium does, writing one of this Mac's own files in it.
test_write_files_writes_a_folder_made_since_it_was_shown() {
  mac
  from_repo home/private_dot_dir/file $'new\n'
  mkdir -p "$HOME/.config/mise"
  printf '[tools]\n' >"$HOME/.config/mise/config.toml"
  on_push 'mkdir "$HOME/.dir"'
  run_tty r m y y -- "$tool" resolve
  assert_status 0
  assert_file .dir/file new
  [[ $(stat -f %Lp "$HOME/.dir") == 700 ]] || fail "~/.dir has mode $(stat -f %Lp "$HOME/.dir")"
}

# Prints every file resolve writes or adds lines to.
home_files() {
  (cd "$HOME" && for f in .pushed .taken .new/file .zshrc .zshrc.local .merged .appfile .config/mise/config.toml .skipped; do echo "== $f" && cat "$f"; done)
}

# What chezmoi is asked first once the state repo is pushed and the lines are
# copied is which files it manages.
test_write_files_a_run_killed_before_the_files_ends_the_same_when_run_again() {
  each_way
  from_repo home/dot_skipped $'repo\n'
  echo mine >"$HOME/.skipped"
  cp -R "$sandbox" "$sandbox.uninterrupted"
  # .skipped is asked about on its own, after the other files.
  run_tty r e b --after "Complete merge" "" r l s m r r m r y y -- "$tool" resolve
  assert_status 0
  home_files >"$sandbox/uninterrupted"
  rm -rf "${HOME:?}" "$sandbox/state" "$sandbox/state.git"
  cp -R "$sandbox.uninterrupted/home" "$sandbox.uninterrupted/state" "$sandbox.uninterrupted/state.git" "$sandbox"
  rm -rf "${sandbox:?}.uninterrupted"
  after_copy 'kill -9 $PPID'
  run_tty r e b --after "Complete merge" "" r l s m r r m r y y -- "$tool" resolve
  assert_file .taken old
  assert_file .merged $'one\n2\n3\n4\n5'
  assert_file .zshrc.local moved=1
  run_tty r e r r r r s r r r r y -- "$tool" resolve
  assert_status 0
  diff "$sandbox/uninterrupted" <(home_files) || fail "the files differ"
}

# Takes the rest of an app's adopt, for a push, and more of the state repo.
pushing() {
  local adopt=$1
  shift
  mac config $'one\n' apps/one/check $'grep -q two config || { printf "k\\tk\\n"; exit 2; }\n' apps/one/adopt $'echo two >config\n'"$adopt"$'\n' "$@"
}

test_write_files_updates_a_template_whose_data_the_push_changed() {
  pushing 'echo "shared = 2" >>home/.chezmoidata/more.toml' home/.chezmoidata/more.toml $'\n' home/dot_tmpl.tmpl $'{{ if hasKey . "shared" }}new{{ else }}old{{ end }}\n' \
    home/dot_ignored.tmpl $'{{ if hasKey . "shared" }}new{{ else }}old{{ end }}\n'
  mkdir -p "$HOME/.config/macelium"
  echo 'file:.ignored' >"$HOME/.config/macelium/ignored"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_file .tmpl new
  assert_file .ignored old
}

test_write_files_a_file_the_run_has_nothing_to_write_to_can_be_edited_meanwhile() {
  pushing '' home/dot_settings $'old\n'
  on_push 'echo edit >>"$HOME/.settings"'
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_file .settings $'old\nedit'
}

test_write_files_keeps_an_edit_made_between_the_snapshot_and_the_comparison() {
  pushing 'echo new >home/dot_file' home/dot_file $'old\n'
  # After the comparison's chezmoi status, which it would not have listed.
  echo '[[ $* != "status --recursive=false "* || -e $HOME/once ]] || { touch "$HOME/once"; echo edit >>"$HOME/.file"; }' >"$sandbox/after-chezmoi"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_file .file $'old\nedit'
}

test_write_files_keeps_a_file_an_adopt_took_only_part_of() {
  mac home/dot_appfile $'a\nb\n' apps/one/targets $'~/.appfile\n' apps/one/adopt $'printf "A\\nb\\n" >home/dot_appfile\n'
  printf 'A\nB\n' >"$HOME/.appfile"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_file .appfile $'A\nB'
}

test_write_files_leaves_this_macs_own_version_of_what_the_push_has_chezmoi_manage() {
  pushing 'mkdir home/dot_dir; echo repo | tee home/dot_mine home/dot_absent home/dot_dir/file >/dev/null'
  echo mine >"$HOME/.mine"
  mkdir -m 700 "$HOME/.dir"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_file .mine mine
  assert_file .absent repo
  assert_file .dir/file repo
  [[ $(stat -f %Lp "$HOME/.dir") == 700 ]] || fail "~/.dir has mode $(stat -f %Lp "$HOME/.dir")"
}

# resolve offers ~/.zshrc for the state repo, so it has read it.
test_write_files_leaves_a_skipped_new_file_that_the_push_has_chezmoi_manage() {
  pushing 'echo repo >home/dot_zshrc'
  echo 'export MINE=1' >"$HOME/.zshrc"
  run_tty s m y y -- "$tool" resolve
  assert_status 0
  assert_file .zshrc 'export MINE=1'
}

test_write_files_updates_a_symlink_to_a_folder() {
  pushing 'echo b >home/symlink_dot_link' home/symlink_dot_link $'a\n' home/a/file $'a\n' home/b/file $'b\n'
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(readlink "$HOME/.link") == b ]] || fail "~/.link leads to $(readlink "$HOME/.link")"
  assert_file a/file a
}

test_write_files_deletes_nothing_that_was_not_listed() {
  pushing 'rm -r home/dot_gone home/dot_dir; echo .gone >home/.chezmoiremove; echo file >home/dot_dir' home/dot_gone $'x\n' home/dot_dir/file $'x\n'
  echo mine >"$HOME/.dir/mine"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_file .gone x
  assert_file .dir/mine mine
}

test_write_files_writes_the_rest_when_the_push_breaks_a_template() {
  pushing 'echo "{{ .none }}" >home/dot_bad.tmpl; echo new >home/dot_good' home/dot_bad.tmpl $'old\n' home/dot_good $'old\n'
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "chezmoi apply ~/.bad: "
  assert_file .bad old
  assert_file .good new
}

# A config template newer than this Mac's config.
newer_config() {
  mac home/dot_file.tmpl $'{{ if hasKey . "lean" }}new{{ else }}old{{ end }}\n'
  from_repo home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n[data]\nlean = true\n' "$@"
}

test_write_files_lists_what_a_new_chezmoi_config_changes_before_the_go_ahead() {
  # Which fails without the new config.
  newer_config home/dot_needs.tmpl $'{{ .lean }}\n'
  # chezmoi reads what is typed while it runs.
  run_tty y --after "2 files differ." r r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Regenerate chezmoi's config?" "==> chezmoi init" "── ~/.file · changed in state" "Go ahead?"
  assert_file .file new
  assert_file .needs true
  [[ -z $(chezmoi status) ]] || fail "chezmoi status: $(chezmoi status)"
}

test_write_files_goes_on_with_the_old_chezmoi_config() {
  newer_config
  run diff
  assert_status 2
  assert_contains "$out" "chezmoi's config"
  run_tty n -- "$tool" resolve
  assert_status 0
  assert_file .file old
  echo '[[ $1 != init ]] || exit 1' >"$sandbox/on-chezmoi"
  run_tty y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "chezmoi init: it failed, so files were compared using the old config"
  assert_file .file old
}

test_write_files_runs_scripts_in_chezmois_order() {
  mac
  from_repo home/run_once_after_a.sh $'#!/bin/sh\necho "ran after" >>"$STUB_LOG"\n' home/run_once_m.sh $'#!/bin/sh\necho "ran m" >>"$STUB_LOG"\n' \
    home/run_once_before_z.sh $'#!/bin/sh\necho "ran before" >>"$STUB_LOG"\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" "ran before" "ran m" "ran after"
}

test_write_files_exits_1_when_chezmoi_init_failed_and_nothing_was_chosen() {
  newer_config home/dot_other $'new\n'
  echo '[[ $1 != init ]] || exit 1' >"$sandbox/on-chezmoi"
  run_tty y --after "1 file differs." s -- "$tool" resolve
  assert_status 1
  assert_order "$out" "No changes made." "── Failed (1)" "chezmoi init: it failed, so files were compared using the old config" \
    "Run \`macelium resolve\` to try it again."
}

test_write_files_lists_a_failed_chezmoi_init_when_the_go_ahead_is_declined() {
  newer_config home/dot_other $'new\n'
  echo '[[ $1 != init ]] || exit 1' >"$sandbox/on-chezmoi"
  run_tty y --after "1 file differs." r n -- "$tool" resolve
  assert_status 1
  assert_order "$out" "Go ahead?" "── Failed (1)" "chezmoi init: it failed, so files were compared using the old config" \
    "Run \`macelium resolve\` to try it again."
}

test_write_files_holds_the_hooks_when_chezmoi_cannot_list_the_files() {
  pushing 'echo "{{ .none }}" >home/.chezmoiignore' apps/two/watches $'config\n' apps/two/after-apply $'echo "two hook ran" >>"$STUB_LOG"\n'
  run_tty s r y -- "$tool" resolve
  assert_status 0
  : >"$STUB_LOG"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_not_contains "$STUB_LOG" "two hook ran"
}

# The file goes to the state repo as it was shown, so the tool's removal, which
# chezmoi would undo, waits for a run that finds it there.
test_write_files_leaves_a_tool_undecided_when_its_config_is_added_in_the_same_run() {
  mac home/dot_keep $'x\n'
  real_mise
  mkdir -p "$HOME/.config/mise"
  printf '[tools]\ngo = "1.23"\nzig = "0.9"\n' >"$HOME/.config/mise/config.toml"
  installed_tool zig 0.9
  run_tty m l y y -- "$tool" resolve
  assert_order "$out" "Not removed: go 1.23 not installed" \
    "~/.config/mise/config.toml is now in the state repo. Run \`macelium resolve\` again to remove go there." "left undecided: go 1.23 not installed"
  assert_file .config/mise/config.toml $'[tools]\ngo = "1.23"\nzig = "0.9"'
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$STUB_LOG" "unuse"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Remove from state  m"
  assert_file .config/mise/config.toml $'[tools]\nzig = "0.9"'
}

# Takes pairs of a state repo file and its content, pushed from another clone,
# so this Mac's checkout is behind its upstream.
from_another_clone() {
  [[ -d $sandbox/other ]] || git clone -q "$sandbox/state.git" "$sandbox/other"
  git -C "$sandbox/other" pull -q 2>/dev/null
  while (($#)); do
    mkdir -p "$(dirname "$sandbox/other/$1")"
    printf '%s' "$2" >"$sandbox/other/$1"
    shift 2
  done
  git -C "$sandbox/other" add -A
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -m other
  git -C "$sandbox/other" push -q 2>/dev/null
}

# diff finds what resolve finds: behind its upstream, the checkout is
# fast-forwarded, and what the new commits change is shown, with no question
# and no file of this Mac's written.
test_write_files_diff_fast_forwards_the_checkout_and_shows_what_the_new_commits_change() {
  mac home/dot_file $'old\n'
  from_another_clone home/dot_file $'new\n'
  run diff
  assert_status 2
  assert_contains "$out" "~/.file"
  assert_not_contains "$out" "Pulled"
  [[ $(git -C "$state" rev-parse HEAD) == $(git --git-dir="$sandbox/state.git" rev-parse HEAD) ]] || fail "the checkout was not fast-forwarded"
  assert_file .file old
}

# A checkout that can't be fast-forwarded, as with a commit never pushed, is
# compared as it is, with a warning, and the commits it lacks listed.
test_write_files_diff_compares_a_checkout_it_cannot_fast_forward_as_it_is() {
  mac home/dot_file $'old\n'
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m mine
  local mine
  mine=$(git -C "$state" rev-parse HEAD)
  from_another_clone home/dot_file $'new\n'
  run diff
  assert_status 2
  assert_contains "$err" "could not bring state's checkout up to date, so it is compared as it is"
  assert_contains "$out" "Repo: commits the checkout lacks"
  assert_contains "$out" "Run \`macelium resolve\` to resolve differences"
  assert_not_contains "$out" "Nothing to resolve"
  [[ $(git -C "$state" rev-parse HEAD) == "$mine" ]] || fail "the checkout moved"
  assert_file .file old
}

# Changes never committed in the checkout are compared as they are, and left
# there: diff asks nothing and settles nothing.
test_write_files_diff_compares_uncommitted_changes_and_leaves_them() {
  mac home/dot_file $'old\n'
  printf 'edited\n' >"$state/home/dot_file"
  run diff
  assert_status 2
  assert_contains "$out" "~/.file"
  [[ $(git -C "$state" status --porcelain) == " M home/dot_file" ]] || fail "git status: $(git -C "$state" status --porcelain)"
  assert_file .file old
}

# A stale chezmoi config is warned of, not regenerated.
test_write_files_diff_warns_of_a_stale_chezmoi_config() {
  newer_config
  : >"$STUB_LOG"
  run diff
  assert_status 2
  assert_contains "$err" "chezmoi's config is from an older config template, so the files are compared using it"
  assert_not_contains "$STUB_LOG" "chezmoi init"
}

# With nothing decided, resolve writes no file and runs no script, a run_
# script, which chezmoi runs every time, included, and runs no brew bundle or
# mise install.
test_write_files_writes_and_runs_nothing_with_nothing_decided() {
  mac Brewfile $'brew "hello"\n' home/dot_taken $'old\n' \
    home/run_always.sh $'#!/bin/sh\necho "always ran" >>"$STUB_LOG"\n'
  from_repo home/dot_taken $'new\n' home/run_onchange_script.sh $'#!/bin/sh\necho "script ran" >>"$STUB_LOG"\n'
  : >"$STUB_LOG"
  run_tty s s s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_file .taken old
  assert_not_contains "$STUB_LOG" "always ran"
  assert_not_contains "$STUB_LOG" "script ran"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$out" "==> "
}

# Not once per file: one failed step for the files, and one for the scripts,
# each with chezmoi's error.
test_write_files_reports_a_chezmoi_status_failure_every_file_shares_once() {
  mac home/dot_a $'old\n' home/dot_b $'old\n' home/dot_c $'old\n' home/dot_mine $'old\n'
  from_repo home/dot_a $'new\n' home/dot_b $'new\n' home/dot_c $'new\n' \
    home/run_once_script.sh $'#!/bin/sh\necho "script ran" >>"$STUB_LOG"\n' home/run_once_other.sh $'#!/bin/sh\necho "script ran" >>"$STUB_LOG"\n'
  echo mine >"$HOME/.mine"
  # Every chezmoi status fails from the push on, for no one file.
  printf '%s\n' '[[ $1 != status ]] || { printf "chezmoi: first line\nsecond line\n" >&2; exit 1; }' >"$sandbox/fails"
  on_push "cp '$sandbox/fails' '$sandbox/on-chezmoi'"
  : >"$STUB_LOG"
  run_tty k r y y -- "$tool" resolve
  assert_status 1
  [[ $(grep -c '^second line$' "$out") == 2 && $(grep -c '^  second line$' "$out") == 2 ]] || fail "chezmoi's error, not once per step: $(cat "$out")"
  assert_order "$out" "── Failed (2)" "  chezmoi apply: \`chezmoi status\` exited 1:" "  chezmoi's scripts: \`chezmoi status\` exited 1:" \
    "── Not run, because something they need failed (5)" "  chezmoi apply ~/.a" "  chezmoi apply ~/.b" "  chezmoi apply ~/.c" "  ~/other.sh" "  ~/script.sh"
  assert_not_contains "$STUB_LOG" "script ran"
  assert_file .a old
}

test_write_files_runs_a_due_script_beside_one_chezmoi_cannot_tell_about() {
  mac home/dot_mine $'old\n'
  from_repo home/run_once_good.sh $'#!/bin/sh\necho "good ran" >>"$STUB_LOG"\n' \
    home/run_once_broken.sh.tmpl $'#!/bin/sh\necho "broken ran" >>"$STUB_LOG"\n'
  echo mine >"$HOME/.mine"
  # The push breaks its template, after it was chosen to run.
  on_push "echo '{{ .none }}' >>'$state/home/run_once_broken.sh.tmpl'"
  : >"$STUB_LOG"
  run_tty m r r y y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "── Failed (1)" "  ~/broken.sh: \`chezmoi status\` exited 1:" "map has no entry for key"
  assert_contains "$STUB_LOG" "good ran"
  assert_not_contains "$STUB_LOG" "broken ran"
}

test_write_files_leaves_a_declined_script_chezmoi_cannot_tell_about() {
  mac home/dot_mine $'old\n'
  from_repo home/run_once_declined.sh.tmpl $'#!/bin/sh\necho "declined ran" >>"$STUB_LOG"\n' \
    home/run_once_good.sh $'#!/bin/sh\necho "good ran" >>"$STUB_LOG"\n'
  echo mine >"$HOME/.mine"
  # The push breaks its template, after it was declined.
  on_push "echo '{{ .none }}' >>'$state/home/run_once_declined.sh.tmpl'"
  : >"$STUB_LOG"
  run_tty m e s r y y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "~/declined.sh: "
  assert_contains "$STUB_LOG" "good ran"
  assert_not_contains "$STUB_LOG" "declined ran"
}

test_write_files_reports_no_shared_script_failure_when_every_script_is_declined() {
  mac home/dot_mine $'old\n'
  from_repo home/run_once_one.sh $'#!/bin/sh\necho "script ran" >>"$STUB_LOG"\n' \
    home/run_once_two.sh $'#!/bin/sh\necho "script ran" >>"$STUB_LOG"\n'
  echo mine >"$HOME/.mine"
  printf '%s\n' '[[ $1 != status ]] || { echo "chezmoi: it failed" >&2; exit 1; }' >"$sandbox/fails"
  on_push "cp '$sandbox/fails' '$sandbox/on-chezmoi'"
  : >"$STUB_LOG"
  run_tty m s y y -- "$tool" resolve
  # chezmoi status failed for the scripts, so it was asked about each.
  assert_contains "$STUB_LOG" "chezmoi status --include=scripts --recursive=false"
  assert_not_contains "$out" "chezmoi's scripts"
  assert_not_contains "$STUB_LOG" "script ran"
}
