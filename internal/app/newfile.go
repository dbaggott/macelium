package app

import (
	"fmt"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/ui"
)

// files returns the dotfiles component, or nil without one.
func (s *Session) files() *dotfiles.Component {
	for _, c := range s.components {
		if d, ok := c.(*dotfiles.Component); ok {
			return d
		}
	}
	return nil
}

const keepsIdentity = "Your git name and email on this Mac stay as they are, in ~/.gitconfig.local."

// printNewFile shows a file the state repo lacks.
func (s *Session) printNewFile(item component.Item) {
	if f, ok := s.newFile(item); ok {
		s.ui().Text(f.Shown, ui.Mac, 0)
	}
}

// newFile returns what the last full check read of a file the state repo
// lacks.
func (s *Session) newFile(item component.Item) (dotfiles.NewFile, bool) {
	files := s.files()
	if files == nil || item.Target == "" || !reconcile.IsNew(item) {
		return dotfiles.NewFile{}, false
	}
	return files.NewFile(item.Target)
}

// printSecrets shows what the scan for secrets of what sharing an item adds
// to the state repo found.
func (s *Session) printSecrets(item component.Item) {
	if item.Scan == component.NotScanned {
		return
	}
	p := s.ui()
	s.println()
	switch {
	case len(item.Secrets) > 0:
		look := "This line looks like a secret:"
		if n := len(item.Secrets); n > 1 {
			look = fmt.Sprintf("These %d lines look like secrets:", n)
		}
		s.println("  " + p.Warning(look))
		s.printLines(item.Secrets)
	case item.Scan == component.Scanned:
		s.println("  " + p.Ticked("No secrets found."))
	case item.Compared != nil && item.Compared.Mac.CanShare:
		s.println("  macelium could not scan what this adds for secrets now; it is scanned again before anything is committed.")
	}
}

// printAdding says what adding a file the state repo lacks does.
func (s *Session) printAdding(item component.Item) {
	f, ok := s.newFile(item)
	if !ok {
		return
	}
	if item.Description != "" {
		s.println("  " + item.Description)
		return
	}
	if item.Compared != nil && item.Compared.Mac != nil && !item.Compared.Mac.CanShare {
		return
	}
	if len(item.Secrets) == 0 && f.Loader != "" {
		s.println("  Adding it puts " + f.Loader + " at the end that loads " + item.LocalFile + ", for anything")
		s.println("  that belongs only on this Mac.")
	}
	if f.KeepsIdentity {
		s.println("  " + keepsIdentity)
	}
	if s.isPublic() {
		s.println("  " + s.stateRepoName() + " is public: anyone can read this file.")
	}
}

// printDropped shows a dropped file: what changed in it since it was last
// synced, when it was edited, and else what it holds.
func (s *Session) printDropped(item component.Item) {
	files := s.files()
	if files == nil {
		return
	}
	d, ok := files.DroppedFile(item.Target)
	switch {
	case !ok:
	case d.Compared && len(d.Edits.Lines) == 0:
		s.println("  " + s.ui().Paint("Its permissions changed on this Mac since it was last synced", ui.Bold+ui.Mac))
		s.ui().Text(d.Shown, ui.Mac, 0)
	case d.Compared:
		s.println("  " + s.ui().Paint("Changed on this Mac since it was last synced", ui.Bold+ui.Mac))
		s.ui().SideDiff(d.Edits, ui.Mac, 0)
	case d.Edited:
		s.println("  " + s.ui().Warning("Changed on this Mac since it was last synced, in ways that can't be shown."))
		s.ui().Text(d.Shown, ui.Mac, 0)
	default:
		s.ui().Text(d.Shown, ui.Mac, 0)
	}
}

func (s *Session) printLines(lines []string) {
	for _, line := range lines {
		s.println("      " + line)
	}
}

// printTaking says what the state repo's version of a file with a .local file
// never synced does with what only this Mac's has.
func (s *Session) printTaking(item component.Item) {
	files := s.files()
	if files == nil || item.Target == "" {
		return
	}
	t, ok := files.Taking(item.Target)
	if !ok {
		return
	}
	const updating = "Updating this Mac "
	s.println()
	if t.Moves > 0 {
		s.println("  " + updating + "moves " + staterepo.SecretsPhrase(t.Moves) + " to " + t.Local + " first.")
	}
	if t.KeepsIdentity {
		s.println("  " + keepsIdentity)
	}
	if t.Moves > 0 && !t.Loaded {
		s.println("  " + s.ui().Warning(s.stateRepoName()+"'s version doesn't load "+t.Local+"."))
	}
	if t.ChangesIdentity {
		s.println("  " + s.ui().Warning(updating+"changes your git name or email on this Mac."))
	}
	if n := len(t.Loses); n > 0 {
		s.println("  " + s.ui().Warning(updating+"loses "+staterepo.SecretsPhrase(n)+" and can't be moved safely:"))
		s.printLines(t.Loses)
	}
}

// printLinkNote says what replacing or removing a symlinked dotfile (or its
// .local file) does, or why a /nix/store link is left alone.
func (s *Session) printLinkNote(item component.Item) {
	files := s.files()
	if files == nil || item.Target == "" {
		return
	}
	n, ok := files.LinkNote(item.Target)
	if !ok {
		return
	}
	if n.NixStore {
		s.println("  " + n.Target + " is a symlink into /nix/store, which another tool, such as home-manager, manages.")
		return
	}
	if n.Target != "" {
		switch {
		case n.Removes && n.AddBack:
			s.println("  " + n.Target + " is a symlink to " + n.Dest + ".")
			s.println("  Removing it deletes the symlink, and adding it back puts a regular file here instead.")
			s.println("  " + n.Dest + " stays as it is, but changes to it will no longer reach this Mac's " + n.Target + ".")
		case n.Removes:
			s.println("  " + n.Target + " is a symlink to " + n.Dest + ".")
			s.println("  Removing it deletes the symlink. " + n.Dest + " stays.")
		default:
			s.println("  " + n.Target + " is a symlink to " + n.Dest + ". macelium will put a regular file here instead.")
			s.println("  " + n.Dest + " stays as it is, but changes to it will no longer reach this Mac's " + n.Target + ".")
		}
	}
	if n.LocalTarget != "" {
		s.println("  " + n.LocalTarget + " is a symlink to " + n.LocalDest + ". macelium will put a regular file there instead.")
		s.println("  " + n.LocalDest + " stays as it is, but changes to it will no longer reach this Mac's " + n.LocalTarget + ".")
	}
}
