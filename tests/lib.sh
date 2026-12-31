# shellcheck shell=bash
# Sourced by tests/run.sh into each test's subshell: the sandbox, ways to run
# macelium in it, and assertions. An assertion that fails prints why and
# exits the test's subshell.

# The terminal's end-of-file character, ^D, as an answer to run_tty.
eof=$'\x04'
# A lone Esc, as an answer to run_tty, sent with no Enter after it. A key
# sent with it would be read as the rest of an arrow key's sequence, so it
# ends its answers.
esc=$'\033'
# The Down and Up arrow keys, as answers to run_tty: each is sent with the
# Enter that follows it, so "$down" alone picks the choice below the one
# highlighted, and "$down$down" the one below that.
# shellcheck disable=SC2034 # the tests read them
down=$'\033[B' up=$'\033[A'

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
# The test build of macelium that tests/run.sh builds, with the hidden
# commands, __bootstrap among them, which runs setup's last step on its own,
# and the stand-in for that step.
harness=$root/tests/.build/macelium-harness
# What the tests run: the test build, since diff and resolve read the apps in
# /Applications, which it takes from the sandbox instead.
tool=$harness
# The macelium released, for the tests of what its command line shows.
# shellcheck disable=SC2034 # the tests read it
release=$root/macelium
# shellcheck disable=SC2034 # the tests read it
version=$(cat "$root/VERSION")

# A temporary home, the stubs first on PATH, and an empty call log.
setup_sandbox() {
  # pwd -P, since macOS's temporary directory is under a symlink.
  sandbox=$(cd "$(mktemp -d)" && pwd -P)
  trap 'rm -rf "$sandbox"' EXIT
  export HOME=$sandbox/home STUB_LOG=$sandbox/calls.log STUB_BREW_STDIN=$sandbox/brew-stdin.log STUB_MACELIUM=$harness
  export MACELIUM_HARNESS_APPLICATIONS=$sandbox/Applications
  # The tests expect the macOS flow, whatever they run on.
  export MACELIUM_HARNESS_PLATFORM=darwin
  mkdir -p "$HOME" "$sandbox/bin"
  cp "$root"/tests/stubs/* "$sandbox/bin/"
  export PATH=$sandbox/bin:$PATH SHELL=$sandbox/bin/login-shell
  unset XDG_CONFIG_HOME XDG_DATA_HOME MISE_CONFIG_DIR STUB_SHELL_NOISE STUB_SHELL_ENV STUB_SHELL_HANGS STUB_SHELL_FAILS STUB_SHELL_BACKGROUND MACELIUM_HARNESS_SHELL_ENV_TIMEOUT STUB_CASK_LIST HOMEBREW_BUNDLE_MAS_SKIP STUB_SOURCE_PATH STUB_CHEZMOI_SOURCE_PATH_WARNS STUB_CHEZMOI_STATUS STUB_CHEZMOI_DIFF STUB_CHEZMOI_DIFF_FAILS STUB_CHEZMOI_SOURCES STUB_CHEZMOI_RECHECK STUB_CHEZMOI_MANAGED STUB_CHEZMOI_APPLY_READS STUB_BREW_UNLISTED STUB_BREW_UNLISTED_CASKS STUB_BREW_MISSING STUB_BREW_OUTDATED STUB_BREW_OUTDATED_VERSIONS \
    STUB_BREW_UPGRADE_FAILS STUB_BREW_TAP_FAILS STUB_BREW_UPDATE_FAILS STUB_BREW_SELF_OUTDATED STUB_BREW_SELF_PINNED STUB_BREW_OUTDATED_FAILS HOMEBREW_BUNDLE_BREW_SKIP STUB_BREW_BUNDLE_OUTPUT STUB_BREW_BUNDLE_FAILS STUB_BREW_INSTALLED_FAILS STUB_BREW_FORMULAE STUB_BREW_UNLISTED_TAPS STUB_BREW_PREFIX STUB_BREW_CASKROOM STUB_BREW_APPDIR STUB_BREW_REINSTALL_FAILS STUB_BREW_UNINSTALL_FAILS STUB_BREW_UNPIN_FAILS STUB_BREW_PINNED STUB_BREW_PINNED_CASKS STUB_BREW_CACHE STUB_BREW_DUMP STUB_SUDO_ASKS STUB_FDESETUP_STATUS STUB_FDESETUP_FAILS GIT_CONFIG_GLOBAL MACELIUM_UPGRADED_FROM MACELIUM_LOCK_HOLDER MACELIUM_SKIP_SELF_UPGRADE VISUAL EDITOR \
    MACELIUM_HARNESS_SCAN_FAILS MACELIUM_HARNESS_MACHINE_CONTRACT MACELIUM_HARNESS_TEND MACELIUM_HARNESS_NIX_STORE STUB_DEFAULTS_DIR STUB_DEFAULTS_WRITE_FAILS STUB_COMPUTER_NAME STUB_CHEZMOI_DATA STUB_MACELIUM_NO_SETUP STUB_MACELIUM_STATUS STUB_MACELIUM_LATEST STUB_GH_VISIBILITY STUB_GH_API_DIR STUB_GH_DELETE_FAILS STUB_MISE_FAILS STUB_MISE_DOCTOR_FAILS STUB_CHEZMOI_APPLY_COPIES STUB_CHEZMOI_APPLY_FAILS STUB_CHEZMOI_APPLY_BUNDLES STUB_BREW_CASK_APPS STUB_BREW_CASK_VERSIONS STUB_BREW_INFO_FAILS STUB_BREW_INFO_ERROR STUB_BREW_INFO_INSTALLED_ERROR STUB_BREW_CAVEATS STUB_BREW_EXTENSIONS STUB_BREW_EXTENSIONS_FAIL STUB_BREW_INSTALL_FAILS STUB_BREW_INSTALL_ERROR STUB_CODE_FAILS STUB_CODE_PACK STUB_PGREP_PROCESSES STUB_PGREP_FAILS STUB_NOTIFIER_STATUS STUB_NOTIFIER_FAILS STUB_SYSTEMD HOMEBREW_BUNDLE_CASK_SKIP HOMEBREW_BUNDLE_NO_UPGRADE
  : >"$STUB_LOG"
  : >"$STUB_BREW_STDIN"
}

# Takes the state repo's files as pairs of a path and its content. Makes it a
# clone of a bare repo, so it has an upstream, at $state, which the chezmoi
# stub names as its source path, with the guard hooks installed.
make_state() {
  state=$sandbox/state
  git init -q --bare "$sandbox/state.git"
  git init -q "$state"
  while (($#)); do
    mkdir -p "$(dirname "$state/$1")"
    printf '%s' "$2" >"$state/$1"
    shift 2
  done
  git -C "$state" add -A
  git -C "$state" -c user.name=test -c user.email=test@example.com commit -q -m state
  git -C "$state" remote add origin "$sandbox/state.git"
  git -C "$state" push -q -u origin HEAD 2>/dev/null
  # As a bootstrap would.
  "$harness" __install-guard "$state" >/dev/null
  export STUB_SOURCE_PATH=$state
}

# Takes a file's path from the home directory, and the content it was last
# synced with, with mode 644, optionally, which is otherwise what it holds now.
# Records it in macelium's sync record as synced at the state repo's HEAD, or
# at no commit there is when there is none.
synced() {
  local record=$HOME/.local/state/macelium/sync-record commit=0000000000000000000000000000000000000000 hash head
  if [[ -n ${state:-} ]] && head=$(git -C "$state" rev-parse HEAD 2>/dev/null); then commit=$head; fi
  if (($# > 1)); then hash=644:$(printf '%s' "$2" | shasum -a 256); else hash=$(stat -f %Lp "$HOME/$1"):$(shasum -a 256 <"$HOME/$1"); fi
  mkdir -p "$(dirname "$record")"
  [[ -s $record ]] || echo "macelium sync record 1" >"$record"
  printf '%s\t%s\t%s\n' "$commit" "${hash%% *}" "$HOME/$1" >>"$record"
}

# Takes a file's path from the home directory. Deletes its entry in macelium's
# sync record, as if it were never synced.
unsynced() {
  local record=$HOME/.local/state/macelium/sync-record
  grep -v "	$HOME/$1\$" "$record" >"$record.new"
  mv "$record.new" "$record"
}

# Prints a bash command that runs the real chezmoi, not the stub, with the
# arguments it gets. On a terminal, chezmoi asks it for its background color
# and waits 5s for an answer that script's terminal never gives; TERM=dumb has
# it not ask.
real_chezmoi() { printf 'TERM=dumb %q "$@"' "$(PATH=${PATH#"$sandbox/bin:"} command -v chezmoi)"; }

# Has the real mise read and edit the sandbox's configs, offline, with each call
# recorded, and install only recorded.
real_mise() {
  rm "$sandbox/bin/mise"
  hash -r
  local real
  real=$(command -v mise) || fail "mise is not on PATH"
  # shellcheck disable=SC2086 # names, one a word
  unset ${!MISE_@} ${!__MISE_@}
  export MISE_OFFLINE=1
  # shellcheck disable=SC2016 # the script expands them
  printf '#!/bin/bash\necho "mise $*" >>"$STUB_LOG"\n[[ $3 != install ]] || exit 0\nexec "%s" "$@"\n' "$real" >"$sandbox/bin/mise"
  chmod +x "$sandbox/bin/mise"
  hash -r
}

# Takes a tool and its version, which mise then finds installed.
installed_tool() { mkdir -p "$HOME/.local/share/mise/installs/$1/$2/bin"; }

# Takes macelium's arguments. Runs it with no terminal, setting status, and
# out and err to the files holding its output.
run() {
  out=$sandbox/out err=$sandbox/err
  "$tool" "$@" >"$out" 2>"$err" </dev/null
  status=$?
}

# Runs scheduled-check as run does, with no record of a last check, so a check
# is due whatever the schedule.
run_due_check() {
  rm -f "$HOME/.local/state/macelium/last-check"
  run scheduled-check
}

# Takes --after and a prompt's text, optionally, then the answers to give, a
# line each, then --, then the command and its arguments. Runs it on a
# terminal, setting status, and out to the file holding what the terminal
# showed. The status is the one the command's own shell records, since script
# exits 1, saying "write master: Input/output error", when it passes on input
# just as the command exits. The answers wait until the command has written to
# the terminal, since a terminal that script has just opened drops what arrives before the
# command starts; script -F flushes its typescript after each write, so what
# the command writes is visible while it runs. With --after, they wait for the
# prompt's text instead, so their echo follows that prompt. A command that has
# not written it within $tty_answer_deadline seconds is ended, failing the
# test, and one that exits without writing it fails the test at once. An
# answer ending in $eof is sent with no newline, so the $eof ends one read:
# once the answers run out, only the first read gets end-of-file and any
# later one blocks, so a test of end-of-file sends one per read it expects,
# and one more. A one-letter answer is sent with no newline too, as a menu's
# letter takes its choice at once, and a newline after it would be an Enter
# at the next menu; '' is a bare Enter, which a menu answered by a letter
# drops when it follows at once. A --after and its text among the answers
# hold the answers after it until the terminal shows that text, as an Enter
# meant for the question after a letter's needs.
run_tty() {
  local typescript=$sandbox/typescript unsent=$sandbox/tty-unsent pid=$sandbox/tty-pid exited=$sandbox/tty-status i waited
  local -a answers=('') afters=('')
  while [[ $1 != -- ]]; do
    if [[ $1 == --after ]]; then
      if [[ -n ${answers[${#answers[@]} - 1]} ]]; then
        answers+=('')
        afters+=('')
      fi
      afters[${#afters[@]} - 1]=$2
      shift 2
      continue
    fi
    i=$((${#answers[@]} - 1))
    if [[ $1 == *"$eof" || $1 == [[:alpha:]] || $1 == "$esc" ]]; then answers[i]+=$1; else answers[i]+=$1$'\n'; fi
    shift
  done
  shift
  out=$sandbox/out err=$sandbox/out
  rm -f "$typescript" "$unsent" "$pid" "$exited"
  {
    for i in "${!answers[@]}"; do
      [[ -n ${answers[i]} ]] || continue
      wait_for_text "$typescript" "${afters[i]}" "$pid"
      waited=$?
      if ((waited == 2)); then
        echo "the command exited before the terminal showed what the answers wait for" >"$unsent"
        exit
      elif ((waited != 0)); then
        # Without its answers the command may block on a later read for
        # good, so it is ended, which ends script.
        echo "the terminal did not show what the answers wait for in ${tty_answer_deadline}s" >"$unsent"
        pkill -P "$(<"$pid")"
        break
      fi
      printf '%s' "${answers[i]}"
    done
    sleep 1
    # A menu reads its keys in raw mode, where script sends no end-of-file
    # when its input ends, so the end of the answers is sent as a key.
    printf '%s' "$eof"
  } | bash -c 'echo $$ >"$1"; shift; exec script -q -F "$@"' _ "$pid" "$typescript" \
    /bin/bash -c '"${@:2}"; echo $? >"$1"' _ "$exited" "$@" >/dev/null
  status=${PIPESTATUS[1]}
  [[ -e $typescript ]] || fail "script exited $status before writing its typescript"
  # Colors and cursor movements are left out of $out, so that text they
  # split still matches, and a menu's redraw, which moves up over the last,
  # starts a line of its own; $typescript keeps them.
  tr -d '\r' <"$typescript" | perl -pe 's/\e\[\d*A/\n/g; s/\e\[[0-9;?]*[A-Za-z]//g' >"$out"
  [[ ! -e $unsent ]] || fail "$(<"$unsent"), so they were not all sent"
  [[ -s $exited ]] || fail "script exited $status before the command did"
  status=$(<"$exited")
}

tty_answer_deadline=30

# Takes a file, a fixed string, which may be empty, and the file that holds
# the pid of the process writing the first, once it has started. Succeeds once
# the first file holds the string and at least a byte. Returns 1 once
# $tty_answer_deadline seconds have passed without it, or 2 once the process
# has exited without writing it.
wait_for_text() {
  local tries=$((tty_answer_deadline * 10))
  until shows_text "$1" "$2"; do
    # -s, since the pid file is empty for a moment before it holds the pid.
    if [[ -s $3 ]] && ! kill -0 "$(<"$3")" 2>/dev/null; then
      # What it wrote between the check above and its exit still counts.
      shows_text "$1" "$2" || return 2
      return 0
    fi
    ((--tries > 0)) || return 1
    sleep 0.1
  done
}

# Takes a file and a fixed string, which may be empty. Succeeds if the file
# holds the string and at least a byte.
shows_text() {
  [[ -s $1 ]] && grep -qF -- "$2" "$1"
}

# Takes how many seconds to hold the terminal's input open, then the command
# and its arguments. Runs it on a terminal as run_tty does, with no answers,
# keeping what the terminal showed as raw bytes, \r and escapes included.
run_tty_raw() {
  local hold=$1
  shift
  out=$sandbox/out err=$sandbox/out
  sleep "$hold" | script -q /dev/null "$@" >"$out"
  status=${PIPESTATUS[1]}
}

# Takes a path from home, and prints the one run's copy of it.
kept_copy() { cat "$HOME"/.local/state/macelium/history/*/files/"$1"; }

# Takes n. Prints what the nth resolve step's `brew bundle --file=-` read on
# stdin.
brew_bundle_stdin() {
  awk -v n="$1" '/^==> brew / { i += ($0 == "==> brew bundle --file=-"); reading = ($0 == "==> brew bundle --file=-" && i == n); next } reading' "$STUB_BREW_STDIN"
}

fail() {
  echo "  $1" >&2
  if [[ -n ${out:-} && -f $out ]]; then
    echo "  --- output" >&2
    sed 's/^/  /' "$out" >&2
  fi
  if [[ -n ${err:-} && $err != "${out:-}" && -f $err ]]; then
    echo "  --- stderr" >&2
    sed 's/^/  /' "$err" >&2
  fi
  exit 1
}

assert_status() {
  [[ $status == "$1" ]] || fail "exit status $status, expected $1"
}

# Takes a file and a fixed string it must hold.
assert_contains() {
  grep -qF -- "$2" "$1" || fail "$(basename "$1") lacks: $2"
}

assert_not_contains() {
  if grep -qF -- "$2" "$1"; then fail "$(basename "$1") holds: $2"; fi
}

# Takes a file and fixed strings, each of which must appear on a later line
# than the one the string before it was found on, which is the first such
# line.
assert_order() {
  local file=$1 line previous=0 text
  shift
  for text in "$@"; do
    line=$(tail -n +$((previous + 1)) "$file" | grep -nF -- "$text" | head -n 1 | cut -d : -f 1)
    if [[ -z $line ]]; then
      grep -qF -- "$text" "$file" || fail "$(basename "$file") lacks: $text"
      fail "$(basename "$file"): '$text' is not after what precedes it"
    fi
    previous=$((previous + line))
  done
}

# A chezmoi setup that is not macelium's (refuse_foreign_chezmoi), as each
# case sets it up, and its refusal.

# Takes the source the chezmoi stub names, and writes a chezmoi config file,
# whose content the stub ignores. With no source, chezmoi source-path fails,
# as on a config chezmoi can't parse.
chezmoi_config() {
  mkdir -p "$HOME/.config/chezmoi"
  printf '[data]\nemail = "me@example.com"\n' >"$HOME/.config/chezmoi/chezmoi.toml"
  if [[ -n ${1:-} ]]; then export STUB_SOURCE_PATH=$1; else unset STUB_SOURCE_PATH; fi
}

# A git tree with no macelium.conf, as chezmoi's own source.
other_source() {
  other=$sandbox/other
  git init -q "$other"
  printf 'x\n' >"$other/dot_zshrc"
}

# Sets listing to every path under the sandbox but the stub log, the output,
# run_tty's typescript, pid and status files, and macelium's lock, which a
# refused run took first, with its folders, to compare before and after a refusal.
listing_now() {
  listing=$(cd "$sandbox" && find . ! -path ./calls.log ! -path ./out ! -path ./err ! -path ./typescript ! -path ./tty-pid ! -path ./tty-status \
    ! -path ./home/.local ! -path ./home/.local/state ! -path ./home/.local/state/macelium ! -path ./home/.local/state/macelium/lock | sort)
}

# Takes the command refused. Checks the run that the last listing_now came
# before: exit 1, the refusal's guidance, and nothing changed.
assert_refused() {
  local before=$listing
  assert_status 3
  assert_contains "$out" "macelium $1: this Mac has a chezmoi setup that is not macelium's:"
  assert_contains "$out" "Save the old chezmoi source if it holds anything not saved elsewhere"
  assert_contains "$out" "Keep a copy of any age or gpg key file"
  assert_contains "$out" "3. Delete chezmoi's config and state, in $HOME/.config/chezmoi, its cache, in $HOME/.cache/chezmoi, and its source, "
  assert_contains "$out" "\`macelium setup\` then asks about the files left in place."
  assert_not_contains "$out" "checkout not found"
  assert_not_contains "$STUB_LOG" "chezmoi init"
  assert_not_contains "$STUB_LOG" "sudo"
  listing_now
  [[ $listing == "$before" ]] || fail "files changed: $(diff <(printf '%s\n' "$before") <(printf '%s\n' "$listing"))"
}

# The self-upgrade, which resolve and diff offer before comparing this Mac
# with the state repo, and setup before its first question.

# Takes the state repo's files after the manifest, and makes macelium
# outdated (make_outdated_self_prefix).
make_outdated_self() {
  make_state macelium.conf $'contract 1\n' "$@"
  make_outdated_self_prefix
}

# Has brew outdated report macelium outdated, from 0.21.0 to 0.99.0, and puts
# at $sandbox/prefix/bin/macelium, where brew --prefix leads, a macelium that
# records how it was run.
make_outdated_self_prefix() {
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
  assert_not_contains "$out" "to resolve differences between this Mac"
  assert_not_contains "$out" "No changes. This Mac matches"
}

# Takes the command run. Checks that macelium upgraded itself, then ran the
# upgraded macelium's command.
assert_upgraded_and_execd() {
  assert_order "$STUB_LOG" \
    "brew update --quiet" \
    "brew outdated --json=v2 dbaggott/tap/macelium" \
    "brew upgrade dbaggott/tap/macelium" \
    "upgraded macelium $1 MACELIUM_UPGRADED_FROM=$version"
}

# Takes GitHub's REST responses, each a path and its JSON, for the forge
# checks of a repo on github.com, such as the push check.
github_api() {
  export STUB_GH_API_DIR=$sandbox/gh-api
  mkdir -p "$STUB_GH_API_DIR"
  while (($#)); do
    printf '%s' "$2" >"$STUB_GH_API_DIR/${1//\//_}.json"
    shift 2
  done
}
