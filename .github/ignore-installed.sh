#!/usr/bin/env bash
# Records the App Store apps and VS Code extensions this Mac has, and the
# settings of macelium's catalog it sets, as ignored, in
# ~/.config/macelium/ignored, so macelium plan reports none of them. For a CI
# runner, whose image may come with some.
set -euo pipefail

# The PATH macelium gives brew, which finds the editor on it.
export PATH=$PATH:/usr/local/bin
record=~/.config/macelium/ignored
mkdir -p "$(dirname "$record")"
{
  for receipt in /Applications/*.app/Contents/_MASReceipt; do
    [[ -e $receipt ]] || continue
    app=${receipt%/Contents/_MASReceipt}
    printf 'mas:%s\t%s\n' "$(mdls -raw -name kMDItemAppStoreAdamID "$app")" "$(basename "$app" .app)"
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
