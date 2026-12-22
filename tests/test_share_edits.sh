# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# resolve shares an edit to a plain dotfile the state repo has, writing its
# source itself, with the real chezmoi.

# mac, from_repo and the like, without test_write_files.sh's tests, which run
# from that file.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_write_files.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

remote_commits() { git --git-dir="$sandbox/state.git" rev-list --count HEAD; }

in_repo() { git --git-dir="$sandbox/state.git" show "HEAD:$1"; }

# A chezmoi config that commits and pushes what chezmoi writes to the source,
# and runs a hook before re-add, which records that it ran.
committing='sourceDir = {{ .chezmoi.workingTree | quote }}
[git]
autoCommit = true
autoPush = true
[hooks.re-add.pre]
command = "touch"
args = ["'
committing_end='/re-add-hook"]
'

# Takes the state repo's files after its manifest. Connects this Mac to it,
# with the chezmoi config committing.
committing_mac() {
  mac home/.chezmoi.toml.tmpl "$committing$sandbox$committing_end" "$@"
  : >"$STUB_LOG"
}

# Prints what the checkout, its history and chezmoi's records are now.
state_now() {
  git -C "$state" status --porcelain
  git -C "$state" log --format=%H
  git --git-dir="$sandbox/state.git" log --format=%H
  cat "$HOME/.local/state/macelium/sync-record"
}

# Applies the state repo's main branch into an empty home, with no config of
# the user's, and prints the home.
empty_home() {
  local fresh=$sandbox/fresh
  rm -rf "$fresh"
  mkdir -p "$fresh/home" "$fresh/config" "$fresh/source"
  git --git-dir="$sandbox/state.git" archive HEAD | tar -x -C "$fresh/source"
  printf '{}' >"$fresh/config/chezmoi.json"
  chezmoi apply --force --config "$fresh/config/chezmoi.json" --persistent-state "$fresh/config/state.boltdb" \
    --source "$fresh/source/home" --destination "$fresh/home" >/dev/null || fail "chezmoi apply into an empty home failed"
  echo "$fresh/home"
}

test_share_edits_commits_and_pushes_nothing_before_the_review_with_a_committing_config() {
  committing_mac home/dot_config/app/plain $'shared\n'
  printf 'shared\nmine\n' >"$HOME/.config/app/plain"
  local before
  before=$(state_now)
  run_tty m y n -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "declined at the review"
  [[ ! -e $sandbox/re-add-hook ]] || fail "the re-add hook ran"
  assert_not_contains "$STUB_LOG" "re-add"
  [[ $(state_now) == "$before" ]] || fail "the checkout, its history or the sync record changed: $(diff <(echo "$before") <(state_now))"

  local commits
  commits=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_one_commit_of home/dot_config/app/plain "$commits"
  [[ $(in_repo home/dot_config/app/plain) == $'shared\nmine' ]] || fail "the source: $(in_repo home/dot_config/app/plain)"
  [[ ! -e $sandbox/re-add-hook ]] || fail "the re-add hook ran"
}

# Takes the files the state repo's last commit changes, a line each, and how
# many commits it had before. That commit is macelium's, and the only new one.
assert_one_commit_of() {
  local files
  files=$(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)
  [[ $files == "$1" ]] || fail "the commit holds: $files"
  [[ $(remote_commits) == $(($2 + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $(($2 + 1))"
  [[ -n $(git --git-dir="$sandbox/state.git" log -1 --format='%(trailers:key=Macelium-Mac,valueonly)') ]] ||
    fail "the last commit is not macelium's: $(git --git-dir="$sandbox/state.git" log -1 --format=%B)"
}

# With the scan of the edit before the go-ahead failing, sharing it is still
# offered, and the scan before committing stops it.
test_share_edits_scans_an_edit_with_a_committing_config() {
  committing_mac home/dot_config/app/plain $'shared\n'
  local token
  token=ghp_aB3$(openssl rand -hex 40 | cut -c 1-33)
  printf 'shared\ntoken=%s\n' "$token" >"$HOME/.config/app/plain"
  local before
  before=$(state_now)
  export MACELIUM_HARNESS_EDIT_SCAN_FAILS=1
  run_tty m y "$down" -- "$tool" resolve
  assert_status 1
  assert_order "$out" "macelium could not scan what this adds for secrets now; it is scanned again before anything is committed." \
    "Update state from this machine  m" "look like secrets"
  assert_contains "$out" "stopped: nothing was committed"
  [[ $(state_now) == "$before" ]] || fail "the checkout, its history or the sync record changed: $(diff <(echo "$before") <(state_now))"
  [[ -z $(git --git-dir="$sandbox/state.git" log --all --format=%h -S "$token") ]] || fail "the state repo has the token"
}

# An edit that adds a line that looks like a secret lists it before the
# go-ahead and is shared only with it included, which the scan before
# committing then takes without asking.
test_share_edits_lists_a_secret_an_edit_adds_and_includes_it_when_chosen() {
  mac home/dot_zshrc $'shared\n'
  local token
  token=ghp_aB3$(openssl rand -hex 40 | cut -c 1-33)
  printf 'shared\nexport GITHUB_TOKEN=%s\n' "$token" >"$HOME/.zshrc"
  run_tty a y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.zshrc" "  ⚠ This line looks like a secret:" "      export GITHUB_TOKEN=…" \
    "Update state from this machine, including that line  a" "Commit this and push it"
  assert_not_contains "$out" "Update state from this machine  m"
  assert_not_contains "$out" "Include these lines?"
  [[ $(in_repo .gitleaksignore) == home/dot_zshrc:github-pat:2 ]] || fail ".gitleaksignore: $(in_repo .gitleaksignore)"
  assert_contains <(in_repo home/dot_zshrc) "$token"
}

# Only the lines an edit adds are scanned: one the state repo has already is
# not listed again.
test_share_edits_scans_only_the_lines_an_edit_adds() {
  local token
  token=ghp_aB3$(openssl rand -hex 40 | cut -c 1-33)
  mac home/dot_zshrc "export GITHUB_TOKEN=$token"$'\n'
  printf 'export GITHUB_TOKEN=%s\nalias ll="ls -l"\n' "$token" >"$HOME/.zshrc"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.zshrc" "  ✔ No secrets found." "Update state from this machine  m"
  assert_contains <(in_repo home/dot_zshrc) 'alias ll="ls -l"'
}

test_share_edits_a_file_made_executable_is_executable_in_a_new_home() {
  mac home/dot_config/app/run $'echo hi\n'
  chmod 755 "$HOME/.config/app/run"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(git --git-dir="$sandbox/state.git" ls-tree -r --name-only HEAD home/dot_config/app) == home/dot_config/app/executable_run ]] ||
    fail "the sources: $(git --git-dir="$sandbox/state.git" ls-tree -r --name-only HEAD home/dot_config/app)"
  local fresh
  fresh=$(empty_home)
  [[ -x $fresh/.config/app/run ]] || fail "not executable: $(ls -l "$fresh/.config/app/run")"
  assert_clean_diff
}

# diff finds nothing, and a later edit shows as edited on this Mac.
assert_clean_diff() {
  run diff
  assert_status 0
  [[ -z $(chezmoi status) ]] || fail "chezmoi status: $(chezmoi status)"
}

test_share_edits_an_edit_shared_leaves_diff_clean_and_a_later_one_shows_as_this_macs() {
  mac home/dot_config/app/plain $'shared\n'
  printf 'shared\nmine\n' >"$HOME/.config/app/plain"
  local commits
  commits=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Update state from this machine  m" "── Ready to apply" "Update state from this machine" "    ~/.config/app/plain" "Changes applied"
  assert_one_commit_of home/dot_config/app/plain "$commits"
  [[ $(in_repo home/dot_config/app/plain) == $'shared\nmine' ]] || fail "the source: $(in_repo home/dot_config/app/plain)"
  assert_not_contains "$STUB_LOG" "chezmoi apply --force --recursive=false"
  assert_clean_diff
  printf 'shared\nmine\nlater\n' >"$HOME/.config/app/plain"
  run diff
  assert_status 2
  grep -qE '~/\.config/app/plain +edited on this machine' "$out" || fail "the later edit is not this machine's: $(cat "$out")"
}

# An edit made here goes to the state repo, one made there comes to this Mac,
# each shown as that side's change, and a file edited on both sides is asked
# about.
test_share_edits_updates_each_from_the_side_that_changed() {
  mac home/dot_both $'old\n' home/dot_here $'old\n' home/dot_there $'old\n'
  echo mine >"$HOME/.both"
  echo mine >"$HOME/.here"
  from_repo home/dot_both $'theirs\n' home/dot_there $'theirs\n'
  run_tty e s s s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── 2 of 3 · ~/.here · edited on this machine" "Changed on this machine" "│ -old" "│ +mine" \
    "── 3 of 3 · ~/.there · changed in state" "Changed in state" "│ -old" "│ +theirs" "No changes made."
  run_tty k s y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Different on this machine (3)" "Update each from the side that changed: 1 in state, 1 on this machine," \
    "Decide each  e" "── ~/.both · ⚠ edited on both sides" "── Ready to apply" "Changes applied"
  assert_not_contains "$out" "Update 2 in state"
  [[ $(cat "$HOME/.here" "$HOME/.there" "$HOME/.both") == $'mine\ntheirs\nmine' ]] || fail "this machine's: $(cat "$HOME/.here" "$HOME/.there" "$HOME/.both")"
  [[ $(in_repo home/dot_here) == mine && $(in_repo home/dot_there) == theirs && $(in_repo home/dot_both) == theirs ]] ||
    fail "the sources: $(in_repo home/dot_here) $(in_repo home/dot_there) $(in_repo home/dot_both)"
}

# A file the state repo removes is its change too.
test_share_edits_keeps_an_edit_made_here_as_the_state_repo_removes_another_file() {
  mac home/dot_here $'old\n' home/dot_gone $'old\n'
  echo mine >"$HOME/.here"
  git -C "$state" rm -q home/dot_gone
  from_repo home/.chezmoiremove $'.gone\n'
  run_tty k y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Different on this machine (2)" "Update each from the side that changed: 1 in state, 1 on this machine  k" "Decide each  e" "Changes applied"
  assert_not_contains "$out" "Update both"
  [[ $(cat "$HOME/.here") == mine && $(in_repo home/dot_here) == mine && ! -e $HOME/.gone ]] || fail "not each side's change"
}

# A mode the state repo changed is its change too, and so is one to a file
# deleted here, so neither is this Mac's change alone.
test_share_edits_takes_no_side_for_a_file_whose_mode_changed_there() {
  mac home/dot_here $'old\n' home/dot_mode $'old\n' home/dot_there $'old\n' home/dot_deleted $'old\n'
  echo mine >"$HOME/.here"
  echo mine >"$HOME/.mode"
  rm "$HOME/.deleted"
  git -C "$state" mv home/dot_mode home/executable_dot_mode
  from_repo home/dot_there $'theirs\n' home/dot_deleted $'theirs\n'
  run_tty k s s n -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Update each from the side that changed: 1 in state, 1 on this machine," \
    "── ~/.mode" "- only on this machine   + only in state" \
    "── ~/.deleted" "- only on this machine   + only in state" "+theirs" "No changes made."
}

# With every change made here, one answer also undoes them all.
test_share_edits_undoes_every_edit_made_here() {
  mac home/dot_one $'old\n' home/dot_two $'old\n'
  echo mine | tee "$HOME/.one" >"$HOME/.two"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Update both from state  r" "Update both in state from this machine  m" "Decide each  e" "Skip for now  s" "Changes applied"
  assert_not_contains "$out" "Ignore both"
  [[ $(cat "$HOME/.one" "$HOME/.two") == $'old\nold' ]] || fail "not undone: $(cat "$HOME/.one" "$HOME/.two")"
}

test_share_edits_an_emptied_file_comes_back_empty() {
  mac home/dot_config/app/plain $'shared\n'
  : >"$HOME/.config/app/plain"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(git --git-dir="$sandbox/state.git" ls-tree -r --name-only HEAD home/dot_config/app) == home/dot_config/app/empty_plain ]] ||
    fail "the sources: $(git --git-dir="$sandbox/state.git" ls-tree -r --name-only HEAD home/dot_config/app)"
  local fresh
  fresh=$(empty_home)
  [[ -f $fresh/.config/app/plain && ! -s $fresh/.config/app/plain ]] || fail "not an empty file: $(ls -la "$fresh/.config/app")"
  assert_clean_diff
}

test_share_edits_leaves_a_file_of_only_blank_space_undecided_and_shares_the_other_file() {
  mac home/dot_config/app/plain $'shared\n' home/dot_config/app/other $'other\n'
  printf '\n' >"$HOME/.config/app/plain"
  printf 'other\nmine\n' >"$HOME/.config/app/other"
  local commits
  commits=$(remote_commits)
  run_tty e m m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "$HOME/.config/app/plain holds only blank space, which chezmoi doesn't keep." "left undecided:"
  assert_not_contains "$out" "stopped"
  assert_one_commit_of home/dot_config/app/other "$commits"
  [[ $(in_repo home/dot_config/app/other) == $'other\nmine' ]] || fail "the other source: $(in_repo home/dot_config/app/other)"
  [[ $(in_repo home/dot_config/app/plain) == shared && -z $(git -C "$state" status --porcelain) ]] ||
    fail "the blank file's source changed: $(git -C "$state" status --porcelain)"
  [[ $(cat "$HOME/.config/app/plain") == "" && -s $HOME/.config/app/plain ]] || fail "this machine's blank file changed"
  run diff
  assert_status 2
  assert_contains "$out" "~/.config/app/plain"
  assert_not_contains "$out" "~/.config/app/other"
}

test_share_edits_takes_only_the_chosen_file_in_an_exact_folder() {
  mac home/exact_dot_tool/dot_keep $'' home/exact_dot_tool/one $'1\n' home/exact_dot_tool/two $'2\n'
  printf 'one\n' >"$HOME/.tool/one"
  printf 'two\n' >"$HOME/.tool/two"
  printf 'mine\n' >"$HOME/.tool/unmanaged"
  # Share ~/.tool/one, skip ~/.tool/two, and leave ~/.tool/unmanaged.
  run_tty e m s i y y -- "$tool" resolve
  assert_status 0
  local files
  files=$(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)
  [[ $files == home/exact_dot_tool/one ]] || fail "the commit holds: $files"
}

test_share_edits_refuses_a_target_now_a_folder_and_shares_the_other_file() {
  mac home/dot_config/app/plain $'shared\n' home/dot_config/app/other $'other\n'
  rm "$HOME/.config/app/plain"
  mkdir "$HOME/.config/app/plain"
  printf 'other\nmine\n' >"$HOME/.config/app/other"
  run_tty e m s y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── 1 of 2 · ~/.config/app/other" "Update state from this machine  m" "── 2 of 2 · ~/.config/app/plain" "Skip for now  s"
  local block
  block=$(sed -n '/── 2 of 2 · ~\/.config\/app\/plain/,/Skip for now/p' "$out")
  [[ $block != *"Update state from this machine"* ]] || fail "offered to share a folder: $block"
  [[ $(in_repo home/dot_config/app/other) == $'other\nmine' ]] || fail "the other file: $(in_repo home/dot_config/app/other)"
  [[ $(in_repo home/dot_config/app/plain) == shared ]] || fail "the folder's source changed"
}

test_share_edits_refuses_a_new_source_name_git_ignores() {
  mac .gitignore $'home/dot_config/app/executable_*\n' home/dot_config/app/run $'echo hi\n'
  chmod 755 "$HOME/.config/app/run"
  local before
  before=$(remote_commits)
  run_tty m y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "git ignores home/dot_config/app/executable_run, the name chezmoi gives its source now, so it would never be committed." "left undecided:"
  [[ $(remote_commits) == "$before" ]] || fail "it pushed"
  [[ $(cat "$state/home/dot_config/app/run") == "echo hi" && -z $(git -C "$state" status --porcelain --ignored) ]] ||
    fail "the source changed: $(git -C "$state" status --porcelain --ignored)"
}

test_share_edits_stops_when_the_editor_commits() {
  mac home/dot_config/app/greeting.tmpl $'hi\n'
  printf 'hi there\n' >"$HOME/.config/app/greeting"
  cat >"$sandbox/bin/editor" <<EOF
#!/bin/bash
echo 'hi there' >"\$1"
git -C "$state" -c user.name=editor -c user.email=editor@example.com commit -q -am "the editor's commit"
EOF
  chmod +x "$sandbox/bin/editor"
  export EDITOR=$sandbox/bin/editor
  local before
  before=$(remote_commits)
  run_tty m y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "stopped: a commit was made in $state while the change was written, past the review and the scan for secrets:" \
    "the editor's commit" "macelium made no commit of its own, and nothing on this machine was changed. Run \`macelium resolve\` to push it, or undo it with git."
  [[ $(git -C "$state" log -1 --format=%s) == "the editor's commit" && $(git -C "$state" rev-list --count "@{upstream}..HEAD") == 1 ]] ||
    fail "the commits: $(git -C "$state" log --format=%s)"
  [[ $(remote_commits) == "$before" ]] || fail "it pushed"

  run_tty x -- "$tool" resolve
  assert_order "$out" "has 1 commit that was never pushed:" "the editor's commit" "Push it, and go on"
}

# A file chezmoi never wrote has no entry in its state, and none is left when
# a secret stops sharing it.
test_share_edits_a_file_never_synced_is_shared_and_its_missing_entry_put_back() {
  mac home/dot_zshrc $'repo\n'
  unsynced .zshrc
  local token
  token=ghp_aB3$(openssl rand -hex 40 | cut -c 1-33)
  printf 'mine\ntoken=%s\n' "$token" >"$HOME/.zshrc"
  local before
  before=$(state_now)
  export MACELIUM_HARNESS_EDIT_SCAN_FAILS=1
  run_tty m y "$down" -- "$tool" resolve
  unset MACELIUM_HARNESS_EDIT_SCAN_FAILS
  assert_status 1
  assert_order "$out" "── ~/.zshrc · already on this machine, differs from state" "look like secrets" "stopped: nothing was committed"
  [[ $(state_now) == "$before" ]] || fail "the checkout, its history or the sync record changed: $(diff <(echo "$before") <(state_now))"

  printf 'mine\n' >"$HOME/.zshrc"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(in_repo home/dot_zshrc) == mine ]] || fail "the source: $(in_repo home/dot_zshrc)"
  assert_clean_diff
  grep -q "	$HOME/.zshrc$" "$HOME/.local/state/macelium/sync-record" || fail "the record has no entry"
}

test_share_edits_a_declined_edit_by_hand_leaves_only_its_file_out_of_the_commit() {
  mac home/dot_config/app/greeting.tmpl $'hi\n' home/dot_config/app/plain $'shared\n'
  printf 'hi there\n' >"$HOME/.config/app/greeting"
  printf 'shared\nmine\n' >"$HOME/.config/app/plain"
  printf '#!/bin/bash\necho edited >>"$1"\n' >"$sandbox/bin/editor"
  chmod +x "$sandbox/bin/editor"
  export EDITOR=$sandbox/bin/editor
  # Both shared, the template's edit not made again, then the plain file's
  # committed.
  run_tty e m m y n y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "still differs from its edited source" "its edit was undone." "left undecided:"
  assert_not_contains "$out" "stopped"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == home/dot_config/app/plain ]] ||
    fail "the commit holds: $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)"
  [[ $(in_repo home/dot_config/app/plain) == $'shared\nmine' ]] || fail "the plain source: $(in_repo home/dot_config/app/plain)"
  [[ $(in_repo home/dot_config/app/greeting.tmpl) == hi ]] || fail "the template: $(in_repo home/dot_config/app/greeting.tmpl)"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout: $(git -C "$state" status --porcelain)"
}

test_share_edits_a_declined_edit_by_hand_undoes_what_its_editor_changed_beside_the_source() {
  mac home/dot_config/app/greeting.tmpl $'hi\n'
  printf 'hi there\n' >"$HOME/.config/app/greeting"
  printf '#!/bin/bash\necho edited >>"$1"\necho "# edited" >>"%s/home/.chezmoidata.toml"\n' "$state" >"$sandbox/bin/editor"
  chmod +x "$sandbox/bin/editor"
  export EDITOR=$sandbox/bin/editor
  local before data
  before=$(git --git-dir="$sandbox/state.git" rev-parse HEAD)
  data=$(cat "$state/home/.chezmoidata.toml")
  # The template shared, edited twice, then the edit not made again.
  run_tty m y y n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "left undecided:"
  [[ $(cat "$state/home/.chezmoidata.toml") == "$data" ]] || fail ".chezmoidata.toml: $(cat "$state/home/.chezmoidata.toml")"
  [[ -z $(git --git-dir="$sandbox/state.git" log --format= --name-only "$before..HEAD" -- home/.chezmoidata.toml) ]] ||
    fail "a commit holds .chezmoidata.toml"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout: $(git -C "$state" status --porcelain)"
}

test_share_edits_no_code_runs_re_add() {
  local found
  found=$(grep -rn 're-add' "$root/internal" --include='*.go')
  [[ -z $found ]] || fail "$found"
}

# Takes what runs once, after the chezmoi diff that shows the files: after the
# last full Check read them, and before any is written.
after_shown() {
  printf 'if [[ $1 == diff && ! -e "%s/once" ]]; then touch "%s/once"\n%s\nfi\n' "$sandbox" "$sandbox" "$1" >"$sandbox/after-chezmoi"
}

test_share_edits_leaves_out_a_file_edited_after_it_was_shown_and_shares_the_other() {
  mac home/dot_config/app/plain $'shared\n' home/dot_config/app/other $'other\n'
  printf 'shared\nmine\n' >"$HOME/.config/app/plain"
  printf 'other\nmine\n' >"$HOME/.config/app/other"
  after_shown 'echo theirs >>"$HOME/.config/app/plain"'
  local commits
  commits=$(remote_commits)
  run_tty e m m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "Adopt ~/.config/app/plain: it was edited while resolve ran, so it is left as it is"
  assert_one_commit_of home/dot_config/app/other "$commits"
  [[ $(in_repo home/dot_config/app/other) == $'other\nmine' ]] || fail "the other file: $(in_repo home/dot_config/app/other)"
  [[ $(in_repo home/dot_config/app/plain) == shared ]] || fail "the edited file's source: $(in_repo home/dot_config/app/plain)"
  local message
  message=$(git --git-dir="$sandbox/state.git" log -1 --format=%B)
  [[ $message == *"dotfile:~/.config/app/other"* && $message != *plain* ]] || fail "the commit message: $message"
  assert_file .config/app/plain $'shared\nmine\ntheirs'
}

test_share_edits_commits_nothing_when_the_only_file_was_edited_after_it_was_shown() {
  mac home/dot_config/app/plain $'shared\n'
  printf 'shared\nmine\n' >"$HOME/.config/app/plain"
  after_shown 'echo theirs >>"$HOME/.config/app/plain"'
  local before
  before=$(remote_commits)
  run_tty m y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "Adopt ~/.config/app/plain: it was edited while resolve ran, so it is left as it is"
  assert_not_contains "$out" "Nothing to commit"
  assert_not_contains "$HOME/Library/Logs/macelium/resolve.log" "Nothing to commit"
  assert_contains "$HOME/Library/Logs/macelium/resolve.log" "Failed step: Adopt ~/.config/app/plain"
  [[ $(remote_commits) == "$before" ]] || fail "it pushed"
  assert_file .config/app/plain $'shared\nmine\ntheirs'
}
