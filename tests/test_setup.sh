# shellcheck shell=bash disable=SC2154,SC2034 # tests/lib.sh sets sandbox and state, and reads out, err and status
# macelium setup, run by the macelium-setup stub, which stubs its bootstrap,
# with the state repo's GitHub URL pointed at a local one.

# Takes setup's arguments. Runs it with no terminal, as run does.
run_setup() {
  out=$sandbox/out err=$sandbox/err
  macelium-setup "$@" >"$out" 2>"$err" </dev/null
  status=$?
}

# A state repo that https://github.com/example/state clones, and so do
# https://git.example.org/me/state and its SSH forms, and a gh that records
# its call and fails, so a test never signs in.
cloneable_state() {
  make_state macelium.conf $'contract 1\n'
  local form
  for form in https://github.com/example/state https://git.example.org/me/state \
    ssh://git@git.example.org/me/state git@git.example.org:me/state; do
    git config --global --add url."file://$sandbox/state.git".insteadOf "$form"
  done
  cat >"$sandbox/bin/gh" <<'STUB'
#!/bin/bash
echo "gh $*" >>"$STUB_LOG"
exit 1
STUB
  chmod +x "$sandbox/bin/gh"
}

test_setup_refuses_arguments_that_name_no_repo() {
  local args
  for args in "state" "example/state/extra" "example/" "example/state $sandbox/a $sandbox/b" \
    https://github.com/example/state/extra git@github.com:example https://git.example.org/ ftp://git.example.org/me/state; do
    # shellcheck disable=SC2086 # each case is its words
    run_setup $args
    assert_status 1
    assert_contains "$err" "Usage: macelium setup [<owner>/<repo>|<git URL>] [<path>]"
  done
  [[ ! -s $STUB_LOG ]] || fail "it ran: $(cat "$STUB_LOG")"
}

test_setup_needs_a_terminal() {
  run_setup
  assert_status 3
  assert_contains "$err" "macelium setup: needs a terminal for its prompts"
  run_setup example/state
  assert_status 3
  assert_contains "$err" "macelium setup: needs a terminal for its prompts"
  [[ ! -s $STUB_LOG ]] || fail "it ran: $(cat "$STUB_LOG")"
}

# The self-upgrade, after the banner.

test_setup_upgrades_itself_first_then_runs_again_with_its_arguments() {
  cloneable_state
  make_outdated_self_prefix
  run_tty u -- macelium-setup example/state "$sandbox/clone"
  assert_status 0
  assert_order "$out" "m a c e l i u m" "macelium 0.21.0 → 0.99.0 available." "Upgrade macelium, then proceed  u"
  assert_upgraded_and_execd "setup example/state $sandbox/clone"
  assert_not_contains "$STUB_LOG" "Setting up this Mac"
}

test_setup_goes_on_without_the_upgrade_or_stops() {
  cloneable_state
  make_outdated_self_prefix
  run_tty p n -- macelium-setup example/state "$sandbox/clone"
  assert_status 0
  assert_not_contains "$STUB_LOG" "brew upgrade"
  assert_contains "$STUB_LOG" "Setting up this Mac from $sandbox/clone"

  : >"$STUB_LOG"
  run_tty x -- macelium-setup example/state "$sandbox/clone2"
  assert_status 3
  assert_contains "$out" "No changes made."
  [[ ! -e $sandbox/clone2 ]] || fail "cloned"
}

test_setup_skips_the_upgrade_check_after_install_sh() {
  cloneable_state
  make_outdated_self_prefix
  export MACELIUM_SKIP_SELF_UPGRADE=1
  run_tty n -- macelium-setup example/state "$sandbox/clone"
  assert_status 0
  assert_not_contains "$STUB_LOG" "brew update"
  assert_not_contains "$out" "available."
}

test_setup_after_a_self_upgrade_asks_nothing_of_it() {
  cloneable_state
  make_outdated_self_prefix
  export MACELIUM_UPGRADED_FROM=0.0.1
  run_tty n -- macelium-setup example/state "$sandbox/clone"
  assert_status 0
  assert_contains "$out" "Upgraded macelium to "
  assert_not_contains "$out" "→ 0.99.0"
  assert_not_contains "$STUB_LOG" "brew outdated --json=v2 dbaggott/tap/macelium"
  assert_not_contains "$STUB_LOG" "upgraded macelium"
  assert_contains "$STUB_LOG" "Setting up this Mac from $sandbox/clone"
}

test_setup_refuses_a_foreign_chezmoi_setup_before_anything_else() {
  cloneable_state
  other_source
  chezmoi_config "$other"
  : >"$STUB_LOG"
  run_tty -- macelium-setup example/state "$sandbox/clone"
  assert_status 3
  assert_contains "$out" "macelium setup: this Mac has a chezmoi setup that is not macelium's"
  assert_contains "$out" "Run macelium setup again."
  [[ ! -e $sandbox/clone ]] || fail "it cloned"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

test_setup_refuses_a_path_holding_something_else_before_the_network() {
  cloneable_state
  mkdir -p "$sandbox/other"
  touch "$sandbox/other/file"
  : >"$STUB_LOG"
  run_tty -- macelium-setup example/state "$sandbox/other"
  assert_status 3
  assert_contains "$out" "$sandbox/other holds something other than a clone of example/state"
  assert_not_contains "$STUB_LOG" "gh "
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

test_setup_refuses_a_clone_of_another_repo() {
  cloneable_state
  git init -q "$sandbox/other"
  git -C "$sandbox/other" remote add origin https://github.com/example/other.git
  run_tty -- macelium-setup example/state "$sandbox/other"
  assert_status 3
  assert_contains "$out" "holds something other than a clone of example/state"
}

test_setup_clones_and_bootstraps_then_resumes() {
  cloneable_state
  run_tty -- macelium-setup example/state
  assert_status 0
  assert_contains "$out" "git can read example/state"
  ! grep -v '^gh auth status ' "$STUB_LOG" | grep -q '^gh ' || fail "it called gh beyond auth status: $(cat "$STUB_LOG")"
  [[ -f $HOME/.local/share/macelium/state/macelium.conf ]] || fail "not cloned to ~/.local/share/macelium/state"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/state tty=yes"

  : >"$STUB_LOG"
  run_tty -- macelium-setup example/state
  assert_status 0
  assert_contains "$out" "✔ Clone: $HOME/.local/share/macelium/state is already a clone of example/state"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/state tty=yes"
}

test_setup_takes_a_path_and_a_dot_git_name_and_exits_with_the_bootstrap_status() {
  cloneable_state
  export STUB_MACELIUM_STATUS=3
  run_tty -- macelium-setup example/state.git "$sandbox/elsewhere"
  assert_status 3
  assert_contains "$STUB_LOG" "Setting up this Mac from $sandbox/elsewhere tty=yes"
}

test_setup_accepts_owner_and_repo_and_https_ssh_and_scp_urls() {
  cloneable_state
  local arg n=0
  for arg in example/state https://github.com/example/state https://git.example.org/me/state \
    ssh://git@git.example.org/me/state git@git.example.org:me/state; do
    n=$((n + 1))
    : >"$STUB_LOG"
    run_tty -- macelium-setup "$arg" "$sandbox/clone-$n"
    assert_status 0
    [[ -f $sandbox/clone-$n/macelium.conf ]] || fail "$arg: not cloned"
    assert_contains "$STUB_LOG" "Setting up this Mac from $sandbox/clone-$n tty=yes"
  done
}

# Takes a remote URL and setup's first argument. Makes a clone with that
# remote, and runs setup on it.
run_setup_on_clone_of() {
  rm -rf "$sandbox/clone"
  git clone -q "$sandbox/state.git" "$sandbox/clone"
  git -C "$sandbox/clone" remote set-url origin "$1"
  run_tty -- macelium-setup "$2" "$sandbox/clone"
}

test_setup_takes_a_clone_naming_the_repo_in_another_form() {
  cloneable_state
  # GitHub names compare in any case, and git's URL rewrite does not.
  git config --global --add url."file://$sandbox/state.git".insteadOf https://github.com/Example/State
  local pair remote arg
  for pair in "https://github.com/example/state|git@github.com:Example/State.git" \
    "ssh://git@github.com/EXAMPLE/state/|example/state" \
    "https://git.example.org/me/state|git@git.example.org:me/state" \
    "git@git.example.org:me/state.git|https://git.example.org/me/state/" \
    "ssh://other@git.example.org:2222/me/state|https://git.example.org/me/state.git"; do
    remote=${pair%%|*} arg=${pair#*|}
    run_setup_on_clone_of "$remote" "$arg"
    assert_status 0
    assert_contains "$out" "✔ Clone: $sandbox/clone is already a clone of"
  done
}

test_setup_refuses_a_clone_naming_another_case_on_another_host() {
  cloneable_state
  run_setup_on_clone_of https://git.example.org/Me/State https://git.example.org/me/state
  assert_status 3
  assert_contains "$out" "$sandbox/clone holds something other than a clone of https://git.example.org/me/state"
}

test_setup_defaults_the_path_to_the_data_directory() {
  cloneable_state
  mkdir -p "$HOME/Developer" "$HOME/git"
  run_tty -- macelium-setup example/state
  assert_status 0
  assert_contains "$out" "Path: $HOME/.local/share/macelium/state"
  rm -rf "$HOME/.local/share/macelium/state"
  run_tty -- macelium-setup https://git.example.org/me/state.git ""
  assert_contains "$out" "Path: $HOME/.local/share/macelium/state"
  rm -rf "$HOME/.local/share/macelium/state"
  XDG_DATA_HOME=data run_tty -- macelium-setup example/state
  assert_contains "$out" "Path: $HOME/.local/share/macelium/state"
  rm -rf "$HOME/.local/share/macelium/state"
  export XDG_DATA_HOME=$sandbox/data
  run_tty -- macelium-setup example/state
  assert_contains "$out" "Path: $sandbox/data/macelium/state"
  [[ -f $sandbox/data/macelium/state/macelium.conf ]] || fail "not cloned"
}

test_setup_uses_a_clone_of_the_repo_found_away_from_the_default_path() {
  cloneable_state
  mkdir -p "$HOME/git"
  git clone -q https://github.com/example/state "$HOME/git/my-state"
  git init -q "$HOME/git/other"
  touch "$HOME/git/other/macelium.conf"
  run_tty -- macelium-setup example/state
  assert_status 0
  assert_contains "$out" "Path: $HOME/git/my-state"
  assert_contains "$out" "✔ Clone: $HOME/git/my-state is already a clone of example/state"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/git/my-state tty=yes"
  [[ ! -e $HOME/.local/share/macelium/state ]] || fail "it cloned a second copy"
}

test_setup_clones_to_the_default_path_past_a_clone_never_pushed() {
  cloneable_state
  macelium-setup --init "$HOME/state"
  git -C "$HOME/state" remote add origin https://github.com/example/state
  run_tty -- macelium-setup example/state
  assert_status 0
  assert_contains "$out" "==> Cloning example/state to $HOME/.local/share/macelium/state"
}

test_setup_from_another_host_says_how_it_signs_in_and_never_calls_gh() {
  cloneable_state
  run_tty -- macelium-setup https://git.example.org/me/state "$sandbox/clone"
  assert_status 0
  assert_order "$out" "git.example.org sign-in: needs a personal access token or a registered SSH key" \
    "==> Cloning https://git.example.org/me/state to $sandbox/clone"
  assert_not_contains "$STUB_LOG" "gh "
}

test_setup_signs_in_before_the_clone_when_github_refuses_an_anonymous_read() {
  cloneable_state
  git config --global url."file://$sandbox/missing.git".insteadOf https://github.com/example/private
  run_tty -- macelium-setup example/private "$sandbox/clone"
  assert_status 3
  assert_contains "$out" "==> Signing in to GitHub"
  assert_contains "$STUB_LOG" "gh auth login"
  assert_contains "$out" "stopped: git can't read example/private without a GitHub sign-in"
  assert_not_contains "$out" "==> Cloning"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

# A token in the state repo's URL.

# Checks that neither what the run printed nor what macelium keeps on this Mac
# holds the token.
assert_token_not_shown() {
  assert_not_contains "$out" tok123
  local held
  held=$(grep -rl tok123 "$HOME/Library/Logs" "$HOME/.local/state" 2>/dev/null)
  [[ -z $held ]] || fail "the token is in $held"
}

test_setup_never_shows_a_token_in_the_url_and_gives_it_to_git() {
  cloneable_state
  local url=https://me:tok123@git.example.org/me/state
  git config --global --add url."file://$sandbox/state.git".insteadOf "$url"
  run_tty -- macelium-setup "$url" "$sandbox/clone"
  assert_status 0
  assert_contains "$out" "==> Cloning https://git.example.org/me/state to $sandbox/clone"
  assert_token_not_shown
  [[ $(git -C "$sandbox/clone" config remote.origin.url) == "$url" ]] || fail "git did not get the URL as typed"

  run_tty -- macelium-setup "$url" "$sandbox/clone"
  assert_status 0
  assert_contains "$out" "is already a clone of https://git.example.org/me/state"
  assert_token_not_shown

  chezmoi_config "$sandbox/clone"
  run_tty '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "This Mac is already set up from $sandbox/clone (https://git.example.org/me/state)."
  assert_token_not_shown
}

test_setup_never_shows_a_token_in_the_url_of_a_clone_it_finds() {
  cloneable_state
  git clone -q "$sandbox/state.git" "$HOME/git/state"
  git -C "$HOME/git/state" remote set-url origin https://tok123@git.example.org/me/state
  run_tty '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found your state repo at $HOME/git/state (https://git.example.org/me/state)."
  assert_token_not_shown
}

test_setup_never_shows_a_token_in_the_url_when_it_fails() {
  cloneable_state
  local url=https://me:tok123@git.example.org/me/gone
  git config --global url."file://$sandbox/gone.git".insteadOf "$url"
  run_tty -- macelium-setup "$url" "$sandbox/clone"
  assert_status 3
  assert_contains "$out" "stopped: git clone https://git.example.org/me/gone failed"
  assert_token_not_shown

  run_setup http://me:tok123@git.example.org/me/state
  assert_status 1
  assert_contains "$err" "the state repo given is neither <owner>/<repo> nor a git URL"
  assert_not_contains "$err" tok123

  run_setup me/state "$sandbox/clone" "$url"
  assert_status 1
  assert_contains "$err" "unexpected argument 'https://git.example.org/me/gone'"
}

# The no-argument form.

# A Mac for the no-argument form, on top of cloneable_state's. GitHub's
# repos are bare repos under $sandbox/github, <owner>/<repo>.git, which git
# reads at their GitHub URL without a sign-in when github_repo makes them
# public, and after gh auth setup-git otherwise; any other GitHub URL reads
# nothing. gh is signed out until auth login, which signs in as the next of
# the logins $STUB_GH_LOGIN lists, the last again once they run out, and
# fails when it is unset; sign_in_as signs it in before a run. Its repo create
# refuses --private when $STUB_GH_PRIVATE_REFUSED is set; its repo view
# fails as on a network error when $STUB_GH_VIEW_FAILS is. Its api answers
# as tests/stubs/gh's does, from $STUB_GH_API_DIR. git's config
# and chezmoi's data name Ann Lee <ann@example.com>, who authors the first commit.
guided_mac() {
  cloneable_state
  mkdir -p "$sandbox/github"
  git config --global url."file://$sandbox/nowhere/".insteadOf https://github.com/
  cat >"$sandbox/bin/gh" <<'STUB'
#!/bin/bash
echo "gh $*" >>"$STUB_LOG"
root=$(dirname "$STUB_LOG")/github signed=$STUB_LOG.signed-in
# Takes <owner>/<repo>, and has git read its bare repo at its GitHub URL.
expose() {
  git config --global url."file://$root/$1.git".insteadOf "https://github.com/$1"
}
case "$1 ${2:-}" in
  "auth status") [[ -e $signed ]] ;;
  "auth login")
    [[ -n ${STUB_GH_LOGIN:-} ]] || exit 1
    n=$(($(cat "$STUB_LOG.logins" 2>/dev/null || echo 0) + 1))
    echo "$n" >"$STUB_LOG.logins"
    read -ra logins <<<"$STUB_GH_LOGIN"
    ((n <= ${#logins[@]})) || n=${#logins[@]}
    printf '%s\n' "${logins[n - 1]}" >"$signed"
    ;;
  "auth setup-git")
    for repo in "$root"/*/*.git; do
      [[ -e $repo ]] || continue
      repo=${repo#"$root"/}
      expose "${repo%.git}"
    done
    ;;
  "repo view")
    # gh repo view github.com/<owner>/<repo> --json isEmpty,visibility
    [[ -e $signed ]] || exit 1
    [[ -z ${STUB_GH_VIEW_FAILS:-} ]] || { echo "HTTP 502: Bad Gateway" >&2; exit 1; }
    repo=${3#github.com/}
    if [[ ! -d $root/$repo.git ]]; then
      echo "GraphQL: Could not resolve to a Repository with the name '$repo'. (repository)" >&2
      exit 1
    fi
    empty=true visibility=PRIVATE
    [[ -z $(git -C "$root/$repo.git" for-each-ref) ]] || empty=false
    [[ ! -e $root/$repo.public ]] || visibility=PUBLIC
    echo "{\"isEmpty\":$empty,\"visibility\":\"$visibility\"}"
    ;;
  "repo create")
    # gh repo create <name> --private|--public
    if [[ $4 == --private && -n ${STUB_GH_PRIVATE_REFUSED:-} ]]; then
      echo "GraphQL: private repositories are not available on this plan" >&2
      exit 1
    fi
    git init -q --bare "$root/$3.git"
    [[ $4 != --public ]] || touch "$root/$3.public"
    expose "$3"
    ;;
  "api --hostname")
    [[ -e $signed ]] || exit 4
    [[ $4 != user ]] || { cat "$signed"; exit; }
    [[ -n ${STUB_GH_API_DIR:-} ]] || exit 4
    path=${4%%\?*}
    file=$STUB_GH_API_DIR/${path//\//_}.json
    [[ -f $file ]] || { echo "gh: Not Found (HTTP 404)" >&2; exit 1; }
    cat "$file"
    ;;
  *) exit 1 ;;
esac
STUB
  chmod +x "$sandbox/bin/gh"
  unset STUB_GH_LOGIN STUB_GH_PRIVATE_REFUSED STUB_GH_VIEW_FAILS STUB_GH_API_DIR
  export STUB_CHEZMOI_DATA='{"name": "Ann Lee", "email": "ann@example.com"}'
  git config --global user.name 'Ann Lee'
  git config --global user.email ann@example.com
}

# Takes a login, and has gh signed in as it, as before setup runs.
sign_in_as() {
  printf '%s\n' "$1" >"$STUB_LOG.signed-in"
}

# Takes <owner>/<repo>, then public or private, then empty, for a repo with
# no refs, or nothing, for a copy of the state repo. Makes it on the GitHub
# guided_mac fakes.
github_repo() {
  local bare=$sandbox/github/$1.git
  mkdir -p "$(dirname "$bare")"
  if [[ ${3:-} == empty ]]; then
    git init -q --bare "$bare"
  else
    git clone -q --bare "$sandbox/state.git" "$bare"
  fi
  if [[ $2 == public ]]; then
    touch "$sandbox/github/$1.public"
    git config --global url."file://$bare".insteadOf "https://github.com/$1"
  fi
}

# Takes <owner>/<repo>, a private repo on the GitHub guided_mac fakes, and
# has git no longer read it, as on a fresh run, before gh auth setup-git.
forget_private_repo() {
  git config --global --remove-section url."file://$sandbox/github/$1.git"
}

# Takes a path, and writes a new state repo there with it committed, as a run
# whose push failed leaves it.
committed_state() {
  macelium-setup --init "$1"
  git -C "$1" add -A
  git -C "$1" -c user.name=init -c user.email=init@example.com commit -q -m init
}

# Takes a bare repo, and fails the test unless it has a ref.
assert_pushed() {
  [[ -n $(git -C "$1" for-each-ref) ]] || fail "nothing pushed to $1"
}

# Takes a checkout, and fails the test unless its branch has an upstream.
assert_upstream() {
  git -C "$1" rev-parse --abbrev-ref '@{upstream}' >/dev/null 2>&1 || fail "$1's branch has no upstream"
}

test_setup_guided_finds_a_public_github_repo_with_no_sign_in() {
  guided_mac
  github_repo me/macelium-state public
  run_tty '' me '' '' -- macelium-setup
  assert_status 0
  # The terminal shows each prompt on the line its answer's echo ends, so the
  # prompts are checked for, not their order.
  assert_order "$out" "Welcome to Macelium!  You will now be guided through the setup." \
    "What source control provider do you use?" "GitHub" "Another git provider"
  assert_contains "$out" "GitHub username (empty if you do not have an account yet):"
  assert_contains "$out" "Found https://github.com/me/macelium-state."
  assert_contains "$out" "Set up this Mac from it?"
  assert_contains "$out" "Where do you want to clone the state repo? [$HOME/.local/share/macelium/macelium-state]:"
  assert_order "$out" "==> Cloning me/macelium-state to $HOME/.local/share/macelium/macelium-state" \
    "==> Setting up this Mac from $HOME/.local/share/macelium/macelium-state"
  [[ -f $HOME/.local/share/macelium/macelium-state/macelium.conf ]] || fail "not cloned"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_not_contains "$STUB_LOG" "gh auth login"
  assert_not_contains "$STUB_LOG" "gh repo"
}

test_setup_guided_asks_for_another_repo_when_the_found_one_is_declined() {
  guided_mac
  github_repo me/macelium-state public
  github_repo me/dotfiles public
  run_tty '' me n me/dotfiles '' n -- macelium-setup
  assert_status 0
  assert_contains "$out" "Your state repo, as <owner>/<repo> on GitHub or a git URL:"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/dotfiles tty=yes"
}

test_setup_guided_finds_a_private_github_repo_after_the_sign_in() {
  guided_mac
  export STUB_GH_LOGIN=me
  github_repo me/macelium-state private
  run_tty '' me '' '' -- macelium-setup
  assert_status 0
  assert_order "$STUB_LOG" "gh auth login" "gh auth setup-git" "gh api --hostname github.com user" "gh repo view github.com/me/macelium-state" \
    "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_order "$out" "No public me/macelium-state found; signing in to look for a private one." \
    "✔ Signed in to GitHub as me" "Found https://github.com/me/macelium-state. Set up this Mac from it?"
  assert_not_contains "$out" "so you can push changes from this machine"
  [[ -f $HOME/.local/share/macelium/macelium-state/macelium.conf ]] || fail "not cloned"
}

test_setup_guided_has_an_account_created_with_no_username() {
  guided_mac
  export STUB_GH_LOGIN=me
  github_repo me/macelium-state private
  run_tty '' '' '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "You'll need a GitHub account. Opening https://github.com/signup in your browser." \
    "Create the account there, then come back and press Enter to sign in" "✔ Signed in to GitHub as me"
  assert_order "$STUB_LOG" "open https://github.com/signup" "gh auth login" "gh api --hostname github.com user"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
}

test_setup_guided_takes_another_name_when_none_is_found() {
  guided_mac
  export STUB_GH_LOGIN=me
  github_repo me/dotfiles private
  run_tty '' me "$down" me/dotfiles '' -- macelium-setup
  assert_status 0
  assert_order "$out" \
    "No macelium-state repo found for me. Is this your first time, or is your repo named something else?" \
    "First time: create me/macelium-state" "Something else: give its name or URL"
  assert_contains "$out" "Where do you want to clone the state repo? [$HOME/.local/share/macelium/dotfiles]:"
  [[ -f $HOME/.local/share/macelium/dotfiles/macelium.conf ]] || fail "not cloned"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/dotfiles tty=yes"
}

test_setup_guided_creates_a_private_github_repo_the_first_time_then_resumes_at_the_bootstrap() {
  guided_mac
  export STUB_GH_LOGIN=me
  run_tty '' me '' '' '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "Who can read the new repo?" "Only you (private)" "Anyone (public), not recommended: it reveals your Mac's configuration"
  assert_order "$STUB_LOG" "gh repo create me/macelium-state --private" \
    "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_pushed "$sandbox/github/me/macelium-state.git"
  assert_upstream "$HOME/.local/share/macelium/macelium-state"
  [[ ! -e $sandbox/github/me/macelium-state.public ]] || fail "created public"

  # The second run finds the clone, and sets this Mac up from it with no
  # question about where the repo is.
  forget_private_repo me/macelium-state
  : >"$STUB_LOG"
  run_tty '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found your state repo at $HOME/.local/share/macelium/macelium-state (https://github.com/me/macelium-state). Set up this Mac from it?"
  assert_not_contains "$out" "What source control provider do you use?"
  assert_not_contains "$out" "Git name"
  ! grep -v '^gh auth status ' "$STUB_LOG" | grep -q '^gh ' || fail "it called gh beyond auth status: $(cat "$STUB_LOG")"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
}

test_setup_guided_creates_a_public_github_repo() {
  guided_mac
  export STUB_GH_LOGIN=me
  run_tty '' me '' '' "$down" '' '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "✔ Created me/macelium-state."
  assert_order "$STUB_LOG" "gh repo create me/macelium-state --public" \
    "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  [[ -e $sandbox/github/me/macelium-state.public ]] || fail "not created public"
}

test_setup_guided_offers_public_when_github_refuses_a_private_repo() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_GH_PRIVATE_REFUSED=1
  run_tty '' me '' '' '' '' '' y -- macelium-setup
  assert_status 0
  assert_order "$out" "GraphQL: private repositories are not available on this plan" \
    "GitHub did not create a private repo, for the reason above. Create a public one? Not recommended: it reveals your Mac's configuration."
  assert_order "$STUB_LOG" "gh repo create me/macelium-state --private" "gh repo create me/macelium-state --public" \
    "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_pushed "$sandbox/github/me/macelium-state.git"
}

test_setup_guided_stops_when_public_is_declined_after_github_refuses_private() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_GH_PRIVATE_REFUSED=1
  run_tty '' me '' '' '' '' '' "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: gh repo create me/macelium-state failed"
  assert_not_contains "$STUB_LOG" "--public"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

# The repo setup creates is born blocked, as an org's ruleset can make it:
# setup stops after creating it and before pushing, and once the repo is
# fixed, the next run pushes.
test_setup_guided_stops_when_the_repo_it_creates_is_born_blocked_then_resumes_at_the_push() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_GH_API_DIR=$sandbox/gh-api
  mkdir -p "$STUB_GH_API_DIR"
  printf '%s' '{"archived": false, "permissions": {"admin": true, "push": true}}' >"$STUB_GH_API_DIR/repos_me_macelium-state.json"
  printf '%s' '[{"type": "creation", "ruleset_id": 7}]' >"$STUB_GH_API_DIR/repos_me_macelium-state_rules_branches_main.json"
  printf '%s' '{"id": 7, "name": "org rules", "current_user_can_bypass": "never"}' >"$STUB_GH_API_DIR/repos_me_macelium-state_rulesets_7.json"
  run_tty '' me '' '' '' '' '' -- macelium-setup
  assert_status 3
  assert_order "$out" \
    "stopped: github.com/me/macelium-state won't accept macelium's pushes to main" \
    "  • main doesn't exist yet, and creating it is restricted (ruleset \"org rules\")." \
    "    Fix: in Settings → Rules → Rulesets, edit \"org rules\" and remove that rule, or add yourself to its bypass list." \
    "The repo was created but nothing was pushed. Fix the repo, then run macelium setup again."
  assert_order "$STUB_LOG" "gh repo create me/macelium-state --private" "gh api --hostname github.com repos/me/macelium-state"
  [[ -z $(git -C "$sandbox/github/me/macelium-state.git" for-each-ref) ]] || fail "it pushed"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"

  rm -r "$STUB_GH_API_DIR"
  forget_private_repo me/macelium-state
  : >"$STUB_LOG"
  run_tty '' '' '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found a state repo not pushed yet at $HOME/.local/share/macelium/macelium-state."
  assert_not_contains "$out" "Where do you want to keep the new state repo?"
  assert_contains "$out" "✔ $HOME/.local/share/macelium/macelium-state already holds the new state repo"
  assert_order "$out" "==> Pushing $HOME/.local/share/macelium/macelium-state to me/macelium-state" "✔ me/macelium-state is ready." "Next, choose what goes in it."
  assert_not_contains "$out" "Git name"
  assert_not_contains "$STUB_LOG" "gh repo create"
  assert_pushed "$sandbox/github/me/macelium-state.git"
  assert_upstream "$HOME/.local/share/macelium/macelium-state"
}

test_setup_guided_resumes_at_the_create_when_the_checkout_is_written() {
  guided_mac
  export STUB_GH_LOGIN=me
  mkdir -p "$HOME/git"
  macelium-setup --init "$HOME/git/state"
  : >"$STUB_LOG"
  run_tty '' me '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "Found a state repo not pushed yet at $HOME/git/state." \
    "What source control provider do you use?"
  assert_not_contains "$out" "Where do you want to keep the new state repo?"
  assert_contains "$out" "✔ $HOME/git/state already holds the new state repo"
  assert_not_contains "$out" "Git name"
  assert_order "$STUB_LOG" "gh repo create me/macelium-state --private" \
    "Setting up this Mac from $HOME/git/state tty=yes"
}

test_setup_guided_asks_the_path_when_the_checkout_never_pushed_names_another_repo() {
  guided_mac
  export STUB_GH_LOGIN=me
  committed_state "$HOME/git/old"
  git -C "$HOME/git/old" remote add origin https://github.com/me/old-state
  : >"$STUB_LOG"
  run_tty '' me '' '' '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "Found a state repo not pushed yet at $HOME/git/old." \
    "$HOME/git/old's remote names another repo than me/macelium-state, so it is not the new state repo." \
    "Where do you want to keep the new state repo? [$HOME/.local/share/macelium/macelium-state]:"
  assert_order "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
}

test_setup_guided_resumes_at_the_create_when_init_has_run() {
  guided_mac
  export STUB_GH_LOGIN=me
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  : >"$STUB_LOG"
  run_tty '' me '' '' '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "✔ $HOME/.local/share/macelium/macelium-state already holds the new state repo"
  assert_not_contains "$out" "Git name"
  assert_order "$STUB_LOG" "gh repo create me/macelium-state --private" \
    "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
}

test_setup_guided_stops_at_an_empty_repo_that_refuses_pushes() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_GH_API_DIR=$sandbox/gh-api
  github_repo me/macelium-state private empty
  mkdir -p "$STUB_GH_API_DIR"
  printf '%s' '{"archived": true, "permissions": {"admin": true, "push": true}}' >"$STUB_GH_API_DIR/repos_me_macelium-state.json"
  run_tty '' me '' '' -- macelium-setup
  assert_status 3
  assert_order "$out" \
    "stopped: github.com/me/macelium-state won't accept macelium's pushes to main" \
    "  • The repo is archived." "    Fix: unarchive it in Settings → General." \
    "Nothing was pushed. Fix the repo, then run macelium setup again."
  assert_not_contains "$out" "Git name"
  [[ ! -e $HOME/.local/share/macelium/macelium-state ]] || fail "it wrote $HOME/.local/share/macelium/macelium-state"
}

test_setup_guided_pushes_into_an_empty_github_repo() {
  guided_mac
  export STUB_GH_LOGIN=me
  github_repo me/macelium-state private empty
  run_tty '' me '' '' '' '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found https://github.com/me/macelium-state, with nothing in it yet. Use it as your state repo?"
  assert_not_contains "$out" "Who can read the new repo?"
  assert_order "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_not_contains "$STUB_LOG" "gh repo create"
  [[ $(git -C "$HOME/.local/share/macelium/macelium-state" config --get remote.origin.url) == https://github.com/me/macelium-state ]] ||
    fail "origin: $(git -C "$HOME/.local/share/macelium/macelium-state" config --get remote.origin.url)"
  assert_pushed "$sandbox/github/me/macelium-state.git"
}

test_setup_guided_confirms_an_empty_public_github_repo_before_using_it() {
  guided_mac
  export STUB_GH_LOGIN=me
  github_repo me/macelium-state public empty
  run_tty '' me '' '' '' '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found https://github.com/me/macelium-state, with nothing in it yet."
  assert_contains "$out" "Use it as your state repo?"
  assert_contains "$out" "me/macelium-state is public: anyone can read it, and it reveals your Mac's configuration."
  assert_order "$STUB_LOG" "gh auth login" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_not_contains "$STUB_LOG" "gh repo create"
  assert_pushed "$sandbox/github/me/macelium-state.git"
}

test_setup_guided_stops_when_gh_cannot_say_whether_the_repo_exists() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_GH_VIEW_FAILS=1
  run_tty '' me "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_order "$out" "HTTP 502: Bad Gateway" "stopped: gh repo view github.com/me/macelium-state failed"
  assert_not_contains "$out" "No macelium-state repo found"
  assert_not_contains "$out" "Git name"
}

test_setup_guided_refuses_to_create_for_a_path_whose_remote_names_a_missing_repo() {
  guided_mac
  export STUB_GH_LOGIN=me
  committed_state "$HOME/.local/share/macelium/macelium-state"
  git -C "$HOME/.local/share/macelium/macelium-state" remote add origin https://github.com/me/macelium-state
  : >"$STUB_LOG"
  run_tty '' me '' "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: $HOME/.local/share/macelium/macelium-state's remote names me/macelium-state, which GitHub does not have"
  assert_not_contains "$STUB_LOG" "gh repo create"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

test_setup_guided_starts_in_a_clone_of_the_empty_repo_unless_it_holds_something() {
  guided_mac
  git init -q --bare "$sandbox/empty.git"
  git config --global url."file://$sandbox/empty.git".insteadOf https://git.example.org/me/empty
  git clone -q https://git.example.org/me/empty "$HOME/.local/share/macelium/empty" 2>/dev/null
  touch "$HOME/.local/share/macelium/empty/file"
  run_tty "$down" https://git.example.org/me/empty '' -- macelium-setup
  assert_status 3
  assert_contains "$out" "macelium setup: $HOME/.local/share/macelium/empty holds something other than a new state repo for https://git.example.org/me/empty"
  assert_not_contains "$out" "Git name"
  assert_not_contains "$out" "==> Pushing"
  rm "$HOME/.local/share/macelium/empty/file"
  run_tty "$down" https://git.example.org/me/empty '' '' '' -- macelium-setup
  assert_status 0
  assert_pushed "$sandbox/empty.git"
}

test_setup_guided_refuses_a_path_holding_something_else_before_writing() {
  guided_mac
  export STUB_GH_LOGIN=me
  mkdir -p "$HOME/.local/share/macelium/macelium-state"
  touch "$HOME/.local/share/macelium/macelium-state/file"
  run_tty '' me '' '' -- macelium-setup
  assert_status 3
  assert_contains "$out" "macelium setup: $HOME/.local/share/macelium/macelium-state holds something other than a new state repo for me/macelium-state: run macelium setup again and answer another path"
  assert_not_contains "$out" "Git name"
  assert_not_contains "$STUB_LOG" "gh repo create"
}

test_setup_guided_clones_from_another_host_to_the_path_given() {
  guided_mac
  # shellcheck disable=SC2088 # the answer's ~, for setup to expand
  run_tty "$down" https://git.example.org/me/state '~/elsewhere/state' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "The state repo's git URL:" "git.example.org sign-in: needs a personal access token or a registered SSH key"
  assert_contains "$out" "Where do you want to clone the state repo? [$HOME/.local/share/macelium/state]:"
  assert_contains "$out" "The path $HOME/elsewhere does not exist, should I create it?"
  assert_contains "$out" "==> Cloning https://git.example.org/me/state to $HOME/elsewhere/state"
  [[ $(grep -c 'sign-in: needs' "$out") == 1 ]] || fail "the sign-in line is not printed once"
  [[ -f $HOME/elsewhere/state/macelium.conf ]] || fail "not cloned"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/elsewhere/state tty=yes"
  assert_not_contains "$STUB_LOG" "gh "
}

test_setup_guided_says_nothing_of_https_for_an_ssh_url_git_cannot_read() {
  guided_mac
  git config --global url."file://$sandbox/missing.git".insteadOf git@git.example.org:me/missing
  run_tty "$down" git@git.example.org:me/missing "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: git can't read git@git.example.org:me/missing."
  assert_not_contains "$out" "HTTPS"
}

test_setup_guided_stops_at_another_host_git_cannot_read() {
  guided_mac
  git config --global url."file://$sandbox/missing.git".insteadOf https://git.example.org/me/missing
  run_tty "$down" https://git.example.org/me/missing "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: git can't read https://git.example.org/me/missing. git.example.org sign-in: needs a personal access token or a registered SSH key"
  assert_not_contains "$out" "Where do you want to clone the state repo?"
  assert_not_contains "$out" "Git name"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

test_setup_guided_pushes_into_an_empty_repo_on_another_host_at_an_empty_path() {
  guided_mac
  git init -q --bare "$sandbox/empty.git"
  git config --global url."file://$sandbox/empty.git".insteadOf https://git.example.org/me/empty
  mkdir -p "$HOME/.local/share/macelium/empty"
  run_tty "$down" https://git.example.org/me/empty '' '' '' -- macelium-setup
  assert_status 0
  assert_not_contains "$out" "Who can read the new repo?"
  assert_order "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/empty tty=yes"
  [[ $(git -C "$HOME/.local/share/macelium/empty" config --get remote.origin.url) == https://git.example.org/me/empty ]] ||
    fail "origin: $(git -C "$HOME/.local/share/macelium/empty" config --get remote.origin.url)"
  assert_pushed "$sandbox/empty.git"
  assert_upstream "$HOME/.local/share/macelium/empty"
  assert_not_contains "$STUB_LOG" "gh "
}

test_setup_guided_resumes_at_the_push_on_another_host() {
  guided_mac
  git init -q --bare "$sandbox/empty.git"
  git config --global url."file://$sandbox/empty.git".insteadOf https://git.example.org/me/empty
  committed_state "$HOME/empty"
  git -C "$HOME/empty" remote add origin https://git.example.org/me/empty
  : >"$STUB_LOG"
  run_tty "$down" https://git.example.org/me/empty '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found a state repo not pushed yet at $HOME/empty."
  assert_not_contains "$out" "Git name"
  assert_order "$out" "==> Committing $HOME/empty" "==> Pushing $HOME/empty to https://git.example.org/me/empty" "✔ https://git.example.org/me/empty is ready." "Next, choose what goes in it."
  assert_pushed "$sandbox/empty.git"
  [[ $(git -C "$HOME/empty" rev-list --count HEAD) == 1 ]] || fail "the commit was not amended"
}

# Takes the answers before an end-of-file, and what a test of that prompt
# needs set up first. Fails the test unless setup stops, exit 1, with
# nothing created.
assert_stops_at_end_of_file() {
  rm -f "$STUB_LOG.signed-in"
  run_tty "$@" "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: no answer"
  assert_not_contains "$out" "Git name"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
  assert_not_contains "$STUB_LOG" "gh repo create"
  [[ ! -e $HOME/.local/share/macelium/macelium-state && ! -e $HOME/.local/share/macelium/state ]] || fail "it wrote the path"
}

test_setup_guided_stops_at_end_of_file_on_the_host_username_url_and_path() {
  guided_mac
  assert_stops_at_end_of_file
  assert_stops_at_end_of_file ''
  assert_stops_at_end_of_file 2
  github_repo me/macelium-state public
  assert_stops_at_end_of_file '' me
  assert_stops_at_end_of_file '' me ''
}

test_setup_guided_stops_at_end_of_file_on_the_first_time_question_another_name_and_visibility() {
  guided_mac
  export STUB_GH_LOGIN=me
  assert_stops_at_end_of_file '' me
  assert_stops_at_end_of_file '' me 2
  assert_stops_at_end_of_file '' me 1
  assert_stops_at_end_of_file '' me 1 ''
}

# Who it signs in as.

test_setup_guided_confirms_the_account_gh_is_signed_in_as() {
  guided_mac
  sign_in_as me
  github_repo me/macelium-state private
  run_tty '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "gh is signed in to GitHub as me. Continue as me?" "Yes" "No, sign in to another account" \
    "✔ Signed in to GitHub as me" "Found https://github.com/me/macelium-state."
  assert_not_contains "$out" "GitHub username"
  assert_not_contains "$STUB_LOG" "gh auth login"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
}

test_setup_guided_signs_in_to_another_account_when_the_signed_in_one_is_declined() {
  guided_mac
  sign_in_as me
  export STUB_GH_LOGIN=bob
  github_repo bob/macelium-state private
  run_tty '' "$down" '' -- macelium-setup
  assert_status 0
  assert_order "$out" "Continue as me?" "==> Signing in to GitHub" "✔ Signed in to GitHub as bob"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_contains "$STUB_LOG" "gh repo view github.com/bob/macelium-state"
}

test_setup_guided_signs_in_as_the_username_given_when_gh_signs_in_as_another() {
  guided_mac
  export STUB_GH_LOGIN="me bob"
  github_repo bob/macelium-state private
  run_tty '' bob '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "✔ Signed in to GitHub as me" "gh is signed in as me, not bob." "Sign in as bob" "Continue as me" \
    "==> Signing in to GitHub as bob" "✔ Signed in to GitHub as bob"
  assert_contains "$STUB_LOG" "gh repo view github.com/bob/macelium-state"
}

test_setup_guided_goes_on_as_the_signed_in_account_when_asked_to() {
  guided_mac
  export STUB_GH_LOGIN=me
  github_repo me/macelium-state private
  run_tty '' bob "$down" '' '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "gh is signed in as me, not bob."
  assert_contains "$STUB_LOG" "gh repo view github.com/me/macelium-state"
  [[ $(grep -c 'gh auth login' "$STUB_LOG") == 1 ]] || fail "it signed in again"
}

test_setup_guided_stops_when_the_second_sign_in_is_not_the_username_given() {
  guided_mac
  export STUB_GH_LOGIN=me
  run_tty '' bob 1 "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: signed in as me, not bob"
  assert_not_contains "$out" "Git name"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

# A state repo already on this Mac.

# Takes the path of a clone, under ~, of the repo github_repo makes as
# me/macelium-state.
clone_state() {
  mkdir -p "$(dirname "$1")"
  git clone -q "$sandbox/github/me/macelium-state.git" "$1"
  git -C "$1" remote set-url origin https://github.com/me/macelium-state
}

test_setup_guided_offers_a_clone_found_under_a_code_directory_before_any_question() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/git/my-state"
  run_tty '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found your state repo at $HOME/git/my-state (https://github.com/me/macelium-state). Set up this Mac from it?"
  assert_not_contains "$out" "What source control provider do you use?"
  assert_not_contains "$out" "==> Clon"
  assert_contains "$out" "==> Setting up this Mac from $HOME/git/my-state"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/git/my-state tty=yes"
  ! grep -v '^gh auth status ' "$STUB_LOG" | grep -q '^gh ' || fail "it called gh beyond auth status: $(cat "$STUB_LOG")"
  [[ ! -e $HOME/.local/share/macelium/macelium-state ]] || fail "it cloned a second copy"
}

test_setup_guided_offers_the_clone_it_runs_in_first() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/git/a-state"
  clone_state "$sandbox/elsewhere/state"
  mkdir -p "$sandbox/elsewhere/state/sub"
  # The terminal is wide enough for the sandbox's paths, which would
  # otherwise wrap.
  # shellcheck disable=SC2016 # the script's $1 is bash's
  run_tty --after "↑↓ move" "$down" n -- /bin/bash -c 'stty cols 200; cd "$1" && exec macelium-setup' _ "$sandbox/elsewhere/state/sub"
  assert_status 0
  assert_order "$out" "Found these state repos on this Mac. Which one do you want to set up this Mac from?" \
    "$sandbox/elsewhere/state (https://github.com/me/macelium-state)" \
    "$HOME/git/a-state (https://github.com/me/macelium-state)" "None of these"
  assert_contains "$STUB_LOG" "Setting up this Mac from $sandbox/elsewhere/state tty=yes"
}

test_setup_guided_goes_on_as_before_when_none_of_the_clones_found_is_chosen() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/git/a-state"
  clone_state "$HOME/code/b-state"
  run_tty "$down$down$down" '' me '' "$HOME/other" n -- macelium-setup
  assert_status 0
  assert_contains "$out" "None of these"
  assert_contains "$out" "What source control provider do you use?"
  assert_contains "$out" "Where do you want to clone the state repo?"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/other tty=yes"
}

test_setup_guided_asks_the_path_when_the_clone_found_is_declined() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/my-state"
  run_tty n --after "What source control provider" '' me '' "$HOME/other" n -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found your state repo at $HOME/my-state"
  assert_contains "$out" "Set up this Mac from it?"
  assert_not_contains "$out" "It is already cloned at"
  assert_contains "$out" "Where do you want to clone the state repo? [$HOME/.local/share/macelium/macelium-state]:"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/other tty=yes"
}

test_setup_guided_stops_at_end_of_file_on_a_clone_found() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/.local/share/macelium/macelium-state"
  run_tty "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: no answer"
  assert_not_contains "$STUB_LOG" "Setting up this Mac"
}

# A Mac set up already, from the checkout chezmoi's config names.

test_setup_guided_sets_a_mac_set_up_already_up_again_from_its_checkout() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/git/macelium-state"
  chezmoi_config "$HOME/git/macelium-state"
  : >"$STUB_LOG"
  run_tty '' -- macelium-setup
  assert_status 0
  assert_order "$out" "This Mac is already set up from $HOME/git/macelium-state (https://github.com/me/macelium-state)." \
    "Set it up again from there" "Use a different state repo" "==> Setting up this Mac from $HOME/git/macelium-state"
  assert_not_contains "$out" "Found your state repo"
  assert_not_contains "$out" "What source control provider do you use?"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/git/macelium-state tty=yes"
  ! grep -v '^gh auth status ' "$STUB_LOG" | grep -q '^gh ' || fail "it called gh beyond auth status: $(cat "$STUB_LOG")"
}

test_setup_guided_offers_no_github_sign_in_setting_up_again_from_a_checkout_not_on_github() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/git/macelium-state"
  chezmoi_config "$HOME/git/macelium-state"
  git -C "$HOME/git/macelium-state" remote set-url origin https://gitlab.com/me/macelium-state
  run_tty '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "This Mac is already set up from $HOME/git/macelium-state (https://gitlab.com/me/macelium-state)."
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/git/macelium-state tty=yes"
  assert_not_contains "$out" "Sign in to GitHub"

  git -C "$HOME/git/macelium-state" remote remove origin
  : >"$STUB_LOG"
  run_tty '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "This Mac is already set up from $HOME/git/macelium-state."
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/git/macelium-state tty=yes"
  assert_not_contains "$out" "Sign in to GitHub"
}

test_setup_guided_moves_a_mac_set_up_already_to_another_state_repo() {
  guided_mac
  github_repo me/macelium-state public
  github_repo me/dotfiles public
  clone_state "$HOME/.local/share/macelium/macelium-state"
  chezmoi_config "$HOME/.local/share/macelium/macelium-state"
  run_tty "$down" '' me n me/dotfiles '' n -- macelium-setup
  assert_status 0
  assert_order "$out" "This Mac is already set up from $HOME/.local/share/macelium/macelium-state" "What source control provider do you use?"
  assert_not_contains "$out" "Found your state repo"
  assert_not_contains "$out" "It is already cloned at"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/dotfiles tty=yes"
}

test_setup_guided_never_offers_the_checkout_being_replaced() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/.local/share/macelium/macelium-state"
  chezmoi_config "$HOME/.local/share/macelium/macelium-state"
  run_tty "$down" '' me '' "$HOME/other" n -- macelium-setup
  assert_status 0
  assert_not_contains "$out" "It is already cloned at"
  assert_contains "$out" "Where do you want to clone the state repo?"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/other tty=yes"
}

test_setup_guided_signed_in_asks_before_taking_the_repo_being_replaced() {
  guided_mac
  sign_in_as me
  github_repo me/macelium-state private
  github_repo me/other private
  clone_state "$HOME/.local/share/macelium/macelium-state"
  chezmoi_config "$HOME/.local/share/macelium/macelium-state"
  run_tty "$down" '' '' n me/other '' n -- macelium-setup
  assert_status 0
  assert_order "$out" "Continue as me?" "Found https://github.com/me/macelium-state. Set up this Mac from it?" \
    "Your state repo, as <owner>/<repo> on GitHub or a git URL:" "Where do you want to clone the state repo? [$HOME/.local/share/macelium/other]:"
  [[ -f $HOME/.local/share/macelium/other/macelium.conf ]] || fail "not cloned"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/other tty=yes"
}

test_setup_guided_signed_in_goes_on_with_the_repo_being_replaced_when_confirmed() {
  guided_mac
  sign_in_as me
  github_repo me/macelium-state private
  clone_state "$HOME/.local/share/macelium/macelium-state"
  chezmoi_config "$HOME/.local/share/macelium/macelium-state"
  run_tty "$down" '' '' '' "$HOME/other" n -- macelium-setup
  assert_status 0
  assert_order "$out" "Found https://github.com/me/macelium-state. Set up this Mac from it?" \
    "Where do you want to clone the state repo?"
  assert_not_contains "$out" "Your state repo, as"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/other tty=yes"
}

test_setup_guided_signed_in_asks_before_taking_the_repo_of_a_declined_clone() {
  guided_mac
  sign_in_as me
  github_repo me/macelium-state private
  github_repo me/other private
  clone_state "$HOME/git/my-state"
  run_tty n --after "What source control provider" '' '' n me/other '' n -- macelium-setup
  assert_status 0
  assert_order "$out" "Found your state repo at $HOME/git/my-state" "Continue as me?" \
    "Found https://github.com/me/macelium-state. Set up this Mac from it?" "Your state repo, as <owner>/<repo> on GitHub or a git URL:"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/other tty=yes"
}

test_setup_guided_never_takes_the_checkout_being_replaced_as_the_clone_path() {
  guided_mac
  sign_in_as me
  github_repo me/macelium-state private
  local replaced=$HOME/.local/share/macelium/macelium-state
  clone_state "$replaced"
  chezmoi_config "$replaced"
  run_tty "$down" '' '' '' '' "$replaced" "$HOME/other" n -- macelium-setup
  assert_status 0
  assert_not_contains "$out" "Where do you want to clone the state repo? ["
  assert_order "$out" "Where do you want to clone the state repo?" "answer a path" \
    "$replaced is the checkout you turned down: answer another path"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/other tty=yes"
}

test_setup_guided_never_takes_a_declined_clone_as_the_clone_path() {
  guided_mac
  sign_in_as me
  github_repo me/macelium-state private
  local declined=$HOME/.local/share/macelium/macelium-state
  clone_state "$declined"
  run_tty n --after "What source control provider" '' '' '' "$declined" "$HOME/other" n -- macelium-setup
  assert_status 0
  assert_not_contains "$out" "It is already cloned at"
  assert_order "$out" "Found https://github.com/me/macelium-state. Set up this Mac from it?" \
    "$declined is the checkout you turned down: answer another path"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/other tty=yes"
}

test_setup_guided_asks_for_another_repo_when_the_private_one_found_after_the_sign_in_is_declined() {
  guided_mac
  export STUB_GH_LOGIN=me
  github_repo me/macelium-state private
  github_repo me/other private
  run_tty '' me n me/other '' n -- macelium-setup
  assert_status 0
  assert_order "$out" "✔ Signed in to GitHub as me" "Found https://github.com/me/macelium-state. Set up this Mac from it?" \
    "Your state repo, as <owner>/<repo> on GitHub or a git URL:"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/other tty=yes"
}

test_setup_guided_offers_another_clone_past_the_checkout_being_replaced() {
  guided_mac
  github_repo me/macelium-state public
  clone_state "$HOME/.local/share/macelium/macelium-state"
  chezmoi_config "$HOME/.local/share/macelium/macelium-state"
  clone_state "$HOME/git/my-state"
  run_tty "$down" '' me '' '' n -- macelium-setup
  assert_status 0
  assert_contains "$out" "It is already cloned at $HOME/git/my-state. Set up this Mac from that clone?"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/git/my-state tty=yes"
}

test_setup_guided_offers_a_clone_at_the_default_path_once_past_a_mac_set_up_already() {
  guided_mac
  github_repo me/macelium-state public
  chezmoi_config "$state"
  git clone -q https://github.com/me/macelium-state "$HOME/.local/share/macelium/macelium-state"
  run_tty "$down" '' me '' '' n -- macelium-setup
  assert_status 0
  assert_contains "$out" "Found https://github.com/me/macelium-state."
  assert_contains "$out" "It is already cloned at $HOME/.local/share/macelium/macelium-state. Set up this Mac from that clone?"
  assert_contains "$out" "✔ Clone: $HOME/.local/share/macelium/macelium-state is already a clone of me/macelium-state"
  assert_not_contains "$out" "Where do you want to clone"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
}

test_setup_guided_offers_a_clone_under_a_code_directory_once_past_a_mac_set_up_already() {
  guided_mac
  github_repo me/macelium-state public
  chezmoi_config "$state"
  clone_state "$HOME/git/my-state"
  run_tty "$down" '' me '' '' n -- macelium-setup
  assert_status 0
  assert_contains "$out" "It is already cloned at $HOME/git/my-state. Set up this Mac from that clone?"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/git/my-state tty=yes"
}

test_setup_guided_asks_the_path_when_the_clone_at_the_default_path_is_declined() {
  guided_mac
  github_repo me/macelium-state public
  chezmoi_config "$state"
  git clone -q https://github.com/me/macelium-state "$HOME/.local/share/macelium/macelium-state"
  run_tty "$down" '' me '' n "$HOME/other" n -- macelium-setup
  assert_status 0
  assert_contains "$out" "Where do you want to clone the state repo? [$HOME/.local/share/macelium/macelium-state]:"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/other tty=yes"
}

test_setup_guided_offers_a_clone_of_a_private_repo_at_the_default_path() {
  guided_mac
  sign_in_as me
  github_repo me/macelium-state private
  chezmoi_config "$state"
  clone_state "$HOME/.local/share/macelium/macelium-state"
  run_tty "$down" '' '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "Found https://github.com/me/macelium-state. Set up this Mac from it?" "It is already cloned at $HOME/.local/share/macelium/macelium-state."
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
}

# A path whose directory is missing.

test_setup_guided_asks_the_path_again_when_creating_its_directory_is_declined() {
  guided_mac
  github_repo me/macelium-state public
  run_tty '' me '' "$HOME/a/state" n "$HOME/b/state" y n -- macelium-setup
  assert_status 0
  assert_contains "$out" "The path $HOME/a does not exist, should I create it?"
  assert_contains "$out" "The path $HOME/b does not exist, should I create it?"
  [[ ! -e $HOME/a ]] || fail "created $HOME/a"
  assert_contains "$STUB_LOG" "Setting up this Mac from $HOME/b/state tty=yes"
}

# The secret scan and the review before the push.

test_setup_guided_scans_the_staged_diff_then_reviews_it_and_scans_the_push() {
  guided_mac
  export STUB_GH_LOGIN=me
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  run_tty '' me '' '' '' -- macelium-setup
  assert_status 0
  assert_order "$out" "==> Scanning the staged changes in $HOME/.local/share/macelium/macelium-state for secrets (betterleaks)" \
    "No secrets detected in the staged changes." "── Ready to push to me/macelium-state (" "  │ contract 1" \
    "Private repo, branch main." \
    "✔ betterleaks found no secrets in these changes." \
    "Commit this and push it to me/macelium-state?" "==> Committing $HOME/.local/share/macelium/macelium-state" \
    "==> Scanning the commits me/macelium-state lacks for secrets (betterleaks)" "No secrets detected in the commits to push."
  assert_not_contains "$out" "inspect the files"
  assert_order "$STUB_LOG" \
    "chezmoi data --source $HOME/.local/share/macelium/macelium-state" "gh repo create" "Setting up this Mac from"
  [[ $(git -C "$HOME/.local/share/macelium/macelium-state" log -1 --format='%an <%ae>') == "Ann Lee <ann@example.com>" ]] ||
    fail "author: $(git -C "$HOME/.local/share/macelium/macelium-state" log -1 --format='%an <%ae>')"
  [[ $(git -C "$HOME/.local/share/macelium/macelium-state" rev-list --count HEAD) == 1 ]] || fail "more than one commit"
}

test_setup_guided_asks_the_commit_author_when_chezmoi_data_names_none() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_CHEZMOI_DATA='{}'
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  run_tty '' me '' '' '' Bo bo@example.com -- macelium-setup
  assert_status 0
  assert_contains "$out" "The state repo's chezmoi data names no author for its commit."
  [[ $(git -C "$HOME/.local/share/macelium/macelium-state" log -1 --format='%an <%ae>') == "Bo <bo@example.com>" ]] ||
    fail "author: $(git -C "$HOME/.local/share/macelium/macelium-state" log -1 --format='%an <%ae>')"
}

test_setup_guided_commits_nothing_on_a_secret_found_then_resumes_at_the_scan() {
  guided_mac
  export STUB_GH_LOGIN=me
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  echo 'export DB_PASSWORD=hunter2' >"$HOME/.local/share/macelium/macelium-state/secret.sh"
  run_tty '' me '' '' "$down" -- macelium-setup
  assert_status 3
  assert_not_contains "$out" "Commit this and push it"
  assert_not_contains "$out" hunter2
  assert_order "$out" "Finding:     export DB_PASSWORD=REDACTED" \
    "betterleaks found what look like secrets, shown above redacted." "Include these lines?" \
    "stopped: betterleaks found what look like secrets in $HOME/.local/share/macelium/macelium-state, so nothing was committed or pushed"
  [[ -z $(git -C "$HOME/.local/share/macelium/macelium-state" rev-list --all) ]] || fail "it committed"
  [[ -z $(git -C "$HOME/.local/share/macelium/macelium-state" diff --cached --name-only) ]] || fail "it left it staged"
  assert_not_contains "$STUB_LOG" "gh repo create"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
  [[ ! -e $sandbox/github/me/macelium-state.git ]] || fail "created the repo"

  rm "$HOME/.local/share/macelium/macelium-state/secret.sh"
  : >"$STUB_LOG"
  run_tty '' '' '' '' '' '' -- macelium-setup
  assert_status 0
  assert_contains "$out" "✔ $HOME/.local/share/macelium/macelium-state already holds the new state repo"
  assert_contains "$out" "No secrets detected in the staged changes."
  assert_not_contains "$out" "Git name"
  assert_order "$STUB_LOG" "gh repo create me/macelium-state --private" \
    "Setting up this Mac from $HOME/.local/share/macelium/macelium-state tty=yes"
  assert_pushed "$sandbox/github/me/macelium-state.git"
}

test_setup_guided_pushes_nothing_when_the_review_is_declined() {
  guided_mac
  export STUB_GH_LOGIN=me
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  run_tty '' me '' '' n -- macelium-setup
  assert_status 3
  assert_contains "$out" "Nothing was committed or pushed."
  assert_not_contains "$STUB_LOG" "gh repo create"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

test_setup_guided_shows_the_whole_diff_then_asks_the_review_again() {
  guided_mac
  export STUB_GH_LOGIN=me
  local checkout=$HOME/.local/share/macelium/macelium-state
  macelium-setup --init "$checkout"
  seq -f 'line %g' 40 >"$checkout/long"
  run_tty '' me '' '' d --after "line 40" n -- macelium-setup
  assert_status 3
  assert_order "$out" "  │ line 30" "Commit this and push it to me/macelium-state?" "Show the whole diff" \
    "  │ line 40" "Commit this and push it to me/macelium-state?" "Nothing was committed or pushed."
  sed -n '/line 40/,$p' "$out" >"$sandbox/asked-again"
  assert_not_contains "$sandbox/asked-again" "Show the whole diff"
  [[ -z $(git -C "$checkout" rev-list --all) ]] || fail "it committed"
  assert_not_contains "$STUB_LOG" "gh repo create"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

test_setup_guided_stops_at_end_of_file_on_the_review() {
  guided_mac
  export STUB_GH_LOGIN=me
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  run_tty '' me '' '' "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: no answer"
  assert_not_contains "$STUB_LOG" "gh repo create"
  assert_not_contains "$STUB_LOG" "Setting up this Mac from"
}

test_setup_guided_stops_when_the_scan_fails() {
  guided_mac
  export STUB_GH_LOGIN=me MACELIUM_HARNESS_SCAN_FAILS=1
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  run_tty '' me '' '' '' -- macelium-setup
  assert_status 3
  assert_order "$out" "stopped: could not scan $HOME/.local/share/macelium/macelium-state for secrets: \`git diff --cached" "failed to parse --submodule option parameter: 'macelium-harness-scan-fails', so nothing was committed or pushed"
  assert_not_contains "$out" "==> Committing"
  assert_not_contains "$STUB_LOG" "gh repo create"
}

test_setup_guided_stops_at_end_of_file_on_the_commit_author() {
  guided_mac
  export STUB_GH_LOGIN=me STUB_CHEZMOI_DATA='{}'
  macelium-setup --init "$HOME/.local/share/macelium/macelium-state"
  run_tty '' me '' '' '' "$eof" "$eof" -- macelium-setup
  assert_status 3
  assert_contains "$out" "stopped: no answer"
  assert_not_contains "$STUB_LOG" "gh repo create"
  [[ -z $(git -C "$HOME/.local/share/macelium/macelium-state" rev-list --all) ]] || fail "it committed"
}
