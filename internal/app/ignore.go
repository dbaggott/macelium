package app

import (
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/mise"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/term"
	"github.com/dbaggott/macelium/internal/wording"
)

// ignoredWord is config's command that shows and changes what this Mac
// ignores.
const ignoredWord = "ignored"

// requireIgnored reports whether what this Mac ignores can be read,
// recording why when not: resolve and setup stop, since Homebrew could
// otherwise take over an ignored app.
func (r *Run) requireIgnored() bool {
	if _, err := ignored.Read(r.home); err != nil {
		r.refuse(err.Error())
		return false
	}
	return true
}

// ignoredEntry is something this Mac ignores: an item of the record, with its
// label for a name, or a mise tool that disable_tools turns off.
type ignoredEntry struct {
	component.Ignored
	tool bool
}

// ignoredEntries returns what this Mac ignores: what the record holds, then
// mise's disable_tools, warning when it can't read that.
func (r *Run) ignoredEntries() ([]ignoredEntry, error) {
	recorded, err := ignored.Read(r.home)
	if err != nil {
		return nil, err
	}
	tools, err := mise.Disabled(r.home)
	if err != nil {
		r.warn(wording.Fill("could not list the mise tools this {machine} ignores: ") + err.Error())
	}
	var entries []ignoredEntry
	for _, rec := range recorded {
		rec.Name = ignored.Label(rec)
		entries = append(entries, ignoredEntry{rec, false})
	}
	for _, t := range tools {
		entries = append(entries, ignoredEntry{component.Ignored{Key: t, Name: "mise tool " + t}, true})
	}
	return entries, nil
}

// configIgnored asks, in a checklist, which of what this Mac ignores to go
// on ignoring, and stops ignoring the rest. Without a terminal it prints
// what this Mac ignores, a line each. It returns config's exit status.
func (r *Run) configIgnored() int {
	entries, err := r.ignoredEntries()
	if err != nil {
		r.printError(err.Error())
		return 1
	}
	r.printWarnings()
	if len(entries) == 0 {
		r.println(wording.Fill("Nothing is ignored on this {machine}."))
		return 0
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	if !interactive() {
		r.println(strings.Join(names, "\n"))
		return 0
	}
	checked, ok := r.checkOrStop(term.Checklist{Question: wording.Fill("Checked: ignored on this {machine}. Unchecked: shown again."), Items: names})
	if !ok {
		return 1
	}
	var recorded, tools, shown []string
	for i, e := range entries {
		switch {
		case checked[i]:
			continue
		case e.tool:
			tools = append(tools, e.Key)
		default:
			recorded = append(recorded, e.Key)
		}
		shown = append(shown, e.Name)
	}
	if len(shown) == 0 {
		return 0
	}
	if len(recorded) > 0 {
		err = ignored.Remove(r.history, r.home, recorded)
	}
	if err == nil && len(tools) > 0 {
		err = mise.Enable(r.history, r.home, tools)
	}
	if err != nil {
		r.printError(err.Error())
		return 1
	}
	r.println("No longer ignored: " + strings.Join(shown, ", ") + ". Run `macelium resolve`.")
	return 0
}
