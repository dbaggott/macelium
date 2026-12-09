package dotfiles

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
)

const untrackedLabel = "no longer tracked"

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
// without its trailing newlines, or its size when it is not text.
func shownText(data []byte) string {
	if isText(data) {
		return strings.TrimRight(string(data), "\n")
	}
	if len(data) == 1 {
		return "(not text, 1 byte)"
	}
	return fmt.Sprintf("(not text, %d bytes)", len(data))
}

// removeUntracked deletes from this Mac those of decisions' files that are no
// longer tracked, which chezmoi does not manage, and returns those it did not.
// One that is a symlink is deleted, not what it leads to.
func (c *Component) removeUntracked(x component.Executor, env *component.Env, decisions []component.Decision) []failure {
	var failed []failure
	for _, d := range decisions {
		if _, ok := c.untracked[d.Target]; !ok || stateOf(d.Target) == absent {
			continue
		}
		if !c.asShown(d.Target) {
			failed = append(failed, failure{d.Target, editedSince})
			continue
		}
		x.UI().Step("Removing " + component.Tilde(env.Home, d.Target))
		if err := os.Remove(d.Target); err != nil {
			failed = append(failed, failure{d.Target, err.Error()})
		}
	}
	return failed
}
