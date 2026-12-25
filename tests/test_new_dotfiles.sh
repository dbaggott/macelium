# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, out, status and the like
# shellcheck disable=SC2088,SC2016 # a ~ or $ in quotes is text macelium prints or a file holds
# The dotfiles resolve looks for, added, ignored and replaced, with the real
# chezmoi.

# Takes the state repo's files after its manifest. Connects this Mac to it,
# with a Brewfile whose hello is missing, so that an install would show.
new_mac() {
  rm "$sandbox/bin/chezmoi"
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' \
    home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n' \
    home/.chezmoidata.toml $'git_name = "Repo Name"\ngit_email = "repo@example.com"\n' "$@"
  chezmoi init --source "$state" || fail "chezmoi init failed"
  # A random token, so none is in this repo, with a digit and a letter of
  # each case, which betterleaks' entropy check needs.
  token=ghp_aB3$(openssl rand -hex 40 | cut -c 1-33)
}

# Takes a file under the home directory and its content.
home_file() {
  mkdir -p "$(dirname "$HOME/$1")"
  printf '%s' "$2" >"$HOME/$1"
}

in_repo() { git --git-dir="$sandbox/state.git" show "HEAD:$1"; }

remote_commits() { git --git-dir="$sandbox/state.git" rev-list --count HEAD; }

assert_clean() {
  run diff
  assert_status 0
  [[ -z $(chezmoi status) ]] || fail "chezmoi status: $(chezmoi status)"
}

# Takes a text that nothing in the state repo's history may hold.
assert_never_pushed() {
  [[ -z $(git --git-dir="$sandbox/state.git" log --all --format=%h -S "$1") ]] || fail "the state repo has: $1"
}

assert_mode() {
  [[ $(stat -f %Lp "$1") == "$2" ]] || fail "$1 has mode $(stat -f %Lp "$1"), expected $2"
}

# Prints git's name and email outside, then inside, ~/work.
identity() {
  mkdir -p "$HOME/work/repo"
  [[ -d $HOME/work/repo/.git ]] || git init -q "$HOME/work/repo"
  local dir
  for dir in "$HOME" "$HOME/work/repo"; do
    (cd "$dir" && git config user.name && git config user.email)
  done
}

# A ~/.gitconfig with its own identity, and another in ~/work.
work_gitconfig() {
  home_file .gitconfig $'[user]\n\tname = My Name\n\temail = me@example.com\n[includeIf "gitdir:~/work/"]\n\tpath = .gitconfig-work\n[alias]\n\tps = !docker ps --format \'{{.Names}}\'\n'
  home_file .gitconfig-work $'[user]\n\temail = me@work.example.com\n'
}

# Makes pushes to the state repo fail, or succeed again. The check that git
# can push, a dry run, passes.
fail_pushes() {
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
}
allow_pushes() { rm "$sandbox/state.git/hooks/pre-receive"; }

test_new_dotfiles_each_file_is_skipped_then_added_then_clean() {
  new_mac
  home_file .zshrc $'alias ll="ls -l"\nexport KEYTIMEOUT=1\nexport API_KEY=$(security find-generic-password -s api -w)\nexport DB_PASSWORD="$(security find-generic-password -s db -w)"\n'
  work_gitconfig
  home_file .config/mise/config.toml $'[tools]\n'
  chmod 700 "$HOME/.config"
  local before
  before=$(identity)
  run_tty s s s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.gitconfig · Not in state"
  assert_contains "$out" "name = My Name"
  assert_contains "$out" "  Adding it puts a section at the end that loads ~/.gitconfig.local, for anything"
  assert_contains "$out" "  that belongs only on this Mac."
  assert_contains "$out" "Your git name and email on this Mac stay as they are, in ~/.gitconfig.local."
  assert_contains "$out" "~/.config/mise/config.toml · Not in state"
  assert_contains "$out" "│ [tools]"
  assert_contains "$out" "~/.zshrc · Not in state"
  assert_contains "$out" '│ alias ll="ls -l"'
  assert_contains "$out" "  Adding it puts a line at the end that loads ~/.zshrc.local, for anything"
  assert_contains "$out" "Add to state  m"
  assert_contains "$out" "Ignore on this Mac  i"
  assert_contains "$out" "Skip for now  s"
  assert_contains "$out" "No changes made."
  assert_not_contains "$out" "is public"
  run_tty m m m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Add to state"
  for rel in .gitconfig .config/mise/config.toml .zshrc; do
    assert_contains "$out" "    ~/$rel"
  done
  assert_contains "$out" "Changes applied"
  assert_clean
  [[ $(tail -n 1 "$HOME/.zshrc") == '[ ! -r ~/.zshrc.local ] || . ~/.zshrc.local' ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
  [[ ! -e $HOME/.zshrc.local ]] || fail "wrote ~/.zshrc.local with nothing to move"
  in_repo home/private_dot_config/mise/config.toml >/dev/null || fail "~/.config is not private"
  assert_mode "$HOME/.config" 700
  assert_contains <(in_repo home/dot_gitconfig) "email = repo@example.com"
  in_repo home/dot_gitconfig.tmpl >/dev/null 2>&1 && fail "added ~/.gitconfig as a template"
  assert_never_pushed me@example.com
  [[ $(identity) == "$before" ]] || fail "the identity was $before, and is $(identity)"
  [[ $(git config --get alias.ps) == "!docker ps --format '{{.Names}}'" ]] || fail "alias: $(git config --get alias.ps)"
}

# git writes each of these on other lines than the file had, and the lines that
# look like secrets are after them.
test_new_dotfiles_a_gitconfig_gets_the_repos_identity_however_it_is_written() {
  new_mac
  home_file .gitconfig $'# mine\n[user] name = My Name\n\temail = me@\\\nexample.com\n[github]\n\ttoken = '"$token"$'\n'
  local before
  before=$(identity)
  run_tty a y y -- "$tool" resolve
  assert_status 0
  local want=$'# mine\n[user]\n\tname = Repo Name\n\temail = repo@example.com\n[github]\n\ttoken = '"$token"$'\n\n[include]\n\tpath = ~/.gitconfig.local'
  [[ $(in_repo home/dot_gitconfig) == "$want" ]] || fail "the state repo's: $(in_repo home/dot_gitconfig)"
  [[ $(identity) == "$before" ]] || fail "the identity was $before, and is $(identity)"
  assert_never_pushed "My Name"
  assert_clean
}

test_new_dotfiles_each_file_is_ignored_then_clean() {
  new_mac
  home_file .zshrc $'a=1\n'
  home_file .gitconfig $'[core]\n\teditor = vim\n'
  home_file .config/mise/config.toml $'[tools]\n'
  run_tty i i i y -- "$tool" resolve
  assert_status 0
  local want
  want=$(printf '%s\n' \
    $'file:.gitconfig\tfile ~/.gitconfig' \
    $'file:.config/mise/config.toml\tfile ~/.config/mise/config.toml' \
    $'file:.zshrc\tfile ~/.zshrc' | sort)
  [[ $(sort "$HOME/.config/macelium/ignored") == "$want" ]] ||
    fail "ignored: $(cat "$HOME/.config/macelium/ignored")"
  assert_clean
  # Another Mac adding one leaves it ignored.
  printf 'theirs\n' >"$state/home/dot_zshrc"
  git -C "$state" add -A
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m theirs
  git -C "$state" push -q
  run diff
  assert_status 0
  [[ $(cat "$HOME/.zshrc") == a=1 ]] || fail ".zshrc changed"
  run config ignored
  assert_contains "$out" "file ~/.zshrc"
  run_tty n '' -- "$tool" config ignored
  assert_contains "$out" "No longer ignored: "
  assert_contains "$out" "file ~/.zshrc"
  run diff
  assert_status 2
}

test_new_dotfiles_says_when_the_state_repo_is_public() {
  new_mac
  home_file .zshrc $'a=1\n'
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  git config --global url."file://$sandbox/state.git".insteadOf https://github.com/example/state
  git -C "$state" remote set-url origin https://github.com/example/state
  github_api repos/example/state '{"full_name": "example/state", "visibility": "public", "private": false, "permissions": {"push": true}, "default_branch": "main"}'
  export STUB_GH_VISIBILITY=PUBLIC
  run_tty s -- "$tool" resolve
  assert_contains "$out" "  state is public: anyone can read this file."
}

test_new_dotfiles_moves_secret_lines_out_of_the_repo() {
  new_mac
  home_file .zshrc "alias ll='ls -l'"$'\n'"export GITHUB_TOKEN=$token"$'\n'"export DB_PASSWORD='hunter2'"$'\n'"export DB=postgres://me:hunter2@db.example.com"$'\n'
  home_file .zshrc.local $'mine=1\n'
  chmod 644 "$HOME/.zshrc.local"
  cp "$HOME/.zshrc" "$sandbox/before"
  # Declining the go-ahead, then the commit, changes nothing.
  local answers
  for answers in "m n" "m y n"; do
    # shellcheck disable=SC2086 # a letter each
    run_tty $answers -- "$tool" resolve
    cmp -s "$HOME/.zshrc" "$sandbox/before" || fail "~/.zshrc changed"
    [[ $(cat "$HOME/.zshrc.local") == mine=1 ]] || fail "~/.zshrc.local changed"
    [[ -z $(git -C "$state" status --porcelain) ]] || fail "uncommitted: $(git -C "$state" status --porcelain)"
  done
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "  ⚠ These 3 lines look like secrets:" "      export GITHUB_TOKEN=…" "      export DB_PASSWORD=…" "      export DB=…" \
    "Add to state, with those lines moved to ~/.zshrc.local, which is never" "Add to state, including those lines  a" "Ignore on this Mac  i"
  [[ $(cat "$HOME/.zshrc.local") == "mine=1"$'\n'"$(sed -n 2,4p "$sandbox/before")" ]] || fail ".zshrc.local: $(cat "$HOME/.zshrc.local")"
  assert_mode "$HOME/.zshrc.local" 600
  assert_not_contains "$HOME/.zshrc" hunter2
  assert_never_pushed hunter2
  assert_never_pushed "$token"
  assert_clean
}

test_new_dotfiles_includes_secret_lines_only_when_accepted_again() {
  new_mac
  home_file .zshrc "a=1"$'\n'"export GITHUB_TOKEN=$token"$'\n'"export DB_PASSWORD='hunter2'"$'\n'
  local before
  before=$(remote_commits)
  # Enter takes the review's default.
  run_tty a y --after "Commit this and push it" '' -- "$tool" resolve
  assert_status 1
  assert_order "$out" "    ~/.zshrc ⚠ includes 2 lines that look like secrets" "⚠ You chose to include 2 lines that look like secrets:" \
    "    ~/.zshrc: export GITHUB_TOKEN=…" "    ~/.zshrc: export DB_PASSWORD=…" "Commit this and push it to" "❯ No"
  assert_not_contains "$out" "betterleaks found no secrets"
  assert_not_contains "$out" "Include these lines?"
  [[ $(remote_commits) == "$before" && -z $(git -C "$state" status --porcelain) ]] || fail "declining left something"

  # A finding elsewhere in the same commit still stops it: an edit shared
  # with the scan before the go-ahead failing.
  home_file .plain "shared"$'\n'
  printf 'shared\n' >"$state/home/dot_plain"
  git -C "$state" add -A
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m plain
  git -C "$state" push -q
  chezmoi apply "$HOME/.plain"
  echo "OTHER_TOKEN=${token%???}xY9" >>"$HOME/.plain"
  before=$(remote_commits)
  export MACELIUM_HARNESS_EDIT_SCAN_FAILS=1
  run_tty m a y --after "Include these lines?" '' -- "$tool" resolve
  unset MACELIUM_HARNESS_EDIT_SCAN_FAILS
  assert_status 1
  assert_contains "$out" "home/dot_plain:github-pat:2"
  assert_not_contains "$out" "Commit this and push it"
  [[ $(remote_commits) == "$before" ]] || fail "it pushed"

  run_tty s a y y -- "$tool" resolve
  assert_status 0
  [[ $(in_repo .gitleaksignore) == $'home/dot_zshrc:github-pat:2\nhome/dot_zshrc:macelium-password-variable:3' ]] ||
    fail ".gitleaksignore: $(in_repo .gitleaksignore)"
  assert_contains <(in_repo home/dot_zshrc) "$token"
  [[ ! -e $HOME/.zshrc.local ]] || fail "wrote ~/.zshrc.local"
}

# A tool's change to an added ~/.gitconfig is adopted with re-add, no editor.
test_new_dotfiles_adopts_a_tools_change_to_an_added_gitconfig() {
  new_mac
  work_gitconfig
  run_tty m y y -- "$tool" resolve
  assert_status 0
  printf '#!/bin/sh\necho "$1" >>"%s/edited"\n' "$sandbox" >"$sandbox/bin/editor"
  chmod +x "$sandbox/bin/editor"
  export EDITOR=$sandbox/bin/editor
  git config --global tidy.remote.branchScope all
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Changes applied"
  [[ ! -e $sandbox/edited ]] || fail "opened an editor on $(cat "$sandbox/edited")"
  assert_contains <(in_repo home/dot_gitconfig) "branchScope = all"
  assert_contains <(in_repo home/dot_gitconfig) "email = repo@example.com"
  assert_never_pushed me@example.com
  assert_clean
}

test_new_dotfiles_adds_a_plain_gitconfig_without_an_identity_in_the_data() {
  new_mac home/.chezmoidata.toml $'git_name = "Repo Name"\n'
  work_gitconfig
  local before
  before=$(identity)
  run_tty m y y --after "Git email" me@example.com -- "$tool" resolve
  assert_status 0
  assert_contains <(in_repo home/dot_gitconfig) "email = me@example.com"
  [[ ! -e $HOME/.gitconfig.local ]] || fail "wrote ~/.gitconfig.local"
  [[ $(identity) == "$before" ]] || fail "the identity is $(identity)"
  assert_clean
}

test_new_dotfiles_adds_a_linked_file_or_refuses_to_open_up_a_mode() {
  new_mac
  home_file dotfiles/zshrc $'a=1\n'
  chmod 600 "$HOME/dotfiles/zshrc"
  ln -s dotfiles/zshrc "$HOME/.zshrc"
  home_file .gitconfig $'[core]\n\teditor = vim\n'
  chmod 640 "$HOME/.gitconfig"
  run_tty i m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Other users would get more access to ~/.gitconfig than its mode, 640, gives them. Make it 600 or 644 first."
  assert_contains "$out" "~/.zshrc is a symlink to ~/dotfiles/zshrc. Should macelium adopt it?"
  assert_contains "$out" "Adopting makes ~/.zshrc a regular file; ~/dotfiles/zshrc stays, but no longer updates it."
  [[ -f $HOME/.zshrc && ! -L $HOME/.zshrc ]] || fail "~/.zshrc is still a symlink"
  assert_mode "$HOME/.zshrc" 600
  [[ $(cat "$HOME/dotfiles/zshrc") == a=1 ]] || fail "dotfiles/zshrc: $(cat "$HOME/dotfiles/zshrc")"
  [[ $(in_repo home/private_dot_zshrc) == $'a=1\n[ ! -r ~/.zshrc.local ] || . ~/.zshrc.local' ]] || fail "committed: $(in_repo home/private_dot_zshrc)"
  run diff
  assert_status 0
}

# ~/.gitconfig.local can't load a file that loads it.
test_new_dotfiles_refuses_to_add_a_gitconfig_whose_identity_would_change() {
  new_mac
  work_gitconfig
  home_file .gitconfig-work $'[user]\n\temail = me@work.example.com\n[include]\n\tpath = ~/.gitconfig.local\n'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Adding it would change your git name or email on this Mac." "Ignore on this Mac  i"
  assert_not_contains "$out" "Add to state"
  assert_not_contains "$out" "stay as they are"
}

# Taking the state repo's version of every other file writes the files being
# added only after their .local files.
test_new_dotfiles_adds_files_while_taking_the_repos_version_of_the_only_other() {
  new_mac home/dot_other $'repo\n'
  home_file .other $'mine\n'
  home_file .zshrc $'a=1\nexport DB_PASSWORD=hunter2\n'
  work_gitconfig
  local before
  before=$(identity)
  run_tty r m m y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.other") == repo ]] || fail ".other: $(cat "$HOME/.other")"
  [[ $(cat "$HOME/.zshrc.local") == "export DB_PASSWORD=hunter2" ]] || fail "lost the line"
  assert_not_contains "$HOME/.zshrc" hunter2
  [[ $(identity) == "$before" ]] || fail "the identity was $before, and is $(identity)"
  assert_clean
}

test_new_dotfiles_keep_the_moved_lines_when_a_script_rewrites_the_file() {
  new_mac home/run_once_rewrite.sh $'#!/bin/sh\necho a=1 >~/.zshrc\n'
  home_file .zshrc $'a=1\nexport DB_PASSWORD=hunter2\n'
  run_tty m r y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.zshrc") == a=1 ]] || fail ".zshrc: $(cat "$HOME/.zshrc")"
  [[ $(cat "$HOME/.zshrc.local") == "export DB_PASSWORD=hunter2" ]] || fail "lost the line"
}

test_new_dotfiles_uses_the_directory_source_the_repo_has() {
  new_mac home/dot_config/other $'x\n'
  home_file .config/mise/config.toml $'[tools]\n'
  home_file .config/other $'x\n'
  chmod 700 "$HOME/.config"
  chezmoi apply --force "$HOME/.config/other"
  run_tty s m y y -- "$tool" resolve
  assert_status 0
  in_repo home/dot_config/mise/config.toml >/dev/null || fail "added: $(git -C "$state" ls-files)"
  assert_mode "$HOME/.config" 700
}

# With a file ignored, nothing macelium runs writes it.
test_new_dotfiles_no_chezmoi_apply_writes_an_ignored_file() {
  new_mac home/dot_kept $'repo\n' home/dot_other $'repo\n' home/dot_app $'repo\n' home/dot_app2 $'repo\n' \
    apps/one/targets $'~/.app\n~/.app2\n' apps/one/adopt $'exit 1\n'
  local file
  for file in .kept .other .app .app2; do home_file "$file" $'mine\n'; done
  # The apps' items, then the files': each kept one is ignored.
  run_tty i r i r y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.kept" "$HOME/.other" "$HOME/.app" "$HOME/.app2") == $'mine\nrepo\nmine\nrepo' ]] ||
    fail "files: $(cat "$HOME/.kept" "$HOME/.other" "$HOME/.app" "$HOME/.app2")"
  [[ $(cut -f 1 "$HOME/.config/macelium/ignored") == $'file:.kept\nfile:.app' ]] || fail "ignored: $(cat "$HOME/.config/macelium/ignored")"
  # Choosing every other file.
  rm "$HOME/.other"
  run_tty r y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.kept" "$HOME/.other" "$HOME/.app") == $'mine\nrepo\nmine' ]] || fail "the restore wrote an ignored file"
}

test_new_dotfiles_a_push_that_changes_an_ignored_files_source_does_not_write_it() {
  new_mac home/dot_kept.tmpl $'{{ .shared }}\n' home/.chezmoidata.toml $'git_name = "R"\ngit_email = "r@example.com"\nshared = "one"\n' \
    apps/one/check $'grep -q two home/dot_kept.tmpl || { printf "k\\tk\\n"; exit 2; }\n' \
    apps/one/adopt $'echo two >home/dot_kept.tmpl\n'
  # As the source has it, so a push would bring it in line.
  home_file .kept $'one\n'
  mkdir -p "$HOME/.config/macelium"
  echo 'file:.kept' >"$HOME/.config/macelium/ignored"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(in_repo home/dot_kept.tmpl) == two ]] || fail "nothing was pushed"
  [[ $(cat "$HOME/.kept") == one ]] || fail "the push wrote the ignored file"
}

# Adds a .zshrc with a secret and a .gitconfig with its own identity, then
# runs that stopped before this Mac's files were written. Takes whether the
# push fails, or the run dies right after it.
stopped_early() {
  new_mac
  home_file .zshrc "a=1"$'\n'"export GITHUB_TOKEN=$token"$'\n'"export DB_PASSWORD='hunter2'"$'\n'
  work_gitconfig
  local before
  before=$(identity)
  if [[ $1 == push ]]; then
    fail_pushes
    run_tty m m y y -- "$tool" resolve
    assert_status 1
    allow_pushes
  else
    # git, once it has pushed, kills macelium.
    local git
    git=$(command -v git)
    printf '#!/bin/bash\n"%s" "$@"; status=$?\n[[ " $* " != *" push -u "* ]] || kill -9 $PPID\nexit $status\n' "$git" >"$sandbox/bin/git"
    chmod +x "$sandbox/bin/git"
    run_tty m m y y -- "$tool" resolve
    rm "$sandbox/bin/git"
    in_repo home/dot_zshrc >/dev/null || fail "nothing was pushed"
  fi
  assert_contains "$HOME/.zshrc" "$token"
  [[ ! -e $HOME/.zshrc.local && ! -e $HOME/.gitconfig.local ]] || fail "wrote a .local file"
  if [[ $1 == push ]]; then
    run_tty p --after "1 of 2 ·" r --after "2 of 2 ·" r y -- "$tool" resolve
  else
    run_tty r r y -- "$tool" resolve
  fi
  assert_status 0
  assert_contains "$out" "  Updating this Mac moves 2 lines that look like secrets to ~/.zshrc.local first."
  assert_contains "$out" "  Your git name and email on this Mac stay as they are, in ~/.gitconfig.local."
  [[ $(cat "$HOME/.zshrc.local") == "export GITHUB_TOKEN=$token"$'\n'"export DB_PASSWORD='hunter2'" ]] || fail ".zshrc.local: $(cat "$HOME/.zshrc.local")"
  assert_mode "$HOME/.zshrc.local" 600
  assert_not_contains "$HOME/.zshrc" hunter2
  [[ $(identity) == "$before" ]] || fail "the identity was $before, and is $(identity)"
  assert_never_pushed hunter2
  assert_clean
}

test_new_dotfiles_keep_what_was_to_move_when_the_push_fails() { stopped_early push; }

test_new_dotfiles_keep_what_was_to_move_when_the_run_dies_after_the_push() { stopped_early kill; }

# A dropped .zshrc edited here, whose adding back is committed and not pushed,
# keeps its sync record entry (259-D1): once pushed, it is edited on both
# sides, and its line goes only on an explicit "Update this Mac".
test_new_dotfiles_a_file_added_back_and_pushed_later_is_edited_on_both_sides() {
  new_mac home/dot_zshrc $'a=1\n'
  chezmoi apply
  "$harness" __record-sync || fail "recording the sync failed"
  git -C "$state" rm -q home/dot_zshrc
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m gone
  git -C "$state" push -q
  home_file .zshrc $'a=1\nexport DB_PASSWORD=hunter2\n'
  fail_pushes
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "── ~/.zshrc · no longer in state"
  allow_pushes
  run_tty p --after "── ~/.zshrc ·" s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "── ~/.zshrc · ⚠ edited on both sides"
  [[ $(cat "$HOME/.zshrc") == $'a=1\nexport DB_PASSWORD=hunter2' ]] || fail "~/.zshrc: $(cat "$HOME/.zshrc")"
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$HOME/.zshrc" "DB_PASSWORD"
}

test_new_dotfiles_an_unwritable_local_file_stops_the_run_after_the_push() {
  new_mac Brewfile $'brew "hello"\n'
  export STUB_BREW_MISSING='Formula hello'
  home_file .zshrc $'a=1\nexport DB_PASSWORD=hunter2\n'
  home_file .zshrc.local $'mine=1\n'
  chmod 400 "$HOME/.zshrc.local"
  local run
  # Adding the file, then taking the state repo's, which now has it.
  for run in "m r y y" "r r y"; do
    : >"$STUB_LOG"
    # shellcheck disable=SC2086 # a letter each
    run_tty $run -- "$tool" resolve
    assert_status 1
    assert_contains "$out" ".zshrc.local"
    assert_contains "$out" "Run \`macelium resolve\` again once that's fixed."
    assert_contains "$HOME/.zshrc" "export DB_PASSWORD=hunter2"
    [[ $(cat "$HOME/.zshrc.local") == mine=1 ]] || fail "~/.zshrc.local changed"
    in_repo home/dot_zshrc >/dev/null || fail "nothing was pushed"
    assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  done
}

test_new_dotfiles_warns_of_lines_the_repos_version_would_lose() {
  new_mac home/dot_zshrc $'theirs=1\n'
  home_file .zshrc $'if true; then\n  export DB_PASSWORD=hunter2\nfi\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "⚠ Updating this Mac loses 1 line that looks like a secret and can't be moved safely:" "      export DB_PASSWORD=…" \
    "Update this Mac from state  r" "Update state from this Mac, including that line  a" "Ignore on this Mac  i" "Skip for now  s"
}

test_new_dotfiles_never_offers_to_move_a_line_out_of_a_block() {
  new_mac
  home_file .bashrc $'if true; then\nexport DB_PASSWORD=hunter2\nfi\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "⚠ This line looks like a secret" "      export DB_PASSWORD=…" "including that line  a" "Skip for now  s"
  assert_not_contains "$out" "moved to ~/.bashrc.local"
}

test_new_dotfiles_warns_of_an_unindented_line_in_a_block_the_repos_version_would_lose() {
  new_mac home/dot_bashrc $'theirs=1\n'
  home_file .bashrc $'if true; then\nexport DB_PASSWORD=hunter2\nfi\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "⚠ Updating this Mac loses 1 line that looks like a secret and can't be moved safely:" "      export DB_PASSWORD=…"
}

test_new_dotfiles_a_declined_commit_leaves_no_source_behind() {
  new_mac
  home_file .config/mise/config.toml $'[tools]\n'
  run_tty m y n -- "$tool" resolve
  assert_status 1
  [[ ! -e $state/home/dot_config ]] || fail "left: $(find "$state/home/dot_config")"
}

test_new_dotfiles_adds_nothing_chezmoi_is_told_to_ignore() {
  new_mac home/.chezmoiignore $'.zshrc\n.config/mise\n' home/dot_config/mise/config.toml $'x\n'
  home_file .zshrc $'a=1\nexport DB_PASSWORD=hunter2\n'
  home_file .config/mise/config.toml $'[tools]\n'
  local before
  before=$(remote_commits)
  run_tty m y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "mise/config.toml"
  assert_order "$out" "the state repo's .chezmoiignore leaves it out" "left undecided: ~/.zshrc"
  [[ $(remote_commits) == "$before" && ! -e $HOME/.zshrc.local && -z $(git -C "$state" status --porcelain) ]] || fail "it changed something"
}

# The folder has no source, so chezmoi does not list it as ignored.
test_new_dotfiles_judges_an_ignored_folder_by_the_real_home_directory() {
  new_mac home/.chezmoiignore $'{{ if stat (joinPath .chezmoi.destDir ".marker") }}.config/mise{{ end }}\n'
  home_file .marker ''
  home_file .config/mise/config.toml $'[tools]\n'
  run_tty m y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "the state repo's .chezmoiignore leaves it out" "left undecided:"
  [[ ! -e $state/home/dot_config ]] || fail "left: $(find "$state/home/dot_config")"
  rm "$HOME/.marker"
  run_tty m y y -- "$tool" resolve
  assert_status 0
  in_repo home/dot_config/mise/config.toml >/dev/null || fail "it was not added"
}

test_new_dotfiles_commits_nothing_before_the_review_whatever_chezmoi_does() {
  new_mac home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n[git]\nautoCommit = true\nautoPush = true\n'
  home_file .zshrc $'a=1\n'
  local before
  before=$(git -C "$state" rev-parse HEAD)
  run_tty m y n -- "$tool" resolve
  assert_status 1
  [[ $(git -C "$state" rev-parse HEAD) == "$before" && $(git --git-dir="$sandbox/state.git" rev-parse HEAD) == "$before" ]] || fail "it committed"
}

# macelium's own rule finds them, which betterleaks's lack.
test_new_dotfiles_moves_authorization_headers_out_of_the_repo() {
  new_mac
  home_file .gitconfig $'[http "https://one.example.com/"]\n\textraHeader = Authorization: Basic bWU6aHVudGVyMg==\n[http "https://two.example.com/"]\n\textraHeader = Authorization: Bearer 8f3kQ9zLm2\n'
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "⚠ These 2 lines look like secrets:" "      extraHeader =…" "      extraHeader =…"
  assert_never_pushed bWU6aHVudGVyMg
  assert_never_pushed 8f3kQ9zLm2
  [[ $(git config --get-all http.https://one.example.com/.extraHeader) == "Authorization: Basic bWU6aHVudGVyMg==" ]] || fail "the header is lost"
  assert_clean
}

test_new_dotfiles_adds_a_file_with_the_final_newlines_it_has() {
  new_mac
  local ending
  for ending in '' $'\n\n'; do
    home_file .config/mise/config.toml "[settings]"$'\n'"quiet = true$ending"
    cp "$HOME/.config/mise/config.toml" "$sandbox/before"
    run_tty m y y -- "$tool" resolve
    assert_status 0
    cmp "$HOME/.config/mise/config.toml" "$sandbox/before" || fail "this Mac's file changed"
    cmp <(in_repo home/dot_config/mise/config.toml) "$sandbox/before" || fail "the state repo's file differs"
    assert_clean
    git -C "$state" rm -rq home/dot_config
    git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m gone
    git -C "$state" push -q
  done
}

test_new_dotfiles_refuses_to_add_a_file_of_only_blank_space() {
  new_mac
  home_file .config/mise/config.toml $'\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "macelium can't add this file. It holds only blank space, which chezmoi doesn't keep." "Ignore on this Mac  i" "Skip for now  s"
  assert_not_contains "$out" "Add to state"
}

test_new_dotfiles_adds_nothing_git_ignores() {
  new_mac
  home_file .zshrc $'a=1\nexport DB_PASSWORD=hunter2\n'
  # Not ~/.gitconfig, which resolve would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig
  echo '*zshrc' >"$sandbox/gitignore"
  git config --global core.excludesFile "$sandbox/gitignore"
  local before
  before=$(remote_commits)
  run_tty m y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "git ignores home/dot_zshrc, so it would never be committed" "left undecided: ~/.zshrc"
  [[ $(remote_commits) == "$before" && ! -e $HOME/.zshrc.local && ! -e $state/home/dot_zshrc ]] || fail "it changed something"
}

test_new_dotfiles_includes_secret_lines_whatever_chezmoi_does_about_secrets() {
  new_mac home/.chezmoi.toml.tmpl $'sourceDir = {{ .chezmoi.workingTree | quote }}\n[add]\nsecrets = "error"\n'
  home_file .zshrc "export GITHUB_TOKEN=$token"$'\n'
  run_tty a y y -- "$tool" resolve
  assert_status 0
  assert_contains <(in_repo home/dot_zshrc) "$token"
  assert_clean
}

# A declined commit leaves the sync record as it was, and no copy.
test_new_dotfiles_a_declined_commit_leaves_the_sync_record_and_no_copy() {
  new_mac home/dot_zshrc $'a=1\n'
  chezmoi apply
  "$harness" __record-sync || fail "recording the sync failed"
  git -C "$state" rm -q home/dot_zshrc
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m gone
  git -C "$state" push -q
  home_file .zshrc $'a=1\nexport DB_PASSWORD=hunter2\n'
  local record=$HOME/.local/state/macelium/sync-record before
  before=$(cat "$record")
  [[ $before == *.zshrc* ]] || fail "the record has no entry of ~/.zshrc"
  export TMPDIR=$sandbox/tmp
  mkdir "$TMPDIR"
  run_tty m y n -- "$tool" resolve
  assert_status 1
  [[ $(cat "$record") == "$before" ]] || fail "record: $(cat "$record")"
  [[ -z $(git -C "$state" status --porcelain --ignored) ]] || fail "left: $(git -C "$state" status --porcelain --ignored)"
  [[ -z $(find "$TMPDIR" -name 'macelium-add-*') ]] || fail "left: $(find "$TMPDIR")"
}

# Prints the modes of the files the next test adds, and of their folders.
added_modes() {
  (cd "$HOME" && stat -f '%Lp %N' Library .config && find .ssh .config/ghostty "Library/Application Support" -exec stat -f '%Lp %N' {} +)
}

test_new_dotfiles_adds_catalog_files_with_the_modes_they_have() {
  new_mac
  local code="Library/Application Support/Code/User/settings.json" file modes
  home_file .ssh/config $'Host *\n  ServerAliveInterval 60\n'
  home_file .config/ghostty/config $'theme = nord\n'
  home_file "$code" $'{\n  "editor.fontSize": 13\n}\n'
  chmod 700 "$HOME/.ssh" "$HOME/Library" "$HOME/Library/Application Support"
  chmod 600 "$HOME/.ssh/config"
  modes=$(added_modes)
  run_tty m m m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.config/ghostty/config · Not in state"
  assert_contains "$out" "~/.ssh/config · Not in state"
  assert_contains "$out" "~/$code · Not in state"
  assert_contains "$out" "Changes applied"
  assert_not_contains "$out" "Adding it puts"
  assert_clean
  [[ $(added_modes) == "$modes" ]] || fail "the modes were $modes, and are $(added_modes)"
  for file in "home/private_dot_ssh/private_config:.ssh/config" "home/dot_config/ghostty/config:.config/ghostty/config" \
    "home/private_Library/private_Application Support/Code/User/settings.json:$code"; do
    cmp <(in_repo "${file%%:*}") "$HOME/${file#*:}" || fail "the state repo's ${file%%:*} differs"
  done
}

test_new_dotfiles_adds_an_empty_file() {
  new_mac
  home_file .config/ghostty/config ''
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "~/.config/ghostty/config"
  in_repo home/dot_config/ghostty/empty_config >/dev/null || fail "added: $(git -C "$state" ls-files)"
  [[ -f $HOME/.config/ghostty/config && ! -s $HOME/.config/ghostty/config ]] || fail "the file is not empty"
  assert_clean
}

test_new_dotfiles_startup_files_load_the_secrets_moved_out_of_them() {
  new_mac
  home_file .zprofile $'a=1\nexport DB_PASSWORD=hunter2\n'
  home_file .profile $'b=1\nexport OTHER_PASSWORD=hunter3\n'
  run_tty s s -- "$tool" resolve
  assert_contains "$out" "with that line moved to ~/.profile.local"
  assert_contains "$out" "with that line moved to ~/.zprofile.local"
  run_tty m m y y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$HOME/.zprofile.local") == "export DB_PASSWORD=hunter2" ]] || fail ".zprofile.local: $(cat "$HOME/.zprofile.local")"
  [[ $(cat "$HOME/.profile.local") == "export OTHER_PASSWORD=hunter3" ]] || fail ".profile.local: $(cat "$HOME/.profile.local")"
  assert_never_pushed hunter
  assert_clean
  [[ $(env -u ZDOTDIR zsh -l -c 'echo $a $DB_PASSWORD') == "1 hunter2" ]] || fail "a login zsh lacks the value"
  [[ $(sh -c '. ~/.profile; echo $b $OTHER_PASSWORD') == "1 hunter3" ]] || fail "sh lacks the value"
}

test_new_dotfiles_names_a_startup_files_own_local_file() {
  new_mac
  home_file .zprofile $'a=1\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "  Adding it puts a line at the end that loads ~/.zprofile.local, for anything" "  that belongs only on this Mac."
}

test_new_dotfiles_a_startup_file_with_no_local_file_can_be_sourced_under_set_e() {
  new_mac
  home_file .bashrc $'a=1\n'
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ ! -e $HOME/.bashrc.local ]] || fail "wrote ~/.bashrc.local with nothing to move"
  [[ $(bash -c 'set -e; source ~/.bashrc; echo $a') == 1 ]] || fail "sourcing ~/.bashrc failed"
}

# chezmoi lists neither's files as managed.
test_new_dotfiles_leaves_out_what_is_in_a_symlink_or_an_external_of_the_repos() {
  git init -q "$sandbox/vim"
  echo 'set number' >"$sandbox/vim/vimrc"
  git -C "$sandbox/vim" add vimrc
  git -C "$sandbox/vim" -c user.name=test -c user.email=test@example.com commit -q -m vim
  mkdir "$sandbox/ghostty"
  echo 'theme = nord' >"$sandbox/ghostty/config"
  new_mac home/dot_config/symlink_ghostty "$sandbox/ghostty" \
    home/.chezmoiexternal.toml "[\".vim\"]"$'\n'"type = \"git-repo\""$'\n'"url = \"$sandbox/vim\""$'\n'
  chezmoi apply
  [[ -f $HOME/.vim/vimrc && -f $HOME/.config/ghostty/config ]] || fail "chezmoi apply did not write them"
  assert_clean
}

# {machine} is where macelium's own text takes its word for the computer.
test_new_dotfiles_keeps_the_users_text_that_looks_like_a_placeholder() {
  export MACELIUM_HARNESS_PLATFORM=linux
  new_mac 'home/dot_{machine}' $'on this {machine}\n'
  run_tty r y -- "$tool" resolve
  assert_order "$out" '~/.{machine}' "on this {machine}" "Add to this machine  r"
  [[ $(cat "$HOME/.{machine}") == "on this {machine}" ]] || fail "wrote: $(cat "$HOME/.{machine}")"
  run diff
  assert_contains "$out" "No changes. This machine matches the state repo."
}

test_new_dotfiles_names_the_computer_by_its_os() {
  new_mac home/dot_zshrc $'x\n'
  local os
  for os in darwin:Mac linux:machine; do
    export MACELIUM_HARNESS_PLATFORM=${os%:*}
    run diff
    assert_contains "$out" "In state, not on this ${os#*:} (1)"
    run help
    assert_contains "$out" "connect this ${os#*:} to it"
    assert_not_contains "$out" "{machine}"
  done
}

# Each heading a group of files can have, its menu, each file's own screen and
# the summary. A Mac's are in test_groups.sh.
test_new_dotfiles_groups_fit_80_columns_in_the_linux_flow() {
  export MACELIUM_HARNESS_PLATFORM=linux
  local loads='[ ! -r ~/.zshrc.local ] || . ~/.zshrc.local' wide
  new_mac macelium.conf $'contract 3\n' .macelium-catalog $'added ~/.zsh/**\n' home/dot_zshrc $'a\n'"$loads"$'\n' home/dot_zprofile $'a\nb\nc\n'
  chezmoi apply
  "$harness" __record-sync || fail "recording the sync failed"
  printf 'x\n' | tee "$state/home/dot_one" >"$state/home/dot_two"
  printf 'a\nb\nC\n' >"$state/home/dot_zprofile"
  git -C "$state" add home
  git -C "$state" -c user.name=t -c user.email=t@example.com commit -q -m more
  git -C "$state" push -q
  home_file .zshrc $'a\nexport B=1\n'"$loads"$'\n'
  home_file .zsh/aliases.zsh $'alias ll="ls -l"\n'
  home_file .zsh/path.zsh $'path+=(~/bin)\n'
  run_tty e i r e r l e i i y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "In state, not on this machine (2)" "Add both to this machine  r" "Decide each  e" "Remove from state  m" \
    "Different on this machine (2)" "Update each from the side that changed: 1 in state, 1 on this machine  k" \
    "Move this machine's added lines to ~/.zshrc.local  l" "New files ~/.zsh/** matches (2)" "Ignore both on this machine  i" \
    "── Ready to apply" "Update this machine from state" "Keep on this machine only" "Changes applied"
  # But for the sandbox's own paths, which are longer than a real one.
  wide=$(sed -n '/── Files/,/Go ahead?/p' "$out" | grep -vF "$sandbox" | perl -CSD -ne 'print if length > 81')
  [[ -z $wide ]] || fail "wider than 80 columns: $wide"
}
