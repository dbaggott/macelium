package guard

import (
	"fmt"
	"io"
	"strings"

	"github.com/dbaggott/macelium/internal/secrets"
)

// Version is the version of the hooks this macelium writes, in each one's
// marker line. Raise it whenever a hook's text changes.
const Version = 2

// markerPrefix starts the line that marks a hook as macelium's.
const markerPrefix = "# macelium-guard v"

// Hooks are the hooks the guard installs, in the order it reports them.
var Hooks = []string{"pre-commit", "pre-push"}

// The text the two hooks share: the marker, then what runs the hook the
// guard replaced, and scan, which runs macelium's scan. It takes the tree
// from where git runs it, so a commit or push from a linked worktree scans
// that worktree.
const header = `#!/bin/bash
` + markerPrefix + `%d
# macelium installs this hook, and reinstalls it when it differs from what
# macelium writes. It %s
# A %[3]s hook it replaced runs first, as %[3]s.local, and its failure
# fails this one.
set -u
PATH=$PATH:%[5]s
here=$(dirname "$0")
root=$(git rev-parse --show-toplevel) || exit
if ! command -v macelium >/dev/null; then
  echo "macelium-guard: macelium is not installed, or not on PATH, so the %[4]s is refused. To go on without its secret scan, delete macelium's pre-commit and pre-push hooks in $here." >&2
  exit 1
fi

# Takes guard-scan's arguments after the tree, and exits when the scan finds
# a secret or fails.
scan() {
  macelium guard-scan "$root" "$@"
  case $? in
    0) ;;
    3) echo "macelium-guard: betterleaks found what look like secrets, so the %[4]s is refused" >&2; exit 1 ;;
    *) echo "macelium-guard: macelium failed to scan $root, so the %[4]s is refused" >&2; exit 1 ;;
  esac
}
`

const preCommit = `
if [[ -x $here/pre-commit.local ]]; then
  "$here/pre-commit.local" "$@" || exit
fi
scan staged
`

// pre-push reads the refs pushed on stdin, a line each: the local ref and
// its commit, then the remote ref and its commit. A deletion's local commit
// is all zeros, and has nothing to scan.
const prePush = `
input=$(cat)
if [[ -x $here/pre-push.local ]]; then
  if [[ -n $input ]]; then printf '%s\n' "$input"; fi | "$here/pre-push.local" "$@" || exit
fi
while read -r _ sha _ _; do
  [[ -z $sha || $sha =~ ^0+$ ]] && continue
  scan pushed "$sha" "$1"
done <<<"$input"
`

// The exit status of a scan that finds a secret, apart from the 1 of one
// that fails.
const foundStatus = 3

// Scan is what the hooks run, as `macelium guard-scan <tree> <what>`: it
// scans the repo at tree for secrets, in what args name, "staged" for what
// its index adds, or "pushed <commit> <remote>" for the commits from commit
// that the remote lacks, each passing over what that index's or commit's
// secrets.IgnoreFile names. It prints what it finds, or why it could not
// scan, to w, and returns 0 for nothing found, 3 for something, and 1 when
// it could not scan.
func Scan(w io.Writer, tree string, args []string) int {
	var found []secrets.Finding
	var err error
	switch {
	case len(args) == 1 && args[0] == "staged":
		found, err = secrets.Staged(tree)
	case len(args) == 3 && args[0] == "pushed":
		found, err = secrets.Commits(tree, args[1], args[1], "--not", "--remotes="+args[2])
	default:
		err = fmt.Errorf("guard-scan takes staged, or pushed <commit> <remote>, not %q", strings.Join(args, " "))
	}
	if err != nil {
		fmt.Fprintln(w, err)
		return 1
	}
	if len(found) == 0 {
		return 0
	}
	fmt.Fprintln(w, secrets.Report(found))
	return foundStatus
}

// Script returns the text this macelium writes for the hook name, which looks
// for macelium in the folders of path after those of PATH.
func Script(name, path string) string {
	switch name {
	case "pre-commit":
		return fmt.Sprintf(header, Version, "scans what each commit takes for secrets.", name, "commit", path) + preCommit
	case "pre-push":
		return fmt.Sprintf(header, Version, "scans the commits each push sends that the remote lacks for secrets.", name, "push", path) + prePush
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
