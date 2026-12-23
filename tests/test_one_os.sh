# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2016,SC2088 # a $ or ~ in quotes is text a file holds or macelium prints
# Files that mean something on one OS alone, with the real chezmoi, in the flow
# of either.

# Takes the flow's OS, a GOOS, then the state repo's files after its manifest.
# Connects this machine to it, with nothing written. Every chezmoi call is
# logged, and one that renders, writes or runs targets fails when given none.
machine() {
  export MACELIUM_HARNESS_PLATFORM=$1
  shift
  rm "$sandbox/bin/chezmoi"
  printf '#!/bin/bash\necho "chezmoi $*" >>"$STUB_LOG"\ncase $1 in status | diff | apply) [[ $* == *" /"* ]] || { echo "no target: $*" >&2; exit 1; } ;; esac\n%s\n' \
    "$(real_chezmoi)" >"$sandbox/bin/chezmoi"
  chmod +x "$sandbox/bin/chezmoi"
  hash -r
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' \
    home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n' \
    home/.chezmoidata.toml $'git_name = "Test"\ngit_email = "test@example.com"\n' "$@"
  chezmoi init --source "$state" || fail "chezmoi init failed"
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  : >"$STUB_LOG"
}

# A Mac's files: one that no other system can render, and a script.
macs_files=(home/Library/Preferences/x.plist.tmpl '{{ output "no-such-program" }}' home/Library/run_once_mac.sh $'#!/bin/sh\necho "mac script ran" >>"$STUB_LOG"\n'
  home/dot_yabairc $'yabai\n' home/dot_config/yabai/yabairc $'yabai\n')

# Fails the test if chezmoi was asked to render, write or run a Mac's file.
assert_left_off() {
  if grep -E '^chezmoi (status|diff|apply|cat) ' "$STUB_LOG" | grep -E 'Library|yabairc'; then fail "chezmoi was given a Mac's file"; fi
  assert_not_contains "$STUB_LOG" "mac script ran"
  assert_not_contains "$out" yabai
  assert_not_contains "$out" Library/
  [[ ! -e $HOME/Library && ! -e $HOME/.config/yabai ]] || fail "wrote a Mac's file"
}

test_one_os_diff_on_linux_leaves_a_macs_files_off() {
  machine linux "${macs_files[@]}" home/dot_vimrc $'shared\n'
  echo shared >"$HOME/.vimrc"
  run diff
  assert_status 0
  assert_contains "$out" "No changes."
  assert_left_off
}

test_one_os_a_repo_with_nothing_for_linux_has_chezmoi_compare_nothing() {
  machine linux "${macs_files[@]:0:4}"
  run diff
  assert_status 0
  run_tty -- "$tool" resolve
  assert_status 0
  if grep -E '^chezmoi (status|diff|apply)' "$STUB_LOG"; then fail "chezmoi compared something"; fi
}

test_one_os_a_macs_script_never_runs_on_linux() {
  machine linux "${macs_files[@]}" home/run_once_job.sh $'#!/bin/sh\necho "job ran" >>"$STUB_LOG"\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" job.sh
  assert_contains "$STUB_LOG" "job ran"
  assert_left_off
  run_tty -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_left_off
}

test_one_os_a_file_synced_then_left_off_stays_and_is_not_mentioned() {
  machine darwin home/dot_yabairc $'yabai\n' home/dot_vimrc $'shared\n'
  chezmoi apply --force "$HOME/.yabairc" "$HOME/.vimrc" || fail "chezmoi apply failed"
  "$harness" __record-sync || fail "recording the sync failed"
  export MACELIUM_HARNESS_PLATFORM=linux
  "$harness" __install-guard "$state" >/dev/null
  local kept record=$HOME/.local/state/macelium/sync-record
  kept=$(grep yabairc "$record")
  echo mine >"$HOME/.vimrc"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" yabai
  run diff
  assert_status 0
  assert_not_contains "$out" yabai
  # Nor once the state repo has no source for it.
  git -C "$state" rm -q home/dot_yabairc
  git -C "$state" -c user.name=t -c user.email=t@example.com commit -q -m gone
  git -C "$state" push -q
  run diff
  assert_status 0
  assert_not_contains "$out" yabai
  [[ $(cat "$HOME/.yabairc") == yabai ]] || fail "$HOME/.yabairc changed"
  [[ $(grep yabairc "$record") == "$kept" ]] || fail "the record: $(cat "$record")"
}

removes_what_the_state_repo_removes() {
  machine "$1" home/.chezmoiremove $'.gone\n' home/exact_dot_only/kept $'kept\n'
  mkdir "$HOME/.only"
  echo kept >"$HOME/.only/kept"
  echo mine | tee "$HOME/.gone" >"$HOME/.only/other"
  run_tty r r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" .gone
  assert_contains "$out" .only/other
  [[ ! -e $HOME/.gone && ! -e $HOME/.only/other && -e $HOME/.only/kept ]] || fail "left: $(find "$HOME/.gone" "$HOME/.only")"
}
test_one_os_a_mac_removes_what_the_state_repo_removes() { removes_what_the_state_repo_removes darwin; }
test_one_os_linux_removes_what_the_state_repo_removes() { removes_what_the_state_repo_removes linux; }

test_one_os_scripts_run_in_chezmois_order() {
  machine darwin home/run_after_a.sh $'#!/bin/sh\necho ran-after >>"$STUB_LOG"\n' home/run_m.sh $'#!/bin/sh\necho ran-with >>"$STUB_LOG"\n' \
    home/run_once_before_z.sh $'#!/bin/sh\necho ran-before >>"$STUB_LOG"\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" ran-before ran-with ran-after
}

test_one_os_a_stale_config_is_found_without_rendering_a_file() {
  machine linux "${macs_files[@]}" home/dot_zshrc $'shared\n'
  echo shared >"$HOME/.zshrc"
  echo '# new' >>"$state/home/.chezmoi.toml.tmpl"
  git -C "$state" -c user.name=t -c user.email=t@example.com commit -qam template
  git -C "$state" push -q
  run diff
  assert_contains "$out" "older config template"
  assert_left_off
}

brew_lines=$'eval "$(/opt/homebrew/bin/brew shellenv)"\nalias a=b\nexport X=/Applications/X.app\n'

test_one_os_a_first_write_points_out_the_lines_for_macos() {
  machine linux home/dot_zprofile "$brew_lines"
  echo mine >"$HOME/.zprofile"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "These 2 lines look like they're for macOS only:" '      eval "$(/opt/homebrew/bin/brew shellenv)"' "      export X=/Applications/X.app" "Update this machine"
  [[ $(cat "$HOME/.zprofile")$'\n' == "$brew_lines" ]] || fail "wrote $(cat "$HOME/.zprofile")"
  # Not again, now that it is synced.
  echo more >>"$HOME/.zprofile"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "look like"
  assert_not_contains "$out" "Wrap "
}

test_one_os_a_group_names_each_file_with_lines_for_macos() {
  # Lines in a block can't be wrapped, so the file stays in its group.
  machine linux home/dot_zprofile $'if true; then\n  eval "$(/opt/homebrew/bin/brew shellenv)"\n  X=/Applications/X.app\nfi\n' home/dot_vimrc $'set nu\n' home/dot_zshrc $'export ZSH="$HOME/.oh-my-zsh"\nZSH_THEME="powerlevel10k/powerlevel10k"\nsource $ZSH/oh-my-zsh.sh\n'
  run diff
  assert_not_contains "$out" "looks like"
  assert_not_contains "$out" "look like"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "3." "~/.zprofile" "These 2 lines look like they're for macOS only:" "~/.zshrc" \
    "This line loads Powerlevel10k, which isn't installed on this machine:" 'ZSH_THEME="powerlevel10k/powerlevel10k"' \
    "This line loads Oh My Zsh, which isn't installed on this machine:" '      source $ZSH/oh-my-zsh.sh' "Add all 3 to this machine"
  [[ -e $HOME/.vimrc && -e $HOME/.zshrc && -e $HOME/.zprofile ]] || fail "not every file was written"
}

test_one_os_a_mac_points_out_a_line_for_linux() {
  machine darwin home/dot_profile $'export PATH=/home/linuxbrew/.linuxbrew/bin:/opt/homebrew/bin\nexport B=/opt/homebrew\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "This line looks like it's for Linux only:" "      export PATH=/home/linuxbrew" "Add to this Mac"
  assert_not_contains "$out" "macOS only"
}

test_one_os_a_first_write_of_an_apps_file_points_out_its_lines() {
  machine darwin apps/one/targets $'~/.appfile\n' home/dot_appfile $'export PATH=/home/linuxbrew/.linuxbrew/bin\n'
  run diff
  assert_status 2
  assert_not_contains "$out" "Linux only"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "This line looks like it's for Linux only:"
}
