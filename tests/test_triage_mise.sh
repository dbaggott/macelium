# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state and out
# Triage of a missing mise runtime: leaving it uninstalled on all Macs, by
# removing its request from the global config, a chezmoi dotfile, or on
# this Mac only, through disable_tools in config.local.toml; and, for a
# runtime config.local.toml requests, D12's choices.

export_author() {
  export STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
}

remote_commits() {
  git --git-dir="$sandbox/state.git" rev-list --count HEAD
}

shared_config() {
  echo "$HOME/.config/mise/config.toml"
}

local_config() {
  echo "$HOME/.config/mise/config.local.toml"
}

# Takes the global config's source file, relative to home/ in the state
# repo, the global config's content, and the lines mise ls --missing
# prints. Makes the state repo holding the source, and the global config,
# as chezmoi wrote it.
runtimes() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' "home/$1" "$2"
  mkdir -p "$HOME/.config/mise"
  printf '%s' "$2" >"$(shared_config)"
  export STUB_CHEZMOI_SOURCES=.config/mise/config.toml$'\t'$1 STUB_MISE_MISSING=$3
}

missing_go() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23" # build\nzig = "0.9"\n' \
    $'go  1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n'
}

test_triage_mise_adopts_a_missing_runtime_for_all_macs_with_unuse_then_re_add_in_one_commit() {
  missing_go
  export_author
  local before
  before=$(remote_commits)
  run_tty e 1 y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "(1 of 1) mise: go  1.23.0 (missing)" "1) Adopt for all Macs" "2) Adopt for this Mac only" \
    "3) Restore this Mac" "4) Skip" "Apply complete"
  assert_order "$STUB_LOG" "mise -C $HOME unuse --path $(shared_config) go@1.23" \
    "chezmoi --source $state/home re-add $(shared_config)"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  local files
  files=$(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)
  [[ $files == home/dot_config/mise/config.toml ]] || fail "the commit holds: $files"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/mise/config.toml) == $'[tools]\nzig = "0.9"' ]] ||
    fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/mise/config.toml)"
  [[ ! -e $(local_config) ]] || fail "config.local.toml was written"
}

test_triage_mise_refuses_all_macs_when_the_global_configs_source_is_a_template() {
  runtimes dot_config/mise/config.toml.tmpl $'[tools]\ngo = "1.23"\n' \
    $'go  1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n'
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty e 1 y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Not adopted: go  1.23.0 (missing)"
  assert_contains "$out" "$(shared_config)'s source $state/home/dot_config/mise/config.toml.tmpl is a template or a modify_ script, which chezmoi re-add skips."
  assert_contains "$out" "Nothing to commit"
  assert_not_contains "$STUB_LOG" "unuse"
  assert_not_contains "$STUB_LOG" "re-add"
  [[ $(cat "$(shared_config)") == $'[tools]\ngo = "1.23"' ]] || fail "config.toml: $(cat "$(shared_config)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
}

test_triage_mise_refuses_all_macs_when_the_global_config_has_changes_its_source_does_not() {
  missing_go
  printf '[tools]\ngo = "1.23" # build\nzig = "0.9"\n[settings]\nexperimental = true\n' >"$(shared_config)"
  run_tty e 1 y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Not adopted: go  1.23.0 (missing)"
  assert_contains "$out" "$(shared_config) has changes its source $state/home/dot_config/mise/config.toml does not, which re-add would commit with it; resolve them as dotfile drift first."
  assert_contains "$out" "Nothing to commit"
  assert_not_contains "$STUB_LOG" "unuse"
  assert_not_contains "$STUB_LOG" "re-add"
}

test_triage_mise_refuses_a_runtime_whose_unuse_removes_nothing() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.24"\n' \
    $'go  1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n'
  run_tty e 1 y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "mise -C $HOME unuse --path $(shared_config) go@1.23"
  assert_contains "$out" "mise unuse found no request go@1.23 in $(shared_config)."
  assert_contains "$out" "Nothing to commit"
  assert_not_contains "$STUB_LOG" "re-add"
}

test_triage_mise_adopts_a_missing_runtime_for_this_mac_only_in_disable_tools_keeping_the_file() {
  missing_go
  printf '# mine\n[settings]\nexperimental = true\n\n[tools]\nlua = "5.1"\n' >"$(local_config)"
  chmod 644 "$(local_config)"
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty e 2 y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Wrote $(local_config)"
  [[ $(cat "$(local_config)") == $'# mine\n[settings]\ndisable_tools = ["go"]\nexperimental = true\n\n[tools]\nlua = "5.1"' ]] ||
    fail "config.local.toml: $(cat "$(local_config)")"
  [[ $(stat -f %Lp "$(local_config)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_config)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
}

test_triage_mise_creates_config_local_toml_with_mode_0600() {
  missing_go
  run_tty e 2 y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(local_config)") == $'[settings]\ndisable_tools = ["go"]' ]] || fail "config.local.toml: $(cat "$(local_config)")"
  [[ $(stat -f %Lp "$(local_config)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_config)")"
}

test_triage_mise_restores_a_missing_runtime() {
  missing_go
  run_tty e 3 y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$STUB_LOG" "unuse"
}

# node, which config.local.toml requests at 22 over config.toml's 20, and
# which is not installed.
overridden() {
  runtimes dot_config/mise/config.toml $'[tools]\nnode = "20"\ngo = "1.23"\n' \
    $'node  22.1.0 (missing)  ~/.config/mise/config.local.toml  22\n'
  printf '# mine\n[tools]\nnode = "22" # local\n' >"$(local_config)"
}

test_triage_mise_shows_the_requests_of_a_runtime_config_local_toml_overrides() {
  overridden
  run_tty e 5 -- "$tool" apply
  assert_status 0
  assert_order "$out" "(1 of 1) mise: node  22.1.0 (missing)" "  This Mac: not installed" \
    "  Local:    22 (~/.config/mise/config.local.toml)" "  Shared:   20 ($(shared_config))" \
    "1) Keep this Mac's value, for all Macs, removing the override" "2) Keep this Mac's value, for this Mac only" \
    "3) Restore the local value" "4) Restore the shared value, removing this Mac's override" "5) Skip"
}

test_triage_mise_leaves_an_overridden_runtime_uninstalled_on_this_mac_only_replacing_the_local_request() {
  overridden
  run_tty e 2 y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(local_config)") == $'# mine\n[tools]\n\n[settings]\ndisable_tools = ["node"]' ]] ||
    fail "config.local.toml: $(cat "$(local_config)")"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$STUB_LOG" "unuse"
}

test_triage_mise_leaves_an_overridden_runtime_uninstalled_on_all_macs_removing_the_local_request_after_the_push() {
  overridden
  export_author
  local before
  before=$(remote_commits)
  run_tty e 1 y y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "mise -C $HOME unuse --path $(shared_config) node@20"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/mise/config.toml) == $'[tools]\ngo = "1.23"' ]] ||
    fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/mise/config.toml)"
  assert_order "$out" "Commit this and push it" "Removing this Mac's overrides: mise" "Wrote $(local_config)"
  [[ $(cat "$(local_config)") == $'# mine\n[tools]' ]] || fail "config.local.toml: $(cat "$(local_config)")"
}

test_triage_mise_leaves_the_local_request_when_the_push_fails() {
  overridden
  export_author
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty e 1 y y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "but not pushed"
  [[ $(cat "$(local_config)") == $'# mine\n[tools]\nnode = "22" # local' ]] || fail "config.local.toml: $(cat "$(local_config)")"
}

# go, missing too and skipped, so the install names what it installs.
and_go_skipped() {
  STUB_MISE_MISSING+=$'go  1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n'
}

test_triage_mise_installs_an_overridden_runtimes_local_request() {
  overridden
  and_go_skipped
  run_tty e 3 4 y -- "$tool" apply
  assert_status 0
  grep -qx "mise -C $HOME install node@22.1.0" "$STUB_LOG" || fail "no mise install node@22.1.0: $(cat "$STUB_LOG")"
  [[ $(cat "$(local_config)") == $'# mine\n[tools]\nnode = "22" # local' ]] || fail "config.local.toml changed"
}

test_triage_mise_installs_the_shared_request_after_removing_the_local_one() {
  overridden
  and_go_skipped
  run_tty e 4 4 y -- "$tool" apply
  assert_status 0
  assert_order "$out" "Removing this Mac's overrides: mise" "Wrote $(local_config)" "mise install"
  grep -qx "mise -C $HOME install node" "$STUB_LOG" || fail "no mise install node: $(cat "$STUB_LOG")"
  [[ $(cat "$(local_config)") == $'# mine\n[tools]' ]] || fail "config.local.toml: $(cat "$(local_config)")"
  [[ $(cat "$(shared_config)") == $'[tools]\nnode = "20"\ngo = "1.23"' ]] || fail "config.toml changed"
}

test_triage_mise_offers_no_shared_request_for_a_runtime_only_config_local_toml_requests() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23"\n' \
    $'node  22.1.0 (missing)  ~/.config/mise/config.local.toml  22\n'
  printf '[tools]\nnode = "22"\n' >"$(local_config)"
  run_tty e 3 -- "$tool" apply
  assert_status 0
  assert_order "$out" "  Local:    22 (~/.config/mise/config.local.toml)" "  Shared:   not declared" \
    "1) Keep this Mac's value, for this Mac only" "2) Restore the local value" "3) Skip"
  assert_not_contains "$out" "Restore the shared value"
  assert_not_contains "$out" "for all Macs"
}
