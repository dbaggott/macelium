package app

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// resolve decides first and executes after. Reconcile (sections.go) goes through
// the items a section at a time, and decides an outcome for each, or leaves it
// undecided. Once the go-ahead is given, Apply (execute.go) takes those
// decisions, and works out the steps.

// triageItems returns the items resolve triages, in registry order: all
// but the commits the checkout lacks, which resolve offers to pull first, and
// the upgrades, which run as part of brew bundle.
func (s *Session) triageItems() []component.Item {
	var items []component.Item
	for _, c := range s.components {
		for _, check := range c.Checks() {
			for _, item := range check.Items {
				if item.Kind != component.Behind && item.Kind != component.Outdated {
					items = append(items, item)
				}
			}
		}
	}
	return items
}

// componentOf returns the component that found item, or nil.
func (s *Session) componentOf(item component.Item) component.Component {
	for _, c := range s.components {
		if c.Name() == item.Component {
			return c
		}
	}
	return nil
}

// splitUpgrades returns the decisions but for the upgrades', the upgrades to
// run, and, when any is, those to hold back.
func splitUpgrades(decisions []component.Decision) (rest []component.Decision, run, held []component.Item) {
	for _, d := range decisions {
		switch {
		case d.Kind != component.Outdated:
			rest = append(rest, d)
		case d.Run:
			run = append(run, d.Item)
		default:
			held = append(held, d.Item)
		}
	}
	if len(run) == 0 {
		held = nil
	}
	return rest, run, held
}

// keeps reports whether d is decided, and leaves what this Mac has as it is.
func keeps(d component.Decision) bool { return !d.Undecided() && !d.Restores() }

// cannotSkip returns the refusals of the components that say a restore would
// still change the item of one of decisions that which holds for, each with
// its decision.
func (s *Session) cannotSkip(decisions []component.Decision, which func(component.Decision) bool) []refusedDecision {
	env := s.env()
	var out []refusedDecision
	for _, c := range s.components {
		sc, ok := c.(component.SkipChecker)
		if !ok {
			continue
		}
		byKey := map[string]component.Decision{}
		var items []component.Item
		for _, d := range of(c, decisions) {
			if which(d) {
				items = append(items, d.Item)
				byKey[d.Key] = d
			}
		}
		if len(items) == 0 {
			continue
		}
		for _, r := range sc.CannotSkip(env, items) {
			out = append(out, refusedDecision{r, byKey[r.Item.Key]})
		}
	}
	return out
}

// refusedDecision is a refusal with its item's decision.
type refusedDecision struct {
	component.Refusal
	decision component.Decision
}

// noEdit reports whether no edit by hand can resolve a refusal: it names no
// file; or the file is the state repo's, and the decision leaves that as it is.
func noEdit(r refusedDecision) bool {
	return r.Path == "" || !filepath.IsAbs(r.Path) && !r.decision.WritesRepo()
}

// refusalLine returns a refusal on one line: its item, then why.
func refusalLine(r component.Refusal) string {
	return strings.TrimSuffix(r.Item.Summary, ".") + " — " + r.Why
}

// recordRefusals records refusals under heading, each as its decision, then
// why.
func (s *Session) recordRefusals(heading string, refused []refusedDecision) {
	lines := []string{heading}
	for _, r := range refused {
		lines = append(lines, decisionRef(r.decision)+" — "+r.Why)
	}
	s.record(lines...)
}

// decisionRef names a decision in the log: what was decided, then its item's
// component and key.
func decisionRef(d component.Decision) string {
	what := "undecided"
	switch {
	case d.Run:
		what = "run"
	case !d.Undecided():
		what = "state repo " + string(d.Outcome.Repo) + ", this Mac " + string(d.Outcome.Mac)
	}
	return what + ": " + itemRef(d.Item)
}

// of returns c's among decisions.
func of(c component.Component, decisions []component.Decision) []component.Decision {
	return slices.DeleteFunc(slices.Clone(decisions), func(d component.Decision) bool { return d.Component != c.Name() })
}

// only returns those of decisions that which holds for.
func only(decisions []component.Decision, which func(component.Decision) bool) []component.Decision {
	return slices.DeleteFunc(slices.Clone(decisions), func(d component.Decision) bool { return !which(d) })
}

// prepareRestores readies every component for what runs next, upgrade
// being whether brew bundle may upgrade.
func (s *Session) prepareRestores(upgrade bool) {
	for _, c := range s.components {
		if p, ok := c.(component.Preparer); ok {
			p.PrepareRestore(upgrade)
		}
	}
}
