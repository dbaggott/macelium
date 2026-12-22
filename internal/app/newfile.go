package app

import (
	"fmt"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/staterepo"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/wording"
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

const keepsIdentity wording.Phrase = "Your git name and email on this {machine} stay as they are, in ~/.gitconfig.local."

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

// printUnsuited shows the lines of the state repo's version of a file, one this
// machine was never given, that look wrong for it.
func (s *Session) printUnsuited(item component.Item) {
	files := s.files()
	if files == nil {
		return
	}
	u, ok := files.Unsuited(item.Target)
	if !ok {
		return
	}
	p := s.ui()
	if n := len(u.Lines); n > 0 {
		look := "This line looks like it's for " + string(u.OS) + " only:"
		if n > 1 {
			look = fmt.Sprintf("These %d lines look like they're for %s only:", n, u.OS)
		}
		s.println()
		s.println("  " + p.Warning(look))
		s.printLines(u.Lines)
	}
	for _, l := range u.Loads {
		s.println()
		s.println("  " + p.Warning("This line loads "+l.Name+wording.Fill(", which isn't installed on this {machine}:")))
		s.printLines([]string{l.Line})
	}
}

// printGroupUnsuited is printUnsuited for each file of a group, under its name.
func (r *Run) printGroupUnsuited(items []component.Item) {
	files := r.files()
	if files == nil {
		return
	}
	for _, item := range items {
		if _, ok := files.Unsuited(item.Target); ok {
			r.println("\n  " + component.Tilde(r.home, item.Target))
			r.printUnsuited(item)
		}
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
	if len(item.Secrets) == 0 && f.Loader != "" {
		s.println("  Adding it puts " + f.Loader + " at the end that loads " + item.LocalFile + ", for anything")
		s.println(wording.Fill("  that belongs only on this {machine}."))
	}
	if f.KeepsIdentity {
		s.println("  " + wording.Fill(keepsIdentity))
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
		s.println("  " + s.ui().Paint(wording.Fill("Its permissions changed on this {machine} since it was last synced"), ui.Bold+ui.Mac))
		s.ui().Text(d.Shown, ui.Mac, 0)
	case d.Compared:
		s.println("  " + s.ui().Paint(wording.Fill("Changed on this {machine} since it was last synced"), ui.Bold+ui.Mac))
		s.ui().SideDiff(d.Edits, ui.Mac, 0)
	case d.Edited:
		s.println("  " + s.ui().Warning(wording.Fill("Changed on this {machine} since it was last synced, in ways that can't be shown.")))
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
	updating := wording.Fill("Updating this {machine} ")
	s.println()
	if t.Moves > 0 {
		s.println("  " + updating + "moves " + staterepo.SecretsPhrase(t.Moves) + " to " + t.Local + " first.")
	}
	if t.KeepsIdentity {
		s.println("  " + wording.Fill(keepsIdentity))
	}
	if t.Moves > 0 && !t.Loaded {
		s.println("  " + s.ui().Warning(s.stateRepoName()+"'s version doesn't load "+t.Local+"."))
	}
	if t.ChangesIdentity {
		s.println("  " + s.ui().Warning(updating+wording.Fill("changes your git name or email on this {machine}.")))
	}
	if n := len(t.Loses); n > 0 {
		s.println("  " + s.ui().Warning(updating+"loses "+staterepo.SecretsPhrase(n)+" and can't be moved safely:"))
		s.printLines(t.Loses)
	}
}

// nixStoreNote says that store of the of symlinks a line names, which
// resolving adopts, lead into /nix/store, and what home-manager then does.
func nixStoreNote(store, of int) string {
	lead, it, file := "It leads", "it", "the file"
	switch {
	case of == 1:
	case store == 1:
		lead = "1 of them leads"
	default:
		lead, it, file = fmt.Sprintf("%d of them lead", store), "them", "the files"
	}
	return fmt.Sprintf("%s into /nix/store. If home-manager still manages %s, its next switch fails, or moves %s aside, until you remove %s from your home-manager configuration.", lead, it, file, it)
}

// printInside lists what is under a linked folder that adopting it asks
// about next, with the diff of each that has one.
func (r *Run) printInside(item component.Item) {
	if !item.LinkedFolder || r.differences == nil {
		return
	}
	inside := component.Under(r.differences.items, item)
	if len(inside) == 0 {
		return
	}
	r.println()
	if len(inside) == 1 {
		r.println("  Adopting it then asks about 1 item in it:")
	} else {
		r.println(fmt.Sprintf("  Adopting it then asks about %d items in it:", len(inside)))
	}
	for _, in := range inside {
		r.println("    " + strings.Join(r.listLine(in), " · "))
		if d, ok := r.diffOf(in); ok {
			r.ui().SidesDiff(d, r.stateRepoName(), ui.DiffLimit)
		}
	}
}

// printLinkNote says, of an item whose file is a symlink, that resolving it
// adopts the file, putting a regular file in place of the link, or deletes
// the link.
func (s *Session) printLinkNote(item component.Item) {
	files := s.files()
	if files == nil || item.Target == "" {
		return
	}
	n, ok := files.LinkNote(item.Target)
	if !ok {
		return
	}
	s.println()
	switch {
	case n.Folder:
		s.println("  " + n.Target + " is a symlink to " + n.Dest + ". Should macelium adopt it?")
		if n.NixStore {
			s.println("  " + nixStoreNote(1, 1))
		}
		s.println("  Adopting makes " + n.Target + " a real folder, a copy of everything in " + n.Dest + "; " + n.Dest + " stays, but no longer updates it.")
		s.println("  Ignore or Skip leaves the link alone.")
	case n.Removes:
		s.println("  " + n.Target + " is a symlink to " + n.Dest + ". Removing it deletes the link; " + n.Dest + " stays.")
	case n.Target != "":
		s.println("  " + n.Target + " is a symlink to " + n.Dest + ". Should macelium adopt it?")
		if n.NixStore {
			s.println("  " + nixStoreNote(1, 1))
		}
		s.println("  Adopting makes " + n.Target + " a regular file; " + n.Dest + " stays, but no longer updates it.")
		s.println("  Ignore or Skip leaves the link alone.")
	}
	if n.Local != "" {
		s.println("  " + n.Local + " is a symlink to " + n.LocalDest + ". Keeping lines there adopts it too.")
		if n.LocalNixStore {
			s.println("  " + nixStoreNote(1, 1))
		}
	}
}
