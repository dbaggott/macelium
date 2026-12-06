# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state, out and err
# apply runs its steps in order: chezmoi apply, brew bundle over the state
# repo's Brewfile then the local one, mise install, the settings, the hooks.

test_apply_runs_steps_in_order() {
  make_state macelium.conf $'contract 1\n' \
    Brewfile $'brew "hello"\n' \
    macos.sh $'setting com.example.macelium-test greeting string hello\nrestart_on_change com.example.macelium-test MaceliumTest\n' \
    apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n'
  mkdir -p "$HOME/.config/macelium"
  echo 'brew "tree"' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty t t t y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Apply complete"
  assert_order "$STUB_LOG" \
    "chezmoi apply --force" \
    "brew bundle --file=-" \
    "mise -C $HOME install" \
    "defaults write com.example.macelium-test greeting -string hello" \
    "hook one ran"
  # The Brewfile.local step reads it on stdin too, after the shared step and
  # before mise install.
  local steps
  steps=$(grep -nxF "brew bundle --file=-" "$STUB_LOG" | cut -d : -f 1)
  [[ $(wc -l <<<"$steps") -eq 2 && $(tail -n 1 <<<"$steps") -lt $(grep -nF "mise -C $HOME install" "$STUB_LOG" | cut -d : -f 1) ]] ||
    fail "not two brew bundle steps before mise install"
  [[ $(brew_bundle_stdin 2) == 'brew "tree"' ]] || fail "the Brewfile.local step read: $(brew_bundle_stdin 2)"
}

# apply's brew bundle and mise install steps run as logged steps: their
# output goes to macelium-apply.log, and the terminal shows only Homebrew's
# progress lines.

apply_log_path() {
  echo "$HOME/Library/Logs/macelium-apply.log"
}

test_apply_logs_its_brew_bundle_and_mise_install_steps() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT=$'Using hello\nInstalling tree\nUpgrading wget\nTapping some/tap\nDownloading tree.tar.gz'
  run_tty t y -- "$tool" apply
  assert_status 0
  local log
  log=$(apply_log_path)
  assert_contains "$out" "==> brew bundle, the state repo's Brewfile (output in $log)"
  assert_contains "$out" "==> mise install (output in $log)"
  assert_contains "$out" "Installing tree"
  assert_contains "$out" "Upgrading wget"
  assert_contains "$out" "Tapping some/tap"
  assert_not_contains "$out" "Using hello"
  assert_not_contains "$out" "Downloading tree.tar.gz"
  assert_contains "$log" "brew bundle --file=-"
  assert_contains "$log" "mise -C $HOME install"
  assert_contains "$log" "Using hello"
  assert_contains "$log" "Downloading tree.tar.gz"
  assert_contains "$log" "Installing tree"
  assert_contains "$out" "Apply complete"
}

test_apply_stops_when_brew_bundle_fails() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_FAILS=1
  run_tty t y -- "$tool" apply
  assert_status 1
  assert_order "$out" "Failed, exit status 1:" "Error: the bundle failed" "macelium apply: stopped: brew bundle, the state repo's Brewfile failed"
  assert_contains "$(apply_log_path)" "Error: the bundle failed"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$out" "Apply complete"
}

test_apply_says_what_to_do_when_macos_refuses_a_cask_upgrade() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "shottr"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  export STUB_BREW_BUNDLE_OUTPUT="chown: /Applications/Shottr.app/Contents: Operation not permitted
Error: shottr: It seems there is already an App at '/opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app'."
  export STUB_BREW_BUNDLE_FAILS=1
  run_tty t y -- "$tool" apply
  assert_status 1
  assert_order "$out" "Error: the bundle failed" "App Management (System Settings → Privacy & Security → App Management)" \
    "mv /opt/homebrew/Caskroom/shottr/1.10.0/Shottr.app ~/.Trash/" "macelium apply: stopped: brew bundle, the state repo's Brewfile failed"
}

test_apply_declined_changes_nothing() {
  make_state macelium.conf $'contract 1\n' \
    apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n'
  run_tty t n -- "$tool" apply
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_apply_rereads_the_manifest_after_pulling() {
  make_state macelium.conf $'contract 1\n'
  # Another clone pushes a manifest for a newer macelium.
  git clone -q "$sandbox/state.git" "$sandbox/other"
  printf 'contract 3\n' >"$sandbox/other/macelium.conf"
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -am newer
  git -C "$sandbox/other" push -q
  run_tty y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "upgrade macelium"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

# The self-upgrade: before comparing this Mac with the state repo, apply
# asks about a newer macelium, whose upgraded apply then compares it itself.

# Takes the state repo's files after the manifest. Has brew outdated report
# macelium outdated, from 0.21.0 to 0.99.0, and puts at
# $sandbox/prefix/bin/macelium, where brew --prefix leads, a macelium that
# records how it was run.
make_outdated_self() {
  make_state macelium.conf $'contract 1\n' "$@"
  export STUB_BREW_SELF_OUTDATED='0.21.0 0.99.0'
  export STUB_BREW_PREFIX=$sandbox/prefix
  mkdir -p "$STUB_BREW_PREFIX/bin"
  # shellcheck disable=SC2016 # expanded when the upgraded macelium runs
  printf '#!/bin/bash\necho "upgraded macelium $* MACELIUM_UPGRADED_FROM=$MACELIUM_UPGRADED_FROM" >>"$STUB_LOG"\n' \
    >"$STUB_BREW_PREFIX/bin/macelium"
  chmod +x "$STUB_BREW_PREFIX/bin/macelium"
}

# As make_outdated_self, with macelium in the Brewfile, which brew bundle
# check then reports outdated.
make_outdated_self_listed() {
  make_outdated_self Brewfile $'brew "dbaggott/tap/macelium", trusted: true, restart_service: :always\nbrew "hello"\n' "$@"
  export STUB_BREW_OUTDATED='Formula dbaggott/tap/macelium'
}

# Checks that the run compared nothing and changed nothing.
assert_compared_nothing() {
  assert_not_contains "$STUB_LOG" "brew bundle check"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$out" "Plan:"
  assert_not_contains "$out" "No changes. This machine matches"
}

assert_upgraded_and_execd() {
  assert_order "$STUB_LOG" \
    "brew update --quiet" \
    "brew outdated --json=v2 dbaggott/tap/macelium" \
    "brew upgrade dbaggott/tap/macelium" \
    "upgraded macelium apply MACELIUM_UPGRADED_FROM=$version"
}

test_apply_upgrades_itself_first_then_execs_the_new_version() {
  make_outdated_self_listed apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n' \
    macos.sh $'setting com.example.macelium-test greeting string hello\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty '' -- "$tool" apply
  assert_status 0
  assert_contains "$out" "macelium 0.21.0 → 0.99.0 available."
  assert_contains "$out" "Upgrade macelium, then proceed"
  assert_contains "$out" "Proceed without upgrading"
  assert_contains "$out" "Exit"
  assert_upgraded_and_execd
  assert_compared_nothing
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_order "$(apply_log_path)" "macelium $version apply" \
    "Self-upgrade: macelium 0.21.0 → 0.99.0 available. Answer: Upgrade macelium, then proceed"
}

test_apply_upgrades_itself_first_when_the_brewfile_does_not_list_it() {
  make_outdated_self Brewfile $'brew "hello"\n'
  run_tty 1 -- "$tool" apply
  assert_status 0
  assert_upgraded_and_execd
  assert_compared_nothing
}

test_apply_continuing_without_the_self_upgrade_holds_macelium_back() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED=$'Formula dbaggott/tap/macelium\nFormula hello'
  run_tty "$down" u y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Exit" "1 Homebrew upgrade" "Homebrew upgrades (1)" "Formulae:" "    hello" "✔ Upgrade it" \
    "Upgrade   1 Homebrew package" "Go ahead?" "Apply complete"
  assert_not_contains "$out" "Formula dbaggott/tap/macelium"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=macelium dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_order "$(apply_log_path)" "Answer: Proceed without upgrading" \
    "Homebrew upgrades (1): Upgrade it" "brew brew:formula:hello" "Go ahead? yes" "Outcome: Apply complete"
}

test_apply_continuing_with_only_macelium_to_upgrade_has_nothing_to_do() {
  make_outdated_self_listed
  run_tty "$down" -- "$tool" apply
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
  assert_not_contains "$out" "Homebrew upgrades"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

test_apply_stopping_at_the_self_upgrade_runs_nothing() {
  make_outdated_self_listed
  run_tty "$down$down" -- "$tool" apply
  assert_status 0
  assert_contains "$out" "No changes made."
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_compared_nothing
}

test_apply_stops_when_the_self_upgrade_fails() {
  make_outdated_self_listed
  export STUB_BREW_UPGRADE_FAILS=1
  run_tty '' -- "$tool" apply
  assert_status 1
  assert_order "$out" "the upgrade failed" "No changes made."
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_compared_nothing
}

test_apply_stops_when_the_upgraded_macelium_is_not_under_the_prefix() {
  make_outdated_self_listed
  export STUB_BREW_PREFIX=$sandbox/empty-prefix
  run_tty '' -- "$tool" apply
  assert_status 1
  assert_order "$STUB_LOG" "brew upgrade dbaggott/tap/macelium" "brew --prefix"
  assert_contains "$out" "stopped: macelium was upgraded, but not found under brew --prefix to run"
  assert_compared_nothing
}

test_apply_with_macelium_pinned_names_the_upgrade_and_goes_on() {
  make_outdated_self_listed
  export STUB_BREW_SELF_PINNED=1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty u y -- "$tool" apply
  assert_status 0
  assert_order "$out" "macelium 0.21.0 → 0.99.0 available, pinned; consider upgrading." "Formulae:" "    hello" "✔ Upgrade it" "Apply complete"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew upgrade"
}

test_apply_after_a_self_upgrade_asks_nothing_of_it() {
  make_outdated_self_listed
  export MACELIUM_UPGRADED_FROM=0.0.1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty u y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Upgraded macelium to $version."
  assert_contains "$out" "Apply complete"
  assert_not_contains "$out" "→ 0.99.0"
  assert_not_contains "$STUB_LOG" "brew outdated --json=v2 dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "brew upgrade dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
}

test_apply_with_a_failed_self_check_warns_and_goes_on() {
  make_outdated_self_listed
  export STUB_BREW_OUTDATED_FAILS=1 STUB_BREW_OUTDATED=$'Formula hello'
  run_tty u y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 Homebrew upgrade" "Warning: could not check for a newer macelium: \`brew outdated --json=v2 dbaggott/tap/macelium\` exited 1:" \
    "Formulae:" "    hello" "Apply complete"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew upgrade"
}

test_apply_with_brew_update_failing_warns_once_and_goes_on() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_UPDATE_FAILS=1
  run_tty -- "$tool" apply
  assert_status 0
  assert_contains "$out" "No changes. This machine matches the state repo."
  local n
  n=$(grep -c "Warning: brew update failed, so the Homebrew sections are as of its last update: Error: Fetching /opt/homebrew failed!" "$out")
  ((n == 1)) || fail "warned $n times"
  n=$(grep -cxF "brew update --quiet" "$STUB_LOG")
  ((n == 1)) || fail "ran brew update $n times"
}

# A state repo written to a newer contract than this macelium reads: only
# an upgrade goes on.

# Takes the remote's newer manifest, which another clone pushes.
push_newer_manifest() {
  git clone -q "$sandbox/state.git" "$sandbox/other"
  printf 'contract 3\n' >"$sandbox/other/macelium.conf"
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q -am newer
  git -C "$sandbox/other" push -q
}

test_apply_for_a_newer_local_contract_offers_only_the_upgrade_and_fetches_nothing() {
  make_outdated_self
  printf 'contract 3\n' >"$state/macelium.conf"
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -am newer
  # A commit on the remote that a fetch would bring.
  git clone -q "$sandbox/state.git" "$sandbox/other"
  git -C "$sandbox/other" -c user.name=test -c user.email=test@example.com commit -q --allow-empty -m remote
  git -C "$sandbox/other" push -q
  local before
  before=$(git -C "$state" rev-parse '@{u}')
  run_tty "$down" -- "$tool" apply
  assert_status 0
  assert_order "$out" "is written to contract 3, and this macelium reads contract 2" "Upgrade macelium" "Exit" "No changes made."
  assert_not_contains "$out" "Proceed without upgrading"
  [[ $(git -C "$state" rev-parse '@{u}') == "$before" ]] || fail "fetched"
  assert_not_contains "$STUB_LOG" "brew upgrade"

  run_tty '' -- "$tool" apply
  assert_status 0
  assert_upgraded_and_execd
}

test_apply_for_a_newer_pulled_contract_offers_only_the_upgrade() {
  make_outdated_self
  push_newer_manifest
  run_tty y --after "is written to contract 3" '' -- "$tool" apply
  assert_status 0
  assert_order "$out" "Pull them first?" "is written to contract 3" "Exit"
  assert_not_contains "$out" "Proceed without upgrading"
  assert_upgraded_and_execd
  assert_compared_nothing
}

test_apply_for_a_newer_contract_with_macelium_pinned_stops() {
  make_outdated_self
  push_newer_manifest
  export STUB_BREW_SELF_PINNED=1
  run_tty y -- "$tool" apply
  assert_status 1
  assert_order "$out" "is written to contract 3" "macelium 0.21.0 → 0.99.0 is available, but macelium is pinned. Unpin it (\`brew unpin macelium\`"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_compared_nothing
}

test_apply_for_a_newer_contract_with_no_newer_macelium_stops() {
  make_state macelium.conf $'contract 3\n'
  run_tty -- "$tool" apply
  assert_status 1
  assert_order "$out" "is written to contract 3" "No newer macelium is available."
  assert_not_contains "$STUB_LOG" "brew upgrade"

  export STUB_BREW_UPDATE_FAILS=1
  run_tty -- "$tool" apply
  assert_status 1
  assert_contains "$out" "No newer macelium is available as of Homebrew's last update: brew update failed: Error: Fetching /opt/homebrew failed!"

  unset STUB_BREW_UPDATE_FAILS
  export STUB_BREW_OUTDATED_FAILS=1
  run_tty -- "$tool" apply
  assert_status 1
  assert_contains "$out" "No newer macelium is known to be available: the check for one failed:"
}

test_apply_after_a_self_upgrade_stops_on_a_newer_contract() {
  make_outdated_self
  push_newer_manifest
  export MACELIUM_UPGRADED_FROM=0.0.1
  run_tty y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "is written to contract 3"
  assert_not_contains "$out" "Exit"
  assert_not_contains "$STUB_LOG" "brew outdated"
  assert_not_contains "$STUB_LOG" "brew upgrade"
}

# apply compares the settings twice, at its plan and again before writing
# them, and each comparison exports a domain once, apart from its current-host
# settings.
test_apply_exports_each_domain_once_per_comparison() {
  make_state macelium.conf $'contract 1\n' \
    macos.sh $'setting com.example.a one string x\nsetting com.example.a two string y\nsetting --current-host com.example.a three string z\nsetting --current-host com.example.a four string w\n'
  run_tty t y -- "$tool" apply
  assert_status 0
  local n
  n=$(grep -cxF "defaults export com.example.a -" "$STUB_LOG")
  ((n == 2)) || fail "exported com.example.a $n times, expected 2"
  n=$(grep -cxF "defaults -currentHost export com.example.a -" "$STUB_LOG")
  ((n == 2)) || fail "exported com.example.a for the current host $n times, expected 2"
}

# apply says in a line what differs, then the plan's warnings, then goes
# through the sections; a failed check is reported, and apply stops before
# any section.
test_apply_prints_the_plans_warnings_after_the_overview_line() {
  make_state macelium.conf $'contract 1\n'
  rm -f "$state/Brewfile"
  mkdir -p "$HOME/.config/macelium"
  echo 'brew "jq"' >"$HOME/.config/macelium/Brewfile.local"
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty t y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 file differs" "Warning: macelium reads ~/.config/macelium/Brewfile.local only with the state repo's Brewfile" \
    "── Files (1)" "Apply complete"
  assert_not_contains "$out" "Plan:"
}

test_apply_with_a_failed_check_reports_it_and_stops_before_any_section() {
  make_state macelium.conf $'contract 1\n' apps/one/check $'echo broken >&2\nexit 1\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n'
  run_tty -- "$tool" apply
  assert_status 1
  assert_order "$out" "Check 'hooks' failed: \`apps/one/check\` exited 1:" "broken" "No changes made."
  assert_not_contains "$out" "── Files"
  assert_not_contains "$out" "file differs"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

# The upgrades are a question of their own, defaulting to upgrading them
# all. Skipping them still makes the other choices, with brew bundle told to
# upgrade nothing.
test_apply_declining_the_upgrades_still_applies_the_rest_without_upgrading() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED=$'Formula hello\nCask zen'
  run_tty t s y -- "$tool" apply
  assert_status 0
  assert_order "$out" "1 file differs · 2 Homebrew upgrades" "── Files (1)" "── Homebrew upgrades (2)" "Casks:" "    zen" "Formulae:" "    hello" \
    "❯ Upgrade all 2  u" "✔ Skip for now" "Update this Mac from state   ~/.zshrc" "Go ahead?" "Apply complete"
  assert_not_contains "$out" "Upgrade   "
  assert_contains "$STUB_LOG" "chezmoi apply --force"
  assert_order "$STUB_LOG" "brew bundle --file=-" "HOMEBREW_BUNDLE_NO_UPGRADE=1"
}

test_apply_running_the_upgrades_lets_brew_bundle_upgrade() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED='Formula hello'
  run_tty t u y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Update this Mac from state   ~/.zshrc" "Upgrade                      1 Homebrew package" "Apply complete"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
}

# Decide each separately opens a checklist of the upgrades, every one checked.
# The unchecked ones are held back with brew bundle's skip lists, which
# leave the rest to upgrade, and the go-ahead and the log name both.
test_apply_choosing_which_upgrades_holds_back_the_unchecked_ones() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "zen"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED=$'Cask zen\nFormula hello' \
    STUB_BREW_OUTDATED_VERSIONS=$'formula hello 2.12 2.13\ncask zen 1.0 1.1'
  run_tty t e ' ' y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── Homebrew upgrades (2)" "Upgrade all 2  u" "Decide each separately  e" "Skip for now  s" \
    "[x] zen     1.0 → 1.1" "[x] hello   2.12 → 2.13" "space check · a all · n none · enter confirm · esc quit" \
    "✔ 1 of 2 checked" "Upgrade                      hello" "Hold back                    zen" "Go ahead?" "Apply complete"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_CASK_SKIP=zen"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
  assert_order "$(apply_log_path)" "Homebrew upgrades (2): Decide each separately" "brew brew:cask:zen" "brew brew:formula:hello" \
    "Upgrade:" "  brew brew:formula:hello" "Hold back:" "  brew brew:cask:zen" "Go ahead? yes"
}

# With every one left checked, the run is the same as Upgrade all.
test_apply_choosing_every_upgrade_upgrades_them_all() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\ncask "zen"\n'
  export STUB_BREW_OUTDATED=$'Cask zen\nFormula hello'
  run_tty e --after "[x] hello" '' y -- "$tool" apply
  assert_status 0
  assert_order "$out" "✔ 2 of 2 checked" "Upgrade   2 Homebrew packages" "Go ahead?" "Apply complete"
  assert_not_contains "$out" "Hold back"
  assert_contains "$STUB_LOG" "brew bundle --file=-"
  assert_not_contains "$STUB_LOG" "_SKIP="
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
}

# With none checked, nothing upgrades, as with Skip for now.
test_apply_choosing_no_upgrade_upgrades_none() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_BREW_OUTDATED='Formula hello'
  run_tty t e n '' y -- "$tool" apply
  assert_status 0
  assert_order "$out" "✔ 0 of 1 checked" "Update this Mac from state   ~/.zshrc" "Go ahead?" "Apply complete"
  assert_not_contains "$out" "Hold back"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE=1"
  assert_order "$(apply_log_path)" "Homebrew upgrades (1): Decide each separately" "brew brew:formula:hello" "Hold back:" "  brew brew:formula:hello"
  assert_not_contains "$(apply_log_path)" "Upgrade:"
}

# With no upgrade it can hold back, apply offers no checklist.
test_apply_offers_no_upgrade_checklist_when_none_can_be_held_back() {
  make_state macelium.conf $'contract 1\n' Brewfile $'npm "left-pad"\n'
  export STUB_BREW_OUTDATED='npm Package left-pad'
  run_tty s -- "$tool" apply
  assert_contains "$out" "Upgrade it  u"
  assert_not_contains "$out" "Decide each separately"
}

# Esc at the checklist is no answer, which stops the run.
test_apply_quitting_the_upgrades_checklist_changes_nothing() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n'
  export STUB_BREW_OUTDATED='Formula hello'
  run_tty e "$eof" -- "$tool" apply
  assert_status 1
  assert_contains "$out" "no answer"
  assert_not_contains "$STUB_LOG" "brew bundle --file"
}

# A held-back package is skipped by every brew bundle the run starts, a
# state repo's chezmoi script's included, a tap's formula by the name brew
# bundle check gives it.
test_apply_holds_back_unchecked_upgrades_from_a_chezmoi_scripts_brew_bundle() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "someone/tap/hello"\nbrew "jq"\n'
  export STUB_CHEZMOI_STATUS=' M .zshrc'$'\n' STUB_CHEZMOI_APPLY_BUNDLES=1 \
    STUB_BREW_OUTDATED=$'Formula jq\nFormula someone/tap/hello'
  run_tty t e "$down " y -- "$tool" apply
  assert_status 0
  assert_order "$out" "[x] jq" "[x] hello (someone/tap)" "✔ 1 of 2 checked" "Hold back" "Apply complete"
  assert_order "$STUB_LOG" "chezmoi apply" "chezmoi script:" "HOMEBREW_BUNDLE_BREW_SKIP=someone/tap/hello"
  assert_order "$STUB_LOG" "brew bundle --file=-" "HOMEBREW_BUNDLE_BREW_SKIP=someone/tap/hello"
}

# An upgrade of a kind brew bundle has no skip list for stays checked, and
# runs whenever any upgrade does.
test_apply_keeps_an_upgrade_it_cannot_hold_back_checked() {
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\nnpm "left-pad"\n'
  export STUB_BREW_OUTDATED=$'Formula hello\nnpm Package left-pad'
  run_tty e n '' y -- "$tool" apply
  assert_status 0
  assert_order "$out" "[x] hello" "[x] left-pad   (can't hold back)" "[ ] hello" "[x] left-pad   (can't hold back)" "✔ 1 of 2 checked" \
    "Upgrade     left-pad" "Hold back   hello" "Apply complete"
  assert_contains "$STUB_LOG" "HOMEBREW_BUNDLE_BREW_SKIP=hello"
  assert_not_contains "$STUB_LOG" "HOMEBREW_BUNDLE_NO_UPGRADE"
}

# A cask whose app is running says so, in the list and the checklist, and
# stays checked.
test_apply_marks_an_upgrade_whose_app_is_running() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "google-chrome"\ncask "zen"\n'
  export STUB_BREW_OUTDATED=$'Cask google-chrome\nCask zen' \
    STUB_BREW_CASK_APPS=$'google-chrome Google Chrome.app\nzen Zen.app' \
    STUB_PGREP_PROCESSES=$'123 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome\n456 /usr/bin/zenith'
  run_tty e --after "[x] zen" '' y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Casks:" "    google-chrome (running)" "    zen" "[x] google-chrome (running)" "[x] zen" "✔ 2 of 2 checked"
  assert_not_contains "$out" "zen (running)"
  assert_contains "$STUB_LOG" "brew info --cask --json=v2 google-chrome zen"
}

# When the check cannot tell, no cask is marked.
test_apply_marks_no_upgrade_running_when_the_check_fails() {
  make_state macelium.conf $'contract 1\n' Brewfile $'cask "google-chrome"\n'
  export STUB_BREW_OUTDATED='Cask google-chrome' STUB_BREW_CASK_APPS='google-chrome Google Chrome.app' \
    STUB_PGREP_PROCESSES='123 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
  STUB_PGREP_FAILS=1 run_tty s -- "$tool" apply
  assert_contains "$out" "google-chrome"
  assert_not_contains "$out" "(running)"
  STUB_BREW_INFO_FAILS=1 run_tty s -- "$tool" apply
  assert_contains "$out" "google-chrome"
  assert_not_contains "$out" "(running)"
}

# A dotfile's line says which side changed and what updating this Mac
# changes; its screen shows its diff with the sides labeled, in a gutter, cut
# short when long, and d shows it all, then the choices again.
test_apply_shows_a_files_diff_with_its_sides_labeled() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$'MM .zshrc\n M .vimrc\n'
  local diff i
  diff=$'diff --git a/.vimrc b/.vimrc\nindex 1..2 100644\n--- a/.vimrc\n+++ b/.vimrc\n@@ -1 +1 @@\n-set number\n+set nonumber\n'
  diff+=$'diff --git a/.zshrc b/.zshrc\nindex 3..4 100644\n--- a/.zshrc\n+++ b/.zshrc\n@@ -1,40 +1,1 @@\n+export EDITOR=vim\n'
  for i in $(seq 1 40); do diff+="-line $i"$'\n'; done
  export STUB_CHEZMOI_DIFF=$diff
  run_tty e d s s -- "$tool" apply
  assert_status 0
  assert_order "$out" "2 files differ" "── Files (2)" "1.   ~/.zshrc   edited on this Mac   updating this Mac: +1 −40" \
    "2.   ~/.vimrc   changed in state     updating this Mac: +1 −1" \
    "── 1 of 2 · ~/.zshrc · edited on this Mac" "- only on this Mac   + only in state" "line 1" "export EDITOR=vim" "-line 26" \
    "… 14 more lines" "Show the whole diff  d" "-line 40" \
    "── 2 of 2 · ~/.vimrc · changed in state" "+set nonumber" "No changes made."
  assert_contains "$out" "  │ - only on this Mac   + only in state"
  assert_not_contains "$out" "+++ repo"
  # This Mac's side is yellow and the repo's blue, a pair red-green color
  # blindness keeps apart.
  assert_contains "$sandbox/typescript" $'\033[33m- only on this Mac\033[0m   \033[94m+ only in state'
  assert_contains "$sandbox/typescript" $'\033[33m-line 26'
  # The whole diff scrolls the choices away, so they are asked again below
  # it, with nothing more to show.
  sed -n '/-line 40/,/── 2 of 2/p' "$out" >"$sandbox/after-diff"
  assert_contains "$sandbox/after-diff" "Update this Mac from state  t"
  assert_not_contains "$sandbox/after-diff" "Show the whole diff"
  assert_not_contains "$out" "a/.zshrc"
  assert_not_contains "$out" "MM .zshrc"
}
