package brew

import (
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

// pinFlag returns the flag brew pin takes for the entry's kind, or "" for one
// Homebrew can't pin, such as a tap.
func (e entryRef) pinFlag() string {
	for kind, flag := range pinFlags {
		if leaveWords[kind] == e.word {
			return flag
		}
	}
	return ""
}

// listPinned returns the packages of flag's kind that are pinned, without
// their taps, as brew list names them, or why it could not tell.
func listPinned(flag string) (names []string, why string) {
	out, status := run.Capture(nil, "brew", "list", "--pinned", flag)
	if status != 0 {
		return nil, run.Failure("brew list --pinned "+flag, out, status)
	}
	return strings.Fields(out), ""
}

// whileUnpinned runs argv, a step that uninstalls or reinstalls the package e
// names, with the package unpinned: Homebrew skips a pinned one, and exits 0
// all the same. A package that was pinned is pinned again when it is to stay:
// when stays is set, or when the step fails. It reports whether every step
// succeeded, and doesn't run argv when the package can't be unpinned.
func whileUnpinned(x component.Executor, e entryRef, stays bool, argv ...string) bool {
	flag, pinned := e.pinFlag(), false
	if flag != "" {
		names, why := listPinned(flag)
		if why != "" {
			x.FailedStep("brew list --pinned "+flag, why)
			return false
		}
		pinned = slices.ContainsFunc(names, func(n string) bool { return skipName(n) == skipName(e.name) })
	}
	if pinned && !logged(x, "brew", "unpin", flag, e.name) {
		return false
	}
	ok := logged(x, argv...)
	if pinned && (stays || !ok) {
		ok = logged(x, "brew", "pin", flag, e.name) && ok
	}
	return ok
}

// logged runs argv as a logged step named for it, and reports whether it
// succeeded.
func logged(x component.Executor, argv ...string) bool {
	return x.LoggedStep(strings.Join(argv, " "), argv...) == 0
}
