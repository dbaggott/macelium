# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, out, err and status
# The help, usage errors and shell completions.

tool=$release

# Prints the commands macelium --help lists, a line each.
listed_commands() {
  "$tool" --help | awk '/^Commands:$/ { on = 1; next } on && NF == 0 { exit } on { print $1 }'
}

# Takes a command, or nothing, and prints the long options its help lists.
listed_options() {
  "$tool" ${1:+"$1"} --help | grep -oE '^  (-[[:alpha:]], )?--[a-z-]+' | grep -oE -- '--[a-z-]+'
}

test_help_prints_the_usage_and_every_command() {
  run --help
  assert_status 0
  assert_contains "$out" "Usage: macelium <command> [<options>]"
  local command
  for command in setup diff resolve config help; do
    grep -qE "^  $command " "$out" || fail "--help does not list $command"
  done
  for command in settings init bootstrap; do
    ! grep -qE "^  $command " "$out" || fail "--help lists $command"
  done
  run -h
  assert_status 0
  assert_contains "$out" "Usage: macelium <command> [<options>]"
  run help
  assert_status 0
  assert_contains "$out" "Usage: macelium <command> [<options>]"
}

test_no_command_prints_the_help_and_fails() {
  run
  assert_status 1
  assert_contains "$err" "Usage: macelium <command> [<options>]"
  [[ ! -s $out ]] || fail "printed to stdout: $(cat "$out")"
}

test_a_command_help_prints_its_usage_and_runs_nothing() {
  local command
  for command in setup diff resolve config; do
    run "$command" --help
    assert_status 0
    assert_contains "$out" "Usage: macelium $command"
    run help "$command"
    assert_status 0
    assert_contains "$out" "Usage: macelium $command"
  done
  run setup example/state -h
  assert_status 0
  assert_contains "$out" "Usage: macelium setup [<owner>/<repo>|<git URL>] [<path>]"
  [[ ! -s $STUB_LOG ]] || fail "a --help ran something: $(cat "$STUB_LOG")"
}

# shellcheck disable=SC2016 # the backticks quote a command
test_an_unknown_command_or_option_names_it_with_the_usage() {
  run frobnicate
  assert_status 1
  assert_contains "$err" "macelium: unknown command 'frobnicate'"
  assert_contains "$err" 'Run `macelium --help` for more.'
  run diff --bogus
  assert_status 1
  assert_contains "$err" "macelium diff: unknown option '--bogus'"
  assert_contains "$err" "Usage: macelium diff [--notify]"
  assert_contains "$err" 'Run `macelium diff --help` for more.'
  run resolve now
  assert_status 1
  assert_contains "$err" "macelium resolve: unexpected argument 'now'"
  local command
  for command in settings init bootstrap; do
    run "$command"
    assert_status 1
    assert_contains "$err" "macelium: unknown command '$command'"
    assert_contains "$err" "Usage: macelium <command> [<options>]"
  done
  run help init
  assert_status 1
  assert_contains "$err" "macelium help: unknown command 'init'"
  run help frobnicate
  assert_status 1
  assert_contains "$err" "macelium help: unknown command 'frobnicate'"
  [[ ! -s $STUB_LOG ]] || fail "a usage error ran something: $(cat "$STUB_LOG")"
}

# Takes the words after macelium, the last being the one to complete, and
# prints what macelium's completion offers, a line each.
offers() {
  "$tool" __complete "$@" 2>/dev/null | grep -v '^:' | cut -f 1
}

# Takes the words as offers does, and prints the completion's directive to
# the shell: :0 leaves the shell to complete a path.
directive() {
  "$tool" __complete "$@" 2>/dev/null | grep '^:'
}

test_the_completion_offers_every_command_and_option_the_help_lists() {
  local command option
  for option in $(listed_options); do
    offers "$option" | grep -qxF -- "$option" || fail "the completion does not offer $option"
  done
  for command in $(listed_commands); do
    offers '' | grep -qxF "$command" || fail "the completion does not offer $command"
    for option in $(listed_options "$command"); do
      offers "$command" "$option" | grep -qxF -- "$option" || fail "the completion does not offer $command $option"
    done
  done
}

test_the_completion_completes_commands_options_and_paths() {
  [[ $(offers di) == diff ]] || fail "macelium di: $(offers di)"
  [[ $(offers diff --n) == --notify ]] || fail "diff --n: $(offers diff --n)"
  [[ $(offers help res) == resolve ]] || fail "help res: $(offers help res)"
  [[ $(offers help history '') == $'local\nrestore' ]] || fail "help history: $(offers help history '')"
  [[ $(offers history '') == $'local\nrestore' ]] || fail "history: $(offers history '')"
  [[ -z $(offers setup me/state a-) && $(directive setup me/state a-) == :0 ]] ||
    fail "setup me/state a-: not left to the shell's path completion"
  [[ $(offers config '' | paste -sd ' ' -) == "schedule history-days ignored catalog" && $(directive config '') == :4 ]] || fail "config: $(offers config '')"
  [[ $(offers config schedule '' | paste -sd ' ' -) == "every daily default" && $(directive config schedule '') == :4 ]] ||
    fail "config schedule: $(offers config schedule '')"
  [[ $(offers config schedule d | paste -sd ' ' -) == "daily default" ]] || fail "config schedule d: $(offers config schedule d)"
  [[ -z $(offers config ignored '') ]] || fail "config ignored: $(offers config ignored '')"
  [[ $(offers config --shared '' | paste -sd ' ' -) == "schedule history-days" ]] || fail "config --shared: $(offers config --shared '')"
  [[ -z $(offers config schedule every '') && $(directive config schedule every '') == :4 ]] ||
    fail "config schedule every: not left without completions"
}

# shellcheck disable=SC2088 # a ~ in quotes is text the completion offers
test_the_completion_completes_the_catalogs_commands() {
  make_state macelium.conf $'contract 1\n' .macelium-catalog $'added ~/.foo\nadded ~/bin/a b\nremoved ~/.gone\nadded ~/.zshrc\n'
  [[ $(offers config catalog '' | paste -sd ' ' -) == "add remove" ]] || fail "config catalog: $(offers config catalog '')"
  [[ -z $(offers config catalog add a) && $(directive config catalog add a) == :0 ]] || fail "add: not left to the shell's path completion"
  [[ $(offers config catalog remove '') == $'~/.foo\n~/bin/a b' && $(directive config catalog remove '') == :4 ]] ||
    fail "remove: $(offers config catalog remove '')"
  # The shell expands a ~ it passes on.
  [[ $(offers config catalog remove "$HOME/b") == '~/bin/a b' && $(offers config catalog remove '~/.f') == '~/.foo' ]] ||
    fail "remove with a path typed: $(offers config catalog remove "$HOME/b")"
  [[ -z $(offers config catalog remove x '') ]] || fail "remove x: $(offers config catalog remove x '')"
}

test_the_help_never_says_retired() {
  local command
  for command in '' config resolve diff setup history 'history local' 'history restore'; do
    # shellcheck disable=SC2086 # a command and its subcommand, two words
    run help $command
    assert_not_contains "$out" retired
  done
}

test_the_generated_completions_parse() {
  "$tool" completion bash | bash -n || fail "the bash completion does not parse"
  "$tool" completion zsh | zsh -n || fail "the zsh completion does not parse"
}

# shellcheck disable=SC2088 # a ~ in quotes is text the completion offers
test_the_completion_completes_the_paths_the_history_has_a_record_of() {
  local run=$HOME/.local/state/macelium/history/2026-12-08-153012
  mkdir -p "$run"
  printf '{"command": "resolve", "started": "2026-12-08T15:30:12Z", "entries": [{"path": ".zshrc"}, {"path": ".gone"}, {"path": ".zshrc"}]}\n' >"$run/run.json"
  # The shell's completion script expands a ~ before macelium sees it, so both
  # forms come back, and the shell keeps the one its word matches.
  [[ $(offers history restore "$HOME/.z") == $'~/.zshrc\n'"$HOME/.zshrc" && $(directive history restore "$HOME/.z") == :4 ]] ||
    fail "restore ~/.z: $(offers history restore "$HOME/.z")"
  [[ $(offers history local "$HOME/" | paste -sd ' ' -) == "~/.gone $HOME/.gone ~/.zshrc $HOME/.zshrc" ]] || fail "local ~/: $(offers history local "$HOME/")"
  [[ -z $(offers history local "$HOME/x") && $(directive history local "$HOME/x") == :0 ]] || fail "local ~/x: not left to the shell's path completion"
  [[ -z $(offers history local .z) && $(directive history local .z) == :0 ]] || fail "local .z: not left to the shell's path completion"
  [[ -z $(offers history restore '~/.zshrc' '') ]] || fail "restore's run: $(offers history restore '~/.zshrc' '')"
}
