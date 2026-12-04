# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state and out
# Triage of a missing mise runtime: leaving it uninstalled on all Macs, by
# removing its request from the global config's source, a chezmoi dotfile,
# then bringing the deployed config in line after the push, or on this Mac
# only, through disable_tools in config.local.toml; and, for a runtime
# config.local.toml requests, D12's choices.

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
# as chezmoi wrote it and manages it, with chezmoi apply copying the source
# over it.
runtimes() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' "home/$1" "$2"
  mkdir -p "$HOME/.config/mise"
  printf '%s' "$2" >"$(shared_config)"
  export STUB_CHEZMOI_SOURCES=.config/mise/config.toml$'\t'$1 STUB_MISE_MISSING=$3 \
    STUB_CHEZMOI_MANAGED=$'.config\n.config/mise\n.config/mise/config.toml\n' STUB_CHEZMOI_APPLY_COPIES=1
}

# The global config's source in the checkout.
shared_source() {
  echo "$state/home/dot_config/mise/config.toml"
}

published_source() {
  git --git-dir="$sandbox/state.git" show HEAD:home/dot_config/mise/config.toml
}

missing_go() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23" # build\nzig = "0.9"\n' \
    $'go  1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n'
}

test_triage_mise_adopts_a_missing_runtime_for_all_macs_in_its_source_then_converges_the_deployed_config() {
  missing_go
  export_author
  local before
  before=$(remote_commits)
  run_tty e 2 y y -- "$tool" apply
  assert_status 0
  assert_order "$out" "── mise (1)" "go  1.23.0 (missing)" "1 of 1 · mise" "1) Use the repo's version" \
    "2) Keep this Mac's version, and put it in the repo for all Macs" "3) Keep this Mac's version on this Mac only" \
    "4) Skip for now" "Put in the repo, all Macs" "Commit this and push it" "Bringing this Mac's dotfiles in line with what was published" "Apply complete"
  assert_order "$STUB_LOG" "mise -C $HOME unuse --no-prune --path $(shared_source) go@1.23" \
    "chezmoi apply --force $(shared_config)"
  assert_not_contains "$STUB_LOG" "re-add"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  local files
  files=$(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD)
  [[ $files == home/dot_config/mise/config.toml ]] || fail "the commit holds: $files"
  [[ $(published_source) == $'[tools]\nzig = "0.9"' ]] || fail "the source: $(published_source)"
  [[ $(cat "$(shared_config)") == "$(published_source)" ]] || fail "config.toml: $(cat "$(shared_config)")"
  [[ ! -e $(local_config) ]] || fail "config.local.toml was written"
}

test_triage_mise_refuses_all_macs_when_the_global_configs_source_is_a_template() {
  runtimes dot_config/mise/config.toml.tmpl $'[tools]\ngo = "1.23"\n' \
    $'go  1.23.0 (missing)  ~/.config/mise/config.toml  1.23\n'
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty e 2 y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Not adopted: go  1.23.0 (missing)"
  assert_contains "$out" "$(shared_config)'s source $state/home/dot_config/mise/config.toml.tmpl is a template or a modify_ script, not a plain file."
  assert_contains "$out" "Nothing to commit"
  assert_not_contains "$STUB_LOG" "unuse"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(cat "$(shared_config)") == $'[tools]\ngo = "1.23"' ]] || fail "config.toml: $(cat "$(shared_config)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
}

test_triage_mise_adopts_for_all_macs_but_leaves_a_global_config_differing_from_its_source_to_show_as_drift() {
  missing_go
  export_author
  local edited=$'[tools]\ngo = "1.23" # build\nzig = "0.9"\n[settings]\nexperimental = true'
  printf '%s\n' "$edited" >"$(shared_config)"
  export STUB_CHEZMOI_STATUS=$'MM .config/mise/config.toml\n'
  # The Files section is skipped (s), then the runtime adopted for all Macs
  # (e, 2).
  run_tty s e 2 y y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "mise -C $HOME unuse --no-prune --path $(shared_source) go@1.23"
  [[ $(published_source) == $'[tools]\nzig = "0.9"' ]] || fail "the source: $(published_source)"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(cat "$(shared_config)") == "$edited" ]] || fail "config.toml: $(cat "$(shared_config)")"
  run plan
  assert_status 2
  assert_contains "$out" "MM .config/mise/config.toml"
}

test_triage_mise_refuses_a_runtime_whose_unuse_removes_nothing() {
  missing_go
  export STUB_MISE_UNUSE_NOOP=1
  run_tty e 2 y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "mise -C $HOME unuse --no-prune --path $(shared_source) go@1.23"
  assert_contains "$out" "mise unuse found no request go@1.23 in home/dot_config/mise/config.toml."
  assert_contains "$out" "Nothing to commit"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
}

test_triage_mise_refuses_a_runtime_whose_shared_request_is_a_table() {
  runtimes dot_config/mise/config.toml $'[tools]\njq = { version = "1.6", os = ["macos"] }\n' \
    $'jq  1.6 (missing)  ~/.config/mise/config.toml  1.6\n'
  run_tty e 2 y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "home/dot_config/mise/config.toml requests jq as something other than one version."
  assert_not_contains "$STUB_LOG" "unuse"
  [[ $(cat "$(shared_source)") == $'[tools]\njq = { version = "1.6", os = ["macos"] }' ]] || fail "the source: $(cat "$(shared_source)")"
}

test_triage_mise_leaves_both_configs_and_every_install_when_the_push_fails() {
  missing_go
  export_author
  printf '# mine\n[tools]\nlua = "5.1"\n' >"$(local_config)"
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty e 2 y y -- "$tool" apply
  assert_status 1
  assert_contains "$out" "but not pushed"
  [[ $(cat "$(shared_config)") == $'[tools]\ngo = "1.23" # build\nzig = "0.9"' ]] || fail "config.toml: $(cat "$(shared_config)")"
  [[ $(cat "$(local_config)") == $'# mine\n[tools]\nlua = "5.1"' ]] || fail "config.local.toml: $(cat "$(local_config)")"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$STUB_LOG" "uninstall"
  grep -F "unuse" "$STUB_LOG" | grep -qF -- "--no-prune" || fail "the unuse prunes: $(grep -F unuse "$STUB_LOG")"
}

test_triage_mise_reports_a_convergence_that_fails_and_shows_the_runtime_again() {
  missing_go
  export_author
  export STUB_CHEZMOI_APPLY_FAILS=1
  run_tty e 2 y y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "chezmoi apply failed on $(shared_config), so this Mac's dotfiles that differ from what was published show at the next plan"
  [[ $(published_source) == $'[tools]\nzig = "0.9"' ]] || fail "the source: $(published_source)"
  [[ $(cat "$(shared_config)") == $'[tools]\ngo = "1.23" # build\nzig = "0.9"' ]] || fail "config.toml: $(cat "$(shared_config)")"
  run plan
  assert_status 2
  assert_contains "$out" "go  1.23.0 (missing)"
}

test_triage_mise_converges_no_dotfile_for_an_adoption_of_files_chezmoi_does_not_deploy() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/.chezmoidata.toml $'name = "x"\n' \
    macos.sh $'setting com.example.mac speed int 2\n'
  export STUB_DEFAULTS_DIR=$sandbox/defaults STUB_CHEZMOI_MANAGED=$'.config\n'
  mkdir -p "$STUB_DEFAULTS_DIR"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>speed</key><integer>5</integer></dict></plist>\n' \
    >"$STUB_DEFAULTS_DIR/com.example.mac.plist"
  export_author
  run_tty e 2 y y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "Apply complete"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == macos.sh ]] || fail "the commit holds the wrong files"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$out" "could not find the dotfiles"
  assert_not_contains "$out" "Bringing this Mac's dotfiles in line"
}

test_triage_mise_converges_no_template_whose_declined_edit_was_committed_beside_another_adoption() {
  missing_go
  mkdir -p "$state/home/dot_config/app"
  printf '{{ .greeting }}\n' >"$state/home/dot_config/app/greeting.tmpl"
  git -C "$state" add -A
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m greeting
  git -C "$state" push -q 2>/dev/null
  mkdir -p "$HOME/.config/app"
  printf 'hi there\n' >"$HOME/.config/app/greeting"
  export STUB_CHEZMOI_STATUS=$'MM .config/app/greeting\n' STUB_CHEZMOI_RECHECK='MM .config/app/greeting' \
    STUB_CHEZMOI_SOURCES=$STUB_CHEZMOI_SOURCES$'\n.config/app/greeting\tdot_config/app/greeting.tmpl' \
    STUB_CHEZMOI_MANAGED=$STUB_CHEZMOI_MANAGED$'.config/app\n.config/app/greeting\n'
  # shellcheck disable=SC2016 # the editor's own $1
  printf '#!/bin/bash\necho edited >>"$1"\n' >"$sandbox/bin/editor"
  chmod +x "$sandbox/bin/editor"
  export EDITOR=$sandbox/bin/editor
  export_author
  # The template adopted for all Macs (e, 2), the runtime adopted for all
  # Macs (e, 2), then, after the go-ahead, the template's edit not made
  # again (n).
  run_tty e 2 e 2 y n y -- "$tool" apply
  assert_status 0
  assert_contains "$out" "still differs from its edited source"
  local files
  files=$(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD | sort | tr '\n' ' ')
  [[ $files == "home/dot_config/app/greeting.tmpl home/dot_config/mise/config.toml " ]] || fail "the commit holds: $files"
  assert_contains "$STUB_LOG" "chezmoi apply --force $(shared_config)"
  if grep "chezmoi apply" "$STUB_LOG" | grep -qF "$HOME/.config/app/greeting"; then
    fail "the template's target was forced: $(grep "chezmoi apply" "$STUB_LOG")"
  fi
  [[ $(cat "$HOME/.config/app/greeting") == 'hi there' ]] || fail "the greeting: $(cat "$HOME/.config/app/greeting")"
}

test_triage_mise_adopts_a_missing_runtime_for_this_mac_only_in_disable_tools_keeping_the_file() {
  missing_go
  printf '# mine\n[settings]\nexperimental = true\n\n[tools]\nlua = "5.1"\n' >"$(local_config)"
  chmod 644 "$(local_config)"
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty e 3 y -- "$tool" apply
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
  run_tty e 3 y -- "$tool" apply
  assert_status 0
  [[ $(cat "$(local_config)") == $'[settings]\ndisable_tools = ["go"]' ]] || fail "config.local.toml: $(cat "$(local_config)")"
  [[ $(stat -f %Lp "$(local_config)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_config)")"
}

test_triage_mise_restores_a_missing_runtime() {
  missing_go
  run_tty e 1 y -- "$tool" apply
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
  assert_order "$out" "── mise (1)" "node  22.1.0 (missing)" "1 of 1 · mise" "  This Mac: not installed" \
    "  Local:    22 (~/.config/mise/config.local.toml)" "  Shared:   20 ($(shared_config))" \
    "1) Use the value this Mac's override sets" "2) Use the shared repo value, removing this Mac's override" \
    "3) Keep this Mac's value, and put it in the repo for all Macs, removing this Mac's override" \
    "4) Keep this Mac's value on this Mac only, as its override" "5) Skip for now"
}

test_triage_mise_leaves_an_overridden_runtime_uninstalled_on_this_mac_only_replacing_the_local_request() {
  overridden
  run_tty e 4 y -- "$tool" apply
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
  run_tty e 3 y y -- "$tool" apply
  assert_status 0
  assert_contains "$STUB_LOG" "mise -C $HOME unuse --no-prune --path $(shared_source) node@20"
  assert_contains "$STUB_LOG" "chezmoi apply --force $(shared_config)"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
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
  run_tty e 3 y y -- "$tool" apply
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
  run_tty e 1 4 y -- "$tool" apply
  assert_status 0
  grep -qx "mise -C $HOME install node@22.1.0" "$STUB_LOG" || fail "no mise install node@22.1.0: $(cat "$STUB_LOG")"
  [[ $(cat "$(local_config)") == $'# mine\n[tools]\nnode = "22" # local' ]] || fail "config.local.toml changed"
}

test_triage_mise_installs_the_shared_request_after_removing_the_local_one() {
  overridden
  and_go_skipped
  run_tty e 2 4 y -- "$tool" apply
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
    "1) Use the value this Mac's override sets" "2) Keep this Mac's value on this Mac only, as its override" "3) Skip for now"
  assert_not_contains "$out" "Use the shared repo value"
  assert_not_contains "$out" "for all Macs"
}
