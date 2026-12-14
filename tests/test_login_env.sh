# shellcheck shell=bash disable=SC2154,SC2034 # tests/lib.sh sets sandbox, tool, out, err and status, and reads out, err and status
# The scheduled check started with no terminal, as the background service
# starts it, runs with the environment the user's login shell ends with.

# chezmoi's config, in a folder XDG_CONFIG_HOME names, and a state repo that
# is gone. A check that finds the config says the state repo can't be found;
# one that doesn't says macelium isn't set up.
chezmoi_config_elsewhere() {
  mkdir -p "$sandbox/xdg/chezmoi"
  printf '[data]\nemail = "me@example.com"\n' >"$sandbox/xdg/chezmoi/chezmoi.toml"
  export STUB_SOURCE_PATH=$sandbox/gone
}

# Takes NAME=value environment entries. Runs a due scheduled-check, as run
# does, with only PATH, HOME, SHELL and the stubs' own variables, as launchd
# gives the service only PATH, and those entries.
run_check_with_only() {
  rm -f "$HOME/.local/state/macelium/last-check"
  out=$sandbox/out err=$sandbox/err
  env -i PATH="$PATH" HOME="$HOME" SHELL="$SHELL" STUB_LOG="$STUB_LOG" STUB_SOURCE_PATH="$STUB_SOURCE_PATH" "$@" \
    "$tool" scheduled-check >"$out" 2>"$err" </dev/null
  status=$?
}

assert_found_the_chezmoi_config() {
  assert_contains "$STUB_LOG" "Macelium can't find its state repo"
  assert_not_contains "$STUB_LOG" "Macelium isn't set up"
}

test_scheduled_check_takes_the_login_shells_environment() {
  chezmoi_config_elsewhere
  run_check_with_only STUB_SHELL_NOISE='Last login: today XDG_CONFIG_HOME=/nowhere' STUB_SHELL_ENV="XDG_CONFIG_HOME=$sandbox/xdg"
  assert_status 1
  assert_found_the_chezmoi_config
  assert_not_contains "$err" "shell_env"
}

test_scheduled_check_takes_the_environment_of_a_login_shell_that_leaves_a_process_running() {
  chezmoi_config_elsewhere
  local started=$SECONDS
  run_check_with_only STUB_SHELL_BACKGROUND=1 MACELIUM_HARNESS_SHELL_ENV_TIMEOUT=20s STUB_SHELL_ENV="XDG_CONFIG_HOME=$sandbox/xdg"
  assert_status 1
  assert_found_the_chezmoi_config
  assert_not_contains "$err" "shell_env"
  ((SECONDS - started < 15)) || fail "the check took $((SECONDS - started))s"
}

test_scheduled_check_without_the_login_shells_environment_finds_no_chezmoi_config() {
  chezmoi_config_elsewhere
  run_check_with_only
  assert_status 1
  assert_contains "$STUB_LOG" "Macelium isn't set up"
}

test_scheduled_check_keeps_its_environment_when_the_login_shell_hangs() {
  chezmoi_config_elsewhere
  run_check_with_only STUB_SHELL_HANGS=1 MACELIUM_HARNESS_SHELL_ENV_TIMEOUT=1s XDG_CONFIG_HOME="$sandbox/xdg"
  assert_status 1
  assert_found_the_chezmoi_config
  assert_contains "$err" " shell_env=error shell_env_error=$SHELL\\ did\\ not\\ print\\ its\\ environment\\ within\\ 1s"
}

test_scheduled_check_keeps_its_environment_when_the_login_shell_fails() {
  chezmoi_config_elsewhere
  run_check_with_only STUB_SHELL_FAILS=1 XDG_CONFIG_HOME="$sandbox/xdg"
  assert_status 1
  assert_found_the_chezmoi_config
  assert_contains "$err" ' shell_env=error shell_env_error=\`'
  assert_contains "$err" 'exited\ 1:\ login-shell:\ .zshrc:\ parse\ error'
}

test_scheduled_check_on_a_terminal_reads_no_login_shell() {
  chezmoi_config_elsewhere
  export STUB_SHELL_ENV="XDG_CONFIG_HOME=$sandbox/xdg"
  run_tty -- "$tool" scheduled-check --now
  assert_contains "$STUB_LOG" "Macelium isn't set up"
}
