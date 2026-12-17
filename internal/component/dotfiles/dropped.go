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

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/syncrecord"
)

// droppedValue is the state repo's side of a dropped file.
const droppedValue = "no longer in the state repo"

// unreadable is what a screen shows of a file that can't be read.
const unreadable = "(no permission to read it)"

// Dropped is a file the state repo gave this Mac as last synced, and no longer
// does, as the last full Check read it.
type Dropped struct {
	// Shown is what its screen shows of it (shownText), when it was not
	// edited since the sync.
	Shown string
	// Edited is whether it was, and Edits what changed, when what was synced is
	// found to compare.
	Edited, Compared bool
	Edits            gitdiff.File
}

// isDropped reports whether an item is a dropped file.
func isDropped(item component.Item) bool {
	return item.Component == name && item.Declared == droppedValue
}

// inspectDropped returns the item of f, a dropped file, with both sides'
// entries: the state repo's deletes it. Removing it is the default when it is
// as last synced. Adding it back is offered when the state repo has no source
// for it, as for a new file (inspectNew). With full, it reads what the item's
// screen shows.
func (c *Component) inspectDropped(env *component.Env, f File, full bool) (it component.Item, mac, repo component.Entry, err error) {
	target := filepath.Join(env.Home, f.Rel)
	entry, _ := c.record.Get(target)
	var hash string
	if strings.HasPrefix(entry.Hash, "symlink:") {
		hash, _ = syncrecord.Hash(target)
	} else {
		hash, _ = targetSyncHash(target)
	}
	edited := hash != entry.Hash
	if f.AddBack {
		if it, mac, err = c.inspectNew(env, f.Rel, full); err != nil {
			return it, mac, repo, err
		}
	} else {
		it = component.Item{Component: name, Key: targetID(f.Rel), Noun: component.File, Target: target, LocalFile: localOf(f.Rel).shown()}
		mac = component.Entry{ID: it.Key, Ignore: ignored.Dotfile(f.Rel)}
	}
	it.Kind, it.Current, it.Declared = component.Modified, "on this Mac", droppedValue
	it.Summary = path.Join("~", f.Rel) + " (" + droppedValue + ")"
	it.Alone, it.Destructive, it.RestoreByDefault = true, true, !edited
	mac.Value, mac.Changed, mac.Stays = it.Current, component.ChangedInRepo, false
	if edited {
		mac.Changed = component.ChangedBoth
	}
	repo = component.Entry{ID: it.Key, Value: it.Declared, Deletes: true, Ignore: mac.Ignore}
	c.dropped[target] = Dropped{Edited: edited}
	if !full {
		return it, mac, repo, nil
	}
	if inNixStore(target) {
		mac.CannotFollow = target + " is a symlink into /nix/store"
		mac.CanShare = false
		c.linkNotes[target] = LinkNote{Target: path.Join("~", f.Rel), NixStore: true}
	} else if linfo, lerr := os.Lstat(target); lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
		if to, rerr := os.Readlink(target); rerr == nil {
			note := LinkNote{Target: path.Join("~", f.Rel), Dest: linkDisplayPath(env.Home, target, to), Removes: true, AddBack: f.AddBack && mac.CanShare}
			if f.AddBack {
				if nf, ok := c.newFiles[target]; ok && ((len(it.Secrets) > 0 && it.SecretsMove) || nf.KeepsIdentity) {
					note.LocalTarget, note.LocalDest = localLinkNote(env.Home, f.Rel)
				}
			}
			c.linkNotes[target] = note
		}
	}
	// Before the contents, so that an edit made in between shows as one.
	if _, ok := c.snapshot[target]; !ok {
		c.snapshot[target] = stateOf(target)
	}
	data, err := os.ReadFile(target)
	switch {
	case errors.Is(err, os.ErrPermission):
		c.dropped[target] = Dropped{Shown: unreadable, Edited: edited}
		return it, mac, repo, nil
	case err != nil:
		// A symlink that leads nowhere, or to a folder.
		c.dropped[target] = Dropped{Shown: "(" + stateOf(target) + ")", Edited: edited}
		return it, mac, repo, nil
	}
	d := Dropped{Shown: shownText(data), Edited: edited}
	if edited {
		d.Edits, d.Compared = editsSince(env, entry, target)
	}
	c.dropped[target] = d
	return it, mac, repo, nil
}

// DroppedFile returns what the last full Check read of a dropped file, and
// whether target is one.
func (c *Component) DroppedFile(target string) (Dropped, bool) {
	d, ok := c.dropped[target]
	return d, ok
}

// editsSince returns what changed in target since its sync record entry, and
// false when what was synced is not found: the file in the entry's commit whose
// contents have its hash. A template's source is not what it gave this Mac, so
// none is.
func editsSince(env *component.Env, entry syncrecord.Entry, target string) (gitdiff.File, bool) {
	base, remove, ok := syncedFile(env, entry, target, "")
	if !ok {
		return gitdiff.File{}, false
	}
	defer remove()
	d, err := diffFiles(base, target)
	return d, err == nil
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

// removeDropped deletes targets from this Mac, and returns those it did not.
// One that is a symlink is deleted, not what it leads to.
func removeDropped(x component.Executor, env *component.Env, targets []string) []failure {
	var failed []failure
	for _, target := range targets {
		x.UI().Step("Removing " + component.Tilde(env.Home, target))
		if err := os.Remove(target); err != nil {
			failed = append(failed, failure{target, err.Error()})
		}
	}
	return failed
}
