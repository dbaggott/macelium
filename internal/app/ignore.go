package app

import (
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/mise"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/term"
)

// ignoredWord is config's argument that shows and changes what this Mac
// ignores.
const ignoredWord = "ignored"

// requireIgnored reports whether what this Mac ignores can be read, saying
// why when not: resolve and setup stop, since Homebrew could otherwise take
// over an ignored app.
func (s *Session) requireIgnored() bool {
	if _, err := ignored.Read(s.home); err != nil {
		s.printError(err.Error())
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
func (s *Session) ignoredEntries() ([]ignoredEntry, error) {
	recorded, err := ignored.Read(s.home)
	if err != nil {
		return nil, err
	}
	tools, err := mise.Disabled(s.home)
	if err != nil {
		s.warn("could not list the mise tools this Mac ignores: " + err.Error())
	}
	var entries []ignoredEntry
	for _, r := range recorded {
		r.Name = ignored.Label(r)
		entries = append(entries, ignoredEntry{r, false})
	}
	for _, t := range tools {
		entries = append(entries, ignoredEntry{component.Ignored{Key: t, Name: "mise tool " + t}, true})
	}
	return entries, nil
}

// configIgnored asks, in a checklist, which of what this Mac ignores to go
// on ignoring, and stops ignoring the rest. Without a terminal it prints
// what this Mac ignores, a line each. It returns config's exit status.
func (s *Session) configIgnored() int {
	entries, err := s.ignoredEntries()
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	s.printWarnings()
	if len(entries) == 0 {
		s.println("Nothing is ignored on this Mac.")
		return 0
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	if !interactive() {
		s.println(strings.Join(names, "\n"))
		return 0
	}
	checked, ok := s.checkOrStop(term.Checklist{Question: "Checked: ignored on this Mac. Unchecked: shown again.", Items: names})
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
		err = ignored.Remove(s.history, s.home, recorded)
	}
	if err == nil && len(tools) > 0 {
		err = mise.Enable(s.history, s.home, tools)
	}
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	s.println("No longer ignored: " + strings.Join(shown, ", ") + ". Run `macelium resolve`.")
	return 0
}
