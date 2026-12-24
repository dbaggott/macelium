#!/usr/bin/env bash
# Installs a release GoReleaser built with install.sh, as a new Linux user
# does, in a container that has git, curl and none of Homebrew, chezmoi or gh,
# as a user with no root, and sets the machine up from the example at a git URL.
# Then again, with another chezmoi first on PATH. Then
# another clone changes a dotfile: the scheduled check finds it, a new shell says
# so, and once resolve has updated the machine nothing differs.
#
# The release is the one in <dist>, for this machine's architecture, or that
# of $DOCKER_DEFAULT_PLATFORM. curl in the container takes it for GitHub's
# latest.
#
# Usage: .github/e2e-install-linux.sh <dist> <ubuntu|alpine image>
set -euo pipefail

if [[ ${1:-} != --inside ]]; then
  if (($# != 2)); then
    echo "usage: .github/e2e-install-linux.sh <dist> <ubuntu|alpine image>" >&2
    exit 2
  fi
  root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
  dist=$(cd "$1" && pwd)
  case $2 in
    alpine*) install='apk add --no-cache bash curl expect git && adduser -D -s /bin/bash me' ;;
    *) install='apt-get update -q && apt-get install -yq --no-install-recommends ca-certificates curl expect git && useradd -m -s /bin/bash me' ;;
  esac
  image=$(printf 'FROM %s\nRUN %s\nUSER me\nWORKDIR /home/me\n' "$2" "$install" | docker build -q -)
  exec docker run --rm -v "$root:/macelium:ro" -v "$dist:/dist:ro" "$image" bash /macelium/.github/e2e-install-linux.sh --inside
fi

fail() {
  echo "e2e-install-linux: $*" >&2
  exit 1
}

[[ $(id -u) != 0 ]] || fail "it runs as root"
for command in brew chezmoi gh macelium; do
  ! command -v "$command" >/dev/null || fail "the container has $command"
done
for archive in /dist/macelium_linux_*.tar.gz; do
  [[ $(tar -tzf "$archive" | sort | tr '\n' ' ') == "LICENSE LICENSE-chezmoi chezmoi macelium " ]] || fail "$archive holds: $(tar -tzf "$archive")"
done

mkdir -p ~/stubs ~/other
version=$(sed -nE 's/.*"version":"([^"]+)".*/\1/p' /dist/metadata.json)
cat >~/stubs/curl <<EOF
#!/bin/bash
github=https://github.com/dbaggott/macelium/releases
args=()
for arg; do
  case \$arg in
    "\$github/latest") printf '%s' "\$github/tag/v$version"; exit ;;
    "\$github/download/v$version/"*) arg=file:///dist/\${arg##*/} ;;
  esac
  args+=("\$arg")
done
exec $(command -v curl) "\${args[@]}"
EOF
printf '#!/bin/bash\necho "$*" >>~/other/calls\nexit 1\n' >~/other/chezmoi
chmod +x ~/stubs/curl ~/other/chezmoi
export PATH=$HOME/stubs:$PATH

url=https://git.example.com/ci/state.git
git config --global user.name ci
git config --global user.email ci@example.com
git config --global init.defaultBranch main
git config --global url."file://$HOME/state.git".insteadOf "$url"
git init -q --bare state.git
cp -R /macelium/example src
mkdir -p src/home/private_Library
echo "for a Mac" >src/home/private_Library/left-off
git -C src init -q
git -C src add -A
git -C src commit -q -m example
git -C src push -q "$url" main

# Takes a log, and runs install.sh from a pipe, on a terminal.
run_install() {
  # shellcheck disable=SC2016 # the inner shell's
  expect /macelium/.github/setup.exp bash -c 'cat /macelium/install.sh | bash -s "$1"' _ "$url" | tee "$1"
}

run_install first.log
grep -qF " macelium: installed, version $version" first.log || fail "it doesn't say it installed $version"
grep -qF "Add ~/.local/bin to your PATH to run macelium." first.log || fail "it doesn't say to add ~/.local/bin to PATH"
grep -q "^Setup complete" first.log || fail "setup did not end"
[[ $(cat ~/.config/macelium-example/greeting) == "hello from the macelium example" ]] || fail "no greeting"

export PATH=$HOME/other:$HOME/.local/bin:$PATH
[[ $(macelium --version) == "macelium $version" ]] || fail "macelium --version: $(macelium --version)"
"$HOME/.local/lib/macelium/$version/chezmoi" --version
run_install again.log
grep -qF " macelium: already installed, the latest version ($version)" again.log || fail "it doesn't say it is installed"
[[ ! -e ~/Library ]] || fail "it wrote ~/Library"

# The user's own files, which the state repo lacks, so that nothing differs.
mkdir -p ~/.config/macelium
printf 'file:%s\n' .bashrc .profile .bash_logout .gitconfig >~/.config/macelium/ignored
macelium diff || fail "diff exited $? with nothing changed"

# Prints what a new shell says of drift, or nothing.
new_shell_says() { bash -i <<<exit 2>&1 | grep '^macelium: ' || true; }
[[ -z $(new_shell_says) ]] || fail "with nothing changed, a new shell says: $(new_shell_says)"

plain=home/dot_config/macelium-example/plain
git -C src pull -q --rebase "$url" main
echo "from another machine" >>"src/$plain"
git -C src commit -qam change
git -C src push -q "$url" HEAD:main
status=0
macelium scheduled-check --now || status=$?
[[ $status == 2 ]] || fail "scheduled-check exited $status"
[[ $(new_shell_says) == *" has drifted from state. 1 file differs. Run \`macelium resolve\`." ]] || fail "a new shell says: $(new_shell_says)"
expect /macelium/.github/setup.exp macelium resolve
cmp ~/.config/macelium-example/plain "src/$plain" || fail "resolve didn't update the dotfile"
macelium diff || fail "diff exited $? after resolve"
[[ -z $(new_shell_says) ]] || fail "after resolve, a new shell says: $(new_shell_says)"
[[ ! -e ~/Library ]] || fail "resolve wrote ~/Library"
[[ ! -e other/calls ]] || fail "it ran the other chezmoi: $(cat other/calls)"
echo "ok: installed macelium $version, $(uname -m)"
