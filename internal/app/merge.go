package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/wording"
)

// contextLines is how many of the lines around a conflict its screen shows.
const contextLines = 3

// mergeEnd is how a merge screen ended.
type mergeEnd int

const (
	// mergeAccepted is a result accepted.
	mergeAccepted mergeEnd = iota
	// mergeBack goes back to the file's choices, with nothing decided.
	mergeBack
	// mergeStopped is end-of-file, which stops the run.
	mergeStopped
)

// mergeFile is the merge screen of a dotfile whose two versions each have
// changes the other lacks, chosen as d: it takes each conflict in turn, then
// shows the result against each side for it to be accepted. It returns d
// carrying the result accepted.
func (r *Run) mergeFile(d component.Decision) (component.Decision, mergeEnd) {
	dc, ok := r.componentOf(d.Item).(*dotfiles.Component)
	if !ok {
		// Another component's merge is its Adopt's to make.
		return d, mergeAccepted
	}
	env := r.env()
	m, err := dc.StartMerge(env, d.Item)
	if err != nil {
		r.println()
		r.println("  " + r.ui().Warning("Could not merge "+r.displayName(d.Item)+": "+err.Error()))
		return d, mergeBack
	}
	resolved := make([][]byte, m.Conflicts())
	r.println()
	switch sides, _ := r.sidesOf(d.Item); {
	case len(resolved) == 0:
		r.println("  The edits on both sides combine with no conflict.")
	case sides.Based:
		r.println("  " + conflictCount(len(resolved)) + " to resolve. The edits that combine are applied, shown dim around each.")
	default:
		r.println("  With no last-synced copy, each difference is a conflict: " + conflictCount(len(resolved)) + " to resolve.")
	}
	n := 0
	for i, part := range m.Parts {
		if !part.Conflict {
			continue
		}
		var before, after []byte
		if i > 0 {
			before = m.Parts[i-1].Text
		}
		if i+1 < len(m.Parts) {
			after = m.Parts[i+1].Text
		}
		text, end := r.resolveConflict(d.Item, part, n, len(resolved), before, after)
		if end != mergeAccepted {
			return d, end
		}
		// Lines edited without a newline at their end end before the next part.
		if len(after) > 0 && len(text) > 0 {
			text = withNewline(text)
		}
		resolved[n] = text
		n++
	}
	return r.previewMerge(dc, d, m.Result(resolved), m)
}

// conflictCount says how many conflicts there are.
func conflictCount(n int) string {
	if n == 1 {
		return "1 conflict"
	}
	return fmt.Sprintf("%d conflicts", n)
}

// resolveConflict shows the nth of a file's conflicts, between the lines
// before and after it, and returns the lines it is resolved to.
func (r *Run) resolveConflict(item component.Item, part dotfiles.Part, n, total int, before, after []byte) ([]byte, mergeEnd) {
	p, repo := r.ui(), r.stateRepoName()
	r.println()
	r.println("  " + p.Strong(fmt.Sprintf("Conflict %d of %d", n+1, total)))
	if lines := textLines(before); len(lines) > 0 {
		r.printDim(lines[max(0, len(lines)-contextLines):])
	}
	r.println("  " + p.Paint(wording.Fill("This {machine}"), ui.Bold+ui.Mac))
	r.printSideLines(part.Mac, ui.Mac)
	r.println("  " + p.Paint(repo, ui.Bold+ui.Repo))
	r.printSideLines(part.Repo, ui.Repo)
	if lines := textLines(after); len(lines) > 0 {
		r.printDim(lines[:min(len(lines), contextLines)])
	}
	menu := term.Menu{Default: term.NoDefault, GoesBack: true, Choices: []term.Choice{
		r.choice(wording.Fill("Keep this {machine}'s lines"), 'm'),
		r.choice("Keep "+repo+"'s lines", 'r'),
		r.choice(wording.Fill("Keep both, this {machine}'s first"), 'b'),
		{Label: "Edit them in your editor", Key: 'e'},
	}}
	for {
		i, ok := r.pick(menu)
		switch {
		case !ok:
			return nil, mergeStopped
		case i == term.Back:
			return nil, mergeBack
		}
		switch menu.Choices[i].Key {
		case 'm':
			return part.Mac, mergeAccepted
		case 'r':
			return part.Repo, mergeAccepted
		case 'b':
			return append(withNewline(part.Mac), part.Repo...), mergeAccepted
		}
		marked := wording.Fill("<<<<<<< this {machine}\n") + string(withNewline(part.Mac)) + "=======\n" + string(withNewline(part.Repo)) + ">>>>>>> " + repo + "\n"
		if text, ok := r.editText(item, []byte(marked)); ok {
			return text, mergeAccepted
		}
	}
}

// previewMerge shows a merge's result against each side, and has it
// accepted, edited as a whole, or gone back from. A result with lines that
// look like secrets is accepted only with them confirmed.
func (r *Run) previewMerge(dc *dotfiles.Component, d component.Decision, result []byte, m dotfiles.Merging) (component.Decision, mergeEnd) {
	p, repo, env := r.ui(), r.stateRepoName(), r.env()
	for {
		r.println()
		r.println("  " + p.Strong("The merged "+r.displayName(d.Item)))
		mac, theirs, err := m.Against(result)
		if err != nil {
			r.println("  " + p.Warning("Could not compare the result: "+err.Error()))
		} else {
			r.printChange(wording.Fill("Changes to this {machine}'s copy"), mac, ui.Mac)
			r.printChange("Changes to "+repo+"'s copy", theirs, ui.Repo)
		}
		keeps, err := dc.Keeps(env, d.Item, result)
		if err != nil {
			r.println("  " + p.Warning("Could not check the result: "+err.Error()))
		}
		menu := term.Menu{GoesBack: true}
		if keeps {
			menu.Choices = append(menu.Choices, term.Choice{Label: "Complete merge"})
		} else if err == nil {
			r.println()
			r.println("  The result holds only blank space, which chezmoi doesn't keep.")
		}
		menu.Choices = append(menu.Choices, term.Choice{Label: "Edit the result in your editor", Key: 'e'})
		i, ok := r.pick(menu)
		switch {
		case !ok:
			return d, mergeStopped
		case i == term.Back:
			return d, mergeBack
		case menu.Choices[i].Key == 'e':
			if text, ok := r.editText(d.Item, result); ok {
				result = text
			}
			continue
		}
		accepted, end := r.acceptMerge(dc, d, result)
		if end != mergeBack {
			return accepted, end
		}
	}
}

// acceptMerge returns d carrying result, once any lines that look like
// secrets that it adds to the state repo are confirmed; mergeBack is a
// return to the preview.
func (r *Run) acceptMerge(dc *dotfiles.Component, d component.Decision, result []byte) (component.Decision, mergeEnd) {
	numbers, shown, err := dc.ScanMerged(r.env(), d.Item, result)
	if err != nil {
		r.println("  macelium could not scan the result for secrets now; it is scanned again before anything is committed.")
	}
	if len(numbers) > 0 {
		look := "This line looks like a secret:"
		if len(shown) > 1 {
			look = fmt.Sprintf("These %d lines look like secrets:", len(shown))
		}
		r.println()
		r.println("  " + r.ui().Warning(look))
		r.printLines(shown)
		lines := "those lines"
		if len(shown) == 1 {
			lines = "that line"
		}
		menu := term.Menu{Default: term.NoDefault, GoesBack: true, Choices: []term.Choice{
			r.choice("Complete merge, including "+lines, 'a'),
		}}
		i, ok := r.pick(menu)
		switch {
		case !ok:
			return d, mergeStopped
		case i == term.Back:
			return d, mergeBack
		}
	}
	d.Merged = append([]byte{}, result...)
	d.MergedSecrets, d.Secrets, d.WithSecrets = numbers, shown, len(numbers) > 0
	return d, mergeAccepted
}

// printChange prints what a merge's result changes in one side's copy.
func (r *Run) printChange(heading string, change gitdiff.File, sgr string) {
	r.println("  " + r.ui().Paint(heading, ui.Bold+sgr))
	if len(change.Lines) == 0 {
		r.ui().Block([]string{r.ui().Paint("none", ui.Dim)}, 0)
		return
	}
	r.ui().SideDiff(change, sgr, 0)
}

// editText opens text, of item's target, in $EDITOR, and returns it as saved,
// or false when the editor failed. The file is private, as a dotfile can hold
// secrets, and named as the target is, which an editor can go by.
func (r *Run) editText(item component.Item, text []byte) ([]byte, bool) {
	dir, err := os.MkdirTemp("", "macelium-merge-")
	if err != nil {
		r.println("  " + r.ui().Warning(err.Error()))
		return nil, false
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, filepath.Base(item.Target))
	if err := os.WriteFile(path, text, 0o600); err != nil {
		r.println("  " + r.ui().Warning(err.Error()))
		return nil, false
	}
	argv := run.EditArgv(path)
	if r.interactive(argv[0], argv[1:]...) != 0 {
		r.println("  " + r.ui().Warning("The editor failed on "+path+"."))
		return nil, false
	}
	edited, err := os.ReadFile(path)
	if err != nil {
		r.println("  " + r.ui().Warning(err.Error()))
		return nil, false
	}
	return edited, true
}

// printSideLines prints a side's lines of a conflict in its color, or that it
// has none.
func (r *Run) printSideLines(text []byte, sgr string) {
	lines := textLines(text)
	if len(lines) == 0 {
		r.ui().Block([]string{r.ui().Paint("(no lines)", ui.Dim)}, 0)
		return
	}
	r.ui().Text(strings.Join(lines, "\n"), sgr, 0)
}

// printDim prints lines a conflict sits between, dim.
func (r *Run) printDim(lines []string) {
	r.ui().Text(strings.Join(lines, "\n"), ui.Dim, 0)
}

// textLines splits text into its lines, with no line for a final newline.
func textLines(text []byte) []string {
	if len(text) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
}

// withNewline returns text ending in a newline, unless it is empty.
func withNewline(text []byte) []byte {
	if len(text) == 0 || bytes.HasSuffix(text, []byte("\n")) {
		return text
	}
	return append(text[:len(text):len(text)], '\n')
}
