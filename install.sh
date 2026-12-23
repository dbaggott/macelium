#!/bin/bash
# Installs macelium, or upgrades it, then hands over to macelium setup, which
# finds or creates the state repo and sets the machine up from it. On a Mac it
# installs through Homebrew, which it installs when it is missing. On Linux it
# installs for this user alone, with no root:
#   curl -fsSL https://github.com/dbaggott/macelium/releases/latest/download/install.sh | bash
# or, naming the state repo:
#   curl -fsSL https://github.com/dbaggott/macelium/releases/latest/download/install.sh | bash -s <owner>/<repo>|<git URL> [<path>]
#
# Bash reads this script from the pipe as it runs it, so the whole of it is
# one function, called on the last line, and every step that can prompt
# reads /dev/tty, since stdin is the pipe. Written for the bash macOS ships,
# 3.2, and on Linux for BusyBox's commands too.

install_macelium() {
  set -uo pipefail

  has_terminal() {
    (: </dev/tty) 2>/dev/null && return 0
    echo "install.sh: needs a terminal for its prompts" >&2
    return 1
  }

  # How macelium's output looks (internal/ui), for what install.sh says
  # before macelium is installed: step says what it is doing now, and
  # finished what is done, or already was.
  local bold='' green='' reset=''
  if [[ -t 1 ]]; then
    bold=$'\033[1m' reset=$'\033[0m'
    [[ -n ${NO_COLOR:-} ]] || green=$'\033[38;5;34m'
  fi
  step() { printf '%s==> %s%s\n' "$bold" "$1" "$reset"; }
  finished() { printf '%s✔%s %s\n' "$green" "${green:+$reset}" "$1"; }

  # Sets brew to the first of the prefixes Homebrew installs to that holds
  # it, or to nothing.
  local brew=''
  find_brew() {
    local prefix
    for prefix in /opt/homebrew /usr/local; do
      if [[ -x $prefix/bin/brew ]]; then
        brew=$prefix/bin/brew
        return
      fi
    done
  }

  # macelium's spinner (internal/term, Spinner), which install.sh runs before
  # macelium is installed.
  local spinner=('n  ' 'T  ' 'T  ' '/  ' '_. ' '., ' ' o ' ' n ' ' T ' ' T ' ' \ ' '._ ' ',. ' 'o  ')

  # Takes what is being done, and redraws it on the cursor's line, led by the
  # spinner and followed by the time so far, until killed or this run exits.
  spin() {
    local frame=0 start=$SECONDS elapsed
    while kill -0 "$$" 2>/dev/null; do
      elapsed=$((SECONDS - start))
      printf '\r\033[K  %s %s... %dm%02ds' "${spinner[frame % ${#spinner[@]}]}" "$1" $((elapsed / 60)) $((elapsed % 60))
      ((frame++))
      sleep 0.15
    done
  }

  # Takes what is being done and a command. Runs the command while the
  # spinner turns, setting spun to its output, which is shown only when it
  # fails.
  local spun
  with_spinner() {
    local label=$1 spinner_pid output status
    shift
    output=$(mktemp) || return 1
    spin "$label" >/dev/tty &
    spinner_pid=$!
    "$@" >"$output" 2>&1
    status=$?
    kill "$spinner_pid" 2>/dev/null
    wait "$spinner_pid" 2>/dev/null
    printf '\r\033[K' >/dev/tty
    spun=$(cat "$output")
    rm -f "$output"
    ((status == 0)) || printf '%s\n' "$spun" >&2
    return "$status"
  }

  # Installs the Command Line Tools, which Homebrew's installer needs, unless
  # they are installed, the way that installer does but with the spinner,
  # since softwareupdate shows no progress while it downloads and installs
  # them. When softwareupdate offers none, Homebrew's installer is left to
  # install them.
  install_command_line_tools() {
    local placeholder=/tmp/.com.apple.dt.CommandLineTools.installondemand.in-progress label
    xcode-select -p >/dev/null 2>&1 && return 0
    # softwareupdate lists the tools only while this file exists.
    touch "$placeholder"
    with_spinner "Finding the Command Line Tools for Xcode" softwareupdate -l
    label=$(sed -n 's/^ *\* Label: \(Command Line Tools.*\)$/\1/p' <<<"$spun" | sort -V | tail -n 1)
    if [[ -z $label ]]; then
      rm -f "$placeholder"
      echo "Command Line Tools for Xcode: Homebrew's installer installs them, and macOS shows no progress while it does, which can take 15 minutes or more"
      return 0
    fi
    step "Installing $label"
    echo "    macOS shows no progress for this download, and it can take 15 minutes or more."
    # shellcheck disable=SC2024 # the terminal is sudo's input, not a file it writes
    sudo -v </dev/tty || {
      rm -f "$placeholder"
      echo "install.sh: stopped: installing the Command Line Tools needs sudo" >&2
      return 1
    }
    # One sudo for both, since the install can outlast sudo's cached
    # credentials.
    # shellcheck disable=SC2016 # $1 is the inner shell's
    if ! with_spinner "Installing $label" sudo -n /bin/sh -c \
      'softwareupdate -i "$1" && xcode-select --switch /Library/Developer/CommandLineTools' sh "$label"; then
      rm -f "$placeholder"
      echo "install.sh: stopped: installing $label failed" >&2
      return 1
    fi
    rm -f "$placeholder"
    finished "$label: installed"
  }

  # Upgrades macelium when its tap has a newer one, and says which version
  # this run goes on with. brew upgrade refreshes the tap first, as it does
  # for any command naming a tap's formula unless it did so in the last five
  # minutes, and leaves a macelium that is the latest as it is.
  upgrade_macelium() {
    local before after
    before=$(brew list --versions dbaggott/tap/macelium)
    if ! with_spinner "Upgrading macelium if a newer one is out" brew upgrade dbaggott/tap/macelium; then
      echo "install.sh: stopped: brew upgrade dbaggott/tap/macelium failed" >&2
      return 1
    fi
    after=$(brew list --versions dbaggott/tap/macelium)
    if [[ $after == "$before" ]]; then
      finished "macelium: already installed, the latest version (${after##* })"
    else
      finished "macelium: upgraded from ${before##* } to ${after##* }"
    fi
  }

  # Taps dbaggott/tap, trying again after a wait when the clone fails. For
  # some seconds after a push to the tap, GitHub has refused anonymous clones
  # of it (observed in CI, right after a release wrote the formula).
  tap_macelium() {
    local attempt
    for attempt in 1 2 3 4; do
      brew tap dbaggott/tap && return 0
      ((attempt < 4)) || break
      echo "Tapping dbaggott/tap failed; trying again in 10 seconds"
      sleep 10
    done
    echo "install.sh: stopped: brew tap dbaggott/tap failed" >&2
    return 1
  }

  # Installs Homebrew and macelium, each unless it already is, and upgrades
  # a macelium already installed to the latest. Leaves brew, and so
  # macelium, on PATH.
  install_tools() {
    if command -v brew >/dev/null; then
      finished "Homebrew: already installed"
    else
      find_brew
      if [[ -n $brew ]]; then
        finished "Homebrew: already installed"
      else
        install_command_line_tools || return 1
        step "Installing Homebrew"
        /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)" </dev/tty || {
          echo "install.sh: stopped: the Homebrew installer failed" >&2
          return 1
        }
        find_brew
        if [[ -z $brew ]]; then
          echo "install.sh: stopped: no brew in /opt/homebrew or /usr/local after Homebrew's installer" >&2
          return 1
        fi
      fi
      eval "$("$brew" shellenv bash)"
    fi

    if brew list --formula dbaggott/tap/macelium >/dev/null 2>&1; then
      upgrade_macelium || return 1
    else
      tap_macelium || return 1
      step "Installing macelium"
      brew install dbaggott/tap/macelium </dev/tty || {
        echo "install.sh: stopped: brew install dbaggott/tap/macelium failed" >&2
        return 1
      }
    fi
  }

  # Whether the release in the folder is of the version, and runs here.
  runs_here() {
    [[ $("$1/macelium" --version 2>&1) == "macelium $2" ]] && "$1/chezmoi" --version >/dev/null 2>&1
  }

  # Downloads the version's archive for the architecture, checks it, and puts
  # it whole in its folder among the versions.
  unpack_release() {
    local version=$1 arch=$2 versions=$3 archive=macelium_linux_$2.tar.gz url=$releases/download/v$1 want got
    mkdir -p "$versions" && staging=$(mktemp -d "$versions/.new.XXXXXX") || return 1
    trap 'rm -rf "$staging"' EXIT
    if ! with_spinner "Downloading macelium $version" \
      curl -fsSL --fail-early -o "$staging/checksums.txt" "$url/checksums.txt" -o "$staging/$archive" "$url/$archive"; then
      echo "install.sh: stopped: downloading macelium $version failed" >&2
      return 1
    fi
    want=$(awk -v name="$archive" '$2 == name { print $1 }' "$staging/checksums.txt")
    got=$(sha256sum "$staging/$archive")
    if [[ -z $want || ${got%% *} != "$want" ]]; then
      echo "install.sh: stopped: the download doesn't match the release's checksums" >&2
      return 1
    fi
    # -o, so that root's files are root's, not the archive's owner's.
    if ! { mkdir "$staging/$version" && tar -xozf "$staging/$archive" -C "$staging/$version"; }; then
      echo "install.sh: stopped: unpacking macelium $version failed" >&2
      return 1
    fi
    if ! runs_here "$staging/$version" "$version"; then
      echo "install.sh: stopped: macelium $version doesn't run here" >&2
      return 1
    fi
    # What is there, if anything, doesn't run.
    rm -rf "${versions:?}/$version" && mv "$staging/$version" "$versions/$version" || return 1
    rm -rf "$staging"
  }

  # Installs macelium, or upgrades it, in ~/.local, laid out as macelium's own
  # upgrade lays it out (internal/release): a folder for each version, holding
  # macelium and the chezmoi it runs, and a link to the current one's macelium,
  # which one rename replaces, so that whatever fails leaves the version there
  # was. Then hands over to its setup.
  install_on_linux() {
    local releases=https://github.com/dbaggott/macelium/releases
    local versions=$HOME/.local/lib/macelium bin=$HOME/.local/bin
    local link=$bin/macelium arch version before='' old
    if ! command -v git >/dev/null; then
      echo "install.sh: needs git. Install it with your package manager, such as sudo apt install git, then run install.sh again" >&2
      return 1
    fi
    arch=$(uname -m)
    case $arch in
      x86_64 | amd64) arch=amd64 ;;
      aarch64 | arm64) arch=arm64 ;;
      *)
        echo "install.sh: stopped: macelium has no build for Linux on $arch, only on x86_64 and arm64" >&2
        return 1
        ;;
    esac
    # GitHub redirects to the latest release's tag.
    version=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$releases/latest")
    version=${version##*/tag/v}
    if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
      echo "install.sh: stopped: couldn't find macelium's latest release" >&2
      return 1
    fi

    [[ ! -x $link ]] || before=$("$link" --version 2>/dev/null)
    before=${before#macelium }
    if [[ $before == "$version" && $(readlink "$link") == "$versions/$version/macelium" ]] && runs_here "$versions/$version" "$version"; then
      finished "macelium: already installed, the latest version ($version)"
    else
      # It is there when only the link failed last time.
      runs_here "$versions/$version" "$version" || unpack_release "$version" "$arch" "$versions" || return 1
      # mv moves it into a folder of the link's name, so where it went is checked.
      if ! { mkdir -p "$bin" && ln -s "$versions/$version/macelium" "$link.new.$$" && mv -f "$link.new.$$" "$link" &&
        [[ $(readlink "$link") == "$versions/$version/macelium" ]]; }; then
        rm -f "$link.new.$$"
        echo "install.sh: stopped: linking $link to macelium $version failed" >&2
        return 1
      fi
      # All but this version and the one it replaces, which can be running.
      for old in "$versions"/* "$versions"/.new.*; do
        [[ $old == "$versions/$version" || $old == "$versions/$before" ]] || rm -rf "$old"
      done
      if [[ -z $before || $before == "$version" ]]; then
        finished "macelium: installed, version $version"
      else
        finished "macelium: upgraded from $before to $version"
      fi
    fi
    [[ :$PATH: == *:"$bin":* ]] || echo "Add ~/.local/bin to your PATH to run macelium."
    # It is the latest.
    MACELIUM_SKIP_SELF_UPGRADE=1 exec "$link" setup "$@" </dev/tty
  }

  has_terminal || return 1
  if [[ $(uname -s) == Linux ]]; then
    install_on_linux "$@"
    return
  fi

  install_tools || return 1
  # A tap whose formula is not yet the release this script came from, or
  # that brew did not refresh, can install a macelium from before setup.
  if ! macelium help setup >/dev/null 2>&1; then
    echo "install.sh: stopped: the macelium Homebrew installed has no setup command; run brew update && brew upgrade dbaggott/tap/macelium, then install.sh again" >&2
    return 1
  fi
  # install_tools has just checked for a newer macelium.
  MACELIUM_SKIP_SELF_UPGRADE=1 exec macelium setup "$@" </dev/tty
}

install_macelium "$@"
