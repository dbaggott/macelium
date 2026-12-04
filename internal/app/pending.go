package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
)

// An adoption for every Mac published as a pull request (publish pr) is not
// in the checkout until the pull request merges, so the item still differs
// from it. Until then a pending record keeps apply from reverting it on this
// Mac: plan lists the item as awaiting the pull request and counts it as no
// drift, and apply leaves it out of every restore. The record is dropped
// when gh reports the pull request CLOSED, or MERGED with the checkout not
// behind its upstream, so a squash or rebase merge drops it too, and the
// item then shows as it is. The local edits the adoption waits on, removing
// this Mac's override of the item, are made when the record is dropped as
// MERGED, and discarded when it is CLOSED.

// pendingRecord is an item adopted for every Mac whose pull request has not
// merged: the pull request's URL, and whether this Mac's override of the
// item is removed once it merges.
type pendingRecord struct {
	PR string `json:"pr"`
	// Kind is the item's, since items of one key from different checks,
	// such as a package unlisted and the same package outdated, are
	// different items.
	Kind         component.Kind `json:"kind"`
	DropOverride bool           `json:"drop_override,omitempty"`
}

// pendingFile holds the pending records, by item key.
func (s *Session) pendingFile() string {
	return filepath.Join(s.stateDir(), "pending.json")
}

// readPending returns the pending records, none when there is no file.
func readPending(path string) (map[string]pendingRecord, error) {
	records := map[string]pendingRecord{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return records, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, errors.New(path + " does not parse: " + err.Error())
	}
	return records, nil
}

// writePending writes the records, removing the file when there are none.
func writePending(path string, records map[string]pendingRecord) error {
	if len(records) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// recordPending records the items adopted as awaiting the pull request at
// url, each to have this Mac's override of it removed once it merges when
// it has one and its component can remove it.
func (s *Session) recordPending(url string, adopting []component.Component, adopted []component.Item) error {
	path := s.pendingFile()
	records, err := readPending(path)
	if err != nil {
		return err
	}
	for _, item := range adopted {
		drop := false
		if item.Override != nil {
			for _, c := range adopting {
				if _, ok := c.(component.Overrider); ok && c.Name() == item.Component {
					drop = true
				}
			}
		}
		records[item.Key] = pendingRecord{PR: url, Kind: item.Kind, DropOverride: drop}
	}
	return writePending(path, records)
}

// settlePending reads each pending record's pull request's state, then holds
// the items of the records that still await it out of what the checks
// found. With write, as plan and apply have it but not plan --notify, it
// drops the other records, first removing this Mac's overrides that the
// merged ones wait on and checking this Mac again, with full as the checks
// ran. Without, it writes nothing: a record it would drop shows its item as
// it is, but for a merged one whose override is still to be removed, which
// stays held.
func (s *Session) settlePending(write, full bool) {
	path := s.pendingFile()
	records, err := readPending(path)
	if err != nil {
		s.warn("could not read the adoptions awaiting a pull request: " + err.Error() + ", so they show as drift")
		return
	}
	if len(records) == 0 {
		return
	}
	states := map[string]string{}
	for _, r := range records {
		if _, ok := states[r.PR]; !ok {
			states[r.PR] = s.prState(r.PR)
		}
	}
	behind := s.behindUpstream()
	held := map[string]pendingRecord{}
	var merged []string
	dropped := false
	for key, r := range records {
		switch state := states[r.PR]; {
		case state == "CLOSED":
		case state == "MERGED" && !behind && (write || !r.DropOverride):
			if r.DropOverride {
				merged = append(merged, key)
			}
		default:
			// Without write, a merged record whose override is still to be
			// removed stays held, since the item differs until then.
			held[key] = r
			continue
		}
		delete(records, key)
		dropped = true
	}
	if write && dropped {
		s.dropMergedOverrides(merged, full)
		if err := writePending(path, records); err != nil {
			s.warn("could not write " + path + ": " + err.Error())
		}
	}
	s.hold(held)
}

// pendingKeys returns the keys of the items recorded as awaiting a pull
// request, whatever its state, none when it cannot read them, with a
// warning.
func (s *Session) pendingKeys() map[string]bool {
	records, err := readPending(s.pendingFile())
	if err != nil {
		s.warn("could not read the adoptions awaiting a pull request: " + err.Error())
		return nil
	}
	keys := map[string]bool{}
	for key := range records {
		keys[key] = true
	}
	return keys
}

// prState returns the state gh reports of the pull request at url, OPEN,
// MERGED or CLOSED, or "" when gh cannot say, with a warning.
func (s *Session) prState(url string) string {
	out, status := run.Capture(nil, "gh", "pr", "view", url, "--json", "state", "--jq", ".state")
	if status != 0 {
		s.warn("could not read the state of " + url + ", so what it adopts stays awaiting it: " + detailLine(run.Failure("gh pr view", out, status)))
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(out))
}

// behindUpstream reports whether the checkout lacks commits its upstream
// has, as the last fetch left it, or cannot tell.
func (s *Session) behindUpstream() bool {
	out, status := run.Output("git", "-C", s.repo, "rev-list", "--count", "HEAD..@{upstream}")
	n, err := strconv.Atoi(strings.TrimSpace(out))
	return status != 0 || err != nil || n > 0
}

// dropMergedOverrides removes this Mac's overrides of the items keys name,
// whose adoptions for every Mac have merged, as this Mac's checks find them
// now, then checks this Mac again, with full, when any had one. One it
// cannot remove is reported, and the item shows at the next plan.
func (s *Session) dropMergedOverrides(keys []string, full bool) {
	if len(keys) == 0 {
		return
	}
	var adopting []component.Component
	var items []component.Item
	for _, c := range s.components {
		if _, ok := c.(component.Overrider); !ok {
			continue
		}
		found := false
		for _, check := range c.Checks() {
			for _, item := range check.Items {
				if item.Override != nil && slices.Contains(keys, item.Key) {
					items = append(items, item)
					found = true
				}
			}
		}
		if found {
			adopting = append(adopting, c)
		}
	}
	if len(items) == 0 {
		return
	}
	s.dropAdoptedOverrides(adopting, items, nil)
	s.runChecks(full, component.Machine)
}

// hold moves the items the records held name, by key and kind, out of
// what the checks found, a check with nothing else found ending clean, and
// keeps, by key, the pull request each awaits, which plan lists them under.
func (s *Session) hold(held map[string]pendingRecord) {
	s.awaiting = map[string]string{}
	for key, r := range held {
		s.awaiting[key] = r.PR
	}
	if len(held) == 0 {
		return
	}
	for _, c := range s.components {
		for _, check := range c.Checks() {
			var keep []component.Item
			for _, item := range check.Items {
				if r, ok := held[item.Key]; ok && r.Kind == item.Kind {
					check.Held = append(check.Held, item)
				} else {
					keep = append(keep, item)
				}
			}
			if len(check.Held) == 0 {
				continue
			}
			check.Items = keep
			if check.Result == component.Drift && len(keep) == 0 {
				check.Result = component.Clean
			}
		}
	}
}

// awaitingSections returns plan's lists of the items held, under the pull
// request each awaits, in the order of their URLs, and how many items.
func (s *Session) awaitingSections() (string, int) {
	byPR := map[string][]string{}
	n := 0
	for _, c := range s.components {
		for _, check := range c.Checks() {
			for _, item := range check.Held {
				url := s.awaiting[item.Key]
				byPR[url] = append(byPR[url], c.Name()+": "+item.Summary)
				n++
			}
		}
	}
	urls := make([]string, 0, len(byPR))
	for url := range byPR {
		urls = append(urls, url)
	}
	sort.Strings(urls)
	text := ""
	for _, url := range urls {
		text += component.List("Adopted, awaiting "+url, byPR[url])
	}
	return text, n
}
