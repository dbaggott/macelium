#!/usr/bin/env bash
# Settles what this Mac has besides Homebrew's packages, in ~/.config/macelium,
# so macelium diff reports none of it: records the apps in /Applications, and
# the dotfiles the state repo lacks, as ignored, and lists the VS Code extensions in Brewfile.local, after what it
# has, and the settings of macelium's catalog that are set in macos.local.sh.
# For a CI runner, whose image may come with some.
set -euo pipefail

if [[ -z ${GITHUB_ACTIONS:-} ]]; then
  echo "settle-installed.sh replaces files in ~/.config/macelium, so it runs only in GitHub Actions" >&2
  exit 1
fi

# The PATH macelium gives brew, which finds the editor on it.
export PATH=$PATH:/usr/local/bin
local_files=~/.config/macelium
mkdir -p "$local_files"

for app in /Applications/*.app; do
  id=$(plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist" 2>/dev/null) || continue
  printf 'app:%s\t%s\n' "$id" "$(basename "$app" .app)"
done >"$local_files/ignored"

# Those of the dotfiles macelium looks for that the state repo lacks.
while IFS=$'\t' read -r file _; do
  if [[ -f ~/$file ]] && ! chezmoi source-path ~/"$file" </dev/null >/dev/null 2>&1; then
    echo "file:$file" >>"$local_files/ignored"
  fi
done <"$(dirname "${BASH_SOURCE[0]}")/../internal/component/dotfiles/testdata/sources.tsv"

brew bundle dump --vscode --file=- | { grep '^vscode ' || true; } >>"$local_files/Brewfile.local"

# Each in the type this Mac has it in, which need not be the catalog's.
while IFS=$'\t' read -r host domain key _; do
  case $host in
    user) at=() flag= ;;
    current-host) at=(-currentHost) flag='--current-host ' ;;
    *) continue ;;
  esac
  type=$(defaults ${at[@]+"${at[@]}"} read-type "$domain" "$key" 2>/dev/null) || continue
  value=$(defaults ${at[@]+"${at[@]}"} read "$domain" "$key")
  case $type in
    *boolean) type=bool value=$([[ $value == 1 ]] && echo true || echo false) ;;
    *integer) type=int ;;
    *float) type=float ;;
    *string) type=string ;;
    *) continue ;;
  esac
  printf "setting %s%s %s %s '%s'\n" "$flag" "$domain" "$key" "$type" "$value"
done <"$(dirname "${BASH_SOURCE[0]}")/../internal/catalog/testdata/defaults.tsv" >"$local_files/macos.local.sh"

tail -n +1 "$local_files/ignored" "$local_files/Brewfile.local" "$local_files/macos.local.sh"
