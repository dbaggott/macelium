# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, harness, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or ` in quotes is text macelium prints
# Folder patterns and exclusions in the catalog, with the real chezmoi, and two
# homes sharing one bare state repo where they need it.

# two_homes, on_a, on_b and the helpers they use, without the tests of the
# files they are in.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_sync_record.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

# Takes a file under the home directory and its content.
home_file() {
  mkdir -p "$(dirname "$HOME/$1")"
  printf '%s' "$2" >"$HOME/$1"
}

remote() { git --git-dir="$sandbox/state.git" "$@"; }
pushed_list() { remote show HEAD:.macelium-catalog | grep -v '^#'; }
pushed_contract() { remote show HEAD:macelium.conf | grep '^contract'; }
record() { echo "$HOME/.config/macelium/ignored"; }
mac_contract() { cat "$HOME/.config/macelium/contract" 2>/dev/null; }

zsh_files() {
  home_file .zsh/aliases.zsh $'alias ll="ls -l"\n'
  home_file .zsh/sub/path.zsh $'path+=(~/bin)\n'
}

test_catalog_patterns_a_folder_reaches_the_other_mac_and_so_do_its_deletions() {
  two_homes
  zsh_files
  run config catalog add "~/.zsh/**"
  assert_status 0
  assert_order "$out" "~/.zsh/** matches 2 files on this machine:" "  ~/.zsh/aliases.zsh" "  ~/.zsh/sub/path.zsh" "Added ~/.zsh/** to the catalog."
  [[ $(pushed_list) == "added ~/.zsh/**" ]] || fail "list: $(pushed_list)"
  [[ $(pushed_contract) == "contract 3" ]] || fail "contract: $(pushed_contract)"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "New files ~/.zsh/** matches (2)" "~/.zsh/aliases.zsh" "~/.zsh/sub/path.zsh" "Add both to state  m" \
    "Ignore both on this machine  i" "Decide each  e" "Skip for now  s"
  assert_not_contains "$out" "Ignore all"
  remote cat-file -e HEAD:home/dot_zsh/aliases.zsh || fail "the state repo lacks aliases.zsh"
  remote cat-file -e HEAD:home/dot_zsh/sub/path.zsh || fail "the state repo lacks path.zsh"

  on_b
  git -C "$state" pull -q
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_file .zsh/aliases.zsh 'alias ll="ls -l"'
  assert_file .zsh/sub/path.zsh 'path+=(~/bin)'
  run diff
  assert_status 0

  # A removes one, and B removes it by default.
  on_a
  rm "$HOME/.zsh/sub/path.zsh"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  remote cat-file -e HEAD:home/dot_zsh/sub/path.zsh 2>/dev/null && fail "the state repo still has path.zsh"
  on_b
  git -C "$state" pull -q
  run_tty '' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.zsh/sub/path.zsh · no longer in state" "❯ Remove from this machine  r"
  [[ ! -e $HOME/.zsh/sub/path.zsh ]] || fail "B still has path.zsh"
  assert_file .zsh/aliases.zsh 'alias ll="ls -l"'

  # With B's copy edited first, B is shown the edits and has no default.
  on_a
  rm "$HOME/.zsh/aliases.zsh"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  on_b
  git -C "$state" pull -q
  echo 'alias la="ls -a"' >>"$HOME/.zsh/aliases.zsh"
  run_tty '' s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.zsh/aliases.zsh · no longer in state" "  Changed on this machine since it was last synced" '+alias la="ls -a"' \
    "    Remove from this machine  r"
  assert_not_contains "$out" "❯ Remove from this machine"
  [[ -e $HOME/.zsh/aliases.zsh ]] || fail "B lost its edited copy"
}

test_catalog_patterns_an_exclusion_keeps_a_file_out() {
  mac
  zsh_files
  home_file .zsh/work.local.zsh $'export TOKEN_DIR=~/work\n'
  run config catalog add "~/.zsh/**"
  assert_status 0
  assert_contains "$out" "  ~/.zsh/work.local.zsh"
  run diff
  assert_status 2
  assert_contains "$out" "~/.zsh/work.local.zsh"
  run config catalog add '!~/.zsh/*.local.zsh'
  assert_status 0
  assert_order "$out" "!~/.zsh/*.local.zsh takes out 1 file on this machine:" "  ~/.zsh/work.local.zsh" "Added !~/.zsh/*.local.zsh to the catalog"
  [[ $(pushed_list) == $'added ~/.zsh/**\nexcluded ~/.zsh/*.local.zsh' ]] || fail "list: $(pushed_list)"
  run diff
  assert_status 2
  assert_not_contains "$out" "work.local.zsh"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "work.local.zsh"
  remote cat-file -e HEAD:home/dot_zsh/work.local.zsh 2>/dev/null && fail "the state repo has work.local.zsh"
  run diff
  assert_status 0
  # Removing the exclusion offers the file like any other.
  run config catalog remove '!~/.zsh/*.local.zsh'
  assert_status 0
  [[ $(pushed_list) == "added ~/.zsh/**" ]] || fail "list: $(pushed_list)"
  run diff
  assert_status 2
  assert_contains "$out" "~/.zsh/work.local.zsh"
}

test_catalog_patterns_a_file_named_with_a_star_is_added_escaped() {
  mac
  home_file 'a*b' $'x\n'
  home_file axb $'x\n'
  run config catalog add '~/a\*b'
  assert_status 0
  assert_contains "$out" "Added ~/a*b to the catalog. Run \`macelium resolve\` to add the file to"
  [[ $(pushed_list) == 'added ~/a\*b' ]] || fail "list: $(pushed_list)"
  [[ $(pushed_contract) == "contract 3" ]] || fail "contract: $(pushed_contract)"
  run diff
  assert_status 2
  assert_contains "$out" "~/a*b"
  assert_not_contains "$out" "~/axb"
  run config catalog remove '~/a\*b'
  assert_status 0
  assert_contains "$out" "Removed ~/a*b from the catalog."
  [[ -z $(pushed_list) ]] || fail "list: $(pushed_list)"
}

test_catalog_patterns_removing_a_file_a_pattern_takes_in_says_how_to_exclude_it() {
  mac .macelium-catalog $'added ~/.zsh/**\n' macelium.conf $'contract 3\n'
  zsh_files
  run config catalog remove "~/.zsh/aliases.zsh"
  assert_status 1
  assert_contains "$err" "~/.zsh/aliases.zsh is in the catalog through ~/.zsh/**. To leave it out, run \`macelium config catalog add '!~/.zsh/aliases.zsh'\`."
}

# 201 files under ~/many.
many_files() {
  mkdir -p "$HOME/many"
  local i
  for ((i = 1; i <= 201; i++)); do
    printf 'x\n' >"$HOME/many/$i"
  done
}

test_catalog_patterns_past_200_files_ask_twice() {
  mac
  many_files
  local before
  before=$(remote rev-parse HEAD)
  run_tty n -- "$tool" config catalog add "~/many/*"
  assert_contains "$out" "~/many/* matches 201 files on this machine, more than 200, so it is likely a mistake. Add it anyway?"
  assert_not_contains "$out" "slows them"
  assert_contains "$out" "Nothing was changed."
  run_tty y n -- "$tool" config catalog add "~/many/*"
  assert_order "$out" "likely a mistake" "Every check, the scheduled one included, and every resolve will look at all 201 files, which slows them. Add it?" "Nothing was changed."
  [[ $(remote rev-parse HEAD) == "$before" ]] || fail "it saved a declined pattern"
  run_tty y y -- "$tool" config catalog add "~/many/*"
  assert_status 0
  assert_contains "$out" "Added ~/many/* to the catalog."
  [[ $(pushed_list) == "added ~/many/*" ]] || fail "list: $(pushed_list)"
  run diff
  assert_contains "$err" "Warning: the catalog's ~/many/* matches 201 files on this machine, which slows every check and resolve."
  [[ $(grep -c "⚠ the catalog's ~/many/\* matches 201 files" "$err") == 1 ]] || fail "not shown once"
  [[ $(grep -c "Warning: the catalog's ~/many/\* matches 201 files" "$err") == 1 ]] || fail "not recapped once"
}

# The ignore an earlier macelium recorded for a whole pattern, with the Mac
# contract it raised: resolve no longer offers one.
ignore_zsh_pattern() {
  mkdir -p "$HOME/.config/macelium"
  printf 'files:.zsh/**\tfiles ~/.zsh/**\n' >"$(record)"
  echo "contract 2" >"$HOME/.config/macelium/contract"
}

# A pattern's only new file is asked its own question, which ignores that file
# alone.
test_catalog_patterns_a_lone_match_is_asked_its_own_question() {
  mac
  home_file .zsh/aliases.zsh $'alias ll="ls -l"\n'
  run config catalog add "~/.zsh/**"
  assert_status 0
  run_tty i y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "New files ~/.zsh/** matches (1)" "── ~/.zsh/aliases.zsh" "Ignore on this machine  i" "Skip for now  s"
  assert_not_contains "$out" "Ignore all"
  assert_not_contains "$out" "Decide each"
  [[ $(cat "$(record)") == $'file:.zsh/aliases.zsh\tfile ~/.zsh/aliases.zsh' ]] || fail "ignored: $(cat "$(record)")"
  # A file the pattern matches later is still found.
  home_file .zsh/later.zsh $'x\n'
  run diff
  assert_status 2
  assert_contains "$out" "~/.zsh/later.zsh"
  assert_not_contains "$out" "~/.zsh/aliases.zsh"
}

test_catalog_patterns_a_recorded_pattern_ignore_holds_until_the_pattern_is_added_again() {
  mac
  zsh_files
  run config catalog add "~/.zsh/**"
  assert_status 0
  ignore_zsh_pattern
  run diff
  assert_status 0
  # A file the pattern matches later is ignored too.
  home_file .zsh/later.zsh $'x\n'
  run diff
  assert_status 0
  run config ignored
  assert_contains "$out" "files ~/.zsh/**"
  # Adding the pattern again stops ignoring it.
  run config catalog add "~/.zsh/**"
  assert_status 0
  assert_contains "$out" "Its files are no longer ignored on this machine."
  [[ ! -s $(record) ]] || fail "ignored: $(cat "$(record)")"
  run diff
  assert_status 2
  assert_contains "$out" "~/.zsh/later.zsh"
}

# A pattern ignore covers what its own pattern matches, so another Mac adding a
# narrower line that now decides those files doesn't end it.
test_catalog_patterns_a_pattern_ignore_outlasts_a_narrower_line_from_another_mac() {
  two_homes
  on_b
  zsh_files
  run config catalog add "~/.zsh/**"
  assert_status 0
  ignore_zsh_pattern

  on_a
  git -C "$state" pull -q
  home_file .zsh/a.zsh $'a\n'
  home_file .zsh/b.zsh $'b\n'
  run config catalog add "~/.zsh/*.zsh"
  assert_status 0
  run_tty m y y -- "$tool" resolve
  assert_status 0
  remote cat-file -e HEAD:home/dot_zsh/a.zsh || fail "the state repo lacks a.zsh"

  on_b
  git -C "$state" pull -q
  run diff
  assert_status 0
  assert_not_contains "$out" "a.zsh"
  [[ ! -e $HOME/.zsh/a.zsh ]] || fail "B was given a.zsh"
}

test_catalog_patterns_an_old_removed_line_reads_and_removing_writes_none() {
  mac .macelium-catalog $'removed ~/.gone\nadded ~/.foo\n'
  home_file .gone $'x\n'
  run diff
  assert_status 0
  run config catalog remove "~/.foo"
  assert_status 0
  [[ -z $(pushed_list) ]] || fail "list: $(pushed_list)"
  [[ $(pushed_contract) == "contract 1" ]] || fail "contract: $(pushed_contract)"
}

test_catalog_patterns_a_file_chezmoiignore_leaves_off_this_mac_is_a_warning() {
  mac home/.chezmoiignore $'.foo\n' home/dot_foo $'repo\n' .macelium-catalog $'added ~/.foo\n'
  home_file .foo $'mine\n'
  run diff
  assert_status 0
  assert_contains "$err" "Warning: the state repo's .chezmoiignore keeps 1 file off this machine: ~/.foo. macelium doesn't manage .chezmoiignore. To keep a file off one machine, choose Ignore in \`macelium resolve\`."
  run_tty y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "── ~/.foo"
}

# Each new contract's fixture, read by this build.

test_catalog_patterns_contract3_fixture_is_read() {
  cp -R "$root/tests/fixtures/contract3-example" "$sandbox/state"
  make_state
  home_file .zsh/aliases.zsh $'x\n'
  home_file .zsh/work.local.zsh $'x\n'
  run config catalog
  assert_status 0
  assert_contains "$out" $'Added by you:\n  ~/.zsh/**\n  !~/.zsh/*.local.zsh'
  run diff
  assert_status 2
  assert_contains "$out" "~/.zsh/aliases.zsh"
  assert_not_contains "$out" "work.local.zsh"
}

test_catalog_patterns_mac_contract2_fixture_is_read() {
  make_state macelium.conf $'contract 3\n' .macelium-catalog $'added ~/.zsh/**\n'
  mkdir -p "$HOME/.config"
  cp -R "$root/tests/fixtures/mac-contract2" "$HOME/.config/macelium"
  home_file .zsh/aliases.zsh $'x\n'
  run config
  assert_status 0
  assert_contains "$out" "ignored   11 on this machine"
  run diff
  assert_not_contains "$out" "aliases.zsh"
}
