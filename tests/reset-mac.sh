#!/bin/bash
# Deletes your macelium-state repo from GitHub and removes macelium from this
# Mac, so that install.sh can be tested again from the start. It lists what it
# will delete, and deletes nothing until you type the repo's name.
#
# This Mac's own files in ~/.config/macelium, such as Brewfile.local, go too.
# It leaves what macelium shares with the rest of the Mac: your dotfiles and
# their .local files, the packages and macOS settings macelium applied, Touch
# ID for sudo, chezmoi, gh, gitleaks and mise, gh's sign-in, and the
# dbaggott/tap tap. Testing a Mac that never had those takes a VM; there,
# --repo-only, run anywhere gh is signed in, is the rest of the reset.
#
# Usage: tests/reset-mac.sh [--repo-only]
#   --repo-only  delete only the GitHub repo
set -euo pipefail

formula=dbaggott/tap/macelium

stop() {
  printf 'reset-mac.sh: %s\nNothing was deleted.\n' "$1" >&2
  exit 1
}

lower() { tr '[:upper:]' '[:lower:]' <<<"$1"; }

repo_only=
case $#:${1:-} in
  0:) ;;
  1:--repo-only) repo_only=1 ;;
  *) stop "usage: tests/reset-mac.sh [--repo-only]" ;;
esac

login=$(gh api --hostname github.com user --jq .login) || stop "gh can't say who is signed in to github.com"
[[ -n $login ]] || stop "gh can't say who is signed in to github.com"
repo=$login/macelium-state

# GitHub answers for a renamed repo under its old name, so the name it gives
# back decides whether this is the repo asked for.
found=
if answer=$(gh api --hostname github.com "repos/$repo" \
  --jq '"\(.full_name) \(.visibility), created \(.created_at), last pushed \(.pushed_at)"' 2>&1); then
  [[ $(lower "${answer%% *}") == "$(lower "$repo")" ]] || stop "GitHub answers for $repo with another repo: $answer"
  found=1
elif [[ $answer != *"(HTTP 404)"* ]]; then
  stop "couldn't look up $repo: $answer"
fi

# Succeeds when what is at setup's default path, if anything, is a clone of
# $repo, or a state repo with no remote, as setup leaves it when stopped
# before it publishes.
check_clone() {
  local url
  [[ -e ~/.local/share/macelium/macelium-state ]] || return 0
  if url=$(git --git-dir ~/.local/share/macelium/macelium-state/.git config --get remote.origin.url); then
    [[ $(lower "${url%.git}") == *github.com[:/]"$(lower "$repo")" ]]
  else
    [[ -f ~/.local/share/macelium/macelium-state/macelium.conf ]]
  fi
}

present=()
installed=
# Set when chezmoi has a config, which is then macelium's. Without one,
# chezmoi's state can be that of a setup that is not.
chezmoi_config=
if [[ -z $repo_only ]]; then
  [[ $HOME == /?* ]] || stop "HOME is not an absolute path"
  [[ -z ${XDG_CONFIG_HOME:-}${XDG_DATA_HOME:-} ]] ||
    stop "XDG_CONFIG_HOME or XDG_DATA_HOME is set, and this script knows only the default directories"
  for config in ~/.config/chezmoi/chezmoi.{toml,yaml,json,jsonc}; do
    [[ -e $config ]] || continue
    source=$(chezmoi source-path) || stop "chezmoi can't say what source $config names"
    [[ $source/ == ~/.local/share/macelium/macelium-state/* ]] ||
      stop "chezmoi's source is $source, not in ~/.local/share/macelium/macelium-state"
    chezmoi_config=1
    present+=("$config")
  done
  check_clone || stop "$HOME/.local/share/macelium/macelium-state is not a clone of $repo"
  if [[ -n $chezmoi_config && -e ~/.config/chezmoi/chezmoistate.boltdb ]]; then
    present+=(~/.config/chezmoi/chezmoistate.boltdb)
  fi
  # ~/.config/macelium's files one by one, as they can be written by hand.
  for path in ~/.local/share/macelium/macelium-state ~/.config/macelium ~/.config/macelium/* \
    ~/.local/state/macelium ~/Library/Logs/macelium-{apply,bootstrap,drift,resolve,setup}.log; do
    if [[ -e $path || -L $path ]]; then present+=("$path"); fi
  done
  if command -v brew >/dev/null && brew list --formula "$formula" >/dev/null 2>&1; then installed=1; fi
fi

if [[ -z $found$installed && ${#present[@]} == 0 ]]; then
  echo "Nothing to delete."
  exit 0
fi

echo "This deletes, for good:"
if [[ -n $found ]]; then
  echo "  GitHub repo  $answer"
else
  echo "  (no $repo on GitHub that gh can see)"
fi
if [[ -n $installed ]]; then echo "  Homebrew     $formula and its service"; fi
for path in ${present[@]+"${present[@]}"}; do
  echo "  This Mac     $path"
done
echo
if [[ -n $found ]]; then
  echo "If $repo is the state repo you really use, every Mac set up from it loses it."
fi
printf 'Type %s to go ahead: ' "$repo"
typed=
read -r typed || echo
[[ $typed == "$repo" ]] || stop "not confirmed"

# First, as the step most likely to be refused: gh needs the delete_repo scope.
if [[ -n $found ]]; then
  gh repo delete "github.com/$repo" --yes || stop "gh couldn't delete $repo"
fi
[[ -z $repo_only ]] || exit 0

if [[ -n $installed ]]; then
  brew services stop "$formula"
  # Homebrew would otherwise remove gh, chezmoi and the rest along with it.
  HOMEBREW_NO_AUTOREMOVE=1 brew uninstall --formula --force "$formula"
  brew untrust --formula "$formula"
fi
# chezmoi's config goes before the clone it names, so a run cut short can be
# run again. The directory can hold age keys, so it goes only when empty.
if [[ -n $chezmoi_config ]]; then
  rm -f ~/.config/chezmoi/chezmoi.{toml,yaml,json,jsonc} ~/.config/chezmoi/chezmoistate.boltdb
  rmdir ~/.config/chezmoi 2>/dev/null || true
fi
rm -rf ~/.local/share/macelium/macelium-state
rmdir ~/.local/share/macelium 2>/dev/null || true
rm -rf ~/.config/macelium ~/.local/state/macelium
rm -f ~/Library/Logs/macelium-{apply,bootstrap,drift,resolve,setup}.log
echo "Done."
