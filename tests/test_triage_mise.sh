# shellcheck shell=bash disable=SC2154 # tests/lib.sh sets tool, sandbox, state and out
# Triage of a missing mise tool, with the real mise: leaving it uninstalled on
# all Macs, by removing its request from a config's source, a chezmoi dotfile,
# then bringing the deployed config in line after the push, or on this Mac
# only, through disable_tools in config.local.toml; the choices for a tool one of
# this Mac's own configs requests; and those for a tool with several versions.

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
# repo, and the global config's content. Makes the state repo holding the source, and the global config,
# as chezmoi wrote it and manages it, with chezmoi apply copying the source
# over it.
runtimes() {
  real_mise
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' "home/$1" "$2"
  mkdir -p "$HOME/.config/mise"
  printf '%s' "$2" >"$(shared_config)"
  export STUB_CHEZMOI_SOURCES=.config/mise/config.toml$'\t'$1 \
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
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23" # build\nzig = "0.9"\n'
  installed_tool zig 0.9
  installed_tool lua 5.1
}

test_triage_mise_adopts_a_missing_runtime_for_all_macs_in_its_source_then_converges_the_deployed_config() {
  missing_go
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── mise ─" "── go ─" "Install 1.23  r" "Remove from state  m" "Ignore on this machine  i" "── Ready to apply" \
    "Remove from state" "mise: go" "Commit this and push it" "chezmoi apply" "Changes applied"
  assert_order "$STUB_LOG" "mise -C $HOME unuse --no-prune --path" \
    "chezmoi apply --force --recursive=false $(shared_config)"
  assert_not_contains "$STUB_LOG" "chezmoi add"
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
  runtimes dot_config/mise/config.toml.tmpl $'[tools]\ngo = "1.23"\n'
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty m y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Not adopted: go 1.23 not installed"
  assert_order "$out" "$(shared_config)'s source $state/home/dot_config/mise/config.toml.tmpl is a template or a modify_ script, not a plain file." \
    "left undecided: go 1.23 not installed"
  assert_not_contains "$STUB_LOG" "unuse"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(cat "$(shared_config)") == $'[tools]\ngo = "1.23"' ]] || fail "config.toml: $(cat "$(shared_config)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
}

test_triage_mise_adopts_for_all_macs_but_leaves_a_global_config_differing_from_its_source_to_show_as_drift() {
  missing_go
  export_author
  local edited=$'[tools]\ngo = "1.23" # build\nzig = "0.9"\n[settings]\nexperimental = true'
  synced .config/mise/config.toml
  printf '%s\n' "$edited" >"$(shared_config)"
  export STUB_CHEZMOI_STATUS=$'MM .config/mise/config.toml\n'
  # The Files section is skipped (s), then the runtime adopted for all Macs
  # (e, m).
  run_tty s m y y -- "$tool" resolve
  assert_status 0
  [[ $(published_source) == $'[tools]\nzig = "0.9"' ]] || fail "the source: $(published_source)"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  [[ $(cat "$(shared_config)") == "$edited" ]] || fail "config.toml: $(cat "$(shared_config)")"
  run diff
  assert_status 2
  # Measured from when it was last synced, this Mac added [settings] and the
  # adoption took go out of its source.
  assert_order "$out" "── Files ─" "1.   ~/.config/mise/config.toml   ⚠ edited on both sides"
}

test_triage_mise_refuses_a_tool_its_source_does_not_request() {
  runtimes dot_config/mise/config.toml $'[tools]\nzig = "0.9"\n'
  printf '[tools]\ngo = "1.23"\n' >"$(shared_config)"
  run_tty m y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "mise unuse found no request go in home/dot_config/mise/config.toml." "left undecided:"
  [[ -z $(git -C "$state" status --porcelain) ]] || fail "the checkout changed: $(git -C "$state" status --porcelain)"
}

test_triage_mise_leaves_both_configs_and_every_install_when_the_push_fails() {
  missing_go
  export_author
  printf '# mine\n[tools]\nlua = "5.1"\n' >"$(local_config)"
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty m y y -- "$tool" resolve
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
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "chezmoi apply ~/.config/mise/config.toml: it failed"
  [[ $(published_source) == $'[tools]\nzig = "0.9"' ]] || fail "the source: $(published_source)"
  [[ $(cat "$(shared_config)") == $'[tools]\ngo = "1.23" # build\nzig = "0.9"' ]] || fail "config.toml: $(cat "$(shared_config)")"
  run diff
  assert_status 2
  assert_contains "$out" "go 1.23"
}

test_triage_mise_converges_no_dotfile_for_an_adoption_of_files_chezmoi_does_not_deploy() {
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/.chezmoidata.toml $'name = "x"\n' \
    macos.sh $'setting com.example.mac speed int 2\n'
  export STUB_DEFAULTS_DIR=$sandbox/defaults STUB_CHEZMOI_MANAGED=$'.config\n'
  mkdir -p "$STUB_DEFAULTS_DIR"
  printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>speed</key><integer>5</integer></dict></plist>\n' \
    >"$STUB_DEFAULTS_DIR/com.example.mac.plist"
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Changes applied"
  [[ $(git --git-dir="$sandbox/state.git" show --format= --name-only HEAD) == macos.sh ]] || fail "the commit holds the wrong files"
  assert_not_contains "$STUB_LOG" "chezmoi apply"
  assert_not_contains "$out" "could not find the dotfiles"
  assert_not_contains "$out" "Bringing this machine's dotfiles in line"
}

test_triage_mise_adopts_a_missing_runtime_for_this_mac_only_in_disable_tools_keeping_the_file() {
  missing_go
  printf '# mine\n[settings]\nexperimental = true\n\n[tools]\nlua = "5.1"\n' >"$(local_config)"
  chmod 644 "$(local_config)"
  local head
  head=$(git -C "$state" rev-parse HEAD)
  run_tty i y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Wrote $(local_config)"
  [[ $(cat "$(local_config)") == $'# mine\n[settings]\nexperimental = true\ndisable_tools = ["go"]\n\n[tools]\nlua = "5.1"' ]] ||
    fail "config.local.toml: $(cat "$(local_config)")"
  [[ $(stat -f %Lp "$(local_config)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_config)")"
  [[ $(git -C "$state" rev-parse HEAD) == "$head" && -z $(git -C "$state" status --porcelain) ]] || fail "the state repo changed"
  assert_not_contains "$STUB_LOG" "mise -C $HOME install"
}

test_triage_mise_creates_config_local_toml_with_mode_0600() {
  missing_go
  run_tty i y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$(local_config)") == $'[settings]\ndisable_tools = ["go"]' ]] || fail "config.local.toml: $(cat "$(local_config)")"
  [[ $(stat -f %Lp "$(local_config)") == 600 ]] || fail "mode $(stat -f %Lp "$(local_config)")"
}

test_triage_mise_restores_a_missing_runtime() {
  missing_go
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "mise -C $HOME install"
  assert_not_contains "$STUB_LOG" "unuse"
}

# node, which config.local.toml requests at 22 over config.toml's 20, and
# which is not installed.
replaced() {
  runtimes dot_config/mise/config.toml $'[tools]\nnode = "20"\ngo = "1.23"\n'
  installed_tool go 1.23
  own_config $'# mine\n[tools]\nlua = "5.1"\nnode = "22" # local\n'
}

# Takes config.local.toml's content. It requests lua 5.1 in the tests of its
# other tools, so that mise keeps its [tools], which lua is installed for.
own_config() {
  printf '%s' "$1" >"$(local_config)"
  installed_tool lua 5.1
}

# node, which config.local.toml requests at 20 and 22 over config.toml's 18,
# with go, missing too, which the first s skips, so an install names what it
# installs.
several() {
  runtimes dot_config/mise/config.toml $'[tools]\nnode = "18"\ngo = "1.23"\n'
  own_config $'[tools]\nlua = "5.1"\nnode = ["20", "22"] # local\n'
}

assert_local() {
  [[ $(cat "$(local_config)") == "$1" ]] || fail "config.local.toml: $(cat "$(local_config)")"
}

# Takes what mise install was called with, a call a line, or nothing.
assert_installs() {
  local calls
  calls=$(sed -n "s|^mise -C $HOME install *||p" "$STUB_LOG")
  [[ $calls == "${1:-}" ]] || fail "mise install ran with: $calls"
  [[ -n ${1:-} ]] || assert_not_contains "$STUB_LOG" "mise -C $HOME install"
}

test_triage_mise_shows_the_requests_of_a_tool_config_local_toml_replaces() {
  replaced
  run_tty s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── mise ─" "node 22 not installed (asked on its own)" "── node ─" "  Current value                 not installed" \
    "  Saved for this machine only   22   (config.local.toml)" "  Saved in state                20   (config.toml)" \
    "Install 22, saved for this machine only  o" "Install 20, from state  r" \
    "Remove from state  m" "Ignore on this machine  i" "Skip for now  s"
  assert_not_contains "$out" "Decide each"
  assert_not_contains "$out" "replacing"
  assert_installs
}

test_triage_mise_ignores_a_tool_leaving_the_local_request() {
  replaced
  run_tty i y -- "$tool" resolve
  assert_status 0
  assert_local $'# mine\n[tools]\nlua = "5.1"\nnode = "22" # local\n\n[settings]\ndisable_tools = ["node"]'
  assert_installs
  assert_not_contains "$STUB_LOG" "unuse"
  run diff
  assert_status 0
}

test_triage_mise_removes_a_replaced_tool_on_all_macs_and_its_local_request_after_the_push() {
  replaced
  export_author
  local before
  before=$(remote_commits)
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$STUB_LOG" "chezmoi apply --force --recursive=false $(shared_config)"
  assert_installs
  [[ $(remote_commits) == $((before + 1)) ]] || fail "the remote has $(remote_commits) commits, expected $((before + 1))"
  [[ $(published_source) == $'[tools]\ngo = "1.23"' ]] || fail "the source: $(published_source)"
  assert_order "$out" "Commit this and push it" "Removing this machine's own values: mise" "Wrote $(local_config)"
  assert_local $'# mine\n[tools]\nlua = "5.1"'
}

test_triage_mise_leaves_the_local_request_when_the_push_fails() {
  replaced
  export_author
  printf '#!/bin/sh\nexit 1\n' >"$sandbox/state.git/hooks/pre-receive"
  chmod +x "$sandbox/state.git/hooks/pre-receive"
  run_tty m y y -- "$tool" resolve
  assert_status 1
  assert_contains "$out" "but not pushed"
  assert_local $'# mine\n[tools]\nlua = "5.1"\nnode = "22" # local'
}

test_triage_mise_offers_no_shared_request_for_a_tool_only_config_local_toml_requests() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23"\n'
  installed_tool go 1.23
  own_config $'[tools]\nlua = "5.1"\nnode = "22"\n'
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "  Saved for this machine only   22   (config.local.toml)" \
    "Install 22  o" "Remove from config.local.toml  l" "Skip for now  s"
  assert_not_contains "$out" "aved in state"
  assert_not_contains "$out" "from state"
  assert_local $'[tools]\nlua = "5.1"'
  assert_installs
}

test_triage_mise_asks_once_about_a_tool_with_several_versions() {
  several
  run_tty s o y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "In state, not on this machine (1)" "node 20 and 22 not installed (asked on its own)" "── node ─" \
    "  Current value                 not installed" \
    "  Saved for this machine only   20, 22   (config.local.toml)" "  Saved in state                18       (config.toml)" \
    "Install 20 and 22, saved for this machine only  o" "Decide each  e" "Install 18, from state, replacing 20 and 22  r" \
    "Remove from state  m" "Ignore on this machine  i" "Skip for now  s"
  assert_installs "node@20 node@22"
  assert_local $'[tools]\nlua = "5.1"\nnode = ["20", "22"] # local'
}

test_triage_mise_decides_each_version() {
  several
  run_tty s e l o y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "── 1 of 2 · node 20 ─" "Install 20  o" "Remove 20 from config.local.toml  l" "Skip for now  s" "── 2 of 2 · node 22 ─" "Install 22  o" \
    "── Ready to apply" "Install" "mise: node 22" "Remove what's saved for this machine only" "mise: node 20"
  assert_local $'[tools]\nlua = "5.1"\nnode = "22" # local'
  assert_installs "node@22"
}

test_triage_mise_removes_every_version_decided_each_installing_nothing() {
  several
  run_tty s e l l y -- "$tool" resolve
  assert_status 0
  assert_local $'[tools]\nlua = "5.1"'
  assert_installs
  run diff
  assert_contains "$out" "node 18"
}

test_triage_mise_installs_nothing_when_everything_is_skipped() {
  several
  run_tty s e s s -- "$tool" resolve
  assert_status 0
  assert_installs
}

test_triage_mise_follows_the_state_repo_in_place_of_several_versions() {
  several
  # Another of this Mac's own files, which would otherwise take over, and one
  # that config.toml wins over.
  printf '[tools]\nlua = "5.1"\nnode = "16"\n' >"$HOME/mise.toml"
  printf 'node 14\n' >"$HOME/.tool-versions"
  run_tty s r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Saved for this machine only   20, 22   (config.local.toml)" "Saved for this machine only   16       (mise.toml)" \
    "Saved in state                18       (config.toml)" "Install 18, from state, replacing 20, 22 and 16  r"
  assert_not_contains "$out" ".tool-versions"
  assert_order "$out" "Removing this machine's own values: mise" "Wrote $(local_config)" "mise install"
  assert_installs node
  assert_local $'[tools]\nlua = "5.1"'
  [[ $(cat "$HOME/mise.toml") == $'[tools]\nlua = "5.1"' ]] || fail "mise.toml: $(cat "$HOME/mise.toml")"
  [[ $(cat "$HOME/.tool-versions") == "node 14" ]] || fail ".tool-versions: $(cat "$HOME/.tool-versions")"
}

test_triage_mise_says_the_state_repos_version_is_installed() {
  several
  installed_tool node 18
  run_tty s r y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Update this machine to 18, from state, replacing 20 and 22  r" "── Ready to apply" "Update this machine from state" "mise: node"
}

test_triage_mise_removes_the_missing_one_of_several_versions() {
  several
  installed_tool node 22
  installed_tool go 1.23
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "node 20 not installed" "  Current value                 22" \
    "Install 20, saved for this machine only  o" "Remove 20 from config.local.toml  l" \
    "Install 18, from state, replacing 20 and 22  r" "Ignore on this machine, including 22  i" "Skip for now  s"
  assert_not_contains "$out" "Remove from"
  assert_not_contains "$out" "Decide each"
  assert_local $'[tools]\nlua = "5.1"\nnode = "22" # local'
  assert_installs
}

test_triage_mise_removes_one_version_of_a_list_in_the_state_repo() {
  runtimes dot_config/mise/config.toml $'[tools]\nnode = ["20", "22"]\n'
  installed_tool node 22
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Install 20  r" "Remove 20 from state  m" "Ignore on this machine, including 22  i"
  [[ $(published_source) == $'[tools]\nnode = "22"' ]] || fail "the source: $(published_source)"
  assert_installs
}

test_triage_mise_removes_a_version_from_this_macs_tool_versions() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23"\n'
  printf 'node 20 22\n' >"$HOME/.tool-versions"
  run_tty s e l o y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Saved for this machine only   20, 22   (.tool-versions)" "Remove 20 from .tool-versions  l"
  [[ $(cat "$HOME/.tool-versions") == "nodejs 22" ]] || fail ".tool-versions: $(cat "$HOME/.tool-versions")"
  assert_installs "node@22"
}

test_triage_mise_removes_a_version_from_the_state_repos_tool_versions() {
  runtimes dot_tool-versions $'node 20 22\n'
  rm "$(shared_config)"
  printf 'node 20 22\n' >"$HOME/.tool-versions"
  installed_tool node 22
  export STUB_CHEZMOI_SOURCES=.tool-versions$'\t'dot_tool-versions STUB_CHEZMOI_MANAGED=$'.tool-versions\n'
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_tool-versions) == "nodejs 22" ]] || fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_tool-versions)"
  [[ $(cat "$HOME/.tool-versions") == "nodejs 22" ]] || fail ".tool-versions: $(cat "$HOME/.tool-versions")"
}

# mise reads config.toml over ~/.tool-versions, whose request, which the
# question doesn't show, takes over once config.toml's is gone.
test_triage_mise_asks_about_the_request_in_effect_and_leaves_the_other() {
  runtimes dot_config/mise/config.toml $'[tools]\nlua = "5.1"\nnode = "18"\n'
  installed_tool lua 5.1
  printf 'node 20\nlua 5.1\n' >"$HOME/.tool-versions"
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Install 18  r" "Remove from state  m" "Ignore on this machine  i" "Skip for now  s"
  assert_not_contains "$out" "for this machine only"
  [[ $(published_source) == $'[tools]\nlua = "5.1"' ]] || fail "the source: $(published_source)"
  [[ $(cat "$HOME/.tool-versions") == $'node 20\nlua 5.1' ]] || fail ".tool-versions: $(cat "$HOME/.tool-versions")"
}

test_triage_mise_offers_only_to_install_or_ignore_what_mise_cannot_edit() {
  runtimes dot_config/mise/config.toml $'[tools]\nnode = "18"\n[settings]\nidiomatic_version_file_enable_tools = ["ruby"]\n'
  echo 3.4 >"$HOME/.ruby-version"
  export MISE_NODE_VERSION=20
  run_tty s s -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Saved for this machine only   20   (MISE_NODE_VERSION)" "Install 20  o" "Ignore on this machine  i" "Skip for now  s" \
    "Saved for this machine only   3.4   (.ruby-version)" "Install 3.4  o" "Ignore on this machine  i" "Skip for now  s"
  assert_not_contains "$out" "Remove"
  assert_not_contains "$out" "from state"
}

# The choice names one file, so it edits only that one.
test_triage_mise_leaves_this_macs_other_request_when_the_state_repo_has_none() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23"\n'
  installed_tool go 1.23
  own_config $'[tools]\nlua = "5.1"\nnode = "20"\n'
  printf '[tools]\nnode = "16"\n' >"$HOME/mise.toml"
  installed_tool node 16
  run_tty l y -- "$tool" resolve
  assert_status 0
  assert_order "$out" "Install 20  o" "Remove from config.local.toml  l" "Skip for now  s"
  assert_local $'[tools]\nlua = "5.1"'
  [[ $(cat "$HOME/mise.toml") == $'[tools]\nnode = "16"' ]] || fail "mise.toml: $(cat "$HOME/mise.toml")"
  run diff
  assert_status 0
}

# What chezmoi only creates is this Mac's own from then on.
test_triage_mise_counts_a_file_chezmoi_only_creates_as_this_macs() {
  several
  STUB_CHEZMOI_SOURCES+=$'\n.config/mise/config.local.toml\tdot_config/mise/create_config.local.toml'
  STUB_CHEZMOI_MANAGED+=$'.config/mise/config.local.toml\n'
  run_tty s s -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Saved for this machine only   20, 22   (config.local.toml)"
}

# mise trusts such a config only where it was told to, and the edited copy is in
# a directory of its own. A read-only deployed file is edited at its source.
test_triage_mise_removes_a_tool_from_a_config_with_hooks_deployed_read_only() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23"\nzig = "0.9"\n\n[hooks]\nenter = "true"\n'
  chmod 444 "$(shared_config)"
  export STUB_CHEZMOI_APPLY_COPIES=
  installed_tool zig 0.9
  export_author
  run_tty m y y -- "$tool" resolve
  assert_contains "$out" "Remove from state  m"
  [[ $(published_source) == $'[tools]\nzig = "0.9"\n\n[hooks]\nenter = "true"' ]] || fail "the source: $(published_source)"
}

test_triage_mise_leaves_a_projects_own_file() {
  several
  mkdir "$HOME/project"
  printf 'node 20\n' >"$HOME/project/.tool-versions"
  cd "$HOME/project" || fail "no project"
  run_tty s r y -- "$tool" resolve
  assert_status 0
  assert_local $'[tools]\nlua = "5.1"'
  [[ $(cat .tool-versions) == "node 20" ]] || fail ".tool-versions: $(cat .tool-versions)"
}

# A config the run writes, which mise's check could not see, has what it newly
# requests installed, though no mise item was decided.
test_triage_mise_installs_what_a_config_written_in_the_run_newly_requests() {
  runtimes dot_config/mise/config.toml $'[tools]\ngo = "1.23"\n'
  installed_tool go 1.23
  printf '[tools]\ngo = "1.23"\nzig = "0.9"\n' >"$(shared_source)"
  git -C "$state" commit -qam "zig" && git -C "$state" push -q 2>/dev/null
  export STUB_CHEZMOI_STATUS=' M .config/mise/config.toml'$'\n'
  run_tty r y -- "$tool" resolve
  assert_status 0
  assert_installs "zig@0.9"
}

# A state repo whose chezmoi source deploys mise's config to a folder
# MISE_CONFIG_DIR names, ~/.mise-elsewhere, requesting go, which is missing,
# and zig.
relocated_runtimes() {
  real_mise
  export MISE_CONFIG_DIR=$HOME/.mise-elsewhere
  local content=$'[tools]\ngo = "1.23"\nzig = "0.9"\n'
  make_state macelium.conf $'contract 1\n' .chezmoiroot $'home\n' home/dot_mise-elsewhere/config.toml "$content"
  mkdir -p "$MISE_CONFIG_DIR"
  printf '%s' "$content" >"$MISE_CONFIG_DIR/config.toml"
  export STUB_CHEZMOI_SOURCES=.mise-elsewhere/config.toml$'\t'dot_mise-elsewhere/config.toml \
    STUB_CHEZMOI_MANAGED=$'.mise-elsewhere\n.mise-elsewhere/config.toml\n' STUB_CHEZMOI_APPLY_COPIES=1
  installed_tool zig 0.9
}

test_triage_mise_ignores_a_tool_in_the_config_folder_mise_reports() {
  relocated_runtimes
  run_tty i y -- "$tool" resolve
  assert_status 0
  [[ $(cat "$MISE_CONFIG_DIR/config.local.toml") == $'[settings]\ndisable_tools = ["go"]' ]] ||
    fail "config.local.toml: $(cat "$MISE_CONFIG_DIR/config.local.toml" 2>&1)"
  [[ ! -e $HOME/.config/mise ]] || fail "it wrote under ~/.config/mise: $(ls -R "$HOME/.config/mise")"
  run diff
  assert_status 0
}

test_triage_mise_counts_the_relocated_config_chezmoi_deploys_as_the_state_repos() {
  relocated_runtimes
  export_author
  run_tty m y y -- "$tool" resolve
  assert_status 0
  assert_contains "$out" "Remove from state  m"
  [[ $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_mise-elsewhere/config.toml) == $'[tools]\nzig = "0.9"' ]] ||
    fail "the source: $(git --git-dir="$sandbox/state.git" show HEAD:home/dot_mise-elsewhere/config.toml)"
}
