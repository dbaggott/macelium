# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# resolve runs its steps in order: chezmoi apply, brew bundle over the state
# repo's Brewfile then the local one, mise install, the settings, the hooks.

test_resolve_runs_steps_in_order() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'brew "hello"\n' \
    macos.sh $'setting com.example.macelium-test greeting string hello\nrestart_on_change com.example.macelium-test MaceliumTest\n' \
    apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n'
  mkdir -p "$HOME/.config/macelium"
  echo 'brew "tree"' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_MISSING=$'Formula hello\nFormula tree'
  run_tty r r o r r y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Changes applied"
  assert_order "$STUB_LOG" \
    "chezmoi apply --force" \
    "brew bundle --file=-" \
    "defaults write com.example.macelium-test greeting -string hello" \
    "hook one ran"
  # The Brewfile.local step reads it on stdin too, after the shared step and
  # before the settings.
  local steps
  steps=$(grep -nxF "brew bundle --file=-" "$STUB_LOG" | cut -d : -f 1)
  [[ $(wc -l <<<"$steps") -eq 2 && $(tail -n 1 <<<"$steps") -lt $(grep -nF "defaults write" "$STUB_LOG" | cut -d : -f 1) ]] ||
    fail "not two brew bundle steps before the settings"
  [[ $(brew_bundle_stdin 1) == 'brew "hello"' ]] || fail "the Brewfile step read: $(brew_bundle_stdin 1)"
  [[ $(brew_bundle_stdin 2) == 'brew "tree"' ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 2)"
  # No mise item was decided and no mise config written.
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
}

# resolve's brew bundle and mise install steps run as logged steps: their
# output goes to ~/Library/Logs/macelium/resolve.log, and the terminal shows
# only Homebrew's progress lines.

resolve_log_path() {
  echo "$HOME/Library/Logs/macelium/resolve.log"
}

test_resolve_logs_its_brew_bundle_steps() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT=$'Using hello\nInstalling tree\nUpgrading wget\nTapping some/tap\nDownloading tree.tar.gz'
  export STUB_BREW_MISSING='Formula hello'
  run_tty r r y -- "$tool" resolve
  assert_status 0
  local log
  log=$(resolve_log_path)
  assert_contains "$out" "==> brew bundle, the state repo's Brewfile (output in $log)"
  assert_contains "$out" "Installing tree"
  assert_contains "$out" "Upgrading wget"
  assert_contains "$out" "Tapping some/tap"
  assert_not_contains "$out" "Using hello"
  assert_not_contains "$out" "Downloading tree.tar.gz"
  # The steps' output stays between the lines resolve records.
  assert_order "$log" "Go ahead? yes" "brew bundle --file=-" "Outcome: Changes applied"
  assert_contains "$log" "Using hello"
  assert_contains "$log" "Downloading tree.tar.gz"
  assert_contains "$log" "Installing tree"
  assert_contains "$out" "Changes applied"
}

test_resolve_goes_on_past_a_brew_bundle_that_fails() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_FAILS=1 STUB_BREW_MISSING='Formula hello'
  run_tty r r y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "Failed, exit status 1:" "Error: the bundle failed" "── Failed (1)" \
    "brew bundle, the state repo's Brewfile: the bundle failed" "Everything else is done. Run \`macelium resolve\` to try again."
  assert_contains "$(resolve_log_path)" "Error: the bundle failed"
  assert_not_contains "$out" "Changes applied"
}

# After a brew step, resolve reads the caveats of the formulae and casks it
# installed, upgraded or reinstalled from brew info, and shows them.

test_resolve_shows_the_caveats_of_what_brew_bundle_installed() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "me/tap/x"\nvscode "me.ext"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT=$'Installing hello\nInstalling x\nInstalling me.ext'
  export STUB_BREW_CAVEATS=$'hello Add hello to your PATH.\nme/tap/x Restart your Mac.'
  export STUB_BREW_MISSING=$'Formula hello\nCask me/tap/x\nVSCode Extension me.ext'
  run_tty r r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Installing x" "Caveats for hello:" "  Add hello to your PATH." "Caveats for x:" "  Restart your Mac." "Changes applied"
  assert_contains "$(resolve_log_path)" "Caveats for hello:"
  assert_contains "$STUB_LOG" "brew info --formula hello"
  assert_contains "$STUB_LOG" "brew info --cask me/tap/x"
  grep -F "brew info" "$STUB_LOG" | grep -qF "me.ext" && fail "brew info was asked about the vscode entry"
  return 0
}

test_resolve_shows_the_caveats_of_what_a_failed_brew_bundle_installed() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "tree"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT=$'Installing hello\nInstalling tree\nInstalling tree has failed!'
  export STUB_BREW_BUNDLE_FAILS=1
  export STUB_BREW_CAVEATS=$'hello Add hello to your PATH.\ntree Plant tree.' STUB_BREW_MISSING=$'Formula hello\nFormula tree'
  run_tty r r y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "Caveats for hello:" "  Add hello to your PATH." "Failed, exit status 1:"
  assert_not_contains "$out" "Plant tree."
  assert_contains "$STUB_LOG" "brew info --formula hello"
}

test_resolve_reads_no_caveats_when_brew_bundle_installed_nothing() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT='Using hello'
  export STUB_BREW_CAVEATS='hello Add hello to your PATH.'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$STUB_LOG" "brew info --formula hello"
  assert_not_contains "$out" "Caveats for"
}

test_resolve_warns_once_when_it_cannot_read_the_caveats() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  mkdir -p "$HOME/.config/macelium"
  echo 'brew "tree"' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT=$'Installing hello\nInstalling tree'
  export STUB_BREW_INFO_ERROR='no network' STUB_BREW_MISSING=$'Formula hello\nFormula tree'
  run_tty r r o y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Changes applied"
  [[ $(grep -cF "⚠ macelium couldn't read the caveats" "$out") -eq 1 ]] || fail "not shown once"
  [[ $(grep -cF "Warning: macelium couldn't read the caveats" "$out") -eq 1 ]] || fail "not recapped once"
}

test_resolve_says_what_to_do_when_macos_refuses_a_cask_upgrade() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "shottr"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT="chown: /Applications/Shottr.app/Contents: Operation not permitted
Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'."
  export STUB_BREW_BUNDLE_FAILS=1 STUB_BREW_OUTDATED='Cask shottr'
  run_tty r u y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "Error: the bundle failed" "App Management (System Settings → Privacy & Security → App Management)" \
    "mv /opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app ~/.Trash/" "── Failed (1)"
}

test_resolve_declined_changes_nothing() {
  make_state macelium.conf $'contract 1\n' \
    apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n'
  run_tty r n -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_resolve_rereads_the_manifest_after_pulling() {
  make_state macelium.conf $'contract 1\n'
  # Another clone pushes a manifest for a newer macelium.
  git clone -q "$sandbox/state.git" "$sandbox/other"
  printf 'contract 5\n' >"$sandbox/other/macelium.conf"
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -am newer
  git -C "$sandbox/other" push -q
  run_tty y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "upgrade macelium"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

# The self-upgrade: before comparing this Mac with the state repo, resolve
# asks about a newer macelium, whose upgraded resolve then compares it itself.

test_resolve_upgrades_itself_first_then_execs_the_new_version() {
  make_outdated_self_listed apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n' \
    macos.sh $'setting com.example.macelium-test greeting string hello\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty '' -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "macelium 0.21.0 → 0.99.0 available."
  assert_contains "$out" "Upgrade macelium, then proceed"
  assert_contains "$out" "Proceed without upgrading"
  assert_contains "$out" "Exit"
  assert_upgraded_and_execd resolve
  assert_compared_nothing
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_order "$(resolve_log_path)" "macelium $version resolve" \
    "Self-upgrade: macelium 0.21.0 → 0.99.0 available. Answer: Upgrade macelium, then proceed"
}

test_resolve_upgrades_itself_first_when_the_brewfile_does_not_list_it() {
  make_outdated_self Brewfile $'brew "hello"\n'
  run_tty 1 -- "$tool" resolve
  assert_status 0
  assert_upgraded_and_execd resolve
  assert_compared_nothing
}

test_resolve_offers_the_self_upgrade_before_a_fetch_that_fails() {
  make_outdated_self_listed
  rm -rf "$sandbox/state.git"
  run_tty '' -- "$tool" resolve
  assert_status 0
  assert_upgraded_and_execd resolve
  assert_not_contains "$out" "stopped:"
  assert_compared_nothing
}

test_resolve_continuing_without_the_self_upgrade_holds_macelium_back() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello'
  run_tty "$down" u y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Exit" "1 Homebrew upgrade" "Homebrew upgrades (1)" "Formulae:" "    hello" "✔ Upgrade it" \
    "Upgrade 1 Homebrew package" "Go ahead?" "Changes applied"
  assert_not_contains "$out" "Formula dbaggott/tap/macelium"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=macelium dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_order "$(resolve_log_path)" "Answer: Proceed without upgrading" \
    "Homebrew upgrades (1): Upgrade it" "brew brew:formula:hello" "Go ahead? yes" "Outcome: Changes applied"
}

test_resolve_continuing_with_only_macelium_to_upgrade_has_nothing_to_do() {
  make_outdated_self_listed
  run_tty "$down" -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes. This Mac matches the state repo."
  assert_not_contains "$out" "Homebrew upgrades"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

test_resolve_stopping_at_the_self_upgrade_runs_nothing() {
  make_outdated_self_listed
  run_tty "$down$down" -- "$tool" resolve
  assert_status 3
  assert_contains "$out" "No changes made."
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_compared_nothing
}

test_resolve_stops_when_the_self_upgrade_fails() {
  make_outdated_self_listed
  export STUB_BREW_UPGRADE_FAILS=1
  run_tty '' -- "$tool" resolve
  assert_status 3
  assert_order "$out" "the upgrade failed" "No changes made."
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_compared_nothing
}

test_resolve_stops_when_the_upgraded_macelium_is_not_under_the_prefix() {
  make_outdated_self_listed
  export STUB_BREW_PREFIX=$sandbox/empty-prefix
  run_tty '' -- "$tool" resolve
  assert_status 3
  assert_order "$STUB_LOG" "brew upgrade dbaggott/tap/macelium" "brew --prefix"
  assert_contains "$out" "stopped: macelium was upgraded, but not found under brew --prefix to run"
  assert_compared_nothing
}

test_resolve_with_macelium_pinned_names_the_upgrade_and_goes_on() {
  make_outdated_self_listed
  export STUB_BREW_SELF_PINNED=1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty u y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "macelium 0.21.0 → 0.99.0 available, pinned; consider upgrading." "Formulae:" "    hello" "✔ Upgrade it" "Changes applied"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew upgrade"
}

test_resolve_after_a_self_upgrade_asks_nothing_of_it() {
  make_outdated_self_listed
  export MACELIUM_UPGRADED_FROM=0.0.1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty u y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Upgraded macelium to $version."
  assert_contains "$out" "Changes applied"
  assert_not_contains "$out" "→ 0.99.0"
  assert_not_contains "$STUB_LOG" "brew outdated --json=v2 dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "brew upgrade dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
}

test_resolve_with_a_failed_self_check_warns_and_goes_on() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED_FAILS=1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty u y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "⚠ could not check for a newer macelium: \`brew outdated --json=v2 dbaggott/tap/macelium\` exited 1:" "1 Homebrew upgrade" \
    "Formulae:" "    hello" "Warning: could not check for a newer macelium" "Changes applied"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew upgrade"
}

test_resolve_with_brew_update_failing_warns_once_and_goes_on() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UPDATE_FAILS=1
  run_tty -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "No changes. This Mac matches the state repo."
  local n
  n=$(grep -c "⚠ brew update failed, so the Homebrew sections are as of its last update: Error: Fetching /opt/homebrew failed!" "$out")
  ((n == 1)) || fail "shown $n times"
  n=$(grep -c "Warning: brew update failed, so the Homebrew sections are as of its last update: Error: Fetching /opt/homebrew failed!" "$out")
  ((n == 1)) || fail "recapped $n times"
  n=$(grep -cxF "brew update --quiet" "$STUB_LOG")
  ((n == 1)) || fail "ran brew update $n times"
}

# A state repo written to a newer contract than this macelium reads: only
# an upgrade goes on.

# Takes the remote's newer manifest, which another clone pushes.
push_newer_manifest() {
  git clone -q "$sandbox/state.git" "$sandbox/other"
  printf 'contract 5\n' >"$sandbox/other/macelium.conf"
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -am newer
  git -C "$sandbox/other" push -q
}

test_resolve_for_a_newer_local_contract_offers_only_the_upgrade_and_fetches_nothing() {
  make_outdated_self
  printf 'contract 5\n' >"$state/macelium.conf"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -am newer
  # A commit on the remote that a fetch would bring.
  git clone -q "$sandbox/state.git" "$sandbox/other"
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m remote
  git -C "$sandbox/other" push -q
  local before
  before=$(git -C "$state" rev-parse '@{u}')
  run_tty "$down" -- "$tool" resolve
  assert_status 3
  assert_order "$out" "is written to contract 5, and this macelium reads contract 4" "Upgrade macelium" "Exit" "No changes made."
  assert_not_contains "$out" "Proceed without upgrading"
  [[ $(git -C "$state" rev-parse '@{u}') == "$before" ]] || fail "fetched"
  assert_not_contains "$STUB_LOG" "brew upgrade"

  run_tty '' -- "$tool" resolve
  assert_status 0
  assert_upgraded_and_execd resolve
}

test_resolve_for_a_newer_pulled_contract_offers_only_the_upgrade_again() {
  make_outdated_self
  push_newer_manifest
  run_tty "$down" --after "is written to contract 5" '' -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ Proceed without upgrading" "Pulled 1 commit from state:" "is written to contract 5" "Upgrade macelium" "Exit"
  assert_order "$(resolve_log_path)" "Answer: Proceed without upgrading" "Answer: Upgrade macelium, then proceed"
  local n
  n=$(grep -cxF "brew outdated --json=v2 dbaggott/tap/macelium" "$STUB_LOG")
  ((n == 1)) || fail "checked for a newer macelium $n times"
  assert_upgraded_and_execd resolve
  assert_compared_nothing
}

test_resolve_for_a_newer_contract_with_macelium_pinned_stops() {
  make_outdated_self
  push_newer_manifest
  export STUB_BREW_SELF_PINNED=1
  run_tty y -- "$tool" resolve
  assert_status 1
  assert_order "$out" "is written to contract 5" "macelium 0.21.0 → 0.99.0 is available, but macelium is pinned. Unpin it (\`brew unpin macelium\`"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_compared_nothing
}

test_resolve_for_a_newer_contract_with_no_newer_macelium_stops() {
  make_state macelium.conf $'contract 5\n'
  run_tty -- "$tool" resolve
  assert_status 3
  assert_order "$out" "is written to contract 5" "No newer macelium is available."
  assert_not_contains "$STUB_LOG" "brew upgrade"

  export STUB_BREW_UPDATE_FAILS=1
  run_tty -- "$tool" resolve
  assert_status 3
  assert_contains "$out" "No newer macelium is available as of Homebrew's last update: brew update failed: Error: Fetching /opt/homebrew failed!"

  unset STUB_BREW_UPDATE_FAILS
  export STUB_BREW_OUTDATED_FAILS=1
  run_tty -- "$tool" resolve
  assert_status 3
  assert_contains "$out" "No newer macelium is known to be available: the check for one failed:"
}

test_resolve_after_a_self_upgrade_stops_on_a_newer_contract() {
  make_outdated_self
  push_newer_manifest
  export MACELIUM_UPGRADED_FROM=0.0.1
  run_tty y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "is written to contract 5"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew outdated"
  assert_not_contains "$STUB_LOG" "brew upgrade"
}

# resolve compares the settings twice, at its diff and again before writing
# them, and each comparison exports a domain once, apart from its current-host
# settings.
test_resolve_exports_each_domain_once_per_comparison() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.a one string x\nsetting com.example.a two string y\nsetting --current-host com.example.a three string z\nsetting --current-host com.example.a four string w\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  local n
  n=$(grep -cxF "defaults export com.example.a -" "$STUB_LOG")
  ((n == 2)) || fail "exported com.example.a $n times, expected 2"
  n=$(grep -cxF "defaults -currentHost export com.example.a -" "$STUB_LOG")
  ((n == 2)) || fail "exported com.example.a for the current host $n times, expected 2"
}

# resolve says in a line what differs, then the diff's warnings, then goes
# through the sections; a failed check is reported, and resolve stops before
# any section.
test_resolve_prints_the_diffs_warnings_after_the_overview_line() {
  make_state macelium.conf $'contract 1\n'
  rm -f "$state/Brewfile"
  mkdir -p "$HOME/.config/macelium"
  echo 'brew "jq"' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "1 file differs" "⚠ macelium reads ~/.config/macelium/Brewfile.local only with the state repo's Brewfile" \
    "── Files ─" "Warning: macelium reads ~/.config/macelium/Brewfile.local only with the state repo's Brewfile" "Changes applied"
  assert_not_contains "$out" "to resolve differences between this Mac"
}

test_resolve_with_a_failed_check_reports_it_and_stops_before_any_section() {
  make_state macelium.conf $'contract 1\n' apps/one/check $'echo broken >&2\nexit 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty -- "$tool" resolve
  assert_status 1
  assert_order "$out" "stopped: couldn't check Apps" "  \`apps/one/check\` exited 1:" "  broken" \
    "Nothing was changed. Run \`macelium resolve\` again once that's fixed."
  assert_not_contains "$out" "── Files"
  assert_contains "$out" "Couldn't check Apps. 1 file differs."
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

# The upgrades are a question of their own, defaulting to upgrading them
# all. Skipping them still makes the other choices, with brew bundle told to
# upgrade nothing.
test_resolve_declining_the_upgrades_still_applies_the_rest_without_upgrading() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED=$'Formula hello\nCask zen'
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "1 file differs · 2 Homebrew upgrades" "── Files ─" "── Homebrew upgrades (2)" "Casks:" "    zen" "Formulae:" "    hello" \
    "❯ Upgrade all 2  u" "✔ Skip for now" "Update this Mac from state" "    ~/.zshrc" "Go ahead?" "Changes applied"
  assert_not_contains "$out" "Upgrade 2"
  assert_contains "$STUB_LOG" "chezmoi apply --force"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

test_resolve_running_the_upgrades_lets_brew_bundle_upgrade() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED='Formula hello'
  run_tty r u y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Update this Mac from state" "    ~/.zshrc" "Upgrade 1 Homebrew package" "Changes applied"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
}

# What is known to ask for a password is named before the go-ahead, and has a
# brew bundle of its own before the rest's.
test_resolve_runs_what_asks_for_a_password_first() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "zen"\ncask "vpn"\nmas "Trello", id: 1278508951\n'
  export STUB_BREW_OUTDATED=$'Formula hello\nCask zen\nCask vpn\nApp Trello' STUB_BREW_CASK_PKGS=vpn
  run_tty u y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Upgrade 4 Homebrew packages" "Homebrew may ask for your password for these" "Trello" "Go ahead?" "Changes applied"
  assert_order "$STUB_BREW_STDIN" "==> brew bundle --file=-" 'cask "vpn"' 'mas "Trello"' "==> brew bundle --file=-" 'brew "hello"' 'cask "zen"'
}

test_resolve_says_nothing_of_a_password_when_nothing_asks_for_one() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty u y -- "$tool" resolve
  assert_status 0
  assert_not_contains "$out" "your password"
}

test_resolve_uninstalls_a_cask_before_installing_one_that_conflicts_with_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "claude-code@latest"\n'
  export STUB_BREW_MISSING='Cask claude-code@latest' STUB_BREW_UNLISTED_CASKS=$'claude-code\nfirefox' \
    STUB_BREW_CASK_CONFLICTS='claude-code@latest claude-code'
  run_tty e uju r y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" "brew fetch --cask claude-code@latest" "brew uninstall --cask claude-code" "brew bundle --file=-" \
    "brew uninstall --cask firefox"
}

test_resolve_unpins_a_pinned_cask_before_installing_one_that_conflicts_with_it() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "claude-code@latest"\n'
  export STUB_BREW_MISSING='Cask claude-code@latest' STUB_BREW_UNLISTED_CASKS=claude-code \
    STUB_BREW_CASK_CONFLICTS='claude-code@latest claude-code' STUB_BREW_PINNED_CASKS=claude-code
  run_tty u r y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" "brew unpin --cask claude-code" "brew uninstall --cask claude-code" "brew bundle --file=-"
}

# Two packages of each kind that no Brewfile lists, one of them pinned and named with its tap.
pinned_and_not() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UNLISTED=$'me/tap/node\njq' STUB_BREW_UNLISTED_CASKS=$'me/tap/zen\nfirefox' \
    STUB_BREW_PINNED=node STUB_BREW_PINNED_CASKS=zen
}

test_resolve_unpins_a_pinned_package_before_uninstalling_it() {
  pinned_and_not
  run_tty e ujujuju y -- "$tool" resolve
  assert_status 0
  assert_order "$STUB_LOG" "brew unpin --cask me/tap/zen" "brew uninstall --cask me/tap/zen"
  assert_order "$STUB_LOG" "brew unpin --formula me/tap/node" "brew uninstall me/tap/node"
  assert_contains "$STUB_LOG" "brew uninstall --cask firefox"
  assert_contains "$STUB_LOG" "brew uninstall jq"
  assert_not_contains "$STUB_LOG" "brew unpin --cask firefox"
  assert_not_contains "$STUB_LOG" "brew unpin --formula jq"
  assert_not_contains "$STUB_LOG" "brew pin"
  run diff
  assert_status 0
}

test_resolve_does_not_uninstall_a_package_it_cannot_unpin() {
  pinned_and_not
  export STUB_BREW_UNPIN_FAILS=1
  run_tty e ujujuju y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "── Failed (2)"
  assert_not_contains "$STUB_LOG" "brew uninstall --cask me/tap/zen"
  assert_not_contains "$STUB_LOG" "brew uninstall me/tap/node"
  assert_contains "$STUB_LOG" "brew uninstall jq"
}

test_resolve_pins_a_package_again_that_fails_to_uninstall() {
  pinned_and_not
  export STUB_BREW_UNINSTALL_FAILS=1
  run_tty e ujujuju y -- "$tool" resolve
  assert_status 1
  assert_order "$STUB_LOG" "brew unpin --cask me/tap/zen" "brew uninstall --cask me/tap/zen" "brew pin --cask me/tap/zen"
  assert_order "$STUB_LOG" "brew unpin --formula me/tap/node" "brew uninstall me/tap/node" "brew pin --formula me/tap/node"
  assert_not_contains "$STUB_LOG" "brew pin --cask firefox"
  assert_not_contains "$STUB_LOG" "brew pin --formula jq"
}

# Decide each opens a checklist of the upgrades, every one checked.
# The unchecked ones are held back with brew bundle's skip lists, which
# leave the rest to upgrade, and the go-ahead and the log name both.
test_resolve_choosing_which_upgrades_holds_back_the_unchecked_ones() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "zen"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED=$'Cask zen\nFormula hello' \
    STUB_BREW_OUTDATED_VERSIONS=$'formula hello 2.12 2.13\ncask zen 1.0 1.1'
  run_tty r e ' ' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Homebrew upgrades (2)" "Upgrade all 2  u" "Decide each  e" "Skip for now  s" \
    "[x] zen     1.0 → 1.1" "[x] hello   2.12 → 2.13" "space check · a all · n none · enter confirm · esc quit" \
    "✔ 1 of 2 checked" "Upgrade 1" "hello" "Hold back 1" "zen" "Go ahead?" "Changes applied"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_CASK_SKIP=zen"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP"
  assert_not_contains "$STUB_LOG" "--dry-run"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
  assert_order "$(resolve_log_path)" "Homebrew upgrades (2): Decide each" "brew brew:cask:zen" "brew brew:formula:hello" \
    "Upgrade:" "  brew brew:formula:hello" "Hold back:" "  brew brew:cask:zen" "Go ahead? yes"
}

# An unchecked formula Homebrew's dry run of the checked ones names, as a
# dependency or a dependent, is upgraded anyway: the go-ahead and the log
# list it under Upgrade with a note, and it stays in the skip list, which
# keeps its own dependents from being upgraded too.
test_resolve_lists_a_held_back_formula_homebrew_upgrades_anyway_under_upgrade() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "acme/tap/widget"\nbrew "hello"\nbrew "jq"\nbrew "libgit2"\n'
  export STUB_BREW_OUTDATED=$'Formula acme/tap/widget\nFormula hello\nFormula jq\nFormula libgit2' \
    STUB_BREW_DRY_RUN=$'==> Would upgrade 1 dependency:\nacme/tap/widget 1.0 -> 1.1\n==> Would upgrade 1 requested outdated package\nhello           2.12 -> 2.13 (1MB)\n==> Would upgrade 1 dependent\nlibgit2         1.9.7_2 -> 1.9.7_3 (2MB)'
  run_tty e " $down$down $down " y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ 1 of 4 checked" "Upgrade 3" "widget (Homebrew upgrades it with the others), hello," \
    "libgit2 (Homebrew upgrades it with the others)" "Hold back 1" "jq" "Go ahead?" "Changes applied"
  assert_contains "$STUB_LOG" "brew upgrade --dry-run --formula hello"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=acme/tap/widget jq libgit2"
  assert_order "$(resolve_log_path)" "Homebrew upgrades (4): Decide each" "Upgrade:" \
    "  brew brew:formula:acme/tap/widget (Homebrew upgrades it with the others)" "  brew brew:formula:hello" \
    "  brew brew:formula:libgit2 (Homebrew upgrades it with the others)" "Hold back:" "  brew brew:formula:jq" "Go ahead? yes"
}

# With every unchecked formula upgraded anyway, nothing is left under Hold
# back, and the go-ahead still names the upgrades, to show the note.
test_resolve_names_the_upgrades_when_homebrew_upgrades_every_held_back_one() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "libgit2"\nbrew "llhttp"\n'
  export STUB_BREW_OUTDATED=$'Formula libgit2\nFormula llhttp' \
    STUB_BREW_DRY_RUN=$'==> Would upgrade 1 requested outdated package\nllhttp 9.4.4 -> 9.5.0 (38.5KB)\n==> Would upgrade 1 dependent\nlibgit2 1.9.7_2 -> 1.9.7_3 (2MB)'
  run_tty e ' ' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ 1 of 2 checked" "Upgrade 2" "libgit2 (Homebrew upgrades it with the others), llhttp" "Go ahead?" "Changes applied"
  assert_not_contains "$out" "Hold back"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=libgit2"
  assert_order "$(resolve_log_path)" "Homebrew upgrades (2): Decide each" "Upgrade:" \
    "  brew brew:formula:libgit2 (Homebrew upgrades it with the others)" "  brew brew:formula:llhttp" "Go ahead? yes"
  assert_not_contains "$(resolve_log_path)" "Hold back:"
}

# When the dry run fails, resolve warns and holds back what was unchecked.
test_resolve_warns_and_holds_back_when_homebrew_cant_say_what_it_upgrades_anyway() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "jq"\n'
  export STUB_BREW_OUTDATED=$'Formula hello\nFormula jq' STUB_BREW_DRY_RUN_FAILS=1
  run_tty e "$down " y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ 1 of 2 checked" "Couldn't tell which upgrades you held back run anyway, so one may" \
    "Upgrade 1" "hello" "Hold back 1" "jq" "Go ahead?" "Changes applied"
  assert_contains "$out" "the dry run failed"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=jq"
}

# With every one left checked, the run is the same as Upgrade all.
test_resolve_choosing_every_upgrade_upgrades_them_all() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "zen"\n'
  export STUB_BREW_OUTDATED=$'Cask zen\nFormula hello'
  run_tty e --after "[x] hello" '' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ 2 of 2 checked" "Upgrade 2 Homebrew packages" "Go ahead?" "Changes applied"
  assert_not_contains "$out" "Hold back"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
  assert_not_contains "$STUB_LOG" "_SKIP="
  assert_not_contains "$STUB_LOG" "--dry-run"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
}

# With none checked, nothing upgrades, as with Skip for now.
test_resolve_choosing_no_upgrade_upgrades_none() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nbrew "jq"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED=$'Formula hello\nFormula jq'
  run_tty r e n '' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "✔ 0 of 2 checked" "Update this Mac from state" "    ~/.zshrc" "Go ahead?" "Changes applied"
  assert_not_contains "$out" "Hold back"
  assert_not_contains "$STUB_LOG" "--dry-run"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
  assert_order "$(resolve_log_path)" "Homebrew upgrades (2): Decide each" "brew brew:formula:hello" "Hold back:" "  brew brew:formula:hello" "  brew brew:formula:jq"
  assert_not_contains "$(resolve_log_path)" "Upgrade:"
}

test_resolve_asks_about_one_upgrade_without_a_checklist_and_skipping_holds_it_back() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED='Formula hello'
  run_tty r s y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── Homebrew upgrades (1)" "Upgrade it  u" "Skip for now  s" "✔ Skip for now" "Changes applied"
  assert_not_contains "$out" "Decide each"
  assert_not_contains "$STUB_LOG" "brew bundle --file=-"
}

# With no upgrade it can hold back, resolve offers no checklist.
test_resolve_offers_no_upgrade_checklist_when_none_can_be_held_back() {
  make_state macelium.conf $'contract 1\n' Brewfile $'npm "left-pad"\n'
  export STUB_BREW_OUTDATED='npm Package left-pad'
  run_tty s -- "$tool" resolve
  assert_contains "$out" "Upgrade it  u"
  assert_not_contains "$out" "Decide each"
}

# Esc at the checklist is no answer, which stops the run.
test_resolve_quitting_the_upgrades_checklist_changes_nothing() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty e "$eof" -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "no answer"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

# A held-back package is skipped by every brew bundle the run starts, a
# state repo's chezmoi script's included, a tap's formula by the name brew
# bundle check gives it.
test_resolve_holds_back_unchecked_upgrades_from_a_chezmoi_scripts_brew_bundle() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "someone/tap/hello"\nbrew "jq"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_CHEZMOI_APPLY_BUNDLES=1 \
    STUB_BREW_OUTDATED=$'Formula jq\nFormula someone/tap/hello'
  run_tty r e "$down " y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "[x] jq" "[x] hello (someone/tap)" "✔ 1 of 2 checked" "Hold back" "Changes applied"
  assert_order "$STUB_LOG" "chezmoi apply" "chezmoi script:" "HOMEBREW_BUNDLE_BREW_SKIP=someone/tap/hello"
  assert_order "$STUB_LOG" "brew bundle --file=-" "HOMEBREW_BUNDLE_BREW_SKIP=someone/tap/hello"
}

# An upgrade of a kind brew bundle has no skip list for stays checked, and
# runs whenever any upgrade does.
test_resolve_holds_back_an_upgrade_brew_bundle_has_no_skip_list_for() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nnpm "left-pad"\n'
  export STUB_BREW_OUTDATED=$'Formula hello\nnpm Package left-pad'
  run_tty e n ' ' '' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "[x] hello" "[x] left-pad" "✔ 1 of 2 checked" "Upgrade 1" "hello" "Hold back 1" "left-pad" "Changes applied"
  assert_not_contains "$out" "can't hold back"
  [[ $(brew_bundle_stdin 1) == 'brew "hello"' ]] || fail "brew bundle read: $(brew_bundle_stdin 1)"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
}

# A cask whose app is running says so, with a warning, in the list and the
# checklist, and stays checked.
test_resolve_marks_an_upgrade_whose_app_is_running() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "google-chrome"\ncask "zen"\n'
  export STUB_BREW_OUTDATED=$'Cask google-chrome\nCask zen' \
    STUB_BREW_CASK_APPS=$'google-chrome Google Chrome.app\nzen Zen.app' \
    STUB_PGREP_PROCESSES=$'123 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome\n456 /usr/bin/zenith'
  run_tty e --after "[x] zen" '' y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Casks:" "    google-chrome (⚠ running)" "    zen" "[x] google-chrome (⚠ running)" "[x] zen" "✔ 2 of 2 checked"
  assert_not_contains "$out" "zen (running)"
  assert_contains "$sandbox/typescript" $'google-chrome (\033[1m\033[33m⚠\033[0m running)'
  assert_contains "$STUB_LOG" "brew info --cask --json=v2 google-chrome zen"
}

# When the check cannot tell, no cask is marked.
test_resolve_marks_no_upgrade_running_when_the_check_fails() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "google-chrome"\n'
  export STUB_BREW_OUTDATED='Cask google-chrome' STUB_BREW_CASK_APPS='google-chrome Google Chrome.app' \
    STUB_PGREP_PROCESSES='123 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
  STUB_PGREP_FAILS=1 run_tty s -- "$tool" resolve
  assert_contains "$out" "google-chrome"
  assert_not_contains "$out" "(running)"
  STUB_BREW_INFO_FAILS=1 run_tty s -- "$tool" resolve
  assert_contains "$out" "google-chrome"
  assert_not_contains "$out" "(running)"
}

test_resolve_shows_a_change_of_mode_alone() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' M .run\n'
  export STUB_CHEZMOI_DIFF=$'diff --git a/.run b/.run\nold mode 100644\nnew mode 100755\n'
  run_tty s -- "$tool" resolve
  assert_order "$out" "── ~/.run" "  │ old mode 100644" "  │ new mode 100755" "No changes made."
  assert_not_contains "$out" "only on this Mac"
}

# A dotfile's line says which side changed and how, in that side's
# counts; its screen shows what that side changed, in a gutter, cut
# short when long, and d shows it all, then the choices again.
test_resolve_shows_what_the_side_that_changed_a_file_changed() {
  make_state macelium.conf $'contract 1\n' dot_zshrc.tmpl x
  export STUB_CHEZMOI_SOURCES=$'.zshrc\tdot_zshrc.tmpl'
  export STUB_CHEZMOI_STATUS=$'MM .zshrc\n M .vimrc\n'
  echo mine >"$HOME/.zshrc"
  synced .zshrc $'rendered from the source\n'
  local diff i
  diff=$'diff --git a/.vimrc b/.vimrc\nindex 1..2 100644\n--- a/.vimrc\n+++ b/.vimrc\n@@ -1 +1 @@\n-set number\n+set nonumber\n'
  diff+=$'diff --git a/.zshrc b/.zshrc\nindex 3..4 100644\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1,40 +1,1 @@\n+export EDITOR=vim\n'
  for i in $(seq 1 40); do diff+="-line $i"$'\n'; done
  export STUB_CHEZMOI_DIFF=$diff
  run_tty e d s s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "2 files differ" "── Files ─" "1.   ~/.zshrc   edited on this Mac   this Mac +40 −1" \
    "2.   ~/.vimrc   changed in state     state +1 −1" \
    "── 1 of 2 · ~/.zshrc · edited on this Mac" "Changed on this Mac" "line 1" "-export EDITOR=vim" "+line 26" \
    "… 12 more lines" "Show the whole diff  d" "+line 40" \
    "── 2 of 2 · ~/.vimrc · changed in state" "Changed in state" "-set number" "+set nonumber" "No changes made."
  assert_not_contains "$out" "+++ repo"
  # This Mac's side is yellow and the repo's blue, a pair red-green color
  # blindness keeps apart.
  assert_contains "$sandbox/typescript" $'\033[94m+set nonumber'
  assert_contains "$sandbox/typescript" $'\033[33m+line 26'
  # The whole diff scrolls the choices away, so they are asked again below
  # it, with nothing more to show.
  sed -n '/+line 40/,/── 2 of 2/p' "$out" >"$sandbox/after-diff"
  assert_contains "$sandbox/after-diff" "Update this Mac from state  r"
  assert_not_contains "$sandbox/after-diff" "Show the whole diff"
  assert_not_contains "$out" "a/.zshrc"
  assert_not_contains "$out" "MM .zshrc"
}
