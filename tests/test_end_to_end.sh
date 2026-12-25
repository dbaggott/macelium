# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, harness, sandbox, down, out and status
# shellcheck disable=SC2088 # a ~ in quotes is text macelium prints
# A1 to A5 of https://github.com/dbaggott/macelium/issues/176: setup on a first
# Mac, a second and a new one, and resolve between them, with the real chezmoi,
# and the Homebrew and the defaults that keep state. A6 is
# tests/test_one_flow.sh.

# The Homebrew that keeps state, and its apps, without their tests, which run
# from that file.
# shellcheck source=/dev/null
source "$(dirname "${BASH_SOURCE[0]}")/test_hand_apps.sh"
# shellcheck disable=SC2046 # one function name a word
unset -f $(declare -F | awk '$3 ~ /^test_/ { print $3 }')

url=https://git.example.org/me/new

# Takes a Mac's name, and goes on as that Mac, which has nothing at first.
on_mac() {
  export HOME=$sandbox/$1/home HOMEBREW_MAC=$sandbox/$1/homebrew MACELIUM_HARNESS_APPLICATIONS=$sandbox/$1/Applications STUB_DEFAULTS_DIR=$sandbox/$1/defaults
  export STUB_COMPUTER_NAME=$1
  mkdir -p "$HOME" "$HOMEBREW_MAC" "$MACELIUM_HARNESS_APPLICATIONS" "$STUB_DEFAULTS_DIR"
  : >"$STUB_LOG"
}

# The Macs' shared world: an empty repo on a host other than GitHub, and the
# real tools.
macs() {
  printf '#!/bin/bash\n%s\n' "$(real_chezmoi)" >"$sandbox/bin/chezmoi"
  mv "$sandbox/bin/defaults" "$sandbox/bin/read-defaults"
  cat >"$sandbox/bin/defaults" <<'STUB'
#!/bin/bash
# defaults write <domain> <key> -<type> <value> is kept.
if [[ $1 == write && $# == 5 ]]; then
  file=$STUB_DEFAULTS_DIR/$2.plist
  [[ -e $file ]] || printf '<plist version="1.0"><dict/></plist>\n' >"$file"
  type=${4/#-int/-integer}
  plutil -replace "$3" "$type" "$5" "$file"
fi
exec read-defaults "$@"
STUB
  chmod +x "$sandbox/bin/defaults"
  use_homebrew
  unset STUB_SOURCE_PATH
  # Not ~/.gitconfig, which setup would offer to add.
  export GIT_CONFIG_GLOBAL=$sandbox/gitconfig MACELIUM_SKIP_SELF_UPGRADE=1
  git config --global user.name Test
  git config --global user.email test@example.com
  git init -q --bare -b main "$sandbox/new.git"
  git config --global url."file://$sandbox/new.git".insteadOf "$url"
}

published() { git --git-dir="$sandbox/new.git" show "HEAD:${1:-Brewfile}"; }
installed() { sort "$HOMEBREW_MAC/formulae" "$HOMEBREW_MAC/casks" | tr '\n' ' '; }

# Takes a setting's key and value, true or false, of Finder's.
finder() { defaults write com.apple.finder "$1" -bool "$2"; }

# What the first Mac has.
first_mac_has() {
  on_mac first
  printf 'hello\njq\nredis\ndbaggott/tap/macelium\n' >"$HOMEBREW_MAC/formulae"
  echo redis >"$HOMEBREW_MAC/services"
  echo me.extension >"$HOMEBREW_MAC/extensions"
  hand_app "Example App" com.example.app 2.0
  hand_app Second com.example.second 1.0
  hand_app Updates com.example.updates 1.0
  store_app "From Store" com.example.store 1234
  finder ShowPathbar true
  printf 'alias ll="ls -l"\nexport DB_PASSWORD=hunter2\n' >"$HOME/.zshrc"
}

# Sets up a first Mac with one setup run, into a new state repo: ~/.zshrc
# without its secret, hello, redis, Example App, the App Store app and the
# setting are shared, jq, the app Second and the extension stay on that Mac
# only, and the app Updates is ignored.
first_mac() {
  macs
  first_mac_has
  run_tty "$down" "$url" '' '' '' --after "── Files ─" m e mjljmjmjl e mjlji m y y -- "$harness" setup
  assert_status 0
}

test_a1_one_setup_run_offers_all_a_first_mac_has_and_leaves_diff_clean() {
  first_mac
  assert_order "$out" "is ready." "Next, choose what goes in it." "==> Connecting this Mac to new" "==> Starting macelium's drift check" \
    "── Files ─" "~/.zshrc" "On this Mac, not in new (5)" "formula hello" "formula jq" "formula redis" "App Store app From Store" "VS Code extension me.extension" \
    "Apps you installed yourself (3)" "── macOS settings ─" "Show the path bar in Finder" "Setup complete"
  assert_diff_clean
  [[ $(published) == 'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always
brew "hello"
brew "redis", restart_service: :changed
brew "mas"
cask "example-app"
mas "From Store", id: 1234' ]] || fail "Brewfile: $(published)"
  assert_contains <(published macos.sh) "setting com.apple.finder ShowPathbar bool true"
  assert_contains <(published home/dot_zshrc) 'alias ll="ls -l"'
  [[ $(cat "$(local_brewfile)") == $'brew "jq"\ncask "second"\nvscode "me.extension"' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ $(cat "$(record)") == $'app:com.example.updates\tUpdates' ]] || fail "ignored: $(cat "$(record)")"
  [[ $(cat "$HOME/.zshrc.local") == 'export DB_PASSWORD=hunter2' ]] || fail ".zshrc.local: $(cat "$HOME/.zshrc.local")"
  local name
  for name in jq second updates me.extension hunter2; do
    [[ -z $(git --git-dir="$sandbox/new.git" log --all --format=%h -i -G "\b$name\b") ]] || fail "the state repo has had $name"
  done
  [[ $(git --git-dir="$sandbox/new.git" log --format='%(trailers:key=Macelium-Mac,valueonly,separator=)') == $'first\nfirst' ]] ||
    fail "commits: $(git --git-dir="$sandbox/new.git" log)"
}

test_setup_on_a_first_mac_offers_a_catalog_file() {
  macs
  on_mac first
  mkdir -p "$HOME/.config/ghostty"
  echo 'theme = nord' >"$HOME/.config/ghostty/config"
  run_tty "$down" "$url" '' '' '' --after "── Files ─" m y y -- "$harness" setup
  assert_status 0
  assert_order "$out" "── Files ─" "~/.config/ghostty/config" "Setup complete"
  [[ $(published home/dot_config/ghostty/config) == 'theme = nord' ]] || fail "the state repo lacks it"
}

# Quitting at the first question leaves the rest to resolve, which asks the same.
test_a1_quitting_at_the_first_question_leaves_the_same_questions_to_resolve() {
  macs
  first_mac_has
  run_tty "$down" "$url" '' '' '' --after "Skip for now" "$eof" -- "$harness" setup
  assert_status 1
  assert_order "$out" "==> Starting macelium's drift check" "── Files ─" "This Mac is connected to new. Run \`macelium resolve\` to go on."
  assert_contains "$STUB_LOG" "bundle brew dbaggott/tap/macelium"
  [[ $(published) == 'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always' ]] || fail "Brewfile: $(published)"
  run_tty m e mjljmjmjl e mjlji m y y -- "$harness" resolve
  assert_status 0
  assert_order "$out" "~/.zshrc" "On this Mac, not in new (5)" "Apps you installed yourself (3)" "Show the path bar in Finder"
  assert_diff_clean
}

# A2, with a package and an app of its own, the rest of the repo's missing, and
# a setting that differs from a declared one.
test_a2_one_setup_run_asks_a_second_mac_about_each_group() {
  first_mac
  on_mac second
  printf 'wget\nhello\ndbaggott/tap/macelium\n' >"$HOMEBREW_MAC/formulae"
  finder ShowPathbar false
  run_tty --after "── Files ─" r l r r y -- "$harness" setup "$url"
  assert_status 0
  assert_order "$out" "In new, not on this Mac (1)" "~/.zshrc" "On this Mac, not in new (1)" "formula wget" "In new, not on this Mac (4)" \
    "Different on this Mac (1)" "Setup complete"
  assert_not_contains "$out" "── 1 of "
  assert_diff_clean
  [[ $(installed) == "dbaggott/tap/macelium example-app hello mas redis wget " ]] || fail "installed: $(installed)"
  [[ $(cat "$(local_brewfile)") == 'brew "wget"' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ ! -s $HOMEBREW_MAC/extensions && ! -e $MACELIUM_HARNESS_APPLICATIONS/Second.app && ! -e $MACELIUM_HARNESS_APPLICATIONS/Updates.app ]] ||
    fail "it has what the first Mac kept to itself"
}

# With a token in the URL, through the clone, the commit and the push. The
# clone's own git config is where git keeps the URL.
test_setup_never_shows_a_token_in_the_url_through_a_whole_run() {
  first_mac
  on_mac second
  printf 'wget\nhello\ndbaggott/tap/macelium\n' >"$HOMEBREW_MAC/formulae"
  local token_url=https://me:tok123@git.example.org/me/new held
  git config --global --add url."file://$sandbox/new.git".insteadOf "$token_url"
  run_tty --after "── Files ─" r m r r y y -- "$harness" setup "$token_url"
  assert_status 0
  assert_order "$out" "push it to https://git.example.org/me/new" "Setup complete"
  assert_not_contains "$out" tok123
  held=$(grep -rl tok123 "$HOME")
  [[ $held == */new/.git/config ]] || fail "the token is in: $held"
}

# Takes the answers to setup's questions on a second Mac with its own, older
# Example App, after those about files and what the repo has.
second_mac_with_its_own_copy() {
  first_mac
  on_mac second
  rm "$sandbox/bin/mas"
  hand_app "Example App" com.example.app 1.0
  [[ -z ${own_copy:-} ]] || hand_app "$own_copy" com.example.store 1.0
  run_tty --after "── Files ─" r r "$@" -- "$harness" setup "$url"
  assert_status 0
  assert_order "$out" "Homebrew can't take over your copy of Example App: you have 1.0, Homebrew has 2.0." "── Ready to apply" "Setup complete"
}

assert_got_the_store_app() {
  [[ -e "$MACELIUM_HARNESS_APPLICATIONS/From Store.app/Contents/_MASReceipt" ]] || fail "no App Store app"
}

test_a2_a_second_mac_replaces_its_own_copy() {
  second_mac_with_its_own_copy r r y
  assert_got_the_store_app
  [[ $(cat "$HOMEBREW_MAC/casks") == example-app ]] || fail "casks: $(cat "$HOMEBREW_MAC/casks")"
}

# With its own copy of the App Store app too.
test_a2_a_second_mac_keeps_its_own_copies() {
  own_copy="From Store" second_mac_with_its_own_copy i i r y
  assert_contains "$out" "From Store can't be installed from the App Store: this Mac already has a copy."
  [[ ! -s $HOMEBREW_MAC/casks && ! -e "$MACELIUM_HARNESS_APPLICATIONS/From Store.app/Contents/_MASReceipt" ]] || fail "a copy was replaced"
  [[ $(sort "$(record)") == $'cask:example-app\tcask example-app\nmas:From Store\tApp Store app From Store' ]] || fail "ignored: $(cat "$(record)")"
}

test_a2_a_second_mac_removes_the_app_from_the_state_repo() {
  second_mac_with_its_own_copy m r y y
  assert_got_the_store_app
  assert_not_contains <(published) example-app
  assert_contains "$(record)" "app:com.example.app"
}

test_a2_a_second_mac_skips_its_own_copy() {
  second_mac_with_its_own_copy s r y
  assert_got_the_store_app
  [[ ! -s $HOMEBREW_MAC/casks ]] || fail "casks: $(cat "$HOMEBREW_MAC/casks")"
}

test_a3_one_choice_a_section_sets_up_a_new_mac_past_a_cask_that_fails() {
  first_mac
  on_mac new
  run_tty --after "── Files ─" r r r y -- "$harness" setup "$url"
  assert_status 0
  assert_contains "$out" "Setup complete"
  assert_diff_clean
  [[ $(installed) == "dbaggott/tap/macelium example-app hello mas redis " ]] || fail "installed: $(installed)"

  on_mac newer
  HOMEBREW_REFUSES=example-app run_tty --after "── Files ─" r r r y -- "$harness" setup "$url"
  assert_status 1
  assert_order "$out" "── Failed (1)" "cask example-app" "Everything else is done. Run \`macelium resolve\` to try again."
  [[ $(installed) == "dbaggott/tap/macelium hello mas redis " && -e $HOME/.zshrc ]] || fail "installed: $(installed)"
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "In new, not on this Mac (1)"
  assert_diff_clean
}

# Prints what the last run asked, from its first section to its end.
asked() { sed -n '/^── Files ─/,/^No changes made/p' "$out"; }

test_a4_setup_and_resolve_ask_the_same() {
  first_mac
  on_mac second
  printf 'wget\nhello\ndbaggott/tap/macelium\n' >"$HOMEBREW_MAC/formulae"
  hand_app Second com.example.second 1.0
  finder ShowPathbar false
  finder ShowStatusBar true
  # Without the terminal's echo, which shows a key wherever the output has got
  # to when it arrives before a menu reads it.
  # shellcheck disable=SC2016 # expanded by the inner bash
  local by_setup without_echo=(/bin/bash -c 'stty -echo; exec "$@"' _)
  run_tty --after "── Files ─" s s s s s s -- "${without_echo[@]}" "$harness" setup "$url"
  assert_status 0
  by_setup=$(asked)
  run_tty --after "── Files ─" s s s s s s -- "${without_echo[@]}" "$harness" resolve
  assert_status 0
  [[ $by_setup == *"formula wget"*"app Second"*"Cask example-app"*"Different on this Mac (1)"* ]] || fail "setup asked: $by_setup"
  [[ $by_setup == "$(asked)" ]] || fail "they differ: $(diff <(printf '%s\n' "$by_setup") <(asked))"
}

# A5's two Macs, in line with each other, hello then uninstalled on the second.
hello_uninstalled_on_the_second() {
  first_mac
  on_mac second
  run_tty --after "── Files ─" r r r y -- "$harness" setup "$url"
  assert_status 0
  sed -i '' /hello/d "$HOMEBREW_MAC/formulae"
}

test_a5_adding_it_back_or_ignoring_it_leaves_the_first_mac_nothing_to_decide() {
  hello_uninstalled_on_the_second
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_diff_clean
  sed -i '' /hello/d "$HOMEBREW_MAC/formulae"
  run_tty i y -- "$harness" resolve
  assert_status 0
  assert_diff_clean
  on_mac first
  assert_diff_clean
}

test_a5_removing_it_from_the_repo_has_the_first_mac_asked() {
  hello_uninstalled_on_the_second
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_not_contains <(published) hello
  on_mac first
  run_tty y --after "── Homebrew ─" s -- "$harness" resolve
  assert_status 0
  assert_order "$out" "On this Mac, not in new (1)" "formula hello" "Add to new  m" "Keep on this Mac only  l" "Uninstall  u"
}

test_a5_removing_from_the_repo_what_the_first_mac_ignores_leaves_it_clean() {
  hello_uninstalled_on_the_second
  on_mac first
  # Ignored there while missing, then installed again by hand.
  sed -i '' /hello/d "$HOMEBREW_MAC/formulae"
  run_tty i y -- "$harness" resolve
  assert_status 0
  echo hello >>"$HOMEBREW_MAC/formulae"
  on_mac second
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_not_contains <(published) hello
  on_mac first
  git -C "$HOME/.local/share/macelium/new" pull -q
  assert_diff_clean
}

test_a5_an_app_ignored_on_the_first_mac_stays_so_when_the_second_shares_it() {
  hello_uninstalled_on_the_second
  hand_app Updates com.example.updates 1.0
  run_tty m r y y -- "$harness" resolve
  assert_status 0
  assert_contains <(published) 'cask "updates"'
  on_mac first
  git -C "$HOME/.local/share/macelium/new" pull -q
  assert_diff_clean
  # Something else to resolve.
  sed -i '' /redis/d "$HOMEBREW_MAC/formulae"
  : >"$STUB_LOG"
  run_tty r y -- "$harness" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "bundle brew redis"
  assert_not_contains "$STUB_LOG" "bundle cask updates"
}

# A1 to A3 of https://github.com/dbaggott/macelium/issues/207.

# Takes the names of two new Macs, and connects both to a state repo the first
# creates with nothing of its own.
two_macs() {
  macs
  on_mac "$1"
  run_tty "$down" "$url" '' '' '' -- "$harness" setup
  assert_status 0
  on_mac "$2"
  run_tty -- "$harness" setup "$url"
  assert_status 0
}

# Pulls this Mac's clone, which diff does not.
pull() { git -C "$HOME/.local/share/macelium/new" pull -q; }

test_catalog_a1_a_listed_file_from_one_mac_to_the_other_and_away() {
  two_macs a b
  on_mac a
  mkdir "$HOME/.foo"
  echo one >"$HOME/.foo/settings"
  run config catalog add "$HOME/.foo/settings"
  assert_status 0
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_diff_clean

  on_mac b
  run_tty y --after "── Files ─" r y -- "$harness" resolve
  assert_status 0
  [[ $(cat "$HOME/.foo/settings") == one ]] || fail "b lacks the file"
  assert_diff_clean

  # Removed from the catalog, it still syncs both ways.
  on_mac a
  run config catalog remove "$HOME/.foo/settings"
  assert_status 0
  assert_contains "$out" "new still has the file, so it keeps syncing."
  echo two >"$HOME/.foo/settings"
  run_tty m y y -- "$harness" resolve
  assert_status 0
  on_mac b
  run_tty y --after "── Files ─" r y -- "$harness" resolve
  assert_status 0
  [[ $(cat "$HOME/.foo/settings") == two ]] || fail "b has: $(cat "$HOME/.foo/settings")"
  echo three >"$HOME/.foo/settings"
  run_tty m y y -- "$harness" resolve
  assert_status 0
  on_mac a
  run_tty y --after "── Files ─" r y -- "$harness" resolve
  assert_status 0
  [[ $(cat "$HOME/.foo/settings") == three ]] || fail "a has: $(cat "$HOME/.foo/settings")"

  rm -r "$HOME/.foo"
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "── ~/.foo/settings · deleted on this Mac"
  assert_not_contains "$out" "── ~/.foo ·"
  assert_not_contains "$out" "Failed"
  assert_diff_clean

  on_mac b
  pull
  run diff
  assert_status 2
  assert_contains "$out" "~/.foo/settings   no longer in new"
  # Removing it is the default, as b's copy is as last synced.
  run_tty '' y -- "$harness" resolve
  assert_status 0
  [[ ! -e $HOME/.foo/settings ]] || fail "b still has the file"
  assert_diff_clean
  on_mac a
  assert_diff_clean

  run config catalog add "$HOME/.foo/settings"
  assert_status 0
  mkdir "$HOME/.foo"
  echo four >"$HOME/.foo/settings"
  run_tty s -- "$harness" resolve
  assert_order "$out" "── ~/.foo/settings · Not in new" "Add to new  m"
  # Shared again, it is new to the Mac that removed it.
  run_tty m y y -- "$harness" resolve
  assert_status 0
  on_mac b
  pull
  run diff
  assert_contains "$out" "~/.foo/settings   new in new"
}

test_catalog_a2_a_first_mac_adds_a_secret_free_zprofile_a_config_and_a_script() {
  macs
  on_mac first
  mkdir -p "$HOME/.config/ghostty" "$HOME/bin"
  printf 'export A=1\nexport DB_PASSWORD=hunter2\n' >"$HOME/.zprofile"
  echo 'theme = nord' >"$HOME/.config/ghostty/config"
  printf '#!/bin/sh\n' >"$HOME/bin/backup.sh"
  chmod 755 "$HOME/bin/backup.sh"
  run_tty "$down" "$url" '' '' '' --after "── Files ─" m m y y -- "$harness" setup
  assert_status 0
  assert_contains "$out" "~/.config/ghostty/config · Not in new"
  assert_contains "$out" "~/.zprofile · Not in new"
  assert_contains "$out" "Setup complete"
  assert_not_contains "$out" backup.sh
  run config catalog add "$HOME/bin/backup.sh"
  assert_status 0
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_contains "$out" "~/bin/backup.sh · Not in new"
  [[ $(cat "$HOME/.zprofile.local") == 'export DB_PASSWORD=hunter2' ]] || fail ".zprofile.local: $(cat "$HOME/.zprofile.local")"
  assert_not_contains "$HOME/.zprofile" hunter2
  [[ -z $(git --git-dir="$sandbox/new.git" log --all --format=%h -S hunter2) ]] || fail "the state repo has had the secret"
  published home/bin/executable_backup.sh >/dev/null || fail "the state repo lacks the script"
  [[ -x $HOME/bin/backup.sh ]] || fail "the script is not executable"
  assert_diff_clean
}

test_catalog_a3_macs_whose_folders_have_different_permissions() {
  two_macs private open
  chmod 755 "$HOME/.config"
  on_mac private
  mkdir -p "$HOME/.config/ghostty"
  chmod 700 "$HOME/.config"
  echo 'theme = nord' >"$HOME/.config/ghostty/config"
  run_tty m y y -- "$harness" resolve
  assert_status 0
  assert_diff_clean
  on_mac open
  run_tty y --after "── Files ─" r r y -- "$harness" resolve
  assert_status 0
  [[ $(cat "$HOME/.config/ghostty/config") == 'theme = nord' ]] || fail "it lacks the file"
  assert_diff_clean
  assert_diff_clean
}

test_a_state_repo_created_on_linux_sets_a_mac_up_with_its_drift_check() {
  macs
  on_mac linux
  MACELIUM_HARNESS_PLATFORM=linux run_tty '' '' '' -- "$harness" setup "$url"
  assert_status 0
  assert_contains "$out" "is ready."
  [[ $(published) == 'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always' ]] || fail "Brewfile: $(published)"
  on_mac mac
  echo dbaggott/tap/macelium >"$HOMEBREW_MAC/formulae"
  run_tty -- "$harness" setup "$url"
  assert_status 0
  assert_order "$out" "==> Starting macelium's drift check" "macelium will check for drift in the background." "Setup complete."
  assert_diff_clean
}
