# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# What resolve and setup from an existing repo do alike: stop at any problem
# before the go-ahead, push before anything on this Mac changes, then write
# this Mac's records, then go on past what fails. Its stops are A6 of
# https://github.com/dbaggott/macelium/issues/176.

# Takes run_tty's answers. Runs resolve, or with $as setup the bootstrap of the
# checkout.
run_as() {
  if [[ $as == setup ]]; then
    run_tty "$@" -- "$harness" __bootstrap "$state"
  else
    run_tty "$@" -- "$tool" resolve
  fi
}

# Takes a function, and runs it with as resolve, then setup, each with no state
# repo yet and this Mac's own files gone.
each_command() {
  state=$sandbox/state
  for as in resolve setup; do
    chmod -R u+w "$HOME"
    rm -rf "$state" "$sandbox/state.git" "$sandbox/other" "$HOME"
    mkdir -p "$HOME"
    : >"$STUB_LOG"
    : >"$STUB_BREW_STDIN"
    "$1"
  done
}

# The state repo as each test starts, with a package this Mac lacks, a
# dotfile and a setting that differ, and a cask only this Mac has.
differing() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' macos.sh $'setting com.example.d k int 2\n'
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  export STUB_BREW_MISSING='Formula hello' STUB_BREW_UNLISTED_CASKS=firefox STUB_CHEZMOI_STATUS=$' M .zshrc\n'
  mkdir -p "$(own)"
}

own() { echo "$HOME/.config/macelium"; }

remote_head() { git --git-dir="$sandbox/state.git" rev-parse HEAD; }

# Takes a file and its content, and commits and pushes it from another Mac.
from_another_mac() {
  rm -rf "$sandbox/other"
  git clone -q "$sandbox/state.git" "$sandbox/other"
  printf '%s' "$2" >"$sandbox/other/$1"
  git -C "$sandbox/other" add -A
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -m "from another Mac"
  git -C "$sandbox/other" push -q
}

assert_mac_unchanged() {
  local call
  for call in "chezmoi apply" "brew bundle --file" "brew install" "brew uninstall" "defaults write" "mise -C $HOME install" "sudo"; do
    assert_not_contains "$STUB_LOG" "$call"
  done
  [[ -z $(ls "$(own)") ]] || fail "$as wrote $(ls "$(own)")"
}

# Takes the stop's lines. Checks them, and that the run changed nothing but
# for setup connecting this Mac, unless $unconnected is set.
assert_stopped_before() {
  assert_status 1
  local last="Nothing was changed. Run \`macelium $as\` again once that's fixed."
  if [[ $as == setup && -z ${unconnected:-} ]]; then
    last="This Mac is connected to state. Nothing else was changed. Run \`macelium resolve\` once that's fixed."
  fi
  assert_order "$out" "$@" "$last"
  assert_not_contains "$out" "Go ahead?"
  assert_mac_unchanged
}

stops_when_git_cannot_fetch() {
  differing
  mv "$sandbox/state.git" "$sandbox/gone.git"
  run_as
  unconnected=1 assert_stopped_before "stopped: couldn't fetch state" "does not appear to be a git repository" \
    "macelium needs a network connection to your state repo."
  assert_not_contains "$STUB_LOG" "chezmoi init"
  rm -rf "$sandbox/gone.git"
}
test_one_flow_stops_when_git_cannot_fetch() { each_command stops_when_git_cannot_fetch; }

# The remote takes fetches, and no push.
stops_when_git_cannot_push() {
  differing
  git -C "$state" config remote.origin.pushurl "ssh://git@git.example.com/me/state"
  export GIT_SSH_COMMAND='sh -c "echo git@git.example.com: Permission denied >&2; exit 255"'
  run_as
  unset GIT_SSH_COMMAND
  unconnected=1 assert_stopped_before "stopped: git can't push to ssh://git@git.example.com/me/state" "Permission denied" \
    "Check the SSH key or password git uses for git.example.com."
  assert_not_contains "$out" "Sign in to GitHub?"
}
test_one_flow_stops_when_git_cannot_push() { each_command stops_when_git_cannot_push; }

# git names the token itself when it is the user name in the URL.
stops_without_the_token_git_prints() {
  differing
  git -C "$state" config remote.origin.pushurl https://tok123@git.example.com/me/state
  local real
  real=$(PATH=${PATH#"$sandbox/bin:"} command -v git)
  cat >"$sandbox/bin/git" <<EOF
#!/bin/bash
if [[ \$* == *"push --dry-run"* ]]; then
  echo "fatal: could not read Password for 'https://tok123@git.example.com': terminal prompts disabled" >&2
  exit 128
fi
exec $real "\$@"
EOF
  chmod +x "$sandbox/bin/git"
  run_as
  rm "$sandbox/bin/git"
  unconnected=1 assert_stopped_before "stopped: git can't push to https://git.example.com/me/state" \
    "could not read Password for 'https://git.example.com'"
  assert_not_contains "$out" tok123
}
test_one_flow_stops_without_the_token_git_prints() { each_command stops_without_the_token_git_prints; }

# Has git refuse a push to GitHub, until gh has signed in, as it does over
# HTTPS with no credentials.
github_refuses_pushes() {
  local real
  real=$(PATH=${PATH#"$sandbox/bin:"} command -v git)
  git -C "$state" config remote.origin.pushurl https://github.com/example/state
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global "url.file://$sandbox/state.git.insteadOf" https://github.com/example/state
  cat >"$sandbox/bin/git" <<EOF
#!/bin/bash
if [[ \$* == *"push --dry-run"* && ! -e $sandbox/signed-in ]]; then
  echo "fatal: could not read Username for 'https://github.com': terminal prompts disabled" >&2
  exit 128
fi
exec $real "\$@"
EOF
  cat >"$sandbox/bin/gh" <<EOF
#!/bin/bash
echo "gh \$*" >>"\$STUB_LOG"
case "\$1 \$2" in
'auth status') [[ -e $sandbox/signed-in ]] ;;
'auth login') touch $sandbox/signed-in ;;
'auth setup-git') ;;
'api user' | 'api --hostname') [[ \$* == *user* ]] && echo example ;;
*) exit 1 ;;
esac
EOF
  chmod +x "$sandbox/bin/git" "$sandbox/bin/gh"
}

test_one_flow_resolve_says_how_to_sign_in_when_git_cannot_push_to_github() {
  as=resolve
  differing
  github_refuses_pushes
  run_as
  assert_stopped_before "stopped: git can't push to example/state" "could not read Username" "Run \`gh auth login\` and \`gh auth setup-git\`."
  assert_not_contains "$STUB_LOG" "gh auth login"
}

test_one_flow_setup_has_a_github_user_sign_in_to_push_and_declining_stops_it() {
  as=setup
  differing
  github_refuses_pushes
  run_as n
  unconnected=1 assert_stopped_before "macelium needs to push to example/state. Sign in to GitHub?" \
    "stopped: git can't push to example/state" "Run \`gh auth login\` and \`gh auth setup-git\`."
  assert_not_contains "$STUB_LOG" "gh auth login"
  assert_not_contains "$STUB_LOG" "chezmoi init"
  run_as y --after "── Files ─" s s s s
  assert_status 0
  assert_order "$STUB_LOG" "gh auth login" "gh auth setup-git" "chezmoi init"
}

pulls_ahead_commits_without_asking() {
  differing
  from_another_mac Brewfile $'brew "hello"\nbrew "jq"\n'
  run_as --after "── Files ─" s s s s
  assert_status 0
  assert_order "$out" "Pulled 1 commit from state:" "from another Mac" "── Files ─"
  assert_not_contains "$out" "Pull them now?"
  if [[ $as == resolve ]]; then
    assert_contains "$HOME/Library/Logs/macelium/resolve.log" "Pulled 1 commit from state"
    assert_not_contains "$HOME/Library/Logs/macelium/resolve.log" "from another Mac"
  fi
}
test_one_flow_pulls_ahead_commits_without_asking() { each_command pulls_ahead_commits_without_asking; }

pulls_multiple_ahead_commits_without_asking() {
  differing
  from_another_mac Brewfile $'brew "hello"\nbrew "jq"\n'
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m "another change from another Mac"
  git -C "$sandbox/other" push -q
  run_as --after "── Files ─" s s s s
  assert_status 0
  assert_order "$out" "Pulled 2 commits from state:" "another change from another Mac" "from another Mac" "── Files ─"
  assert_not_contains "$out" "Pull them now?"
}
test_one_flow_pulls_multiple_ahead_commits_without_asking() { each_command pulls_multiple_ahead_commits_without_asking; }

fast_forward_failure_stops_the_run() {
  differing
  from_another_mac Brewfile $'brew "hello"\nbrew "jq"\n'
  local head real_git
  head=$(git -C "$state" rev-parse HEAD)
  real_git=$(command -v git)
  # shellcheck disable=SC2016 # the script expands it
  printf '#!/bin/bash\nreal_git=%q\nif [[ " $* " == *" merge --ff-only "* ]]; then\n  echo "injected fast-forward failure" >&2\n  exit 1\nfi\nexec "$real_git" "$@"\n' "$real_git" >"$sandbox/bin/git"
  chmod +x "$sandbox/bin/git"
  hash -r
  if [[ $as == setup ]]; then run_as y; else run_as; fi
  assert_stopped_before "stopped: couldn't pull state" "injected fast-forward failure"
  assert_not_contains "$out" "Pulled"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" ]] || fail "the failed pull moved the checkout"
}
test_one_flow_resolve_stops_when_the_fast_forward_fails() {
  as=resolve
  state=$sandbox/state
  chmod -R u+w "$HOME"
  rm -rf "$HOME"
  mkdir -p "$HOME"
  fast_forward_failure_stops_the_run
}
test_one_flow_setup_stops_when_the_fast_forward_fails() {
  as=setup
  state=$sandbox/state
  chmod -R u+w "$HOME"
  rm -rf "$HOME"
  mkdir -p "$HOME"
  fast_forward_failure_stops_the_run
}

stops_when_a_section_cannot_be_checked() {
  differing
  STUB_BREW_INSTALLED_FAILS=1 run_as
  assert_stopped_before "stopped: couldn't check Homebrew"
  assert_not_contains "$out" "── Files"
}
stops_when_the_settings_list_cannot_be_read() {
  differing
  chmod 000 "$state/macos.sh"
  run_as
  chmod 644 "$state/macos.sh"
  # git can't read it to say whether it changed, and setup reads that before
  # it connects this Mac.
  unconnected=1 assert_stopped_before "stopped: couldn't read state's uncommitted changes" "macos.sh"
}
test_one_flow_stops_when_the_settings_list_cannot_be_read() { each_command stops_when_the_settings_list_cannot_be_read; }

test_one_flow_stops_when_a_section_cannot_be_checked() { each_command stops_when_a_section_cannot_be_checked; }

# It passes on a clone that is merely behind, which pulls before comparing.
leaves_no_branch_behind() {
  differing
  from_another_mac more x
  run_as --after "── Files ─" s s s s
  assert_status 0
  [[ $(git --git-dir="$sandbox/state.git" for-each-ref refs/heads | wc -l | tr -d ' ') == 1 ]] || fail "the push check left a branch"
}
test_one_flow_push_check_passes_behind_and_leaves_no_branch() { each_command leaves_no_branch_behind; }

# Chooses something of each kind: the dotfile, the setting and the package
# from the repo, and the cask to the repo.
choose_all() { run_as r m r r y "$@"; }

declining_the_commit_changes_nothing() {
  differing
  local head
  head=$(remote_head)
  choose_all n
  assert_status 1
  assert_order "$out" "Commit this and push it to" "stopped: nothing was committed: declined at the review" "Nothing on this Mac was changed."
  [[ $(remote_head) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
  assert_mac_unchanged
}
test_one_flow_declining_the_commit_changes_nothing() { each_command declining_the_commit_changes_nothing; }

# The remote refuses each push but a dry run, while $sandbox/refuse is there.
refuse_pushes() {
  touch "$sandbox/refuse"
  printf '#!/bin/sh\n[ ! -e "%s" ] || { echo "no pushes today" >&2; exit 1; }\n' "$sandbox/refuse" >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
}

failed_push() {
  differing
  refuse_pushes
  choose_all y
  assert_status 1
  assert_order "$out" "stopped: couldn't push to state" "no pushes today" "Your changes are committed in $state, but not pushed." \
    "Nothing else was changed. Run \`macelium resolve\` to pick up from here."
  assert_mac_unchanged
  rm "$sandbox/refuse"
  : >"$STUB_LOG"
}

pushes_the_commit_never_pushed() {
  failed_push
  from_another_mac more x
  export STUB_BREW_UNLISTED_CASKS=
  run_as p --after "── Files ─" s s s s
  assert_status 0
  assert_order "$out" "state has 1 commit that was never pushed:" "macelium: adopt 1 change" "Push it, and go on  p" "Undo it, and go on  u" "Stop here  x"
  assert_not_contains "$out" "Pull them now?"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:Brewfile) == *firefox* && $(git --git-dir="$sandbox/state.git" log -2 --format=%s | tail -n 1) == "from another Mac" ]] ||
    fail "pushed: $(git --git-dir="$sandbox/state.git" log --oneline)"
}
test_one_flow_pushes_a_commit_never_pushed_on_top_of_a_newer_one() { each_command pushes_the_commit_never_pushed; }

undoes_or_stops_at_the_commit_never_pushed() {
  failed_push
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_as x
  assert_status 1
  assert_mac_unchanged
  [[ $(git -C "$state" rev-parse HEAD) == "$head" ]] || fail "Stop here moved the checkout"
  run_as u --after "── Files ─" s s s s
  assert_contains "$out" "Undid $head"
  [[ $(git -C "$state" rev-parse HEAD) == "$(remote_head)" && $(cat "$state/Brewfile") == 'brew "hello"' ]] || fail "not undone"
}
test_one_flow_undoes_or_stops_at_a_commit_never_pushed() { each_command undoes_or_stops_at_the_commit_never_pushed; }

offers_undo_and_stop_after_a_conflict() {
  failed_push
  from_another_mac Brewfile $'brew "other"\n'
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_as p x
  assert_status 1
  assert_order "$out" "Push it, and go on  p" "Couldn't put it on top of state's newer commits, so nothing was changed:" "Undo it, and go on  u" "Stop here  x"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed"
  assert_mac_unchanged
}
test_one_flow_offers_undo_and_stop_when_a_replay_conflicts() { each_command offers_undo_and_stop_after_a_conflict; }

never_undoes_a_commit_made_by_hand() {
  differing
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m "by hand"
  run_as x
  assert_status 1
  assert_order "$out" "by hand" "Push it, and go on  p" "Stop here  x"
  assert_not_contains "$out" "Undo it"
}
test_one_flow_never_offers_to_undo_a_commit_made_by_hand() { each_command never_undoes_a_commit_made_by_hand; }

# A merge and a value this Mac keeps for itself, with a push that fails.
failed_push_keeps_a_merge_and_an_own_value() {
  local base=$'one\ntwo\nthree\nfour\nfive\n' mac=$'ONE\ntwo\nthree\nfour\nfive\n'
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed int 2\n' .chezmoiroot $'home\n' home/dot_plain "$base"
  printf '%s' "$mac" >"$HOME/.plain"
  synced .plain "$base"
  from_another_mac home/dot_plain $'one\ntwo\nthree\nfour\nFIVE\n'
  git -C "$state" pull -q
  mkdir -p "$(own)" "$sandbox/defaults"
  echo 'setting com.example.mac speed int 3' >"$(own)/macos.local.sh"
  printf '<plist version="1.0"><dict><key>speed</key><integer>5</integer></dict></plist>\n' >"$sandbox/defaults/com.example.mac.plist"
  export STUB_DEFAULTS_DIR=$sandbox/defaults STUB_CHEZMOI_STATUS=$'MM .plain\n' STUB_CHEZMOI_SOURCES=$'.plain\tdot_plain' \
    STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  refuse_pushes
  run_as b --after "Complete merge" "" m y y
  assert_status 1
  assert_contains "$out" "stopped: couldn't push to state"
  [[ $(git -C "$state" show HEAD:home/dot_plain) == $'ONE\ntwo\nthree\nfour\nFIVE' ]] || fail "committed: $(git -C "$state" show HEAD:home/dot_plain)"
  [[ $(cat "$HOME/.plain") == "${mac%$'\n'}" ]] || fail "the merge was written: $(cat "$HOME/.plain")"
  [[ $(cat "$(own)/macos.local.sh") == 'setting com.example.mac speed int 3' ]] || fail "macos.local.sh: $(cat "$(own)/macos.local.sh")"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}
test_one_flow_a_failed_push_keeps_a_merge_and_an_own_value_off_this_mac() { each_command failed_push_keeps_a_merge_and_an_own_value; }

goes_on_past_one_cask_script_and_setting() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "figma"\nbrew "hello"\n' \
    macos.sh $'setting com.example.d bad int 2\nsetting com.example.d good int 2\n' \
    apps/figma/after-apply $'echo "figma hook ran" >>"$STUB_LOG"\n' apps/one/after-apply $'echo "one hook ran" >>"$STUB_LOG"\n'
  export STUB_BREW_MISSING=$'Cask figma\nFormula hello' STUB_BREW_BUNDLE_FAILS=1 STUB_DEFAULTS_WRITE_FAILS=bad \
    STUB_BREW_BUNDLE_OUTPUT=$'Installing figma has failed!\nError: Download failed on Cask \'figma\'' \
    STUB_CHEZMOI_STATUS=$' R bad.sh\n R good.sh\n' STUB_CHEZMOI_APPLY_FAILS="$HOME/bad.sh"
  run_as r r r r y
  assert_status 1
  assert_order "$STUB_LOG" "chezmoi apply --force --recursive=false $HOME/good.sh" "brew bundle --file=-" "defaults write com.example.d good" "one hook ran"
  assert_not_contains "$STUB_LOG" "figma hook ran"
  assert_order "$out" "/bad.sh: chezmoi: apply failed" "cask figma: Download failed on Cask 'figma'" "setting com.example.d bad: could not write it" \
    "── Not run, because something they need failed (1)" "  figma's after-apply hook" "Everything else is done. Run \`macelium resolve\` to try again."
}
test_one_flow_goes_on_past_a_cask_a_script_and_a_setting_that_fail() { each_command goes_on_past_one_cask_script_and_setting; }

# Takes the file, then run_as's answers, which keep something in it.
assert_stops_at_unwritable() {
  local file=$1
  shift
  mkdir -p "$(dirname "$file")"
  touch "$file"
  chmod 400 "$file"
  run_as "$@"
  assert_status 1
  assert_order "$out" "stopped: couldn't write ~/${file#"$HOME/"}" "permission denied" "── Not run (" "Run \`macelium resolve\` again once that's fixed."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "defaults write"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
}

stops_at_an_unwritable_brewfile_local() {
  differing
  export STUB_BREW_MISSING=
  assert_stops_at_unwritable "$(own)/Brewfile.local" r e l '' r y
}
test_one_flow_stops_at_an_unwritable_brewfile_local() { each_command stops_at_an_unwritable_brewfile_local; }

stops_at_an_unwritable_macos_local_sh() {
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed int 2\n'
  mkdir -p "$sandbox/defaults"
  printf '<plist version="1.0"><dict><key>speed</key><integer>5</integer></dict></plist>\n' >"$sandbox/defaults/com.example.mac.plist"
  export STUB_DEFAULTS_DIR=$sandbox/defaults STUB_CHEZMOI_STATUS=$' M .zshrc\n'
  assert_stops_at_unwritable "$(own)/macos.local.sh" r e l '' y
}
test_one_flow_stops_at_an_unwritable_macos_local_sh() { each_command stops_at_an_unwritable_macos_local_sh; }

stops_at_an_unwritable_mise_config() {
  make_state macelium.conf $'contract 1\n'
  real_mise
  mkdir -p "$HOME/.config/mise"
  printf '[tools]\ngo = "1.23"\n' >"$HOME/.config/mise/config.toml"
  export STUB_CHEZMOI_MANAGED=$'.config/mise/config.toml\n' STUB_CHEZMOI_STATUS=$' M .zshrc\n'
  assert_stops_at_unwritable "$HOME/.config/mise/config.local.toml" r e i '' y
}
test_one_flow_stops_at_an_unwritable_mise_config() { each_command stops_at_an_unwritable_mise_config; }

# A mise config the run writes from a home that had none requests a tool this
# Mac lacks, which the run installs, though mise's check, made before the file
# was written, had nothing to install.
installs_what_a_mise_config_written_in_the_run_newly_requests() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' \
    home/dot_config/mise/config.toml $'[tools]\nzig = "0.9"\n'
  real_mise
  export STUB_CHEZMOI_SOURCES=$'.config/mise/config.toml\tdot_config/mise/config.toml' \
    STUB_CHEZMOI_MANAGED=$'.config\n.config/mise\n.config/mise/config.toml\n' STUB_CHEZMOI_APPLY_COPIES=1
  run_as r y
  assert_status 0
  assert_not_contains "$out" "── mise ─"
  assert_contains "$STUB_LOG" "mise -C $HOME install zig@0.9"
}
test_one_flow_installs_what_a_mise_config_written_in_the_run_newly_requests() { each_command installs_what_a_mise_config_written_in_the_run_newly_requests; }

leaves_a_declined_hand_edit_undecided() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$(own)"
  printf 'brew "wget",\n  args: ["x"]\nbrew "jq"\n' >"$(own)/Brewfile.local"
  export STUB_BREW_MISSING='Formula wget' STUB_CHEZMOI_STATUS=$' M .zshrc\n'
  run_as r l y n
  assert_status 0
  assert_order "$out" "Open $(own)/Brewfile.local in your editor to make the change yourself?" "left undecided: Formula wget needs to be installed."
  assert_contains "$STUB_LOG" "chezmoi apply --force"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  [[ $(head -n 1 "$(own)/Brewfile.local") == 'brew "wget",' ]] || fail "Brewfile.local changed"
}
test_one_flow_leaves_a_declined_hand_edit_undecided_and_does_the_rest() { each_command leaves_a_declined_hand_edit_undecided; }

leaves_out_an_undecided_extension() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$(own)"
  printf 'brew "jq"\nvscode "me.ext" if OS.mac?\n' >"$(own)/Brewfile.local"
  export STUB_BREW_MISSING=$'Formula jq\nVSCode Extension me.ext'
  run_as o l y n
  assert_status 0
  assert_contains "$out" "left undecided: VSCode Extension me.ext needs to be installed."
  [[ $(brew_bundle_stdin 1) == 'brew "jq"' ]] || fail "local bundle: $(brew_bundle_stdin 1)"
}
test_one_flow_leaves_an_undecided_extension_out_of_brewfile_local() { each_command leaves_out_an_undecided_extension; }

# An undecided entry Brewfile.local lists across lines holds up nothing else
# of it.
runs_the_rest_past_an_undecided_extension() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$(own)"
  printf 'brew "jq"\nbrew "tree"\nvscode "me.ext" if OS.mac? &&\n  true\n' >"$(own)/Brewfile.local"
  export STUB_BREW_MISSING=$'Formula jq\nVSCode Extension me.ext' STUB_BREW_OUTDATED='Formula tree'
  run_as o l u y n
  assert_status 0
  assert_contains "$out" "left undecided: VSCode Extension me.ext needs to be installed."
  [[ $(brew_bundle_stdin 1) == $'brew "jq"\nbrew "tree"' ]] || fail "local bundle: $(brew_bundle_stdin 1)"
}
test_one_flow_runs_the_rest_past_an_undecided_extension() { each_command runs_the_rest_past_an_undecided_extension; }

names_this_mac_in_the_commit() {
  differing
  STUB_COMPUTER_NAME='' choose_all y
  assert_status 0
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format='%(trailers:key=Macelium-Mac,valueonly)') == "$(hostname)" ]] ||
    fail "message: $(git --git-dir="$sandbox/state.git" log -1 --format=%B)"
  assert_not_contains "$out" "How do you want to set up this Mac?"
  assert_not_contains "$STUB_LOG" "sudo"
}
test_one_flow_names_this_mac_in_the_commit_by_its_host_name_without_another() { each_command names_this_mac_in_the_commit; }

# git blames the sign-in for an archived repo, which signing in can't fix.
test_one_flow_names_an_archived_repo_rather_than_the_sign_in() {
  as=setup
  differing
  github_refuses_pushes
  github_api repos/example/state '{"archived": true, "permissions": {"admin": true, "push": true}}'
  cp "$root/tests/stubs/gh" "$sandbox/bin/gh"
  run_as
  assert_status 1
  assert_contains "$out" "stopped: github.com/example/state won't accept macelium's pushes"
  assert_contains "$out" "archived"
  assert_not_contains "$out" "Sign in to GitHub?"
}

test_one_flow_reads_a_manifest_that_a_replay_brought() {
  as=resolve
  failed_push
  from_another_mac macelium.conf $'contract 99\n'
  run_as p
  assert_status 1
  assert_contains "$out" "is written to contract 99"
  assert_not_contains "$out" "── Files"
}

# Changes never committed in the checkout: an edited, a staged and an
# untracked file.
hand_changes() {
  differing
  echo '# mine' >>"$state/Brewfile"
  echo staged >"$state/staged"
  git -C "$state" add staged
  echo untracked >"$state/untracked"
}

# Takes what the checkout's status and index were. Checks they still are.
assert_checkout_as() {
  [[ $(git -C "$state" status --porcelain) == "$1" ]] || fail "the status changed: $(git -C "$state" status --porcelain)"
  [[ $(git -C "$state" write-tree 2>/dev/null) == "$2" ]] || fail "the index changed"
}

shows_changes_never_committed_first() {
  hand_changes
  local st tree head
  st=$(git -C "$state" status --porcelain) tree=$(git -C "$state" write-tree) head=$(git -C "$state" rev-parse HEAD)
  run_as x
  assert_status 1
  assert_order "$out" "state has changes that were never committed (3 files)" "Brewfile" "staged" "untracked" \
    "+# mine" "Commit and push them, and go on  c" "Stash them, and go on  s" "Stop here  x"
  assert_not_contains "$out" "── Files"
  assert_not_contains "$out" "Show the whole diff"
  assert_checkout_as "$st" "$tree"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" ]] || fail "it committed"
  assert_mac_unchanged
}
test_one_flow_shows_changes_never_committed_first_and_stops() { each_command shows_changes_never_committed_first; }

ignores_what_git_ignores() {
  differing
  echo ignored >>"$state/.git/info/exclude"
  echo x >"$state/ignored"
  run_as --after "── Files ─" s s s s
  assert_status 0
  assert_not_contains "$out" "never committed"
}
test_one_flow_has_no_screen_for_what_git_ignores() { each_command ignores_what_git_ignores; }

# Two more files, committed and pushed, to delete.
with_files_to_delete() {
  echo one >"$state/gone-staged"
  echo two >"$state/gone"
  git -C "$state" add gone-staged gone
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m "files to delete"
  git -C "$state" push -q
}

commits_and_pushes_them() {
  differing
  with_files_to_delete
  from_another_mac more x
  echo '# mine' >>"$state/Brewfile"
  echo staged >"$state/staged"
  git -C "$state" add staged
  echo untracked >"$state/untracked"
  git -C "$state" rm -q gone-staged
  rm "$state/gone"
  run_as c --after "── Files ─" s s s s
  assert_status 0
  assert_not_contains "$out" "Commit this and push it to"
  assert_not_contains "$out" "never pushed"
  local remote=$sandbox/state.git
  [[ $(git --git-dir="$remote" log -1 --format=%B) == "Commit changes made by hand" ]] || fail "pushed: $(git --git-dir="$remote" log -1 --format=%B)"
  [[ $(git --git-dir="$remote" log -1 --skip=1 --format=%s) == "from another Mac" ]] || fail "not on top of the newer commit"
  [[ $(git --git-dir="$remote" ls-tree --name-only HEAD | tr '\n' ' ') == "Brewfile macelium.conf macos.sh more staged untracked " ]] ||
    fail "the commit has $(git --git-dir="$remote" ls-tree --name-only HEAD | tr '\n' ' ')"
  [[ $(git --git-dir="$remote" show HEAD:Brewfile) == *'# mine' ]] || fail "the edit is not in it"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "left: $(git -C "$state" status --porcelain)"
}
test_one_flow_commits_and_pushes_changes_never_committed() { each_command commits_and_pushes_them; }

stops_at_a_secret_with_nothing_committed() {
  hand_changes
  echo 'export DB_PASSWORD=hunter2' >"$state/secret.sh"
  local st tree head
  st=$(git -C "$state" status --porcelain) tree=$(git -C "$state" write-tree) head=$(git -C "$state" rev-parse HEAD)
  run_as c "$down"
  assert_status 1
  assert_order "$out" "Commit and push them" "Finding:     export DB_PASSWORD=REDACTED" "Include these lines?" "stopped: nothing was committed"
  assert_checkout_as "$st" "$tree"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && ! -e $state/.gitleaksignore ]] || fail "it committed, or wrote .gitleaksignore"
  assert_mac_unchanged
}
test_one_flow_stops_at_a_secret_in_changes_never_committed() { each_command stops_at_a_secret_with_nothing_committed; }

# The Brewfile staged, then edited again, conflicting with another Mac's.
takes_the_commit_back_on_a_conflict() {
  differing
  from_another_mac Brewfile $'brew "theirs"\n'
  echo 'brew "staged"' >"$state/Brewfile"
  git -C "$state" add Brewfile
  echo 'brew "mine"' >"$state/Brewfile"
  local st tree head
  st=$(git -C "$state" status --porcelain) tree=$(git -C "$state" write-tree) head=$(git -C "$state" rev-parse HEAD)
  run_as c x
  assert_status 1
  assert_order "$out" "These changes conflict with newer commits in state, so they weren't committed:" \
    "Stash them, and go on  s" "Stop here  x"
  sed -n '/conflict with newer commits/,$p' "$out" >"$sandbox/after"
  assert_not_contains "$sandbox/after" "Commit and push them"
  assert_checkout_as "$st" "$tree"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && $(cat "$state/Brewfile") == 'brew "mine"' ]] || fail "the checkout changed"
  [[ $(git --git-dir="$sandbox/state.git" log -1 --format=%s) == "from another Mac" ]] || fail "it pushed"
  assert_mac_unchanged
}
test_one_flow_takes_the_commit_back_when_changes_never_committed_conflict() { each_command takes_the_commit_back_on_a_conflict; }

warns_of_an_allowlist_edit() {
  differing
  echo 0123abcd >"$state/.gitleaksignore"
  run_as x
  assert_order "$out" "never committed" "0123abcd" "These changes edit the secret scan's allowlist: .gitleaksignore." "Stop here  x"
}
test_one_flow_warns_of_an_allowlist_edit_never_committed() { each_command warns_of_an_allowlist_edit; }

keeps_the_commit_when_the_push_fails() {
  hand_changes
  refuse_pushes
  run_as c
  assert_status 1
  assert_order "$out" "stopped: couldn't push to state" "no pushes today"
  [[ $(git -C "$state" log -1 --format=%B) == "Commit changes made by hand" ]] || fail "the commit is gone"
  assert_mac_unchanged
  rm "$sandbox/refuse"
  run_as x
  assert_order "$out" "state has 1 commit that was never pushed:" "Commit changes made by hand" "Push it, and go on  p" "Stop here  x"
  assert_not_contains "$out" "Undo it"
}
test_one_flow_keeps_the_commit_of_changes_never_committed_when_the_push_fails() { each_command keeps_the_commit_when_the_push_fails; }

stashes_them() {
  hand_changes
  run_as s --after "── Files ─" s s s s
  assert_status 0
  assert_contains "$out" "Stashed. To get them back, run: git -C $state stash pop --index"
  assert_contains "$HOME/Library/Logs/macelium/$as.log" "Stashed the changes never committed"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "left: $(git -C "$state" status --porcelain)"
  git -C "$state" stash pop -q --index
  [[ $(git -C "$state" diff --cached --name-only) == staged && $(tail -n 1 "$state/Brewfile") == '# mine' && -e $state/untracked ]] ||
    fail "not got back: $(git -C "$state" status --porcelain)"
}
test_one_flow_stashes_changes_never_committed() { each_command stashes_them; }

# The manifest, edited to name another Brewfile, is stashed with it.
stashes_a_manifest_edit_out_of_the_run() {
  differing
  printf 'contract 1\nbrewfile Brewfile.mine\n' >"$state/macelium.conf"
  echo 'brew "mine"' >"$state/Brewfile.mine"
  run_as s --after "── Files ─" s s s s
  assert_status 0
  sed -n '/Stashed/,$p' "$out" >"$sandbox/after"
  assert_contains "$sandbox/after" hello
  assert_not_contains "$STUB_LOG" Brewfile.mine
}
test_one_flow_stashes_a_manifest_edit_out_of_the_run() { each_command stashes_a_manifest_edit_out_of_the_run; }

# One with a commit, which git add would take as a broken gitlink, and one
# with none, which git add refuses.
stops_at_a_repo_inside_the_checkout() {
  differing
  git init -q "$state/nested"
  git -C "$state/nested" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m nested
  git init -q "$state/empty"
  run_as
  unconnected=1 assert_stopped_before "stopped: empty, nested in state are git repos of their own" \
    "macelium can neither commit nor stash them. Move them out of $state, or delete them."
  assert_not_contains "$out" "Commit and push them"
}
test_one_flow_stops_at_a_git_repo_inside_the_checkout() { each_command stops_at_a_repo_inside_the_checkout; }

# A commit never pushed, then the changes committed, and a stop at the
# question about both.
takes_the_commit_back_on_a_stop_before_the_push() {
  hand_changes
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m "by hand"
  local st tree head
  st=$(git -C "$state" status --porcelain) tree=$(git -C "$state" write-tree) head=$(git -C "$state" rev-parse HEAD)
  run_as c x
  assert_status 1
  assert_order "$out" "Commit and push them" "state has 2 commits that were never pushed:" "Commit changes made by hand" "by hand" "Stop here  x" "Nothing was changed."
  assert_checkout_as "$st" "$tree"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" ]] || fail "the commit stayed"
  assert_mac_unchanged
}
test_one_flow_takes_the_commit_back_on_a_stop_before_the_push() { each_command takes_the_commit_back_on_a_stop_before_the_push; }

shows_and_commits_a_rename() {
  differing
  with_files_to_delete
  git -C "$state" mv gone renamed
  run_as c --after "── Files ─" s s s s
  assert_status 0
  assert_order "$out" "never committed (2 files)" "1 of 2 · gone · removed" "2 of 2 · renamed · new"
  assert_not_contains "$out" "Commit this and push it to"
  [[ $(git --git-dir="$sandbox/state.git" ls-tree --name-only HEAD | tr '\n' ' ') == "Brewfile gone-staged macelium.conf macos.sh renamed " ]] ||
    fail "the commit has $(git --git-dir="$sandbox/state.git" ls-tree --name-only HEAD | tr '\n' ' ')"
}
test_one_flow_shows_and_commits_a_rename() { each_command shows_and_commits_a_rename; }

# The Brewfile edited and staged, then put back as it was.
offers_no_commit_of_staged_changes_alone() {
  differing
  echo '# mine' >>"$state/Brewfile"
  git -C "$state" add Brewfile
  git -C "$state" show HEAD:Brewfile >"$state/Brewfile"
  run_as s --after "── Files ─" s s s s
  assert_status 0
  assert_order "$out" "state has staged changes that were never committed (1 file)" "+# mine" \
    "only what is staged differs, so there is nothing to commit." "Stash them, and go on  s" "Stop here  x"
  assert_not_contains "$out" "Commit and push them"
  git -C "$state" stash pop -q --index
  [[ $(git -C "$state" show :Brewfile) == *'# mine' ]] || fail "the staged edit is not got back"
}
test_one_flow_offers_no_commit_of_staged_changes_alone() { each_command offers_no_commit_of_staged_changes_alone; }

# A file staged as new, then deleted, is in neither HEAD nor the files. git
# stashes the staged file, and pop puts it back in the files too.
stashes_a_file_staged_then_deleted() {
  differing
  echo new >"$state/new"
  git -C "$state" add new
  rm "$state/new"
  run_as s --after "── Files ─" s s s s
  assert_status 0
  assert_order "$out" "state has staged changes that were never committed (1 file)" \
    "only what is staged differs, so there is nothing to commit." "Stash them, and go on  s"
  git -C "$state" stash pop -q --index
  [[ $(git -C "$state" status --porcelain) == "A  new" ]] || fail "not got back: $(git -C "$state" status --porcelain)"
}
test_one_flow_stashes_a_file_staged_then_deleted() { each_command stashes_a_file_staged_then_deleted; }

stops_mid_rebase_or_merge() {
  differing
  from_another_mac Brewfile $'brew "theirs"\n'
  echo 'brew "mine"' >"$state/Brewfile"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -am mine
  git -C "$state" -c user.name=test -c user.email=test@example.com pull -q --rebase >/dev/null 2>&1 && fail "the rebase did not stop"
  run_as
  unconnected=1 assert_stopped_before "stopped: state is in the middle of a rebase" "Finish it with \`git -C $state rebase --continue\`"
  assert_not_contains "$out" "never committed"
  git -C "$state" rebase --abort
  git -C "$state" -c user.name=test -c user.email=test@example.com pull -q --no-rebase >/dev/null 2>&1 && fail "the merge did not stop"
  run_as
  unconnected=1 assert_stopped_before "stopped: state is in the middle of a merge" "or abort it with \`git -C $state merge --abort\`"
  git -C "$state" merge --abort
  git -C "$state" bisect start >/dev/null
  run_as
  unconnected=1 assert_stopped_before "stopped: state is in the middle of a bisect" "End it with \`git -C $state bisect reset\`."
  git -C "$state" bisect reset >/dev/null 2>&1
  # Two commits cherry-picked, paused after the first, whose conflict was
  # resolved and committed.
  local mine
  mine=$(git -C "$state" rev-parse HEAD)
  git -C "$state" reset -q --hard HEAD~1
  echo extra >"$state/extra"
  git -C "$state" add extra
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m extra
  git -C "$state" reset -q --hard origin/HEAD
  git -C "$state" -c user.name=test -c user.email=test@example.com cherry-pick "$mine" "HEAD@{1}" >/dev/null 2>&1 && fail "the cherry-pick did not stop"
  echo 'brew "both"' >"$state/Brewfile"
  git -C "$state" add Brewfile
  git -C "$state" -c user.name=test -c user.email=test@example.com -c core.editor=true commit -q --no-edit
  [[ -f $state/.git/sequencer/todo && ! -e $state/.git/CHERRY_PICK_HEAD ]] || fail "the cherry-pick is not paused between commits"
  run_as
  unconnected=1 assert_stopped_before "stopped: state is in the middle of a cherry-pick" "Finish it with \`git -C $state cherry-pick --continue\`"
}
test_one_flow_stops_mid_rebase_or_merge() { each_command stops_mid_rebase_or_merge; }
