# shellcheck shell=bash disable=SC2154,SC2034 # tests/lib.sh sets root, harness, version, sandbox, state, out and status
# install.sh and macelium's own upgrade on Linux, with uname stubbed and the
# releases served from the sandbox.

installer=$root/install.sh

# A Linux machine, $STUB_ARCH's or else x86_64, with git and none of Homebrew,
# chezmoi, gh or macelium. install.sh's curl reads the releases, which are
# those in $sandbox/releases: latest holds the latest version, and
# <version>/ a version's archives and checksums.
linux_machine() {
  export MACELIUM_HARNESS_PLATFORM=linux MACELIUM_HARNESS_STUB_SETUP=1
  rm -f "$sandbox/bin/brew" "$sandbox/bin/chezmoi" "$sandbox/bin/gh" "$sandbox/bin/macelium"
  mkdir -p "$sandbox/releases"
  bin=$HOME/.local/bin versions=$HOME/.local/lib/macelium
  export RELEASES=$sandbox/releases
  cat >"$sandbox/bin/uname" <<'STUB'
#!/bin/bash
case $1 in
  -s) echo Linux ;;
  -m) echo "${STUB_ARCH:-x86_64}" ;;
esac
STUB
  cat >"$sandbox/bin/curl" <<'STUB'
#!/bin/bash
echo "curl $*" >>"$STUB_LOG"
github=https://github.com/dbaggott/macelium/releases
while (($#)); do
  case $1 in
    -o) out=$2; shift ;;
    -w) ;;
    "$github/latest") printf '%s' "$github/tag/v$(<"$RELEASES/latest")" ;;
    "$github"/download/v*) cp "$RELEASES/${1#"$github"/download/v}" "$out" || exit 22 ;;
  esac
  shift
done
STUB
  # Not every macOS has it.
  printf '#!/bin/bash\nexec shasum -a 256 "$@"\n' >"$sandbox/bin/sha256sum"
  chmod +x "$sandbox/bin/uname" "$sandbox/bin/curl" "$sandbox/bin/sha256sum"
}

# Takes a version, and publishes it as the latest: a macelium that says it is
# that version, records its other calls and runs the test build, and a chezmoi
# that records its calls.
publish() {
  local release=$sandbox/releases/$1 files=$sandbox/release-files arch
  rm -rf "$files" "$release"
  mkdir -p "$files" "$release"
  cat >"$files/macelium" <<STUB
#!/bin/bash
[[ \$1 != --version ]] || { echo "macelium $1"; exit; }
tty=no
[[ -t 0 ]] && tty=yes
echo "macelium-$1 \$* tty=\$tty skip=\${MACELIUM_SKIP_SELF_UPGRADE:-} from=\${MACELIUM_UPGRADED_FROM:-}" >>"\$STUB_LOG"
[[ -z \${RUN_HARNESS:-} ]] || exec "$harness" "\$@"
exit "\${STUB_MACELIUM_STATUS:-0}"
STUB
  # shellcheck disable=SC2016 # the stub's own
  printf '#!/bin/bash\necho "chezmoi-%s $*" >>"$STUB_LOG"\n' "$1" >"$files/chezmoi"
  chmod +x "$files/macelium" "$files/chezmoi"
  echo ours >"$files/LICENSE"
  echo theirs >"$files/LICENSE-chezmoi"
  for arch in amd64 arm64; do
    echo "$arch" >"$files/LICENSE"
    tar -czf "$release/macelium_linux_$arch.tar.gz" -C "$files" LICENSE LICENSE-chezmoi chezmoi macelium
  done
  (cd "$release" && shasum -a 256 ./*.tar.gz | sed 's#\./##' >checksums.txt)
  echo "$1" >"$sandbox/releases/latest"
}

# Checks that the version is the current one, and runs.
assert_current() {
  [[ $("$bin/macelium" --version) == "macelium $1" ]] || fail "not running $1: $(ls -l "$bin")"
  [[ $(readlink "$bin/macelium") == "$versions/$1/macelium" ]] || fail "the link: $(readlink "$bin/macelium")"
  [[ -x $versions/$1/chezmoi && -s $versions/$1/LICENSE && -s $versions/$1/LICENSE-chezmoi ]] || fail "in $1: $(ls "$versions/$1")"
  [[ -z $(find "$versions" "$bin" -name '*.new*') ]] || fail "left: $(find "$versions" "$bin" -name '*.new*')"
}

test_install_linux_installs_and_hands_over_to_setup_with_its_arguments() {
  linux_machine
  publish 4.0.0
  export STUB_MACELIUM_STATUS=3
  run_tty -- bash "$installer" example/state "$sandbox/a path"
  assert_status 3
  assert_order "$out" "✔ macelium: installed, version 4.0.0" "Add ~/.local/bin to your PATH to run macelium."
  assert_contains "$STUB_LOG" "macelium-4.0.0 setup example/state $sandbox/a path tty=yes skip=1"
  assert_current 4.0.0
  [[ $(cat "$versions/4.0.0/LICENSE") == amd64 ]] || fail "not amd64's"
}

test_install_linux_takes_the_architectures_archive_and_refuses_others() {
  linux_machine
  publish 4.0.0
  STUB_ARCH=riscv64 run_tty -- bash "$installer"
  assert_status 1
  assert_contains "$out" "install.sh: stopped: macelium has no build for Linux on riscv64"
  assert_not_contains "$STUB_LOG" curl
  STUB_ARCH=aarch64 PATH=$PATH:$bin run_tty -- bash "$installer"
  assert_status 0
  [[ $(cat "$versions/4.0.0/LICENSE") == arm64 ]] || fail "not arm64's"
  assert_not_contains "$out" "Add ~/.local/bin"
}

test_install_linux_without_git_downloads_nothing() {
  linux_machine
  publish 4.0.0
  mkdir "$sandbox/no-git"
  ln -s "$(command -v bash)" "$sandbox/no-git/"
  run_tty -- env PATH="$sandbox/bin:$sandbox/no-git" bash "$installer"
  assert_status 1
  assert_contains "$out" "install.sh: needs git. Install it with your package manager, such as sudo apt install git, then run install.sh again"
  assert_not_contains "$STUB_LOG" curl
  [[ ! -e $HOME/.local ]] || fail "it wrote ~/.local"
}

test_install_linux_needs_a_terminal() {
  linux_machine
  out=$sandbox/out err=$sandbox/err
  bash "$installer" >"$out" 2>"$err" </dev/null
  status=$?
  assert_status 1
  assert_contains "$err" "install.sh: needs a terminal for its prompts"
  assert_not_contains "$STUB_LOG" curl
}

test_install_linux_run_again_says_what_it_did() {
  linux_machine
  publish 4.0.0
  run_tty -- bash "$installer"
  : >"$STUB_LOG"
  run_tty -- bash "$installer"
  assert_status 0
  assert_contains "$out" "✔ macelium: already installed, the latest version (4.0.0)"
  assert_not_contains "$STUB_LOG" "/download/"
  publish 4.1.0
  run_tty -- bash "$installer"
  assert_contains "$out" "✔ macelium: upgraded from 4.0.0 to 4.1.0"
  assert_current 4.1.0
  publish 4.2.0
  run_tty -- bash "$installer"
  assert_current 4.2.0
  [[ $(cd "$versions" && echo *) == "4.1.0 4.2.0" ]] || fail "versions left: $(ls "$versions")"
}

test_install_linux_that_fails_leaves_the_installed_macelium() {
  linux_machine
  publish 4.0.0
  run_tty -- bash "$installer"
  local archive=$sandbox/releases/4.1.0/macelium_linux_amd64.tar.gz why
  for why in "downloading macelium 4.1.0 failed" "the download doesn't match the release's checksums" \
    "unpacking macelium 4.1.0 failed" "macelium 4.1.0 doesn't run here" "linking $bin/macelium to macelium 4.1.0 failed"; do
    publish 4.1.0
    case $why in
      downloading*) rm "$archive" ;;
      "the download"*) echo damaged >>"$archive" ;;
      unpacking*)
        echo damaged >"$archive"
        echo "$(shasum -a 256 <"$archive" | cut -d ' ' -f 1)  macelium_linux_amd64.tar.gz" >"$sandbox/releases/4.1.0/checksums.txt"
        ;;
      *"doesn't run here")
        printf '#!/bin/bash\nexit 1\n' >"$sandbox/release-files/chezmoi"
        tar -czf "$archive" -C "$sandbox/release-files" LICENSE LICENSE-chezmoi chezmoi macelium
        echo "$(shasum -a 256 <"$archive" | cut -d ' ' -f 1)  macelium_linux_amd64.tar.gz" >"$sandbox/releases/4.1.0/checksums.txt"
        ;;
      linking*) chmod a-w "$bin" ;;
    esac
    : >"$STUB_LOG"
    run_tty -- bash "$installer"
    chmod u+w "$bin"
    assert_status 1
    assert_contains "$out" "install.sh: stopped: $why"
    assert_not_contains "$STUB_LOG" setup
    assert_current 4.0.0
  done
  # What the link's failure left is used.
  run_tty -- bash "$installer"
  assert_contains "$out" "✔ macelium: upgraded from 4.0.0 to 4.1.0"
  assert_current 4.1.0
}

# macelium's own upgrade.

# This version of macelium installed, by install.sh, on a machine set up from a
# state repo whose dotfile matches, and the releases served to it.
installed_linux() {
  linux_machine
  cp "$root/tests/stubs/chezmoi" "$sandbox/bin/"
  unset MACELIUM_HARNESS_STUB_SETUP
  export MACELIUM_HARNESS_TEND=1 STUB_CHEZMOI_DATA='{"name": "Test", "email": "test@example.com"}'
  make_state macelium.conf $'contract 1\n' home/.keep ''
  publish "$version"
  run_tty -- bash "$installer"
  assert_current "$version"
  "$harness" __serve-releases "$sandbox/releases" "$sandbox/url" >/dev/null 2>&1 &
  server=$!
  # So that bash says nothing of its end.
  disown "$server"
  trap 'kill "$server"; rm -rf "$sandbox"' EXIT
  local tries=100
  until [[ -s $sandbox/url ]] || ((--tries == 0)); do sleep 0.1; done
  MACELIUM_HARNESS_RELEASES=$(<"$sandbox/url")
  export MACELIUM_HARNESS_RELEASES RUN_HARNESS=1
  : >"$STUB_LOG"
}

test_upgrade_linux_asks_upgrades_and_runs_the_command_again() {
  installed_linux
  publish 99.0.0
  export MACELIUM_HARNESS_STUB_SETUP=
  run_tty '' "$eof" -- "$bin/macelium" resolve
  assert_order "$out" "macelium $version → 99.0.0 available." "✔ Upgrade macelium, then proceed" "==> Installing macelium 99.0.0" "Upgraded macelium to"
  assert_not_contains "$out" brew
  assert_contains "$STUB_LOG" "macelium-99.0.0 resolve tty=yes skip= from=$version"
  assert_current 99.0.0
}

test_upgrade_linux_going_on_without_it_or_failing_leaves_macelium_as_it_was() {
  installed_linux
  publish 99.0.0
  run_tty "$down" "$eof" -- "$bin/macelium" resolve
  assert_order "$out" "macelium $version → 99.0.0 available." "✔ Proceed without upgrading"
  assert_current "$version"
  echo damaged >>"$sandbox/releases/99.0.0/macelium_linux_amd64.tar.gz"
  echo damaged >>"$sandbox/releases/99.0.0/macelium_linux_arm64.tar.gz"
  run_tty '' -- "$bin/macelium" resolve
  assert_status 3
  assert_contains "$out" "stopped: macelium was not upgraded: the download doesn't match the release's checksums"
  assert_current "$version"
  rm "$sandbox/releases/latest"
  run_tty "$eof" -- "$bin/macelium" resolve
  assert_contains "$out" "could not check for a newer macelium: "
}

test_upgrade_linux_a_development_build_offers_none() {
  installed_linux
  unset MACELIUM_HARNESS_TEND
  publish 99.0.0
  run_tty "$eof" -- "$bin/macelium" resolve
  assert_not_contains "$out" 99.0.0
}

test_upgrade_linux_a_newer_contract_names_the_way_to_upgrade() {
  installed_linux
  export MACELIUM_HARNESS_TEND=
  mkdir -p "$HOME/.config/macelium"
  echo "contract 99" >"$HOME/.config/macelium/contract"
  run diff
  assert_status 3
  # shellcheck disable=SC2016 # the message's own backticks
  assert_contains "$err" 'upgrade macelium (`curl -fsSL https://github.com/dbaggott/macelium/releases/latest/download/install.sh | bash`)'
  assert_not_contains "$err" brew
  export MACELIUM_HARNESS_TEND=1
  run_tty -- "$tool" diff
  assert_contains "$out" "No newer macelium is available."
  rm "$sandbox/releases/latest"
  run_tty -- "$tool" diff
  assert_contains "$out" "No newer macelium is known to be available: the check for one failed: "
  assert_not_contains "$out" Homebrew
}

test_upgrade_linux_twice_leaves_the_timer_and_the_guard_hooks_working() {
  installed_linux
  export STUB_SYSTEMD=$sandbox/systemd
  run_tty y -- "$bin/macelium" resolve
  assert_status 0
  local v service=$HOME/.config/systemd/user/macelium.service
  for v in 98.0.0 99.0.0; do
    publish "$v"
    run_tty '' "$eof" -- "$bin/macelium" resolve
    assert_current "$v"
  done
  [[ ! -e $versions/98.0.0 ]] || fail "98.0.0 is left"
  if grep -rn "$versions" "$HOME/.config" "$HOME/.local/state/macelium/shell" "$state/.git/hooks" "$HOME"/.*rc* 2>/dev/null; then fail "names a version's folder"; fi

  local start
  start=$(sed -n 's/^ExecStart=//p' "$service")
  : >"$STUB_LOG"
  rm -f "$HOME/.local/state/macelium/last-check"
  ${start//%h/$HOME} >"$out" 2>&1 </dev/null
  assert_contains "$STUB_LOG" "macelium-99.0.0 scheduled-check"
  assert_contains "$out" " guard=clean drift_check=clean "

  echo fine >"$state/file"
  git -C "$state" add file
  # Without the machine's own macelium, if any.
  PATH=$sandbox/bin:/usr/bin:/bin git -C "$state" -c user.name=t -c user.email=t@example.com commit -q -m file 2>"$sandbox/hook" || fail "the hook: $(cat "$sandbox/hook")"
  assert_contains "$STUB_LOG" "macelium-99.0.0 guard-scan"
}
