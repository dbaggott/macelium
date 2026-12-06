package app

import (
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/term"
)

// Setup's last step goes through what differs as apply does, from its
// triage on, with what a new Mac needs apart: a run that stops at no failed
// check or step, a state repo it may not push to, and a capture's own edits
// made without asking.

// setupRun is what setup's run of apply's flow knows that apply's does not.
type setupRun struct {
	// captured is a Mac this run captured into a new state repo.
	captured bool
	// blocked says why the state repo takes no push from this Mac, when it
	// does not, so setup offers nothing that updates it.
	blocked string
	// skipped are the components whose check failed, which setup leaves
	// alone, and recheckApps an apps check that failed, which setup checks
	// again once the rest is installed.
	skipped     map[component.Component]bool
	recheckApps bool
}

// The go-ahead summary's groups of the decisions setup makes without
// asking right after a capture.
const (
	groupFinishDotfiles = "Finish connecting your dotfiles"
	groupStartService   = "Start macelium's drift check (its Homebrew service)"
)

// recheckAppsLine is the go-ahead summary's line for an apps check that
// failed.
const recheckAppsLine = "The apps check failed, so it runs again once the rest is installed, and any hooks pending run then."

// The choices of setup's first question on an existing state repo, {repo}
// standing for its name.
const (
	choiceInstallEverything = "Install everything from {repo}"
	choiceSectionBySection  = "Go through it section by section"
	choiceStopHere          = "Stop here"
)

// setupApply goes through what differs as apply does, then, with the
// go-ahead, keeps sudo's credentials fresh, carries out the decisions,
// checks the apps again when their check failed, and lists the steps.
// captured is a Mac this run captured into the checkout.
func (s *Session) setupApply(captured bool) int {
	s.setup = &setupRun{captured: captured, skipped: map[component.Component]bool{}}
	var blocked *blockedError
	s.withSpinner("Fetching the state repo", func() {
		blocked = s.checkoutBlocked()
		s.runChecks(true, component.Checkout)
	})
	if blocked != nil {
		s.setup.blocked = blocked.Error()
		s.println("\nThis Mac can't push to " + s.stateRepoName() + " (" + s.setup.blocked + "), so nothing offered here updates it.")
	}
	if !s.updateCheckout() {
		s.recordStep("git pull", "failed")
		s.println("\nCould not pull, so this Mac is set up from the checkout as it is.")
	}
	if s.manifestFailed {
		s.printError(s.repoDetail)
		return 1
	}
	s.withSpinner("Comparing this machine with the state repo", func() { s.runChecks(true, component.Machine) })
	_, warnings := s.planSections()
	s.setupFailedChecks()
	entries, auto := s.setupEntries()
	t, status, ok := s.triage(entries, auto, warnings)
	switch {
	case t.nothing:
		return s.finishSetup(false)
	case !ok && status == 0:
		s.println("This Mac is connected to " + s.stateRepoName() + ": " + s.goOnLine())
		if s.failedSteps() > 0 {
			return 1
		}
		return 0
	case !ok:
		return status
	}
	stopKeeper, ok := s.startSudo()
	if !ok {
		s.printStopped("sudo failed")
		return 1
	}
	defer stopKeeper()
	for _, c := range s.components {
		switch c := c.(type) {
		case *brew.Component:
			c.KeepSelfLine()
			c.GoOnPastFailures()
		case *dotfiles.Component:
			c.ScriptsApart()
		}
	}
	if t.upgrade() && len(t.heldBack) > 0 {
		s.holdBack(t.heldBack)
	}
	stopped := false
	if t.changes {
		stopped = s.execute(t.decisions, t.upgrade()) != 0
	} else {
		// The apps hooks may run brew bundle, which is to upgrade nothing.
		s.prepareRestores(false)
	}
	if s.setup.recheckApps {
		s.recheckApps()
	}
	return s.finishSetup(stopped)
}

// setupFailedChecks says what setup does about each check that failed: a
// failed fetch goes on with the checkout as it is, a failed apps check is
// checked again once the rest is installed, and any other leaves its
// component alone, listed as failed among the steps.
func (s *Session) setupFailedChecks() {
	for _, c := range s.components {
		for _, check := range c.Checks() {
			switch {
			case check.Result != component.Error:
			case check.FetchFailed:
				s.println("\nCould not fetch " + s.stateRepoName() + ", so this Mac is set up from the checkout as it is: " + strings.SplitN(check.Detail, "\n", 2)[0])
			case c.Name() == "apps":
				s.setup.recheckApps = true
				s.printFailedCheck(check)
			default:
				s.leaveAlone(c, check)
			}
		}
	}
}

// leavesAlone reports whether this run is setup's and leaves c alone, its
// check having failed.
func (s *Session) leavesAlone(c component.Component) bool {
	return s.setup != nil && s.setup.skipped[c]
}

// leaveAlone leaves c alone for the rest of setup, for its check that
// failed, saying why and listing it as failed among the steps.
func (s *Session) leaveAlone(c component.Component, check *component.Check) {
	if !s.setup.skipped[c] {
		s.setup.skipped[c] = true
		s.recordStep(sectionTitle(c)+" check", "failed")
	}
	s.printFailedCheck(check)
	s.println("Setup leaves " + sectionTitle(c) + " as it is.")
}

// setupEntries returns the entries setup goes through, those of a
// component setup leaves alone left out, and the guard hooks', which setup
// installed as it connected this Mac, saying how that went. Right after a
// capture, it returns apart the decisions it makes without asking: the
// files the capture edited, which it finishes connecting, and macelium's
// service, which it starts. With a state repo this Mac can't push to, no
// entry offers to update it.
func (s *Session) setupEntries() (entries []entry, auto []decision) {
	for _, e := range s.triageEntries() {
		if s.leavesAlone(e.c) || s.setup.recheckApps && e.c.Name() == "apps" || e.c.Name() == "guard" {
			continue
		}
		if s.setup.blocked != "" {
			e.item.Resolutions = slices.DeleteFunc(slices.Clone(e.item.Resolutions), func(r component.Resolution) bool {
				return r == component.AdoptAll || r == component.MergeBoth
			})
		}
		switch _, isDotfiles := e.c.(*dotfiles.Component); {
		case s.setup.captured && isDotfiles:
			auto = append(auto, decision{entry: e, choice: component.Restore, group: groupFinishDotfiles})
		case s.setup.captured && brew.IsSelfService(e.item):
			auto = append(auto, decision{entry: e, choice: component.Restore, group: groupStartService})
		default:
			entries = append(entries, e)
		}
	}
	return entries, auto
}

// setupDecide makes setup's decisions. Right after a capture it takes the
// decisions it made without asking, then goes through any other section as
// apply does. Otherwise it first asks whether to install everything from
// the state repo, go through it section by section, or stop here. ok is
// false when setup is to stop, with status its exit status.
func (s *Session) setupDecide(secs []section, silent []entry, auto []decision) (decisions []decision, status int, ok bool) {
	if s.setup.captured {
		decisions, status, ok = s.decide(secs, silent)
		return append(auto, decisions...), status, ok
	}
	label := func(c string) string { return strings.ReplaceAll(c, "{repo}", s.stateRepoName()) }
	choices := []term.Choice{
		{Label: label(choiceInstallEverything), Key: 'i'},
		{Label: choiceSectionBySection, Key: 'g'},
		{Label: choiceStopHere, Key: 'x'},
	}
	s.println()
	i, ok := s.pickOrStop(term.Menu{Question: "How do you want to set up this Mac?", Choices: choices, Default: term.NoDefault})
	if !ok {
		return nil, 1, false
	}
	s.record("How do you want to set up this Mac? " + choices[i].Label)
	switch i {
	case 0:
		return s.installEverything(secs, silent)
	case 1:
		return s.decide(secs, silent)
	}
	s.println("\nNo changes made.")
	s.recordEnd("Outcome: no changes made.")
	return nil, 0, false
}

// goOnLine says how to go on from a setup stopped before any change: apply,
// or, for a state repo apply refuses for taking no push, setup again.
func (s *Session) goOnLine() string {
	if s.setup.blocked != "" {
		return "run `macelium setup` to go on, since `macelium apply` refuses a state repo it can't push to."
	}
	return "run `macelium apply` to go on."
}

// installEverything decides each item as a section's choice to update this
// Mac from the state repo does, and the silent entries Restore. It skips
// without asking an item whose restore removes something from this Mac,
// such as a package only this Mac has, and asks about each other item
// apart, those to ask about alone among them, such as a file chezmoi never
// wrote.
func (s *Session) installEverything(secs []section, silent []entry) ([]decision, int, bool) {
	var decisions []decision
	var ask []entry
	for _, sec := range secs {
		for _, e := range sec.entries {
			switch {
			case len(e.choices()) == 1:
				decisions = append(decisions, decision{entry: e, choice: component.Skip})
			case e.restorable():
				decisions = append(decisions, decision{entry: e, choice: component.Restore})
			case e.item.Destructive && !e.item.Alone:
				decisions = append(decisions, decision{entry: e, choice: component.Skip})
			default:
				ask = append(ask, e)
			}
		}
	}
	for i, e := range ask {
		choice, ok := s.askItem(e, i+1, len(ask))
		if !ok {
			return nil, 1, false
		}
		decisions = append(decisions, decision{entry: e, choice: choice})
	}
	for _, e := range silent {
		decisions = append(decisions, decision{entry: e, choice: component.Restore})
	}
	return decisions, 0, true
}

// recheckApps checks the apps again, now the rest is installed, and runs
// the hooks pending then, as a step. Any other item of theirs is left for
// the next apply.
func (s *Session) recheckApps() {
	env := s.env()
	c := apps.NewComponent()
	c.Check(env, false)
	pending := slices.ContainsFunc(c.Hooks().Items, func(item component.Item) bool { return item.Kind == component.Pending })
	if c.Hooks().Result == component.Error {
		s.recordStep("Apps check", "failed")
		s.printFailedCheck(c.Hooks())
	}
	if pending {
		s.runLoggedStep("Apps hooks", step{label: "run_apps_hooks", fn: func(c *Session) bool { return apps.Run(c.executor(), env) }})
	}
}
