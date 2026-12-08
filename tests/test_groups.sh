# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets root, tool, sandbox, state and out
# The questions about each group of a section, for resolve and for setup from an
# existing repo, with the Homebrew that keeps state.

# Takes a function, and runs it as resolve, then as setup (each_command).
in_both() {
  # shellcheck source=/dev/null
  source "$root/tests/test_hand_apps.sh"
  # shellcheck source=/dev/null
  source "$root/tests/test_one_flow.sh"
  each_command "$1"
}

# A Mac with two items in each group: jq and wget, Second and Updates, node and
# tree, and the pins of hello and yq. Example App is matched to its cask by file
# name alone, and local is saved for this Mac only, and missing.
four_groups() {
  rm -rf "$sandbox/homebrew" "$MACELIUM_HARNESS_APPLICATIONS"
  hand_state $'brew "hello", pin: true\nbrew "yq", pin: true\nbrew "shared"\nbrew "node"\nbrew "tree"\n'
  printf '%s\n' hello yq shared jq wget >"$HOMEBREW_MAC/formulae"
  casks 'unsure|Unsure|9.0|auto|Perhaps another app|x|"artifacts": [{"app": ["Unsure.app"]}]' \
    'second|Second|1.0||Another example|com.example.second|' 'updates|Updates|9.0|auto|It updates itself|com.example.updates|'
  hand_app Second com.example.second 1.0
  hand_app Updates com.example.updates 1.0
  hand_app Unsure com.example.unsure 1.0
  mkdir -p "$HOME/.config/macelium"
  echo 'brew "local"' >"$(local_brewfile)"
  printf 'brew:absent\tformula absent\n' >"$(record)"
}

installed() { sort "$HOMEBREW_MAC/formulae" "$HOMEBREW_MAC/casks" | tr '\n' ' '; }
published() { git --git-dir="$sandbox/state.git" show "HEAD:${1:-Brewfile}"; }

# Each question is answered alone, the rest skipped.
answers_one_group() {
  local base=$'brew "hello", pin: true\nbrew "yq", pin: true\nbrew "shared"\nbrew "node"\nbrew "tree"'
  four_groups
  run_as m s s s s s y y
  assert_status 0
  # hello and yq match but for their pins, which are items of their own.
  assert_order "$out" "── Homebrew ─" "  3 shared · 1 ignored" \
    "On this Mac, not in state (2)" "formula jq" "formula wget" "Add both to state  m" "Keep both on this Mac only  l" "Decide each  e" "Skip for now  s" \
    "Apps you installed yourself (2)" "app Second" "app Updates" "Add both to state, and let Homebrew manage them  m" \
    "Let Homebrew manage both, on this Mac only  l" "Ignore both on this Mac  i" \
    "In state, not on this Mac (2)" "Formula node" "Formula tree" "Install both  r" "Ignore both on this Mac  i" \
    "Different on this Mac (2)" "Formula hello needs to be pinned." "Update both on this Mac from state  r" "Update both in state from this Mac  m" \
    "app Unsure (cask unsure) (asked on its own)" "Formula local needs to be installed. (asked on its own)" "── 1 of 2 · Homebrew"
  [[ $(published) == "$base"$'\nbrew "jq"\nbrew "wget"' ]] || fail "Brewfile: $(published)"
  [[ $(installed) == "hello jq shared wget yq " ]] || fail "installed: $(installed)"

  four_groups
  run_as s i s s s s y
  [[ $(tail -n +2 "$(record)") == $'app:com.example.second\tSecond\napp:com.example.updates\tUpdates' ]] || fail "ignored: $(cat "$(record)")"
  [[ $(installed) == "hello jq shared wget yq " && $(published) == "$base" ]] || fail "installed: $(installed)"

  four_groups
  run_as s l s s s s y
  [[ $(installed) == "hello jq second shared updates wget yq " && $(published) == "$base" ]] || fail "installed: $(installed)"
  [[ $(cat "$(local_brewfile)") == $'brew "local"\ncask "second"\ncask "updates"' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"

  four_groups
  run_as s s r s s s y
  [[ $(installed) == "hello jq node shared tree wget yq " && $(published) == "$base" ]] || fail "installed: $(installed)"

  four_groups
  : >"$STUB_LOG"
  run_as s s s r s s y
  assert_order "$STUB_LOG" "brew pin --formula hello" "brew pin --formula yq"
  [[ $(installed) == "hello jq shared wget yq " && $(published) == "$base" ]] || fail "installed: $(installed)"

  four_groups
  run_as s s s m s s y y
  [[ $(published | head -n 2) == $'brew "hello"\nbrew "yq"' ]] || fail "Brewfile: $(published)"
  [[ $(installed) == "hello jq shared wget yq " ]] || fail "installed: $(installed)"
}
test_groups_each_answer_decides_its_own_group_alone() { in_both answers_one_group; }

# Every answer of every list, over two runs.
decides_each() {
  four_groups
  run_as e mju e lji e rji e rjm s s y y
  assert_status 0
  assert_order "$out" "❯ formula wget   uninstall" "✔ 1 add · 1 uninstall" "✔ 1 this Mac only · 1 ignore" "✔ 1 install · 1 ignore" \
    "✔ 1 use state's · 1 save in state" "── Ready to apply"
  [[ $(published) == $'brew "hello", pin: true\nbrew "yq"\nbrew "shared"\nbrew "node"\nbrew "tree"\nbrew "jq"' ]] || fail "Brewfile: $(published)"
  [[ $(cat "$(local_brewfile)") == $'brew "local"\ncask "second"' ]] || fail "Brewfile.local: $(cat "$(local_brewfile)")"
  [[ $(sort "$(record)") == $'app:com.example.updates\tUpdates\nbrew:absent\tformula absent\nbrew:tree\tformula tree' ]] || fail "ignored: $(cat "$(record)")"
  [[ $(installed) == "hello jq node second shared yq " ]] || fail "installed: $(installed)"
  assert_contains "$STUB_LOG" "brew pin --formula hello"

  four_groups
  # i does nothing to a package only this Mac has, nor u to an app.
  run_as e lijs e mujs e mjs e ljs s s y y
  assert_status 0
  assert_order "$out" "✔ 1 this Mac only · 1 skip" "✔ 1 add · 1 skip" "✔ 1 remove · 1 skip" "✔ 1 save for this Mac only · 1 skip"
  [[ $(published) == $'brew "hello", pin: true\nbrew "yq", pin: true\nbrew "shared"\nbrew "tree"\ncask "second"' ]] || fail "Brewfile: $(published)"
  assert_order "$(local_brewfile)" 'brew "local"' 'brew "jq"'
  assert_contains "$(local_brewfile)" 'brew "hello"'
  [[ $(installed) == "hello jq second shared wget yq " ]] || fail "installed: $(installed)"
}
test_groups_decide_each_gives_each_answer_its_outcome() { in_both decides_each; }

lists_the_groups_in_diff() {
  four_groups
  run diff
  assert_status 2
  assert_order "$out" "── Homebrew ─" "  3 shared · 1 ignored" "On this Mac, not in state (2)" "Apps you installed yourself (2)" \
    "In state, not on this Mac (2)" "Different on this Mac (2)" "(asked on its own)"
}
test_groups_are_diffs_headings_too() { in_both lists_the_groups_in_diff; }

locks_maceliums_row() {
  four_groups
  echo dbaggott/tap/macelium >>"$HOMEBREW_MAC/formulae"
  # s, l and u do nothing to its row, the third.
  run_as e sjsjslu s s s s s y y
  assert_status 0
  assert_contains "$out" "Keep 2 on this Mac only, and go through the other 1  l"
  assert_contains <(published) 'brew "dbaggott/tap/macelium"'
}
test_groups_maceliums_own_row_is_always_shared() { in_both locks_maceliums_row; }

installs_every_file() {
  make_state macelium.conf $'contract 1\n'
  export STUB_CHEZMOI_STATUS=$' A .a\n A .b\n A .c\n'
  run_as r y
  assert_status 0
  assert_order "$out" "In state, not on this Mac (3)" "/.a " "/.b " "/.c " "Install all 3  r" "── Ready to apply"
  assert_contains "$STUB_LOG" "chezmoi apply --force --exclude scripts"
}
test_groups_one_answer_installs_every_file_this_mac_lacks() { in_both installs_every_file; }

# One target is chezmoi's alone to report, and the app's check reports the other.
installs_an_apps_files() {
  make_state macelium.conf $'contract 1\n' apps/one/targets $'~/.a\n~/.b\n' apps/one/adopt $'true\n' apps/one/adopt-local $'true\n' \
    apps/one/check $'[[ -e $HOME/.b ]] && exit 0\nprintf \'~/.b\\tb is missing\\n\'\nexit 2\n'
  export STUB_CHEZMOI_STATUS=$' A .a\nDA .b\n'
  run diff
  assert_order "$out" "── Apps ─" "In state, not on this Mac (2)"
  assert_not_contains "$out" "Different on this Mac"
  run_as r y
  assert_status 0
  assert_order "$out" "In state, not on this Mac (2)" "one: b is missing" "one:  A .a" "Install both  r" "Ignore both on this Mac  i" "── Ready to apply"
  assert_contains "$STUB_LOG" "chezmoi apply --force --recursive=false $HOME/.b $HOME/.a"
}
test_groups_one_answer_installs_every_file_this_mac_lacks_that_an_app_lists() { in_both installs_an_apps_files; }

test_groups_a_missing_file_with_a_value_saved_for_this_mac_only_is_asked_about_alone() {
  make_state macelium.conf $'contract 1\n' apps/one/targets $'~/.a\n' apps/one/adopt $'true\n' apps/one/adopt-local $'true\n' \
    apps/one/drop-local $'true\n' apps/one/check $'printf \'~/.a\\ta differs\\tred\\t\\tgreen\\n\'\nexit 2\n'
  export STUB_CHEZMOI_STATUS=$' A .a\n'
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "one: a differs (asked on its own)" "Use green, saved for this Mac only  o" "Use red, and save it for this Mac only  l"
  assert_not_contains "$out" "Remove this file"
}

runs_the_jobs() {
  # shellcheck disable=SC2016 # expanded when the hook runs
  make_state macelium.conf $'contract 1\n' Brewfile $'brew "hello"\n' apps/one/after-apply $'echo "hook one ran" >>"$STUB_LOG"\n'
  export STUB_CHEZMOI_STATUS=$' R script.sh\n' STUB_BREW_OUTDATED='Formula hello'
  run_as s u y
  assert_status 0
  assert_order "$out" "2 jobs to run · 1 Homebrew upgrade." "── To run on this Mac (2)" "/script.sh" "run one" "Run both  r" "Decide each  e" "── Homebrew upgrades (1)"
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_not_contains "$STUB_LOG" "chezmoi apply --force $HOME/script.sh"
  run diff
  assert_contains "$out" "── To run on this Mac (2)"
  # The hooks in the list, then the script on its own screen.
  run_as e s '' r s y
  assert_not_contains "$STUB_LOG" "hook one ran"
  assert_order "$STUB_LOG" "chezmoi apply --force $HOME/script.sh"
  run_as r s y
  assert_status 0
  assert_order "$out" "✔ Run both" "Run on this Mac" "/script.sh" "run one" "Go ahead?"
  assert_contains "$STUB_LOG" "hook one ran"
}
test_groups_one_answer_runs_every_job() { in_both runs_the_jobs; }
