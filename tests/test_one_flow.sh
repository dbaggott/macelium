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

stops_when_the_pull_is_declined_or_fails() {
  differing
  from_another_mac Brewfile $'brew "hello"\nbrew "jq"\n'
  run_as n
  assert_stopped_before "state has 1 commit this Mac doesn't have yet:" "from another Mac" "Pull them now?" \
    "stopped: state has newer commits" "resolve needs them, so that it compares this Mac with the latest."
  echo '# mine' >>"$state/Brewfile"
  run_as y
  assert_stopped_before "stopped: couldn't pull state" "Brewfile" "Commit or discard your changes in $state."
}
test_one_flow_stops_when_the_pull_is_declined_or_fails() { each_command stops_when_the_pull_is_declined_or_fails; }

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
  assert_stopped_before "stopped: couldn't check macOS settings" "macos.sh"
}
test_one_flow_stops_when_the_settings_list_cannot_be_read() { each_command stops_when_the_settings_list_cannot_be_read; }

test_one_flow_stops_when_a_section_cannot_be_checked() { each_command stops_when_a_section_cannot_be_checked; }

stops_on_uncommitted_changes_to_what_it_would_write() {
  differing
  echo '# mine' >>"$state/Brewfile"
  run_as r m s s
  assert_stopped_before "stopped: Brewfile has uncommitted changes" "Commit or discard them in $state."
  [[ $(tail -n 1 "$state/Brewfile") == '# mine' ]] || fail "the edit is gone"
}
test_one_flow_stops_on_uncommitted_changes_to_what_it_would_write() { each_command stops_on_uncommitted_changes_to_what_it_would_write; }

# It passes on a clone that is merely behind, which then offers the pull.
leaves_no_branch_behind() {
  differing
  from_another_mac more x
  run_as y --after "── Files ─" s s s s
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

# A "Merge both" and a value this Mac keeps for itself, with a push that fails.
failed_push_keeps_a_merge_and_an_own_value() {
  local base=$'one\ntwo\nthree\nfour\nfive\n' mac=$'ONE\ntwo\nthree\nfour\nfive\n'
  make_state macelium.conf $'contract 1\n' macos.sh $'setting com.example.mac speed int 2\n' .chezmoiroot $'home\n' home/dot_plain "$base"
  printf '%s' "$mac" >"$HOME/.plain"
  from_another_mac home/dot_plain $'one\ntwo\nthree\nfour\nFIVE\n'
  git -C "$state" pull -q
  mkdir -p "$(own)" "$sandbox/defaults"
  echo 'setting com.example.mac speed int 3' >"$(own)/macos.local.sh"
  printf '<plist version="1.0"><dict><key>speed</key><integer>5</integer></dict></plist>\n' >"$sandbox/defaults/com.example.mac.plist"
  export STUB_DEFAULTS_DIR=$sandbox/defaults STUB_CHEZMOI_STATUS=$'MM .plain\n' STUB_CHEZMOI_SOURCES=$'.plain\tdot_plain' \
    STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}' STUB_CHEZMOI_STATE
  STUB_CHEZMOI_STATE="{\"entryState\": {\"$HOME/.plain\": {\"type\": \"file\", \"mode\": 420, \"contentsSHA256\": \"$(printf '%s' "$base" | shasum -a 256 | cut -d ' ' -f 1)\"}}}"
  refuse_pushes
  run_as b m y y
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
  assert_order "$STUB_LOG" "chezmoi apply --force $HOME/good.sh" "brew bundle --file=-" "defaults write com.example.d good" "one hook ran"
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

leaves_a_declined_hand_edit_undecided() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$(own)"
  printf 'brew "wget",\n  args: ["x"]\nbrew "jq"\n' >"$(own)/Brewfile.local"
  export STUB_BREW_MISSING='Formula wget' STUB_CHEZMOI_STATUS=$' M .zshrc\n'
  run_as r l y n
  assert_status 0
  assert_order "$out" "Open $(own)/Brewfile.local in your editor to make the change yourself?" "left undecided: Formula wget needs to be installed."
  assert_contains "$STUB_LOG" "chezmoi apply --force"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=wget"
  [[ $(brew_bundle_stdin 2) == *jq* ]] || fail "Brewfile.local was not run"
  [[ $(head -n 1 "$(own)/Brewfile.local") == 'brew "wget",' ]] || fail "Brewfile.local changed"
}
test_one_flow_leaves_a_declined_hand_edit_undecided_and_does_the_rest() { each_command leaves_a_declined_hand_edit_undecided; }

# brew bundle has no skip list for extensions.
leaves_out_an_undecided_extension() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$(own)"
  printf 'brew "jq"\nvscode "me.ext" if OS.mac?\n' >"$(own)/Brewfile.local"
  export STUB_BREW_MISSING=$'Formula jq\nVSCode Extension me.ext'
  run_as o l y n
  assert_status 0
  assert_contains "$out" "left undecided: VSCode Extension me.ext needs to be installed."
  assert_not_contains "$out" "was not kept from installing it"
  [[ $(brew_bundle_stdin 2) == 'brew "jq"' ]] || fail "local bundle: $(brew_bundle_stdin 2)"
}
test_one_flow_leaves_an_undecided_extension_out_of_brewfile_local() { each_command leaves_out_an_undecided_extension; }

lists_what_an_undecided_extension_holds_up() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$(own)"
  printf 'brew "jq"\nbrew "tree"\nvscode "me.ext" if OS.mac? &&\n  true\n' >"$(own)/Brewfile.local"
  export STUB_BREW_MISSING=$'Formula jq\nVSCode Extension me.ext' STUB_BREW_OUTDATED='Formula tree'
  run_as o l u y n
  assert_status 1
  assert_order "$out" "── Failed (1)" "brew bundle, this machine's Brewfile.local: it can't be run without vscode \"me.ext\", which was left undecided" \
    "── Not run, because something they need failed (2)" "  Formula jq needs to be installed" "  Upgrade Formula tree"
  assert_not_contains "$out" "was not kept from installing it"
  [[ -z $(brew_bundle_stdin 2) ]] || fail "local bundle: $(brew_bundle_stdin 2)"
}
test_one_flow_lists_what_an_undecided_extension_holds_up() { each_command lists_what_an_undecided_extension_holds_up; }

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
