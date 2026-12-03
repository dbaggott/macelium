package guard

import (
	"fmt"
	"strings"
)

// Version is the version of the hooks this macelium writes, in each one's
// marker line. Raise it whenever a hook's text changes.
const Version = 1

// markerPrefix starts the line that marks a hook as macelium's.
const markerPrefix = "# macelium-guard v"

// Hooks are the hooks the guard installs, in the order it reports them.
var Hooks = []string{"pre-commit", "pre-push"}

// The text the two hooks share: the marker, then what runs the hook the
// guard replaced and checks the allowlist. A hook calls gitleaks itself,
// so it keeps working without macelium. It takes the tree from where git
// runs it, so a commit or push from a linked worktree scans that worktree
// and reads its .gitleaksignore. gitleaks exits 3 for a finding, so a
// failure to scan says so.
const header = `#!/bin/bash
` + markerPrefix + `%d
# macelium installs this hook, and reinstalls it when it differs from what
# macelium writes. It %s
# A %[3]s hook it replaced runs first, as %[3]s.local, and its failure
# fails this one.
set -u
PATH=$PATH:/opt/homebrew/bin:/usr/local/bin
here=$(dirname "$0")
root=$(git rev-parse --show-toplevel) || exit
if ! command -v gitleaks >/dev/null; then
  echo "macelium-guard: gitleaks is not installed, or not on PATH, so the %[4]s is refused: brew install gitleaks" >&2
  exit 1
fi

# Takes gitleaks's arguments. Scans the tree, reading its allowlist, and
# exits when gitleaks finds a secret or fails.
scan() {
  gitleaks git "$@" --no-banner --redact --verbose --log-level warn --exit-code 3 --gitleaks-ignore-path "$root" "$root"
  case $? in
    0) ;;
    3) echo "macelium-guard: gitleaks found what look like secrets, so the %[4]s is refused" >&2; exit 1 ;;
    *) echo "macelium-guard: gitleaks failed to scan $root, so the %[4]s is refused" >&2; exit 1 ;;
  esac
}

# Takes what the %[4]s takes of the allowlist: staged, or committed. Exits
# when an allowlist file differs from that, since gitleaks reads the one in
# the working tree.
allowlist() {
  local changes
  changes=$(git -C "$root" status --porcelain --ignored -- .gitleaksignore .gitleaks.toml) || exit
  if [[ $1 == staged ]]; then
    changes=$(grep -v '^[MTADRC] ' <<<"$changes")
  fi
  changes=$(cut -c 4- <<<"$changes" | paste -sd , -)
  if [[ -n $changes ]]; then
    echo "macelium-guard: $root has changes to the secret scan's allowlist that are not $1, which gitleaks would read: $changes; the %[4]s is refused" >&2
    exit 1
  fi
}
`

const preCommit = `
if [[ -x $here/pre-commit.local ]]; then
  "$here/pre-commit.local" "$@" || exit
fi
allowlist staged
scan --pre-commit --staged
`

// pre-push reads the refs pushed on stdin, a line each: the local ref and
// its commit, then the remote ref and its commit. A deletion's local commit
// is all zeros, and has nothing to scan.
const prePush = `
input=$(cat)
if [[ -x $here/pre-push.local ]]; then
  if [[ -n $input ]]; then printf '%s\n' "$input"; fi | "$here/pre-push.local" "$@" || exit
fi
allowlist committed
while read -r _ sha _ _; do
  [[ -z $sha || $sha =~ ^0+$ ]] && continue
  scan "--log-opts=$sha --not --remotes=$1"
done <<<"$input"
`

// Script returns the text this macelium writes for the hook name.
func Script(name string) string {
	switch name {
	case "pre-commit":
		return fmt.Sprintf(header, Version, "scans what each commit takes for secrets.", name, "commit") + preCommit
	case "pre-push":
		return fmt.Sprintf(header, Version, "scans the commits each push sends that the remote lacks for secrets.", name, "push") + prePush
	}
	panic("guard: no hook " + name)
}

// marker returns the version a hook's marker line names, as written, and
// whether it has the line, which makes it macelium's.
func marker(text string) (string, bool) {
	for _, line := range strings.Split(text, "\n") {
		if v, ok := strings.CutPrefix(line, markerPrefix); ok {
			return v, true
		}
	}
	return "", false
}
