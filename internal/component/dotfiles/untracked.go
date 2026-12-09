package dotfiles

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/chezmoistate"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
)

const untrackedLabel = "no longer tracked"

// unreadable is what a screen shows of a file that can't be read.
const unreadable = "(no permission to read it)"

// inspectUntracked returns the item of a file on this Mac whose path is retired
// and that the state repo lacks, with both sides' entries: the state repo's
// deletes it. With full, it reads what the item's screen shows.
func (c *Component) inspectUntracked(env *component.Env, rel string, full bool) (it component.Item, mac, repo component.Entry, err error) {
	target := filepath.Join(env.Home, rel)
	it = component.Item{
		Component: name, Kind: component.Modified, Key: targetID(rel), Noun: component.File,
		Current: "on this Mac", Declared: untrackedLabel, Target: target,
		Summary: path.Join("~", rel) + " (" + untrackedLabel + ")", Alone: true, Destructive: true,
	}
	mac = component.Entry{ID: it.Key, Value: it.Current, Edited: true, Ignore: ignored.Dotfile(rel)}
	repo = component.Entry{ID: it.Key, Value: it.Declared, Deletes: true, Ignore: mac.Ignore}
	c.untracked[target] = ""
	if !full {
		return it, mac, repo, nil
	}
	// Before the contents, so that an edit made in between shows as one.
	c.snapshot[target] = stateOf(target)
	data, err := os.ReadFile(target)
	if errors.Is(err, os.ErrPermission) {
		c.untracked[target] = unreadable
		return it, mac, repo, nil
	}
	c.untracked[target] = shownText(data)
	return it, mac, repo, err
}

// Untracked returns what the screen of a file that is no longer tracked shows of
// it, and whether target is one.
func (c *Component) Untracked(target string) (shown string, ok bool) {
	shown, ok = c.untracked[target]
	return shown, ok
}

// isText reports whether a file that holds data can be printed.
func isText[T string | []byte](data T) bool {
	s := string(data)
	return utf8.ValidString(s) && !strings.Contains(s, "\x00")
}

// shownText returns what a screen shows of a file that holds data: its text,
// without its trailing newlines and with any control character, which a terminal
// would act on, spelled out, or its size when it is not text.
func shownText(data []byte) string {
	if isText(data) {
		var b strings.Builder
		for _, r := range strings.TrimRight(string(data), "\n") {
			switch {
			case !unicode.IsControl(r), r == '\n', r == '\t':
				b.WriteRune(r)
			case r < 0x80:
				b.WriteString("^" + string(r^0x40))
			default:
				fmt.Fprintf(&b, "\\u%04x", r)
			}
		}
		return b.String()
	}
	if len(data) == 1 {
		return "(not text, 1 byte)"
	}
	return fmt.Sprintf("(not text, %d bytes)", len(data))
}

// untrackedToRemove returns those of decisions' files to delete from this Mac
// that are no longer tracked, which chezmoi does not manage, and those edited
// since they were shown.
func (c *Component) untrackedToRemove(decisions []component.Decision) (targets []string, failed []failure) {
	for _, d := range decisions {
		if _, ok := c.untracked[d.Target]; !ok || stateOf(d.Target) == absent {
			continue
		}
		if !c.asShown(d.Target) {
			failed = append(failed, failure{d.Target, editedSince})
			continue
		}
		targets = append(targets, d.Target)
	}
	return targets, failed
}

// removeUntracked deletes targets from this Mac, and returns those it did not.
// One that is a symlink is deleted, not what it leads to.
func (c *Component) removeUntracked(x component.Executor, env *component.Env, targets []string) []failure {
	var failed []failure
	for _, target := range targets {
		// Saving the copies can take a while.
		if !c.asShown(target) {
			failed = append(failed, failure{target, editedSince})
			continue
		}
		x.UI().Step("Removing " + component.Tilde(env.Home, target))
		if err := os.Remove(target); err != nil {
			failed = append(failed, failure{target, err.Error()})
			continue
		}
		// Left with chezmoi's record of it, the file would read as deleted here by
		// hand once the state repo has it again.
		if _, ok := c.recorded[target]; ok {
			if err := chezmoistate.Forget(target); err != nil {
				x.Warn(err.Error())
			}
		}
	}
	return failed
}
