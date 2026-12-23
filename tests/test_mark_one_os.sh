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
  machines "$1" home/dot_tool $'tool\n' home/dot_profile $'export PATH=/home/linuxbrew/.linuxbrew/bin\n' home/run_once_job.sh $'#!/bin/sh\ntrue\n'
  on darwin
  echo mine >"$HOME/.vimrc"
  run_tty e s s s s s -- "$tool" resolve
  assert_contains "$out" "Add to this Mac"
  assert_contains "$out" "Run it"
  assert_contains "$out" "This line looks like it's for Linux only:"
  assert_not_contains "$out" "Keep for"
  assert_not_contains "$out" "Move that line"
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

# Takes an OS as uname names it, then a command. Runs it with a uname that
# prints that.
as_os() {
  mkdir -p "$sandbox/uname-$1"
  printf '#!/bin/sh\necho %s\n' "$1" >"$sandbox/uname-$1/uname"
  chmod +x "$sandbox/uname-$1/uname"
  local os=$1
  shift
  env PATH="$sandbox/uname-$os:/usr/bin:/bin" "$@"
}

# Takes a startup file. Prints the PATH, a variable, an alias and what was
# sourced that each shell has once it read the file.
what_it_gives() {
  local shell
  for shell in "zsh -f" "bash --norc --noprofile" dash; do
    # shellcheck disable=SC2086 # a shell and its options
    $shell -c '[ -z "${BASH_VERSION-}" ] || shopt -s expand_aliases; . "$1"
echo "$PATH ${SUB-unset} ${LIB-unset}"
eval greet 2>/dev/null || echo "no greet"' x "$1"
  done
}

test_mark_one_os_wrapping_lines_keeps_what_a_startup_file_does() {
  echo 'LIB=sourced' >"$sandbox/lib"
  local startup=$'export PATH="/opt/homebrew/bin:$PATH"\nexport PATH="$HOME/bin:$PATH"\nexport PATH="/Applications/P.app/bin:$PATH"\n'
  startup+=". $sandbox/lib # /opt/homebrew"$'\n'". $sandbox/lib; : /opt/homebrew"$'\n'
  startup+=$'alias greet="echo /opt/homebrew"\ngreet directly /opt/homebrew\nSUB="/opt/homebrew $(greet)"\n'
  machines 1 home/dot_profile "$startup"
  on linux
  printf '%s' "$startup" >"$sandbox/before"
  run_tty v y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "These 6 lines look like they're for macOS only:" "Wrap those lines in a check for macOS  v" "Add to this machine  r" "Ignore on this machine  i" "Skip for now" \
    "Ready to apply" "Wrap lines in state in a check for macOS" "Add to this machine" "Commit this and push it"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == home/dot_profile ]] || fail "committed: $(git --git-dir="$sandbox/state.git" show --stat HEAD)"
  assert_contract 1
  assert_no_diff
  pushed home/dot_profile >"$sandbox/after"
  [[ $(as_os Darwin bash -c "$(declare -f what_it_gives); what_it_gives $sandbox/before") == "$(as_os Darwin bash -c "$(declare -f what_it_gives); what_it_gives $sandbox/after")" ]] ||
    fail "on a Mac, $(cat "$sandbox/after")"$'\ngives '"$(as_os Darwin bash -c "$(declare -f what_it_gives); what_it_gives $sandbox/after" 2>&1)"
  [[ $(as_os Darwin bash -c "$(declare -f what_it_gives); what_it_gives $sandbox/after" | grep -c directly) == 3 ]] || fail "a shell did not run the alias directly"
  printf '%s\n' 'export PATH="$HOME/bin:$PATH"' ". $sandbox/lib" >"$sandbox/stays"
  [[ $(as_os Linux bash -c "$(declare -f what_it_gives); what_it_gives $sandbox/stays") == "$(as_os Linux bash -c "$(declare -f what_it_gives); what_it_gives $sandbox/after")" ]] ||
    fail "on Linux, $(cat "$sandbox/after")"
  # Not pointed out again, to a machine that is given it for the first time.
  rm -rf "$HOME" "$sandbox/linux-state"
  on linux
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "look like"
  on darwin
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_no_diff
}

test_mark_one_os_a_mac_wraps_lines_for_linux() {
  machines 4 home/dot_zprofile $'export B=/home/linuxbrew/.linuxbrew\n' .macelium-catalog $'linux ~/.tool\n'
  on darwin
  run_tty v y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Wrap that line in a check for Linux  v" "Wrap lines in state in a check for Linux"
  [[ $(pushed home/dot_zprofile) == $'if [ "$(uname)" = Linux ]; then\n  export B=/home/linuxbrew/.linuxbrew\nfi' ]] || fail "$(pushed home/dot_zprofile)"
  assert_no_diff
}

test_mark_one_os_moving_a_line_of_a_gitconfig() {
  machines 1 home/dot_gitconfig $'[credential]\n\thelper = osxkeychain\n[a]\n\tb = c\n'
  on linux
  run_tty v y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Move that line to ~/.gitconfig.macos, for macOS only"
  [[ $(pushed home/dot_gitconfig.macos) == $'[credential]\n\thelper = osxkeychain' ]] || fail "companion: $(pushed home/dot_gitconfig.macos)"
  [[ $(pushed home/dot_gitconfig) == $'[credential]\n[a]\n\tb = c\n\n[include]\n\tpath = ~/.gitconfig.macos' ]] || fail "shared: $(pushed home/dot_gitconfig)"
  assert_contract 4
  assert_no_diff
  [[ ! -e $HOME/.gitconfig.macos ]] || fail "Linux has the Mac's file"
  on darwin
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ $(git config --file "$HOME/.gitconfig" --includes credential.helper) == osxkeychain ]] || fail "the Mac's helper: $(cat "$HOME/.gitconfig")"
  assert_no_diff
}

test_mark_one_os_a_line_of_a_gitconfig_another_overrides_is_not_moved() {
  machines 1 home/dot_gitconfig $'[core]\n\teditor = /Applications/E.app/e\n[core]\n\teditor = vim\n'
  on linux
  run_tty s -- "$tool" resolve
  assert_contains "$out" "This line looks like it's for macOS only:"
  assert_not_contains "$out" "Move that line"
}

test_mark_one_os_wrapping_lines_leaves_a_version_of_this_machines_own() {
  machines 1 home/dot_zprofile "$brew_lines"
  on linux
  echo 'export MINE=1' >"$HOME/.zprofile"
  run_tty v y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.zprofile") == 'export MINE=1' ]] || fail "~/.zprofile: $(cat "$HOME/.zprofile")"
  run diff
  assert_status 2
  assert_contains "$out" "~/.zprofile"
}

test_mark_one_os_a_line_for_both_is_not_wrapped() {
  machines 1 home/dot_zprofile $'if [ -d /opt/homebrew ]; then P=/opt/homebrew; else P=/usr/local; fi\n'
  on linux
  run_tty s -- "$tool" resolve
  assert_contains "$out" "This line looks like it's for macOS only:"
  assert_not_contains "$out" "Wrap that line"
}

test_mark_one_os_lines_are_not_wrapped_in_a_template() {
  machines 1 home/dot_zprofile.tmpl "$brew_lines"
  on linux
  run_tty s -- "$tool" resolve
  assert_contains "$out" "These 2 lines look like they're for macOS only:"
  assert_not_contains "$out" "Wrap those lines"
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
