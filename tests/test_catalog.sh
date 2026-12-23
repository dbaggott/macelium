# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, tool, sandbox, state, out, err and status
# shellcheck disable=SC2088,SC2016 # a ~ or ` in quotes is text macelium prints
# macelium config catalog, and the files resolve finds dropped from the state
# repo, with the real chezmoi.

# Takes the state repo's files, as mac does.
catalog_mac() {
  # shellcheck source=/dev/null
  source "$root/tests/test_write_files.sh"
  mac "$@"
}

# Takes a file under the home directory and its content.
home_file() {
  mkdir -p "$(dirname "$HOME/$1")"
  printf '%s' "$2" >"$HOME/$1"
}

remote() { git --git-dir="$sandbox/state.git" "$@"; }

# Prints the entries of the list as pushed.
pushed_list() { remote show HEAD:.macelium-catalog | grep -v '^#'; }

# Takes what the command that just ran printed, all of it.
assert_says() {
  assert_status 0
  [[ $(cat "$out") == "$1" && ! -s $err ]] || fail "expected: $1"
}

# Sets before to the checkout and the remote as they are.
snapshot() { before=$(at_now); }
at_now() {
  git -C "$state" rev-parse HEAD
  git -C "$state" status --porcelain --untracked-files=all
  cat "$state/.macelium-catalog" 2>&1
  remote rev-parse HEAD
}

# Takes the refusal's text, then the arguments of config catalog. Checks that it
# changed neither the checkout nor the remote.
assert_refuses() {
  local text=$1
  shift
  snapshot
  run config catalog "$@"
  assert_status 1
  assert_contains "$err" "macelium config catalog: $text"
  [[ ! -s $out ]] || fail "printed to stdout"
  [[ $(at_now) == "$before" ]] || fail "changed: $before"$'\n'"to: $(at_now)"
}

record() { echo "$HOME/.config/macelium/ignored"; }

# Takes paths from the home directory, which this Mac then ignores.
ignore() {
  mkdir -p "$HOME/.config/macelium"
  printf 'file:%s\n' "$@" >"$(record)"
}

# What config catalog says about the catalog, after the files, and the hint on
# a Mac that has a state repo.
catalog_intro=$'The catalog above tells macelium what to look for during diff and resolve.\nEntries can be exact paths, glob patterns (~/.zsh/**), or exclusions (!~/.zsh/*.local.zsh).\nRules are read top to bottom—if multiple lines match a file, the last one wins.'
catalog_explanation=$catalog_intro$'\nTo add an entry, or remove one you\'ve added:\n  macelium config catalog add|remove <path or pattern>'

assert_ignored() { grep -q "^file:$1" "$(record)" || fail "~/$1 is not ignored"; }
assert_not_ignored() { ! grep -q "^file:$1" "$(record)" || fail "~/$1 is ignored"; }

assert_diff_is_clean() {
  run diff
  assert_status 0
}

test_catalog_lists_the_default_files_then_the_users_then_the_catalog() {
  catalog_mac
  run config catalog
  assert_status 0
  [[ $(head -n 1 "$out") == "Default:" && $(tail -n 6 "$out") == $'\n'"$catalog_explanation" ]] ||
    fail "it does not start at the default files and end with what the catalog is"
  assert_order "$out" "Default:" "  Bash                 ~/.bashrc, ~/.bash_profile" "  Ghostty   " "The catalog above"
  assert_not_contains "$out" "Added by you:"
  from_repo .macelium-catalog $'# c\n\nadded ~/bin/backup.sh\nremoved ~/.gone\nadded ~/.zshrc\n'
  run config catalog
  assert_status 0
  [[ $(head -n 1 "$out") == "Default:" && $(tail -n 9 "$out") == $'\nAdded by you:\n  ~/bin/backup.sh\n\n'"$catalog_explanation" ]] ||
    fail "the user's files are not between the defaults and what the catalog is"
  assert_order "$out" "Default:" "  Bash                 ~/.bashrc, ~/.bash_profile" "  Ghostty   " "Added by you:" "  ~/bin/backup.sh" "The catalog above"
  run config
  assert_status 0
  assert_contains "$out" $'What macelium tracks\n  catalog   1 added in state\n  ignored   0 on this Mac\n\n  Show or change   macelium config catalog|ignored\n'

}

test_catalog_add_and_remove_push_the_list_alone() {
  catalog_mac home/dot_file $'x\n'
  home_file .foo/settings $'a\n'
  echo edited >"$state/home/dot_file"
  echo untracked >"$state/home/dot_new"
  run config catalog add "$HOME/.foo/settings"
  assert_says 'Added ~/.foo/settings to the catalog. Run `macelium resolve` to add the file to state.'
  [[ $(remote show --format=%s --name-status HEAD) == $'macelium: add ~/.foo/settings to the catalog\n\nA\t.macelium-catalog' ]] || fail "pushed: $(remote show HEAD)"
  assert_contains <(remote show HEAD:.macelium-catalog | head -n 2) "Don't edit this by hand"
  assert_contains <(remote show HEAD:.macelium-catalog | head -n 2) "macelium config catalog add <path>"
  [[ $(pushed_list) == "added ~/.foo/settings" ]] || fail "list: $(pushed_list)"
  run config catalog remove "$HOME/.foo/settings"
  assert_says "Removed ~/.foo/settings from the catalog."
  # The entry goes, leaving no removed line.
  [[ -z $(pushed_list) ]] || fail "list: $(pushed_list)"
  [[ $(git -C "$state" status --porcelain) == $' M home/dot_file\n?? home/dot_new' ]] || fail "status: $(git -C "$state" status --porcelain)"
  snapshot
  assert_refuses "~/.foo/settings isn't in the catalog." remove "$HOME/.foo/settings"
  run config catalog add "$HOME/.foo/settings"
  assert_status 0
  [[ $(pushed_list) == "added ~/.foo/settings" ]] || fail "list: $(pushed_list)"
}

test_catalog_takes_a_path_however_it_is_given_as_one_entry() {
  catalog_mac
  home_file "dir/a b" x
  mkdir "$HOME/other"
  cd "$HOME/other" || fail "no folder"
  run config catalog add "../dir/a b"
  assert_status 0
  snapshot
  local path
  for path in "~/dir/a b" "$HOME/dir//a b" "$HOME/other/../dir/a b"; do
    run config catalog add "$path"
    assert_says "~/dir/a b is already in the catalog."
  done
  [[ $(at_now) == "$before" && $(pushed_list) == "added ~/dir/a b" ]] || fail "list: $(pushed_list)"
}

test_catalog_add_says_what_the_file_is_here_and_in_the_state_repo() {
  catalog_mac home/dot_shared $'x\n'
  run config catalog add "~/.absent"
  assert_says "Added ~/.absent to the catalog. The file isn't on this Mac."
  run config catalog add "~/.shared"
  assert_says "Added ~/.shared to the catalog. state already has the file."
  run config catalog remove "~/.shared"
  assert_says "Removed ~/.shared from the catalog. state still has the file, so it keeps syncing."
  # A retired path has no effect while the state repo has the file.
  assert_diff_is_clean
  echo edited >"$HOME/.shared"
  run diff
  assert_contains "$out" "edited on this Mac"
  assert_not_contains "$out" "no longer in"
}

test_catalog_add_says_when_the_state_repo_is_public() {
  catalog_mac
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  github_api repos/example/state '{"full_name": "example/state", "visibility": "public", "private": false, "permissions": {"push": true}, "default_branch": "main"}'
  export STUB_GH_VISIBILITY=PUBLIC
  ignore .absent
  run config catalog add "~/.absent"
  assert_status 0
  [[ $(head -n 3 "$out") == $'Added ~/.absent to the catalog. The file isn\'t on this Mac.\nIt is no longer ignored on this Mac.\nstate is public: anyone can read this path.' && ! -s $err ]] ||
    fail "it does not say so"
  # The ignored list's.
  assert_contains "$out" '(Run `macelium history` to see or recover replaced files.)'
}

test_catalog_refusals_change_nothing() {
  catalog_mac
  mkdir -p "$HOME/.config/foo"
  ln -s "$HOME/.config/foo" "$HOME/link"
  assert_refuses "~/.config/foo is a folder. Add ~/.config/foo/* for its own files, or ~/.config/foo/** for every file in it." add "~/.config/foo"
  assert_refuses "~/link is a folder." add "~/link"
  assert_refuses "/etc/hosts is outside your home folder." add /etc/hosts
  assert_refuses "$sandbox/x is outside your home folder." add "~/../x"
  assert_refuses "~/.zshrc.local is for this Mac only, so it can't be added." add "~/.zshrc.local"
  assert_refuses "chezmoi can't manage its own config, ~/.config/chezmoi/chezmoi.toml." add "~/.config/chezmoi/chezmoi.toml"
  assert_refuses '"~/a\nb" can'"'"'t be added: its path has a tab, a line break, or a space at its start or end.' add "~/a"$'\n'b
  assert_refuses '~/.zshrc is a default file, so it can'"'"'t be removed. To ignore it on this Mac, run `macelium resolve`.' remove "~/.zshrc"
  assert_refuses "~/.foo isn't in the catalog." remove "~/.foo"
  assert_refuses "unknown command 'list': catalog takes add <path>, remove <path>, or os <path> macos|linux|both" list
  assert_refuses "add takes one path. Put quotes around one with spaces, or a pattern." add
  assert_refuses "remove takes one path." remove a b
}

# Takes where to move the checkout to, and has chezmoi name it there.
move_checkout() {
  mkdir -p "$(dirname "$1")"
  mv "$state" "$1"
  state=$1
  chezmoi init --source "$state" || fail "chezmoi init failed"
}

test_catalog_refuses_macelium_s_own_folders_and_files() {
  catalog_mac
  local this_mac=" is for this Mac only, so it can't be added." path
  for path in .config/macelium/config .config/macelium/Brewfile.local .config/macelium/new-file .local/state/macelium/last-check \
    Library/Logs/macelium/resolve.log .config/mise/config.local.toml .gitconfig.local; do
    home_file "$path" x
    assert_refuses "~/$path$this_mac" add "~/$path"
  done
  assert_refuses "~/.Config/Macelium/new-file$this_mac" add "~/.Config/Macelium/new-file"
  home_file .local/share/macelium/other/file x
  assert_refuses "~/.local/share/macelium/other/file is in a state repo's clone, so it can't be added." add "~/.local/share/macelium/other/file"
  home_file .config/mise/tasks.toml x
  home_file .foo.local x
  run config catalog add "~/.config/mise/tasks.toml"
  assert_status 0
  run config catalog add "~/.foo.local"
  assert_status 0
  [[ $(pushed_list) == $'added ~/.config/mise/tasks.toml\nadded ~/.foo.local' ]] || fail "list: $(pushed_list)"
}

test_catalog_follows_the_config_folder_mise_reports() {
  catalog_mac
  export MISE_CONFIG_DIR=$HOME/.mise-elsewhere
  home_file .mise-elsewhere/config.local.toml x
  assert_refuses "~/.mise-elsewhere/config.local.toml is for this Mac only, so it can't be added." add "~/.mise-elsewhere/config.local.toml"
  run config catalog
  assert_status 0
  assert_contains "$out" "~/.mise-elsewhere/config.toml"
  assert_not_contains "$out" "~/.config/mise/config.toml"
}

test_catalog_with_mise_unable_to_say_uses_its_default_folder_and_diff_warns() {
  catalog_mac
  export MISE_CONFIG_DIR=$HOME/.mise-elsewhere STUB_MISE_DOCTOR_FAILS=1
  home_file .config/mise/config.local.toml x
  assert_refuses "~/.config/mise/config.local.toml is for this Mac only, so it can't be added." add "~/.config/mise/config.local.toml"
  run diff
  assert_contains "$err" "Warning: Couldn't ask mise where its config folder is, so macelium used ~/.config/mise"
  assert_contains "$err" "mise ERROR stub doctor failure"
}

test_catalog_refuses_a_file_in_the_checkout_wherever_it_is() {
  catalog_mac
  move_checkout "$HOME/code/state"
  assert_refuses "~/code/state/home/dot_x is in state's checkout, so it can't be added." add "~/code/state/home/dot_x"
  mkdir -p "$sandbox/volume"
  move_checkout "$sandbox/volume/state"
  ln -s "$sandbox/volume" "$HOME/linked"
  state=$HOME/linked/state
  chezmoi init --source "$state" || fail "chezmoi init failed"
  assert_refuses "~/linked/state/home/dot_x is in state's checkout, so it can't be added." add "~/linked/state/home/dot_x"
  move_checkout "$HOME/.local/share/macelium/state"
  assert_refuses "~/.local/share/macelium/state/notes is in state's checkout, so it can't be added." add "~/.local/share/macelium/state/notes"
}

test_a_file_of_macelium_s_own_in_the_state_repo_is_flagged_and_never_written() {
  catalog_mac
  from_repo home/dot_zshrc.local $'shared\n' home/dot_config/macelium/config $'schedule daily 9\n' home/dot_other $'other\n'
  run diff
  assert_status 2
  assert_contains "$err" "Warning: the state repo has ~/.zshrc.local, one of macelium's own files, which are never shared, so macelium never writes it to a machine. Remove it from the state repo."
  assert_contains "$err" "Warning: the state repo has ~/.config/macelium/config, one of macelium's own files"
  assert_not_contains "$err" "~/.config/macelium,"
  assert_not_contains "$out" ".zshrc.local"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Warning: the state repo has ~/.zshrc.local"
  [[ $(cat "$HOME/.other") == other ]] || fail "~/.other: $(cat "$HOME/.other")"
  [[ ! -e $HOME/.zshrc.local && ! -e $HOME/.config/macelium/config ]] || fail "wrote a file of macelium's own"
}

test_catalog_add_of_a_built_in_path_leaves_the_list() {
  catalog_mac .macelium-catalog $'removed ~/.zshrc\n'
  snapshot
  run config catalog add "~/.zshrc"
  assert_says "~/.zshrc is already in the catalog."
  [[ $(at_now) == "$before" ]] || fail "it changed something"
  # Nor does the retired entry: the file is offered as new.
  home_file .zshrc $'a=1\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "── ~/.zshrc · Not in state" "Add to state  m"
  assert_not_contains "$out" "no longer in"
}

test_catalog_add_stops_ignoring_the_file() {
  catalog_mac .macelium-catalog $'added ~/.active\n' home/dot_appfile $'x\n' apps/one/targets $'~/.appfile\n' apps/one/adopt $'true\n'
  ignore .new .active .zshrc .other
  echo 'app-item:one:~/.appfile' >>"$(record)"
  local rel
  for rel in .new .active .zshrc .appfile; do
    run config catalog add "~/$rel"
    assert_status 0
    [[ $(head -n 2 "$out" | tail -n 1) == "It is no longer ignored on this Mac." ]] || fail "~/$rel: it does not say so"
    assert_not_ignored "$rel"
  done
  [[ $(cut -f 1 "$(record)") == file:.other ]] || fail "ignored: $(cat "$(record)")"
}

# Pushes a commit from another clone, with the file and content it takes.
another_mac_pushes() {
  git clone -q "$sandbox/state.git" "$sandbox/theirs"
  printf '%s' "$2" >"$sandbox/theirs/$1"
  git -C "$sandbox/theirs" add -A
  git -C "$sandbox/theirs" -c user.name=test -c user.email=test@example.com commit -q -m theirs
  git -C "$sandbox/theirs" push -q
}

test_catalog_updates_a_clone_that_is_behind() {
  catalog_mac
  another_mac_pushes .macelium-catalog $'added ~/.theirs\n'
  run config catalog add "~/.mine"
  assert_status 0
  [[ $(pushed_list) == $'added ~/.theirs\nadded ~/.mine' ]] || fail "list: $(pushed_list)"
  [[ $(remote rev-list --count HEAD) == 3 ]] || fail "commits: $(remote log --oneline)"
}

test_catalog_refuses_with_commits_not_pushed() {
  catalog_mac .macelium-catalog $'added ~/.active\n'
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m mine
  local refusal='state has commits that aren'"'"'t pushed yet. Run `macelium resolve` first.'
  assert_refuses "$refusal" add "~/.foo"
  assert_refuses "$refusal" remove "~/.active"
  another_mac_pushes other x
  assert_refuses "$refusal" add "~/.foo"
}

test_catalog_undoes_the_commit_when_the_push_fails() {
  catalog_mac home/dot_file $'x\n'
  echo edited >"$state/home/dot_file"
  ignore .foo
  on_push 'echo "not today" >&2; exit 1'
  assert_refuses "Could not push to state, so nothing was changed." add "~/.foo"
  assert_contains "$err" "not today"
  assert_not_contains "$err" "==>"
  assert_ignored .foo
  [[ $(cat "$state/home/dot_file") == edited ]] || fail "lost an edit"
}

test_catalog_changes_nothing_when_offline_or_the_list_has_edits() {
  catalog_mac .macelium-catalog $'added ~/.active\n'
  mv "$sandbox/state.git" "$sandbox/away.git"
  run config catalog add "~/.foo"
  assert_status 1
  assert_contains "$err" "macelium config catalog: couldn't fetch state, so nothing was changed."
  mv "$sandbox/away.git" "$sandbox/state.git"
  echo 'added ~/.byhand' >>"$state/.macelium-catalog"
  assert_refuses "nothing was changed." add "~/.foo"
  assert_contains "$err" "has uncommitted changes to what this change touches: .macelium-catalog"
}

# What the secret scan finds is shown, with how to go on, and nothing is committed.
test_catalog_stops_at_a_path_that_looks_like_a_secret() {
  catalog_mac
  local token
  token=ghp_aB3$(openssl rand -hex 40 | cut -c 1-33)
  assert_refuses "nothing was changed." add "~/$token"
  assert_contains "$err" "betterleaks found what look like secrets"
  assert_contains "$err" "add these lines to $state/.gitleaksignore"
}

test_catalog_without_a_state_repo() {
  unset STUB_SOURCE_PATH
  run config
  assert_status 0
  assert_contains "$out" $'What macelium tracks\n  ignored   0 on this Mac\n\n  Show or change   macelium config ignored\n\nWhere macelium keeps things'
  assert_not_contains "$out" "catalog"
  run config catalog
  assert_status 0
  [[ $(head -n 1 "$out") == "Default:" && $(tail -n 4 "$out") == $'\n'"$catalog_intro" ]] || fail "it does not start at the default files and end with what the catalog is"
  assert_not_contains "$out" "macelium config catalog add|remove"
  local change
  for change in add remove; do
    run config catalog "$change" "~/.foo"
    assert_status 1
    assert_contains "$err" 'macelium config catalog: macelium isn'"'"'t set up: no state repo on this Mac. Run `macelium setup`.'
  done
}

test_catalog_with_the_state_repo_gone_says_why() {
  chezmoi_config "$sandbox/gone"
  local why="checkout not found: \`git -C $sandbox/gone rev-parse --show-toplevel\` exited 128:"
  run config
  assert_status 1
  assert_contains "$out" "  ignored   0 on this Mac"
  assert_contains "$err" "macelium config: $why"
  run config catalog
  assert_status 1
  assert_contains "$err" "macelium config catalog: $why"
  [[ ! -s $out ]] || fail "it lists the catalog"
}

# A state repo written to a newer contract than this macelium reads: config
# catalog, add and remove offer only the upgrade, then the upgraded macelium
# runs the command as typed.

# Takes the remote's newer manifest, which another clone pushes.
push_newer_manifest() {
  git clone -q "$sandbox/state.git" "$sandbox/other"
  printf 'contract 5\n' >"$sandbox/other/macelium.conf"
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -am newer
  git -C "$sandbox/other" push -q
}

# Takes what the upgraded macelium was run with. Checks that it was run after
# macelium upgraded itself.
assert_reran() {
  assert_order "$STUB_LOG" "brew upgrade dbaggott/tap/macelium" "upgraded macelium $1 MACELIUM_UPGRADED_FROM=$version"
}

test_catalog_on_a_newer_contract_offers_the_upgrade_then_runs_the_same_command() {
  catalog_mac macelium.conf $'contract 5\n' .macelium-catalog $'added ~/.active\n'
  make_outdated_self_prefix
  local command
  for command in "config catalog" "config catalog add ~/.foo" "config catalog remove -- ~/.active"; do
    : >"$STUB_LOG"
    # shellcheck disable=SC2086 # the command's words
    run_tty '' -- "$tool" $command
    assert_status 0
    assert_order "$out" "is written to contract 5, and this macelium reads contract 4" "Upgrade macelium" "Exit"
    assert_not_contains "$out" "Proceed without upgrading"
    assert_reran "$command"
    assert_not_contains "$STUB_LOG" "upgraded macelium resolve"
  done
}

test_catalog_add_and_remove_offer_the_upgrade_when_the_pull_brings_a_newer_contract() {
  catalog_mac .macelium-catalog $'added ~/.active\n'
  make_outdated_self_prefix
  push_newer_manifest
  local command
  for command in "add ~/.foo" "remove ~/.active"; do
    : >"$STUB_LOG"
    # shellcheck disable=SC2086 # the command's words
    run_tty '' -- "$tool" config catalog $command
    assert_status 0
    assert_order "$out" "is written to contract 5" "Upgrade macelium" "Exit"
    assert_reran "config catalog $command"
  done
  [[ $(pushed_list) == "added ~/.active" ]] || fail "the list changed"

  export STUB_BREW_SELF_PINNED=1
  run_tty -- "$tool" config catalog add "~/my file"
  assert_status 1
  assert_contains "$out" 'then run macelium config catalog add ~/my\ file again.'
}

test_catalog_on_a_newer_contract_changes_nothing_on_exit() {
  catalog_mac macelium.conf $'contract 5\n' .macelium-catalog $'added ~/.active\n'
  home_file .foo x
  ignore .foo .active
  make_outdated_self_prefix
  snapshot
  local command
  for command in "add ~/.foo" "remove ~/.active"; do
    # shellcheck disable=SC2086 # the command's words
    run_tty "$down" -- "$tool" config catalog $command
    assert_status 0
    assert_order "$out" "Exit" "No changes made."
    assert_not_contains "$STUB_LOG" "brew upgrade"
  done
  [[ $(at_now) == "$before" ]] || fail "it changed something"
  assert_ignored .foo
  assert_ignored .active
}

test_catalog_after_a_self_upgrade_refuses_a_contract_still_too_new() {
  catalog_mac macelium.conf $'contract 5\n'
  make_outdated_self_prefix
  export MACELIUM_UPGRADED_FROM=0.0.1
  run_tty -- "$tool" config catalog add "~/.foo"
  assert_status 1
  assert_order "$out" "Upgraded macelium to" "macelium config catalog: $state/macelium.conf is written to contract 5"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew outdated"
}

test_catalog_on_a_newer_contract_without_a_terminal_refuses_as_diff_does() {
  catalog_mac macelium.conf $'contract 5\n' .macelium-catalog $'added ~/.active\n'
  make_outdated_self_prefix
  run diff
  assert_status 3
  local refusal change
  refusal=$(grep -F "is written to contract 5" "$err") || fail "diff does not refuse"
  snapshot
  for change in "" "add ~/.foo" "remove ~/.active"; do
    : >"$STUB_LOG"
    # shellcheck disable=SC2086 # the command's words
    run config catalog $change
    assert_status 1
    assert_contains "$err" "macelium config catalog: ${refusal#macelium diff: }"
    assert_not_contains "$STUB_LOG" "brew "
  done
  [[ $(at_now) == "$before" ]] || fail "it changed something"
}

# With no name or email in the state repo's chezmoi data.
test_catalog_says_why_it_asks_for_the_commits_author() {
  catalog_mac home/.chezmoidata.toml $'x = 1\n'
  snapshot
  run_tty --after "Git name" "$eof" -- "$tool" config catalog add "~/.foo"
  assert_status 1
  assert_order "$out" "macelium config catalog: nothing was changed." "  The state repo's chezmoi data names no author for its commit: no answer"
  [[ $(at_now) == "$before" ]] || fail "it changed something"
  run_tty Bo bo@example.com -- "$tool" config catalog add "~/.foo"
  assert_status 0
  assert_order "$out" "The state repo's chezmoi data names no author for its commit." "Git name" "Git email"
  assert_contains "$out" "Added ~/.foo to the catalog."
  assert_not_contains "$out" "==>"
  [[ $(remote log -1 --format='%an <%ae>') == "Bo <bo@example.com>" ]] || fail "author: $(remote log -1 --format='%an <%ae>')"
}

test_catalog_a_line_that_cannot_be_read_stops_everything() {
  catalog_mac
  home_file .foo x
  local line
  for line in "add ~/.foo" "added .foo" "added ~/../foo" "added ~/a//b" "added ~/" $'added ~/.foo\nremoved ~/.foo'; do
    from_repo .macelium-catalog "$line"$'\n'
    run diff
    assert_status 1
    assert_contains "$err" "$state/.macelium-catalog:$(wc -l <<<"$line" | tr -d ' '): not a line macelium wrote: ${line##*$'\n'}"
  done
  local bad="$state/.macelium-catalog:2: not a line macelium wrote: removed ~/.foo"
  assert_refuses "couldn't read the catalog: $bad" add "~/.bar"
  assert_refuses "couldn't read the catalog: $bad"
  run config
  assert_status 1
  assert_contains "$err" "$bad"
  run_tty y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "stopped: couldn't check Files" "$bad" "Nothing was changed."
  run_tty y -- "$harness" __bootstrap "$state"
  assert_status 1
  assert_order "$out" "stopped: couldn't check Files" "$bad"
}

test_catalog_takes_out_the_line_in_the_same_case_of_two() {
  catalog_mac .macelium-catalog $'added ~/.Foo\nadded ~/.foo\n'
  run config catalog remove "~/.foo"
  assert_says "Removed ~/.foo from the catalog."
  [[ $(pushed_list) == "added ~/.Foo" ]] || fail "list: $(pushed_list)"
}

test_catalog_replaces_the_line_in_the_same_case_of_two() {
  catalog_mac .macelium-catalog $'added ~/.Foo\nadded ~/.foo\n'
  run config catalog add '!~/.foo'
  assert_status 0
  [[ $(pushed_list) == $'added ~/.Foo\nexcluded ~/.foo' ]] || fail "list: $(pushed_list)"
}

test_catalog_offers_an_active_path_as_a_built_in_one() {
  catalog_mac .macelium-catalog $'added ~/.binary\nadded ~/.foo\nadded ~/bin/tool\n'
  home_file bin/tool $'#!/bin/sh\necho hi'
  chmod 755 "$HOME/bin/tool"
  home_file .foo $'password\n'
  printf 'a\0b\033[31m\377\n\n' >"$HOME/.binary"
  local binary
  binary=$(shasum "$HOME/.binary")
  run diff
  assert_status 2
  assert_contains "$out" "~/bin/tool"
  run_tty m i m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "~/.binary · Not in state" "  │ (not text, 11 bytes)" "~/.foo · Not in state" "~/bin/tool · Not in state" "  │ echo hi" "Add to state  m" "Ignore on this Mac  i" "Skip for now  s"
  remote cat-file -e HEAD:home/bin/executable_tool || fail "the state repo lacks the script"
  [[ $(stat -f %Lp "$HOME/bin/tool") == 755 && $(cat "$HOME/bin/tool") == $'#!/bin/sh\necho hi' ]] || fail "~/bin/tool changed"
  [[ $(shasum "$HOME/.binary") == "$binary" ]] || fail "~/.binary changed"
  [[ $(remote show HEAD:home/dot_binary | shasum | cut -c 1-40) == "${binary:0:40}" ]] || fail "the state repo's differs"
  assert_diff_is_clean
}

# A file synced here that the state repo then dropped, beside another it keeps.
dropped() {
  catalog_mac home/dot_foo/settings $'one\ntwo\n' home/dot_kept $'kept\n'
  gone_from_repo home/dot_foo/settings
}

test_catalog_removes_a_dropped_file() {
  dropped
  run diff
  assert_status 2
  assert_contains "$out" "~/.foo/settings   no longer in state"
  # Removing it is the default, as it is as last synced.
  run_tty '' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.foo/settings · no longer in state" "  │ one" "  │ two" "Remove from this Mac  r" "    Add back to state  m" "    Ignore on this Mac  i" "    Skip for now  s" \
    "── Ready to apply" "  Remove from this Mac" "    ~/.foo/settings" "==> Removing ~/.foo/settings" "Changes applied"
  [[ -d $HOME/.foo && ! -e $HOME/.foo/settings ]] || fail "~/.foo: $(ls -a "$HOME/.foo")"
  assert_file .kept kept
  assert_diff_is_clean
  # Gone from both sides, it has no entry, so a file made there again is new.
  grep -q "/.foo/settings$" "$HOME/.local/state/macelium/sync-record" && fail "the record keeps it"
  home_file .foo/settings $'again\n'
  from_repo .macelium-catalog $'added ~/.foo/settings\n'
  run diff
  assert_contains "$out" "~/.foo/settings   Not in state"
}

test_catalog_adds_back_a_dropped_file() {
  dropped
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(remote show HEAD:home/dot_foo/settings) == $'one\ntwo' ]] || fail "the state repo lacks it"
  assert_diff_is_clean
}

test_catalog_ignores_a_dropped_file() {
  dropped
  run_tty i y -- "$tool" resolve
  assert_status 0
  assert_file .foo/settings $'one\ntwo'
  assert_diff_is_clean
}

# Edited since it was synced, it shows the edits, and has no default.
test_catalog_shows_the_edits_to_a_dropped_file() {
  dropped
  home_file .foo/settings $'one\nTWO\n'
  run_tty '' r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── ~/.foo/settings · no longer in state" "  Changed on this Mac since it was last synced" "  │ -two" "  │ +TWO" "    Remove from this Mac  r"
  # Without a default, the Enter chose nothing.
  [[ $(grep -c "Remove from this Mac  r" "$out") -ge 2 ]] || fail "the Enter chose"
  [[ ! -e $HOME/.foo/settings ]] || fail "~/.foo/settings is there"
}

test_catalog_leaves_a_dropped_file_that_was_edited_since() {
  dropped
  # An edit made while the go-ahead waits, beside an addition that pushes.
  home_file .zshrc $'a=1\n'
  on_push 'echo three >>"$HOME/.foo/settings"'
  run_tty r m y y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "── Failed (1)" "Remove ~/.foo/settings: it was edited while resolve ran, so it is left as it is"
  assert_file .foo/settings $'one\ntwo\nthree'
}

test_catalog_removes_a_symlink_and_not_what_it_leads_to() {
  catalog_mac home/symlink_dot_link.tmpl $'{{ .chezmoi.homeDir }}/real\n'
  home_file real $'one\n'
  gone_from_repo home/symlink_dot_link.tmpl
  run_tty '' y -- "$tool" resolve
  assert_status 0
  assert_file real one
  [[ ! -L $HOME/.link ]] || fail "the symlink is there"
}

# A file the state repo's .chezmoiignore starts leaving out here has a source,
# so it can't be added back.
test_catalog_offers_a_file_chezmoiignore_leaves_out_as_dropped_without_adding_it_back() {
  dropped
  from_repo home/dot_foo/settings $'one\ntwo\n' home/.chezmoiignore $'.foo/settings\n'
  run_tty '' y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.foo/settings · no longer in state"
  assert_not_contains "$out" "Add back"
  [[ ! -e $HOME/.foo/settings ]] || fail "~/.foo/settings is there"
}

# An old removed line is read as not in the catalog, and nothing more: a file
# it names that was never synced here is not shown.
test_catalog_shows_no_file_only_a_removed_line_names() {
  catalog_mac .macelium-catalog $'removed ~/.foo/settings\nremoved ~/.absent\n'
  home_file .foo/settings $'one\n'
  assert_diff_is_clean
}

# By its name in another letter case, and through a symlink to its folder.
test_catalog_leaves_alone_a_retired_path_that_is_another_files() {
  catalog_mac home/bin/tracked $'x\n' .macelium-catalog $'removed ~/BIN/tracked\nremoved ~/link/tracked\nremoved ~/link/mine\nadded ~/bin/mine\n'
  ln -s "$HOME/bin" "$HOME/link"
  [[ -e $HOME/BIN/tracked ]] || fail "the disk tells letter cases apart"
  home_file bin/mine $'mine\n'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/bin/mine · Not in state"
  assert_not_contains "$out" "no longer in"
}

test_catalog_asks_about_files_it_cannot_read_or_print() {
  catalog_mac .macelium-catalog $'added ~/.escapes\nadded ~/.new\n' home/dot_old x
  gone_from_repo home/dot_old
  home_file .new x
  home_file .escapes $'a\033[2Jb\n'
  chmod 000 "$HOME/.new" "$HOME/.old"
  run_tty s s i y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── 1 of 3 · ~/.old" "in ways that can't be shown" "  │ (no permission to read it)" "    Remove from this Mac  r" \
    "── 2 of 3 · ~/.escapes" "  │ a^[[2Jb" "── 3 of 3 · ~/.new" "  │ (no permission to read it)" \
    "macelium can't add this file. You don't have permission to read it." "    Ignore on this Mac  i"
  assert_not_contains "$out" "macelium could not scan"
}
