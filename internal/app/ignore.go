package app

import (
	"errors"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/mise"
	"github.com/dbaggott/macelium/internal/ignored"
	"github.com/dbaggott/macelium/internal/term"
)

// ignoredWord is config's argument that shows and changes what this Mac
// ignores.
const ignoredWord = "ignored"

// leaveOutIgnored takes the items this Mac ignores out of what the checks
// of components found. A check left with none is clean. With a record it
// can't read, it leaves none out: the Homebrew and macOS checks then fail.
func (s *Session) leaveOutIgnored(components []component.Component) {
	recorded, err := ignored.Read(s.home)
	if err != nil {
		return
	}
	keys := map[string]bool{}
	for _, r := range recorded {
		keys[r.Key] = true
	}
	for _, c := range components {
		for _, check := range c.Checks() {
			isIgnored := func(item component.Item) bool { return item.Offers(component.Ignore) && keys[item.Ignored.Key] }
			if check.Result == component.Drift && slices.ContainsFunc(check.Items, isIgnored) {
				check.Found(slices.DeleteFunc(check.Items, isIgnored))
			}
		}
	}
}

// requireIgnored reports whether what this Mac ignores can be read, saying
// why when not: apply and setup stop, since Homebrew could otherwise take
// over an ignored app.
func (s *Session) requireIgnored() bool {
	if _, err := ignored.Read(s.home); err != nil {
		s.printError(err.Error())
		return false
	}
	return true
}

// ignore records items as ignored on this Mac, has every component protect
// them, and returns overlays with the record when that wrote it.
func (s *Session) ignore(items []component.Ignored, overlays []string) ([]string, error) {
	wrote, err := ignored.Add(s.home, items)
	if !wrote || err != nil {
		return overlays, err
	}
	overlays = s.wrote(overlays, []string{ignored.File(s.home)})
	for _, c := range s.components {
		if p, ok := c.(component.IgnoredProtector); ok {
			err = errors.Join(err, p.ProtectIgnored(s.env()))
		}
	}
	return overlays, err
}

// ignoreLeftovers records as ignored what c says this Mac still has of
// items, whose declarations were removed, so no later check offers to add
// it back. It returns overlays with the record when that wrote it. A
// failure is a warning, since the removal is done.
func (s *Session) ignoreLeftovers(c component.Component, items []component.Item, overlays []string) []string {
	f, ok := c.(component.LeftoverFinder)
	if !ok {
		return overlays
	}
	left, findErr := f.Leftovers(s.env(), items)
	overlays, err := s.ignore(left, overlays)
	if err = errors.Join(findErr, err); err != nil {
		s.warn("could not record the removed packages' apps as ignored on this Mac: " + err.Error())
	}
	return overlays
}

// unignore has c stop ignoring what items, added for every Mac and
// published, need, and returns overlays with the files that wrote. A failure
// is a warning, since the addition is done.
func (s *Session) unignore(c component.Component, items []component.Item, overlays []string) []string {
	u, ok := c.(component.Unignorer)
	if !ok {
		return overlays
	}
	written, err := u.Unignore(s.env(), items)
	if err != nil {
		s.warn("could not stop ignoring what was added to " + s.stateRepoName() + ": " + err.Error())
	}
	return s.wrote(overlays, written)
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
		err = ignored.Remove(s.home, recorded)
	}
	if err == nil && len(tools) > 0 {
		err = mise.Enable(s.home, tools)
	}
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	s.println("No longer ignored: " + strings.Join(shown, ", ") + ". Run `macelium apply`.")
	return 0
}
