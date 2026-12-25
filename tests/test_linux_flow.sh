# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# The Linux flow, which the test build runs on any system: dotfiles, the state
# repo and its guard hooks, and the drift check, with the state repo's other
# parts left alone.

# A state repo with a dotfile that differs, and parts for a Mac that a Mac
# could not read.
linux_state() {
  export MACELIUM_HARNESS_PLATFORM=linux
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "jq\n' macos.sh $'echo hi\n' \
    apps/demo/watches $'nonsense\n' apps/demo/manual-steps $'Open Demo.\n' home/dot_zshrc $'shared\n'
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  export STUB_CHEZMOI_STATUS=$' M .zshrc\n' STUB_CHEZMOI_MANAGED=$'.zshrc\n' STUB_CHEZMOI_SOURCES=$'.zshrc\thome/dot_zshrc' STUB_CHEZMOI_APPLY_COPIES=1
  export STUB_FDESETUP_STATUS='FileVault is Off.' STUB_BREW_UNLISTED=hello
  printf 'mine\n' >"$HOME/.zshrc"
}

# Checks the last run's output and the call log.
assert_macs_parts_left_alone() {
  local text
  for text in "this Mac" "This Mac" FileVault Homebrew Brewfile macos.sh Demo "Warning:" "notifications"; do
    assert_not_contains "$out" "$text"
    assert_not_contains "$err" "$text"
  done
  for text in "brew " "defaults " "osascript " "macelium-notifier " "open "; do
    assert_not_contains "$STUB_LOG" "$text"
  done
}

test_linux_flow_setup_and_resolve_write_dotfiles_alone() {
  linux_state
  run_tty r y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$out" "Connecting this machine to state" "already on this machine, differs from state" "Update this machine from state" "Manual steps" "Run \`exec \$SHELL -l\`" "Setup complete."
  assert_macs_parts_left_alone
  [[ $(cat "$HOME/.zshrc") == shared ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
  assert_contains "$HOME/.local/state/macelium/logs/setup.log" "Outcome: Setup complete."
  [[ ! -e $HOME/Library ]] || fail "wrote ~/Library"
  # shellcheck disable=SC2016 # the hook's own text
  assert_contains "$state/.git/hooks/pre-commit" 'PATH=$PATH:~/.local/bin'

  printf 'mine again\n' >"$HOME/.zshrc"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_macs_parts_left_alone
  [[ $(cat "$HOME/.zshrc") == shared ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
}

test_linux_flow_diff_and_scheduled_check_compare_dotfiles_alone() {
  linux_state
  # make_state installed the Linux flow's hooks.
  run diff
  assert_status 2
  assert_contains "$out" "already on this machine, differs from state"
  assert_order "$out" "Installed without asking (2)" "Drift check" "drift message in zsh   missing" "drift message in zsh   not loaded: ~/.zshrc doesn't load ~/.zshrc.local"
  assert_macs_parts_left_alone
  run_due_check
  assert_status 2
  assert_contains "$out" " chezmoi=drift behind=clean guard=clean drift_check=drift "
  assert_contains "$out" " notified=shell"
  assert_macs_parts_left_alone
}

test_linux_flow_setup_needs_no_homebrew() {
  linux_state
  unset STUB_CHEZMOI_STATUS
  rm "$sandbox/bin/brew"
  chezmoi_config "$state"
  PATH=$sandbox/bin:/usr/bin:/bin run_tty '' --after "Go ahead?" y -- "$tool" setup
  assert_status 0
  assert_order "$out" "This machine is already set up from $state" "Setup complete."
}

test_linux_flow_help_says_what_is_for_macs() {
  local command note="On Linux, macelium manages dotfiles only."
  for command in "" setup diff resolve scheduled-check "config ignored"; do
    # shellcheck disable=SC2086 # the command's words
    MACELIUM_HARNESS_PLATFORM=darwin run help $command
    assert_not_contains "$out" "On Linux"
    # shellcheck disable=SC2086
    MACELIUM_HARNESS_PLATFORM=linux run help $command
    assert_contains "$out" "$note"
    assert_not_contains "$out" "this Mac"
  done
  MACELIUM_HARNESS_PLATFORM=linux run help history
  assert_not_contains "$out" "$note"
}

# Prints the line new shells print, or nothing.
drift_line() { tail -n +2 "$HOME/.local/state/macelium/drift-check"; }

test_linux_flow_setup_installs_the_drift_check_on_the_go_ahead_alone() {
  linux_state
  export STUB_SYSTEMD=$sandbox/systemd
  run_tty s n -- "$harness" __bootstrap "$state"
  assert_order "$out" "2 drift check items need installing." "Ready to apply" "Install" "drift message in zsh" "drift timer" "No changes made."
  [[ $(cat "$HOME/.zshrc") == mine ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
  local rel
  for rel in .zshrc.local .config/systemd .local/state/macelium/shell; do
    [[ ! -e $HOME/$rel ]] || fail "declined, and wrote ~/$rel"
  done
  assert_not_contains "$STUB_LOG" "systemctl --user enable"

  # Every file skipped.
  run_tty s y -- "$harness" __bootstrap "$state"
  assert_status 0
  assert_order "$STUB_LOG" "systemctl --user daemon-reload" "systemctl --user enable macelium.timer" "systemctl --user restart macelium.timer" "loginctl --no-ask-password enable-linger"
  assert_contains "$HOME/.zshrc.local" .local/state/macelium/shell/drift.zsh
  [[ -r $HOME/.local/state/macelium/shell/drift.zsh ]] || fail "no part for zsh"
  assert_contains "$HOME/.config/systemd/user/macelium.service" "ExecStart=%h/.local/bin/macelium scheduled-check"
  # What was skipped still counts.
  [[ $(drift_line) == "macelium: this machine has drifted from state. "*" Run \`macelium resolve\`." ]] || fail "the line: $(drift_line)"
}

test_linux_flow_the_summary_names_each_shell_of_the_drift_message() {
  linux_state
  export STUB_SYSTEMD=$sandbox/systemd
  printf 'mine\n' >"$HOME/.bashrc"
  run_tty s s n -- "$harness" __bootstrap "$state"
  assert_order "$out" "Ready to apply" "Install" "drift message in zsh" "drift message in bash" "drift timer" "No changes made."
}

test_linux_flow_the_line_that_loads_the_message_goes_in_the_state_repo() {
  linux_state
  unset STUB_CHEZMOI_STATUS
  printf 'shared\n' >"$HOME/.zshrc"
  synced .zshrc
  # Installs the part, with the change to the shared file skipped.
  run_tty s y -- "$tool" resolve
  assert_contains "$out" "Add the line that loads it"
  [[ $(cat "$HOME/.zshrc") == shared ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
  run diff
  assert_status 2
  assert_order "$out" "load ~/.zshrc.local (asked on its own)" "drift message in zsh   not loaded: ~/.zshrc doesn't load ~/.zshrc.local"
  # Skipped again, there is nothing to go ahead with.
  run_tty s -- "$tool" resolve
  assert_contains "$out" "No changes made."
  assert_not_contains "$out" "Go ahead"
  [[ -n $(drift_line) ]] || fail "no line for what was skipped"

  run_tty m y y -- "$tool" resolve
  git -C "$state" show HEAD:home/dot_zshrc >"$sandbox/pushed"
  assert_contains "$sandbox/pushed" "[ ! -r ~/.zshrc.local ] || . ~/.zshrc.local"
}

# Runs setup up to the question that
# follows the sign-up page.
sign_up() {
  export MACELIUM_HARNESS_PLATFORM=linux STUB_GH_LOGIN=
  printf '#!/bin/bash\nexit 1\n' >"$sandbox/bin/gh"
  PATH=$sandbox/bin:/usr/bin:/bin run_tty '' '' '' "$eof" "$eof" -- "$tool" setup
  assert_contains "$out" "Create the account there, then come back and press Enter to sign in"
}

test_linux_flow_sign_up_prints_the_address() {
  sign_up
  assert_contains "$out" "You'll need a GitHub account: https://github.com/signup"
  sed 's/^echo "open /echo "xdg-open /' "$sandbox/bin/open" >"$sandbox/bin/xdg-open"
  chmod +x "$sandbox/bin/xdg-open"
  sign_up
  assert_contains "$out" "You'll need a GitHub account. Opening https://github.com/signup in your browser."
  # setup doesn't wait for it.
  local tries=50
  until grep -q '^xdg-open ' "$STUB_LOG" || ((--tries == 0)); do sleep 0.1; done
  assert_contains "$STUB_LOG" "xdg-open https://github.com/signup"
  if grep -q '^open ' "$STUB_LOG"; then fail "ran open"; fi
}

# GitHub at https://github.com/me/macelium-state, a private repo git reaches
# over HTTPS with the password "good" alone, which gh gives once signed in, and
# which the global git config names a helper of another machine for. git runs a
# stand-in for its HTTPS transport.
github_over_https() {
  export MACELIUM_HARNESS_PLATFORM=linux
  make_state macelium.conf $'contract 1\n' home/.keep ''
  unset STUB_SOURCE_PATH
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  local core f
  core=$(git --exec-path)
  mkdir "$sandbox/git-core"
  for f in "$core"/*; do ln -s "$f" "$sandbox/git-core/"; done
  rm -f "$sandbox/git-core/git-remote-https"
  cat >"$sandbox/git-core/git-remote-https" <<EOF
#!/bin/bash
if ! printf 'protocol=https\nhost=github.com\n\n' | GIT_TERMINAL_PROMPT=0 git credential fill 2>/dev/null | grep -qx password=good; then
  echo "fatal: could not read Username for 'https://github.com': terminal prompts disabled" >&2
  exit 128
fi
while read -r verb service; do
  case \$verb in
    capabilities) printf 'connect\n\n' ;;
    connect)
      echo "https \$service" >>"$STUB_LOG"
      echo
      unset GIT_DIR
      exec git "\${service#git-}" "$sandbox/state.git"
      ;;
  esac
done
EOF
  cat >"$sandbox/bin/gh" <<EOF
#!/bin/bash
echo "gh \$*" >>"\$STUB_LOG"
case "\$1 \$2" in
'auth status') [[ -e $sandbox/signed-in ]] ;;
'auth login')
  touch $sandbox/signed-in
  # What gh does when its own question is answered yes.
  git config --global credential.https://github.com.helper '!gh auth git-credential'
  ;;
'auth git-credential') printf 'username=me\npassword=good\n' ;;
'api --hostname') [[ \$* == *' user '* ]] && echo me ;;
'repo view')
  if [[ -n \$(git -C "$sandbox/state.git" for-each-ref) ]]; then empty=false; else empty=true; fi
  echo "{\"isEmpty\":\$empty,\"visibility\":\"PRIVATE\"}"
  ;;
*) exit 1 ;;
esac
EOF
  chmod +x "$sandbox/bin/gh" "$sandbox/git-core/git-remote-https"
  export GIT_EXEC_PATH=$sandbox/git-core
  printf '[user]\n\tname = Test\n\temail = test@example.com\n[credential "https://github.com"]\n\thelper = !/opt/homebrew/bin/no-such-gh auth git-credential\n' >"$HOME/.gitconfig"
  cp "$HOME/.gitconfig" "$sandbox/gitconfig-before"
  mkdir -p "$HOME/.config/macelium"
  # Not offered for the state repo.
  echo "file:.gitconfig" >"$HOME/.config/macelium/ignored"
  # Away from this checkout, whose own git config can name a helper.
  cd "$sandbox" || exit
  # chezmoi's config names the clone.
  clone=$HOME/state
  export STUB_SOURCE_PATH=$clone
  signed_in="git is set up to use this sign-in for macelium-state only. For your other repos, run gh auth setup-git."
}

# Checks that the clone reaches GitHub with gh's sign-in, and that the global
# git config is as it was.
assert_signed_in_for_the_clone_alone() {
  cmp -s "$HOME/.gitconfig" "$sandbox/gitconfig-before" || fail "the global config: $(cat "$HOME/.gitconfig")"
  assert_not_contains "$STUB_LOG" setup-git
  [[ $(git -C "$clone" config --local --get-all credential.https://github.com.helper) == $'\n'"!'$sandbox/bin/gh' auth git-credential" ]] ||
    fail "the clone's config: $(cat "$clone/.git/config")"
  git -C "$clone" fetch -q || fail "git can't fetch"
  git -C "$clone" push -q --no-verify origin HEAD:refs/heads/check || fail "git can't push"
}

test_linux_flow_signing_in_sets_git_up_for_the_state_repo_alone() {
  github_over_https
  run_tty y -- "$tool" setup me/macelium-state "$clone"
  assert_status 0
  assert_order "$out" "Signed in to GitHub as me" "$signed_in" "Cloning" "Setup complete."
  assert_order "$STUB_LOG" "gh auth login" "https git-upload-pack" "https git-receive-pack"
  assert_signed_in_for_the_clone_alone
  # gh moved since: setup sets it again, once.
  git -C "$clone" config --local --replace-all credential.https://github.com.helper ''
  git -C "$clone" config --local --add credential.https://github.com.helper "!'/gone/gh' auth git-credential"
  run_tty -- "$tool" resolve
  assert_contains "$out" "Run \`macelium setup\`."
  run_tty -- "$tool" setup me/macelium-state "$clone"
  assert_status 0
  assert_signed_in_for_the_clone_alone
}

test_linux_flow_a_new_state_repo_keeps_the_sign_in() {
  github_over_https
  rm -rf "$sandbox/state.git" "$state"
  git init -q --bare "$sandbox/state.git"
  run_tty '' me/macelium-state "$clone" '' '' -- "$tool" setup me/macelium-state "$clone"
  assert_contains "$out" "$signed_in"
  [[ -n $(git -C "$sandbox/state.git" for-each-ref) ]] || fail "nothing was pushed: $(cat "$out")"
  assert_signed_in_for_the_clone_alone
}

# Leaves no gh on PATH, this Mac's own included, and has the global git config
# name a helper that gives the password.
gh_gone_for_another_helper() {
  rm "$sandbox/bin/gh"
  git config --global --replace-all credential.https://github.com.helper '!printf "username=me\npassword=good\n" #'
  cp "$HOME/.gitconfig" "$sandbox/gitconfig-before"
  local dir
  mkdir "$sandbox/no-gh"
  for dir in ${PATH//:/ }; do
    [[ ! -x $dir/gh ]] || PATH=${PATH//"$dir"/"$sandbox/no-gh"}
  done
  for dir in git bash; do ln -sf "$(PATH=$PATH:/opt/homebrew/bin:/usr/local/bin command -v "$dir")" "$sandbox/no-gh/"; done
}

test_linux_flow_without_gh_git_uses_the_sign_in_it_has() {
  github_over_https
  gh_gone_for_another_helper
  run_tty -- "$tool" setup me/macelium-state "$clone"
  assert_status 0
  assert_not_contains "$out" "Sign in"
  cmp -s "$HOME/.gitconfig" "$sandbox/gitconfig-before" || fail "the global config changed"
  assert_not_contains "$clone/.git/config" credential
}

test_linux_flow_setup_takes_out_the_sign_in_of_a_gh_that_is_gone() {
  github_over_https
  run_tty y -- "$tool" setup me/macelium-state "$clone"
  assert_status 0
  assert_signed_in_for_the_clone_alone
  gh_gone_for_another_helper
  # The user's own, in the checkout.
  git -C "$clone" config --local --add credential.https://github.com.helper '!mine'
  if git -C "$clone" fetch -q 2>/dev/null; then fail "git fetched with a gh that is gone"; fi
  run_tty -- "$tool" setup me/macelium-state "$clone"
  assert_status 0
  assert_not_contains "$out" "Sign in"
  [[ $(git -C "$clone" config --local --get-all credential.https://github.com.helper) == '!mine' ]] ||
    fail "the clone's config: $(cat "$clone/.git/config")"
  git -C "$clone" fetch -q || fail "git can't fetch"
}

# GitHub's private repo at git@github.com:me/macelium-state, which its SSH key
# alone reads: HTTPS fails, and there is no gh.
github_over_ssh() {
  github_over_https
  gh_gone_for_another_helper
  git config --global --unset-all credential.https://github.com.helper
  cat >"$sandbox/bin/ssh" <<EOF
#!/bin/bash
echo "ssh \$*" >>"$STUB_LOG"
[[ \$* == *"git@github.com git-"*"'me/macelium-state'" ]] || exit 255
command=\${*: -1}
exec git "\$(sed 's/^git-//; s/ .*//' <<<"\$command")" "$sandbox/state.git"
EOF
  chmod +x "$sandbox/bin/ssh"
  unset GIT_SSH GIT_SSH_COMMAND
  ssh_url=git@github.com:me/macelium-state
}

assert_no_https_nor_gh() {
  assert_not_contains "$STUB_LOG" "https git-"
  assert_not_contains "$out" "needs gh"
  assert_not_contains "$out" "Signing in"
}

test_linux_flow_without_gh_a_private_github_repo_is_read_over_ssh() {
  github_over_ssh
  run_tty -- "$tool" setup "$ssh_url" "$clone"
  assert_status 0
  assert_order "$out" "==> Cloning $ssh_url" "Setup complete."
  assert_not_contains "$out" "HTTPS"
  assert_no_https_nor_gh
}

test_linux_flow_a_clone_made_over_https_takes_the_ssh_url_git_can_read() {
  github_over_ssh
  git clone -q "$sandbox/state.git" "$clone"
  git -C "$clone" remote set-url origin https://me:hunter2@github.com/Me/macelium-state
  run_tty -- "$tool" setup "$ssh_url" "$clone"
  assert_status 0
  assert_order "$out" "✔ Clone: $clone is already a clone of $ssh_url" \
    "$clone now uses $ssh_url in place of https://github.com/Me/macelium-state" "Setup complete."
  [[ $(git -C "$clone" remote get-url origin) == "$ssh_url" ]] || fail "origin: $(git -C "$clone" remote get-url origin)"
  assert_no_https_nor_gh
  run_tty -- "$tool" setup "$ssh_url" "$clone"
  assert_status 0
  assert_not_contains "$out" "now uses"
}

test_linux_flow_a_clone_made_over_https_stays_so_when_git_cant_read_the_ssh_url() {
  github_over_https
  run_tty y -- "$tool" setup me/macelium-state "$clone"
  assert_status 0
  printf '#!/bin/bash\nexit 255\n' >"$sandbox/bin/ssh"
  chmod +x "$sandbox/bin/ssh"
  unset GIT_SSH GIT_SSH_COMMAND
  run_tty -- "$tool" setup git@github.com:me/macelium-state "$clone"
  assert_status 0
  assert_not_contains "$out" "now uses"
  [[ $(git -C "$clone" remote get-url origin) == https://github.com/me/macelium-state ]] || fail "origin: $(git -C "$clone" remote get-url origin)"
  assert_signed_in_for_the_clone_alone
}

test_macos_flow_a_clone_made_over_https_stays_so() {
  github_over_ssh
  export MACELIUM_HARNESS_PLATFORM=darwin
  git clone -q "$sandbox/state.git" "$clone"
  git -C "$clone" remote set-url origin https://github.com/me/macelium-state
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/me/macelium-state
  run_tty "$eof" -- "$tool" setup "$ssh_url" "$clone"
  assert_contains "$out" "already a clone of me/macelium-state"
  assert_not_contains "$out" "now uses"
  [[ $(git -C "$clone" config remote.origin.url) == https://github.com/me/macelium-state ]] || fail "the origin changed"
}

test_linux_flow_without_gh_an_empty_github_repo_is_created_over_ssh() {
  github_over_ssh
  rm -rf "$sandbox/state.git" "$state"
  git init -q --bare "$sandbox/state.git"
  run_tty "$clone" '' '' -- "$tool" setup "$ssh_url" "$clone"
  assert_contains "$out" "$ssh_url is ready."
  [[ -n $(git -C "$sandbox/state.git" for-each-ref) ]] || fail "nothing was pushed: $(cat "$out")"
  assert_no_https_nor_gh
}

test_linux_flow_guided_an_empty_repos_checkout_made_over_https_takes_the_ssh_url() {
  github_over_ssh
  local clone=$HOME/git/new-state https=https://github.com/me/macelium-state
  rm -rf "$sandbox/state.git" "$state"
  git init -q --bare "$sandbox/state.git"
  git clone -q "$sandbox/state.git" "$clone"
  git -C "$clone" remote set-url origin "$https"
  run_tty "$down" "$ssh_url" "$clone" '' '' "$eof" -- "$tool" setup
  assert_took_ssh_url_and_pushed

  # The same checkout, as a run whose push did not happen leaves it.
  rm -rf "$sandbox/state.git"
  git init -q --bare "$sandbox/state.git"
  git -C "$clone" remote remove origin
  git -C "$clone" remote add origin "$https"
  rm -rf "$HOME/.config/chezmoi"
  run_tty "$down" "$ssh_url" "$eof" -- "$tool" setup
  assert_contains "$out" "Found a state repo not pushed yet at $clone."
  assert_took_ssh_url_and_pushed
}

assert_took_ssh_url_and_pushed() {
  assert_order "$out" "$clone now uses $ssh_url in place of $https" "==> Pushing $clone to $ssh_url" "$ssh_url is ready."
  [[ $(grep -c "now uses" "$out") == 1 ]] || fail "the origin's line is not printed once: $(cat "$out")"
  [[ $(git -C "$clone" remote get-url origin) == "$ssh_url" ]] || fail "origin: $(git -C "$clone" remote get-url origin)"
  [[ -n $(git -C "$sandbox/state.git" for-each-ref) ]] || fail "nothing was pushed: $(cat "$out")"
  assert_no_https_nor_gh
}

test_linux_flow_a_public_github_repo_named_over_ssh_is_said_to_be_public() {
  github_over_ssh
  rm -rf "$sandbox/state.git" "$state"
  git init -q --bare "$sandbox/state.git"
  # HTTPS reads it with no sign-in.
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/me/macelium-state
  run_tty "$clone" '' '' -- "$tool" setup "$ssh_url" "$clone"
  assert_order "$out" "$ssh_url is public: anyone can read it" "$ssh_url is ready."
}

test_linux_flow_without_gh_what_needs_it_says_how_to_get_it() {
  github_over_ssh
  local needs="needs gh to sign in to GitHub: see https://cli.github.com. Or give setup the state repo's SSH URL."
  run_tty -- "$tool" setup me/macelium-state "$clone"
  assert_status 3
  assert_contains "$out" "$needs"
  run_tty '' me "$eof" -- "$tool" setup
  assert_status 3
  assert_contains "$out" "$needs"
}

# The macOS flow signs in to GitHub for an SSH URL, and probes over HTTPS.
test_macos_flow_a_github_ssh_url_still_signs_in_with_gh() {
  github_over_ssh
  export MACELIUM_HARNESS_PLATFORM=darwin
  # shellcheck disable=SC2016 # the stub's own
  printf '#!/bin/bash\necho "gh $*" >>"$STUB_LOG"\nexit 1\n' >"$sandbox/bin/gh"
  chmod +x "$sandbox/bin/gh"
  run_tty -- "$tool" setup "$ssh_url" "$clone"
  assert_status 3
  assert_order "$STUB_LOG" "gh auth status" "gh auth login"
  assert_contains "$out" "stopped: git can't read me/macelium-state without a GitHub sign-in"
  assert_not_contains "$out" "needs gh"
  assert_not_contains "$STUB_LOG" "ssh "
}
