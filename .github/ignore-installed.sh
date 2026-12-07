#!/usr/bin/env bash
# Records the apps in /Applications and VS Code extensions this Mac has, and the
# settings of macelium's catalog it sets, as ignored, in
# ~/.config/macelium/ignored, so macelium plan reports none of them. For a CI
# runner, whose image may come with some.
set -euo pipefail

if [[ -z ${GITHUB_ACTIONS:-} ]]; then
  echo "ignore-installed.sh replaces ~/.config/macelium/ignored, so it runs only in GitHub Actions" >&2
  exit 1
fi

# The PATH macelium gives brew, which finds the editor on it.
export PATH=$PATH:/usr/local/bin
record=~/.config/macelium/ignored
mkdir -p "$(dirname "$record")"
{
  for app in /Applications/*.app; do
    id=$(plutil -extract CFBundleIdentifier raw "$app/Contents/Info.plist" 2>/dev/null) || continue
    printf 'app:%s\t%s\n' "$id" "$(basename "$app" .app)"
  done
  brew bundle dump --vscode --file=- | sed -nE $'s/^vscode "(.*)"$/vscode:\\1\t\\1/p'
  while IFS=$'\t' read -r host domain key _; do
    case $host in
      user) defaults read "$domain" "$key" &>/dev/null && printf 'macos:%s:%s\t%s\n' "$domain" "$key" "$key" ;;
      current-host) defaults -currentHost read "$domain" "$key" &>/dev/null && printf 'macos:current-host:%s:%s\t%s\n' "$domain" "$key" "$key" ;;
    esac || continue
  done <"$(dirname "${BASH_SOURCE[0]}")/../internal/catalog/testdata/defaults.tsv"
} >"$record"
cat "$record"
