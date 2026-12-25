# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2016,SC2088 # a $ or ~ in quotes is text a file holds or macelium prints
# Files, scripts and lines marked for one OS, with the real chezmoi and shells,
# on a Mac and a Linux machine that share one bare state repo.

# machine and the values it uses, without the tests of the file it is in.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_one_os.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

# Takes a GOOS. Goes to the machine running it, connecting a new one the first
# time, and brings its checkout up to date.
on() {
  export HOME=$sandbox/$1 MACELIUM_HARNESS_PLATFORM=$1
  state=$sandbox/$1-state
  export STUB_SOURCE_PATH=$state
  if [[ ! -d $state ]]; then
    mkdir -p "$HOME"
    git clone -q "$sandbox/state.git" "$state"
    "$harness" __install-guard "$state" >/dev/null
    chezmoi init --source "$state" || fail "chezmoi init failed"
  fi
  git -C "$state" pull -q
  : >"$STUB_LOG"
}

# Takes the first contract, then the state repo's files. Leaves both machines
# to be connected with on.
machines() {
  local contract=$1
  shift
  machine darwin "$@"
  if [[ $contract != 1 ]]; then
    printf 'contract %s\n' "$contract" >"$state/macelium.conf"
    commit "contract $contract"
  fi
}

# Takes a message. Commits and pushes all of the current checkout.
commit() {
  git -C "$state" add -A
  git -C "$state" -c user.name=t -c user.email=t@example.com commit -q --no-verify -m "$1"
  git -C "$state" push -q --no-verify 2>/dev/null || fail "push failed"
}

pushed() { git --git-dir="$sandbox/state.git" show "HEAD:$1"; }
pushed_marks() { pushed .macelium-catalog | grep -v '^#'; }
assert_contract() { [[ $(pushed macelium.conf | grep '^contract') == "contract $1" ]] || fail "contract: $(pushed macelium.conf)"; }

# Fails the test unless diff finds nothing.
assert_no_diff() {
  run diff
  assert_status 0
  assert_contains "$out" "No changes."
}

two_files=(home/dot_vimrc $'shared\n' home/dot_tool $'tool\n' home/run_once_job.sh $'#!/bin/sh\necho "job ran" >>"$STUB_LOG"\n')

test_mark_one_os_from_the_command_and_back() {
  machines 1 "${two_files[@]}"
  on linux
  chezmoi apply --force "$HOME/.vimrc" "$HOME/.tool" || fail "chezmoi apply failed"
  "$harness" __record-sync || fail "recording the sync failed"
  on darwin
  # A Mac makes the first mark, below contract 4.
  run config catalog os "~/.tool" macos
  assert_status 0
  assert_contains "$out" "~/.tool is now for macOS only."
  assert_contract 4
  run config catalog os "~/job.sh" macos
  assert_status 0
  [[ $(pushed_marks) == $'macos ~/.tool\nmacos ~/job.sh' ]] || fail "marks: $(pushed_marks)"
  run config catalog os "~/.tool" macos
  assert_status 0
  assert_contains "$out" "~/.tool is already for macOS only."
  run config catalog
  assert_order "$out" "Marked by you:" "~/.tool    macOS only" "~/job.sh   macOS only"

  on linux
  assert_no_diff
  assert_not_contains "$out" tool
  [[ $(cat "$HOME/.tool") == tool ]] || fail "the copy is gone"
  run_tty -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" job.sh
  assert_not_contains "$STUB_LOG" "job ran"

  run config catalog os "~/.tool" both
  assert_status 0
  assert_contains "$out" "~/.tool is now for macOS and Linux."
  run config catalog os "~/job.sh" both
  assert_status 0
  [[ -z $(pushed_marks) ]] || fail "marks: $(pushed_marks)"
  echo edited >"$HOME/.tool"
  run diff
  assert_status 2
  assert_contains "$out" "~/.tool"
  assert_contains "$out" job.sh
}

test_mark_one_os_from_resolve_on_linux() {
  machines 1 "${two_files[@]}"
  on linux
  run_tty e f s f y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Keep for macOS only  f" "Run it" "Keep for macOS only  f" "Ready to apply" "Keep for macOS only" "~/.tool" "job.sh" "+contract 4" "Commit this and push it"
  assert_not_contains "$STUB_LOG" "job ran"
  [[ ! -e $HOME/.tool ]] || fail "wrote ~/.tool"
  assert_contract 4
  [[ $(pushed_marks | sort) == $'macos ~/.tool\nmacos ~/job.sh' ]] || fail "marks: $(pushed_marks)"
  run diff
  assert_status 2
  assert_not_contains "$out" .tool
  assert_not_contains "$out" job.sh

  on darwin
  run diff
  assert_contains "$out" "~/.tool"
  assert_contains "$out" job.sh
  # The state repo is used with Linux now, so a Mac is asked too.
  run_tty e s f s y y -- "$tool" resolve
  assert_status 0
  # A group's answers leave the mark out, as one would mark many.
  assert_order "$out" "Ignore both on this Mac  i" "Decide each  e" "~/.tool" "~/.vimrc" "Keep for Linux only  f"
  [[ $(pushed_marks | sort) == $'linux ~/.vimrc\nmacos ~/.tool\nmacos ~/job.sh' ]] || fail "marks: $(pushed_marks)"
}

test_mark_one_os_a_file_this_machine_has_its_own_version_of_stays() {
  machines 1 home/dot_tool $'tool\n'
  on linux
  echo mine >"$HOME/.tool"
  run_tty f y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.tool") == mine ]] || fail "~/.tool: $(cat "$HOME/.tool")"
  assert_no_diff
}

test_mark_one_os_a_new_file_and_its_mark_go_in_one_commit() {
  machines 3 .macelium-catalog $'added ~/.tool\n'
  on linux
  echo mine >"$HOME/.tool"
  run_tty f y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Add to state  m" "Add to state, for Linux only  f" "Ignore on this machine" "Ready to apply" "Add to state, for Linux only" "~/.tool"
  [[ $(pushed_marks) == $'added ~/.tool\nlinux ~/.tool' && $(pushed home/dot_tool) == mine ]] || fail "marks: $(pushed_marks)"
  [[ $(git --git-dir="$sandbox/state.git" diff-tree --no-commit-id --name-only -r HEAD | paste -sd ' ' -) == ".macelium-catalog home/dot_tool macelium.conf" ]] ||
    fail "the commit: $(git --git-dir="$sandbox/state.git" show --stat HEAD)"
  assert_no_diff
  on darwin
  assert_no_diff
  # Its own ~/.tool is no new file either.
  echo a-macs >"$HOME/.tool"
  assert_no_diff
}

# Takes a contract. Checks that a Mac connected to a state repo that isn't used
# with Linux is offered nothing about it.
offers_a_mac_nothing_about_linux() {
  machines "$1" home/dot_tool $'tool\n' home/dot_profile $'export A=b\n' home/run_once_job.sh $'#!/bin/sh\ntrue\n'
  on darwin
  echo mine >"$HOME/.vimrc"
  run_tty e s s s s s -- "$tool" resolve
  assert_contains "$out" "Add to this Mac"
  assert_contains "$out" "Run it"
  assert_not_contains "$out" "Keep for"
  assert_not_contains "$out" "for macOS only"
}
test_mark_one_os_a_mac_below_contract_4_gets_the_choices_it_had() { offers_a_mac_nothing_about_linux 3; }
test_mark_one_os_a_mac_with_no_mark_at_contract_4_does_too() { offers_a_mac_nothing_about_linux 4; }

test_mark_one_os_a_mac_only_template_fails_nothing_on_linux() {
  machines 1 home/dot_tool.tmpl '{{ output "no-such-program" }}' home/dot_vimrc $'shared\n'
  on linux
  run diff
  assert_status 1
  run config catalog os "~/.tool" macos
  assert_status 0
  echo shared >"$HOME/.vimrc"
  assert_no_diff
}

test_mark_one_os_only_the_library_is_marked_without_the_user() {
  machines 1 home/dot_yabairc $'yabai\n' home/Library/x $'x\n'
  on linux
  run diff
  assert_status 2
  assert_contains "$out" "~/.yabairc"
  assert_not_contains "$out" "Library"
  run config catalog os "~/.yabairc" macos
  assert_status 0
  [[ $(pushed_marks) == "macos ~/.yabairc" ]] || fail "marks: $(pushed_marks)"
  assert_no_diff
  run config catalog os "~/.yabairc" both
  assert_status 0
  assert_contains "$out" "~/.yabairc is now for macOS and Linux."
  [[ -z $(pushed_marks) ]] || fail "marks: $(pushed_marks)"
  run config catalog os "~/Library/x" linux
  assert_status 1
  assert_contains "$err" "~/Library/x is for macOS only, as everything in ~/Library is."
  run config catalog os "~/.zshrc.macos" linux
  assert_status 1
  assert_contains "$err" "~/.zshrc.macos is for macOS only, as its name says."
  run config catalog os "~/.zshrc.local" linux
  assert_status 1
  run config catalog os "~/Library" linux
  assert_status 1
  assert_contains "$err" "is a folder"
  run config catalog os "~/.zsh/**" linux
  assert_status 1
  assert_contains "$err" "is a pattern"
  run config catalog os "~/.x" windows
  assert_status 1
  assert_contains "$err" "'windows' is not macos, linux or both."
  run config catalog os "~/.x"
  assert_status 1
}

test_mark_one_os_a_companion_is_written_on_its_os_and_local_wins() {
  local name=(zshrc bashrc) f
  # shellcheck disable=SC2088 # as the files hold them
  machines 4 home/dot_gitconfig $'[a]\n\tb = shared\n[include]\n\tpath = ~/.gitconfig.macos\n[include]\n\tpath = ~/.gitconfig.linux\n[include]\n\tpath = ~/.gitconfig.local\n' \
    home/dot_gitconfig.macos $'[a]\n\tb = macos\n\tc = macos\n' home/dot_gitconfig.linux $'[a]\n\tb = linux\n\tc = linux\n'
  on darwin
  for f in "${name[@]}"; do
    printf 'V=shared\n[ ! -r ~/.%s.macos ] || . ~/.%s.macos\n[ ! -r ~/.%s.linux ] || . ~/.%s.linux\n[ ! -r ~/.%s.local ] || . ~/.%s.local\n' "$f" "$f" "$f" "$f" "$f" "$f" >"$state/home/dot_$f"
    printf 'V=macos\nW=macos\n' >"$state/home/dot_$f.macos"
    printf 'V=linux\nW=linux\n' >"$state/home/dot_$f.linux"
  done
  commit companions
  local os this
  for os in darwin linux; do
    this=${os/darwin/macos}
    on $os
    echo 'V=local' | tee "$HOME/.zshrc.local" >"$HOME/.bashrc.local"
    printf '[a]\n\tb = local\n' >"$HOME/.gitconfig.local"
    # Its git name and email stay as they are.
    run_tty r y -- "$tool" resolve
    assert_status 0
    [[ $(cd "$HOME" && find . -maxdepth 1 -name '*.macos' -o -maxdepth 1 -name '*.linux' | sort | paste -sd ' ' -) == "./.bashrc.$this ./.gitconfig.$this ./.zshrc.$this" ]] ||
      fail "on $os: $(ls -A "$HOME")"
    [[ $(zsh -ic 'echo $V $W' 2>/dev/null) == "local $this" ]] || fail "zsh on $os: $(zsh -ic 'echo $V $W' 2>&1)"
    [[ $(bash -ic 'echo $V $W' 2>/dev/null) == "local $this" ]] || fail "bash on $os"
    [[ $(GIT_CONFIG_GLOBAL=$HOME/.gitconfig git config --global --includes a.b) == local && $(GIT_CONFIG_GLOBAL=$HOME/.gitconfig git config --global --includes a.c) == "$this" ]] ||
      fail "git on $os"
    assert_no_diff
  done
}

from_a_mac='It is for macOS only, so it can only be shared from a Mac: create or change it on one, then run `macelium resolve` there.'
from_linux='It is for Linux only, so it can only be shared from a Linux machine: create or change it on one, then run `macelium resolve` there.'

test_mark_one_os_adding_a_file_for_the_other_os_says_where_to_share_it() {
  machines 4 .macelium-catalog $'macos ~/.tool\n'
  on linux
  echo x | tee "$HOME/.gitconfig.macos" "$HOME/.tool" >"$HOME/.zshrc.linux"
  run config catalog add "~/.gitconfig.macos"
  assert_status 0
  [[ $(head -n 1 "$out") == "Added ~/.gitconfig.macos to the catalog. $from_a_mac" ]] || fail "said: $(cat "$out")"
  run config catalog add "~/.gitconfig.macos"
  assert_status 0
  [[ $(head -n 1 "$out") == "~/.gitconfig.macos is already in the catalog. $from_a_mac" ]] || fail "said: $(cat "$out")"
  # The user's mark and the Library say it as a name does.
  run config catalog add "~/.tool"
  assert_contains "$out" "Added ~/.tool to the catalog. $from_a_mac"
  run config catalog add "~/Library/x"
  assert_contains "$out" "Added ~/Library/x to the catalog. $from_a_mac"
  run config catalog add "~/.zshrc.linux"
  assert_contains "$out" 'Added ~/.zshrc.linux to the catalog. Run `macelium resolve` to add the file to'
  assert_not_contains "$out" "can only be shared"

  # The line saved on Linux is what has a Mac offer the file.
  on darwin
  echo x | tee "$HOME/.gitconfig.macos" "$HOME/.zprofile.macos" >"$HOME/.zprofile.linux"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(pushed home/dot_gitconfig.macos) == x ]] || fail "the Mac didn't share it"
  run config catalog add "~/.zprofile.linux"
  assert_status 0
  [[ $(head -n 1 "$out") == "Added ~/.zprofile.linux to the catalog. $from_linux" ]] || fail "said: $(cat "$out")"
  run config catalog add "~/.zprofile.macos"
  assert_contains "$out" 'Added ~/.zprofile.macos to the catalog. Run `macelium resolve` to add the file to'
  assert_not_contains "$out" "can only be shared"
}

test_mark_one_os_adding_a_pattern_for_the_other_os_says_where_to_share_its_files() {
  local pattern
  local from_a_mac='The files it matches on this machine are for macOS only, so they can only be shared from a Mac: create or change them on one, then run `macelium resolve` there.'
  local from_linux='The files it matches on this Mac are for Linux only, so they can only be shared from a Linux machine: create or change them on one, then run `macelium resolve` there.'
  machines 4 .macelium-catalog $'macos ~/.d/marked\n'
  on linux
  mkdir -p "$HOME/.d" "$HOME/Library/x"
  echo x | tee "$HOME/.zshrc.macos" "$HOME/.d/marked" "$HOME/Library/x/a" >"$HOME/.d/plain"
  # By its name, by the user's mark, and in the Library.
  for pattern in "~/.zshrc.m*" "~/.d/m*" "~/Library/x/*"; do
    run config catalog add "$pattern"
    assert_status 0
    [[ $(cat "$out") == "Added $pattern to the catalog. $from_a_mac" ]] || fail "said: $(cat "$out")"
    run config catalog add "$pattern"
    assert_status 0
    [[ $(cat "$out") == "$pattern is already in the catalog. $from_a_mac" ]] || fail "said: $(cat "$out")"
  done
  assert_no_diff
  # With a file for this OS too, there is one for resolve to offer.
  run config catalog add "~/.d/*"
  assert_status 0
  assert_order "$out" "~/.d/* matches 1 file on this machine:" "  ~/.d/plain" 'Run `macelium resolve` to add the files'
  assert_not_contains "$out" "marked"
  assert_not_contains "$out" "can only be shared"
  # No machine shares a file an exclusion takes out.
  run config catalog add '!~/.zshrc.macos'
  assert_status 0
  assert_not_contains "$out" "can only be shared"
  run config catalog add "~/.zshrc.m*"
  [[ $(cat "$out") == "~/.zshrc.m* is already in the catalog." ]] || fail "said: $(cat "$out")"

  # The pattern saved on Linux is what has a Mac offer the files.
  on darwin
  mkdir -p "$HOME/.d"
  echo x | tee "$HOME/.d/marked" >"$HOME/.zprofile.linux"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(pushed home/dot_d/marked) == x ]] || fail "the Mac didn't share it"
  run config catalog add "~/.zprofile.l*"
  assert_status 0
  [[ $(cat "$out") == "Added ~/.zprofile.l* to the catalog. $from_linux" ]] || fail "said: $(cat "$out")"
}

test_mark_one_os_adding_a_companion_below_contract_4_says_to_resolve() {
  machines 3
  on linux
  echo x >"$HOME/.gitconfig.macos"
  run config catalog add "~/.gitconfig.macos"
  assert_status 0
  assert_contains "$out" 'Added ~/.gitconfig.macos to the catalog. Run `macelium resolve` to add the file to'
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(pushed home/dot_gitconfig.macos) == x ]] || fail "it wasn't shared"
}

test_mark_one_os_a_name_means_nothing_below_contract_4() {
  machines 3 home/dot_zshrc.linux $'export L=1\n' home/dot_tool $'tool\n'
  on darwin
  run diff
  assert_status 2
  assert_contains "$out" "~/.zshrc.linux"
  run_tty e s s -- "$tool" resolve
  assert_not_contains "$out" "Keep for"
  # The write that raises the contract says what it does to that file.
  on linux
  run_tty e f s y y -- "$tool" resolve
  assert_order "$out" "~/.zshrc.linux is now for Linux only, as its name says." "Commit this and push it"
  assert_contract 4
  on darwin
  run diff
  assert_not_contains "$out" "~/.zshrc.linux"
}

test_mark_one_os_adding_a_companion_raises_the_contract() {
  machines 3 .macelium-catalog $'added ~/.zshrc.linux\nadded ~/.tool\n'
  on linux
  echo x >"$HOME/.tool"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contract 3
  echo 'export L=1' >"$HOME/.zshrc.linux"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contract 4
  assert_no_diff
}

test_mark_one_os_a_file_the_raised_contract_leaves_off_is_no_failure() {
  machines 3 .macelium-catalog $'added ~/.zshrc.linux\n' home/dot_zprofile.macos $'export M=1\n'
  on darwin
  echo 'export L=1' >"$HOME/.zshrc.linux"
  run_tty r m y y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "left as it is"
  assert_contract 4
  [[ $(pushed home/dot_zshrc.linux) == 'export L=1' && -e $HOME/.zprofile.macos ]] || fail "not both done"
  assert_no_diff
}

test_mark_one_os_a_companion_is_not_offered_a_mark_below_contract_4() {
  machines 3 home/dot_zshrc.linux $'export L=1\n'
  on linux
  run_tty s -- "$tool" resolve
  assert_contains "$out" "~/.zshrc.linux"
  assert_not_contains "$out" "Keep for"
}

test_mark_one_os_a_marks_line_is_an_error_below_contract_4() {
  machines 3 .macelium-catalog $'macos ~/.tool\n'
  on darwin
  run diff
  assert_status 1
  cat "$out" "$err" >"$sandbox/both"
  assert_contains "$sandbox/both" "not a line macelium wrote: macos ~/.tool"
}

test_mark_one_os_an_older_macelium_offers_its_upgrade() {
  machines 1 "${two_files[@]}"
  on darwin
  run config catalog os "~/.tool" macos
  assert_status 0
  on linux
  MACELIUM_HARNESS_CONTRACT=3 run diff
  assert_status 3
  cat "$out" "$err" >"$sandbox/both"
  assert_contains "$sandbox/both" "is written to contract 4, and this macelium reads contract 3: upgrade macelium"
}

test_mark_one_os_the_contract_4_fixture_is_read() {
  cp -R "$root/tests/fixtures/contract4-example" "$sandbox/state"
  rm "$sandbox/bin/chezmoi"
  printf '#!/bin/bash\n%s\n' "$(real_chezmoi)" >"$sandbox/bin/chezmoi"
  chmod +x "$sandbox/bin/chezmoi"
  hash -r
  make_state
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  on linux
  run config catalog
  assert_status 0
  assert_order "$out" "Marked by you:" "macelium-example/mac-only     macOS only" "macelium-example/linux-only   Linux only" "~/.yabairc                              macOS and Linux"
  run diff
  assert_status 2
  assert_contains "$out" "linux-only"
  assert_contains "$out" "~/.yabairc"
  assert_contains "$out" "~/.zprofile.linux"
  assert_not_contains "$out" "mac-only"
  assert_not_contains "$out" ".macos"
}

# The steps of docs/state-repo.md, "One file in two places".
test_mark_one_os_one_copy_of_a_file_macos_keeps_in_the_library() {
  local dir="Library/Application Support/Code/User" shared=.config/Code/User/settings.json
  machines 1 "home/$dir/settings.json" $'{"a": 1}\n'
  on darwin
  chezmoi apply --force "$HOME/Library" || fail "chezmoi apply failed"
  mkdir -p "$HOME/.config/Code/User"
  mv "$HOME/$dir/settings.json" "$HOME/$shared"
  ln -s "$HOME/$shared" "$HOME/$dir/settings.json"
  chezmoi add --template-symlinks "$HOME/$shared" "$HOME/$dir/settings.json" || fail "chezmoi add failed"
  commit "one copy"
  assert_no_diff

  # A Linux machine gets the file and no link, and shares an edit.
  on linux
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_no_diff
  [[ ! -e $HOME/Library ]] || fail "wrote ~/Library on Linux"
  echo '{"a": 2}' >"$HOME/$shared"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(pushed "home/dot_config/Code/User/settings.json") == '{"a": 2}' ]] || fail "the edit wasn't shared"

  # So does the Mac, saving through the link.
  on darwin
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/$dir/settings.json") == '{"a": 2}' ]] || fail "the Mac has: $(cat "$HOME/$dir/settings.json")"
  echo '{"a": 3}' >"$HOME/$dir/settings.json"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(pushed "home/dot_config/Code/User/settings.json") == '{"a": 3}' ]] || fail "the Mac's edit wasn't shared"

  # Another Mac's own file is asked about before the link takes its place, and
  # so is a file an app puts in the link's.
  on mac2
  export MACELIUM_HARNESS_PLATFORM=darwin
  "$harness" __install-guard "$state" >/dev/null
  mkdir -p "$HOME/$dir"
  echo '{"b": 1}' >"$HOME/$dir/settings.json"
  run_tty r r y -- "$tool" resolve
  assert_status 0
  [[ -L $HOME/$dir/settings.json && $(cat "$HOME/$dir/settings.json") == '{"a": 3}' ]] || fail "the second Mac has: $(cat "$HOME/$dir/settings.json")"
  [[ $(cat "$HOME"/.local/state/macelium/history/*/files/"$dir/settings.json") == '{"b": 1}' ]] || fail "the second Mac's own file wasn't saved"
  rm "$HOME/$dir/settings.json"
  echo '{"c": 1}' >"$HOME/$dir/settings.json"
  run diff
  assert_status 2
  assert_contains "$out" "settings.json"
}
