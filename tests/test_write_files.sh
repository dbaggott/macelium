# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# resolve writes every file in one step, before any script, with the real
# chezmoi and gitleaks.

# Takes the state repo's files after its manifest. Connects this Mac to it, as
# chezmoi last wrote it. Every chezmoi call is logged, after running
# $sandbox/on-chezmoi, when there is one, with the call's arguments.
mac() {
  rm "$sandbox/bin/chezmoi" "$sandbox/bin/gitleaks"
  local real
  real=$(command -v chezmoi)
  printf '#!/bin/bash\necho "chezmoi $*" >>"$STUB_LOG"\n[[ ! -e "%s/on-chezmoi" ]] || . "%s/on-chezmoi"\nexec "%s" "$@"\n' "$sandbox" "$sandbox" "$real" >"$sandbox/bin/chezmoi"
  chmod +x "$sandbox/bin/chezmoi"
  hash -r
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' \
    home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n' \
    home/.chezmoidata.toml $'git_name = "Test"\ngit_email = "test@example.com"\n' "$@"
  chezmoi init --source "$state" || fail "chezmoi init failed"
  chezmoi apply --force || fail "chezmoi apply failed"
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
  run_tty r e b r l m r r m r y y -- "$tool" resolve
}

test_write_files_writes_every_file_with_one_apply_before_any_script() {
  each_way
  resolve_each_way
  assert_status 0
  [[ $(applies | grep -c recursive=false) == 1 && $(applies | wc -l) -eq 2 ]] || fail "applied: $(applies)"
  assert_order "$STUB_LOG" "chezmoi apply --force --recursive=false" "script ran" "brew bundle --file=-"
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
  # The folder, file, then skipped.
  run_tty e r r s y -- "$tool" resolve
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

# chezmoi init changes the data its ignore list is made from.
test_write_files_reports_a_file_chezmoi_init_has_it_stop_managing() {
  mac home/.chezmoiignore $'{{ if hasKey . "lean" }}.extra{{ end }}\n' home/dot_extra $'old\n' home/dot_other $'old\n'
  from_repo home/dot_extra $'new\n' home/dot_other $'new\n' \
    home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n[data]\nlean = true\n'
  run_tty r r y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "chezmoi apply ~/.extra: chezmoi no longer manages it, so it is left as it is"
  assert_file .extra old
  assert_file .other new
}

test_write_files_writes_and_runs_nothing_once_chezmoi_init_fails() {
  mac home/dot_other $'old\n' apps/one/targets $'~/.appfile\n' apps/one/adopt $'true\n' apps/one/after-apply $'echo "one hook ran" >>"$STUB_LOG"\n' home/dot_appfile $'old\n'
  from_repo home/dot_other $'new\n' home/dot_appfile $'new\n' home/run_once_script.sh $'#!/bin/sh\necho "script ran" >>"$STUB_LOG"\n' \
    home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n[data]\nlean = true\n'
  echo '[[ $1 != init ]] || exit 1' >"$sandbox/on-chezmoi"
  : >"$STUB_LOG"
  run_tty r r r r r y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "chezmoi apply: chezmoi init failed" "── Not run, because something they need failed (4)" \
    "  chezmoi apply ~/.other" "  chezmoi apply ~/.appfile" "  chezmoi apply ~/script.sh" "  one's after-apply hook"
  [[ -z $(applies) ]] || fail "applied: $(applies)"
  assert_not_contains "$STUB_LOG" "one hook ran"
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
  assert_contains "$out" "chezmoi apply ~/script.sh: "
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
