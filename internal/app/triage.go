package app

import (
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/wording"
)

// resolve decides first and executes after. Reconcile (sections.go) goes through
// the items a section at a time, and decides an outcome for each, or leaves it
// undecided. Once the go-ahead is given, Apply (execute.go) takes those
// decisions, and works out the steps.

// triageItems returns the items resolve triages, in registry order: all
// but the commits the checkout lacks, which resolve pulls first, and
// the upgrades, which run as part of brew bundle, each under a linked folder
// marked as in it (component.MarkIn).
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
	return component.MarkIn(items)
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

// splitUpgrades returns the decisions but for the upgrades', and the
// upgrades', each to run or held back.
func splitUpgrades(decisions []component.Decision) (rest, upgrades []component.Decision) {
	for _, d := range decisions {
		if d.Kind == component.Outdated {
			upgrades = append(upgrades, d)
		} else {
			rest = append(rest, d)
		}
	}
	return rest, upgrades
}

// cannotRestore returns the refusals of the components that can't carry out
// one of decisions, those that restore an item, run an upgrade or take over
// an app, on its own, each with its decision.
func (s *Session) cannotRestore(decisions []component.Decision) []refusedDecision {
	env := s.env()
	var out []refusedDecision
	for _, c := range s.components {
		rc, ok := c.(component.RestoreChecker)
		if !ok {
			continue
		}
		mine := only(of(c, decisions), func(d component.Decision) bool { return d.Restores() || d.TakesOver() })
		if len(mine) == 0 {
			continue
		}
		byKey := map[string]component.Decision{}
		for _, d := range mine {
			byKey[d.Key] = d
		}
		for _, r := range rc.CannotRestore(env, mine) {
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
		what = "state repo " + wording.Fill(wording.Phrase(d.Outcome.Repo)) + wording.Fill(", this {machine} ") + string(d.Outcome.Mac)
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

// prepareRestores readies every component for what runs next, given its
// upgrades among upgrades.
func (s *Session) prepareRestores(upgrades []component.Decision) {
	for _, c := range s.components {
		if p, ok := c.(component.Preparer); ok {
			p.PrepareRestore(of(c, upgrades))
		}
	}
}
