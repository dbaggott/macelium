package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/reconcile"
	"github.com/dbaggott/macelium/internal/run"
)

// checkTable returns each check that ran, in the order plan prints them:
// registry order, the advisory checks last.
func (s *Session) checkTable() []*component.Check {
	var table, advisory []*component.Check
	for _, c := range s.components {
		for _, check := range c.Checks() {
			if check.Advisory {
				advisory = append(advisory, check)
			} else {
				table = append(table, check)
			}
		}
	}
	return append(table, advisory...)
}

func (s *Session) failedChecks() string {
	var failed []string
	for _, c := range s.checkTable() {
		if c.Result == component.Error {
			failed = append(failed, c.Name)
		}
	}
	return strings.Join(failed, ", ")
}

// tally counts the plan's items: those a restore changes, the upgrades,
// those left undecided, which restoring a whole section does not choose,
// and the commits the checkout lacks.
type tally struct{ change, upgrade, undecided, commits int }

func (s *Session) tally() tally {
	var t tally
	for _, c := range s.checkTable() {
		for _, item := range c.Items {
			switch item.Kind {
			case component.Behind:
				t.commits++
			case component.Outdated:
				t.upgrade++
			default:
				if _, ok := reconcile.Update(item); ok {
					t.change++
				} else {
					t.undecided++
				}
			}
		}
	}
	return t
}

// planStatus is 0 when nothing differs, 2 when anything does, 1 when a check
// failed, whatever the others found. An advisory check's drift does not
// count.
func (s *Session) planStatus() int {
	drift := false
	for _, c := range s.checkTable() {
		if c.Result == component.Error {
			return 1
		}
		if c.Result == component.Drift && !c.Advisory {
			drift = true
		}
	}
	if drift {
		return 2
	}
	return 0
}

// planSections returns the components' own sections, in stage then
// registry order, and the warnings about them.
func (s *Session) planSections() (listed []component.Section, warnings []string) {
	env := s.env()
	for _, stage := range []component.Stage{component.Checkout, component.Machine} {
		for _, c := range s.components {
			if c.Stage() != stage {
				continue
			}
			sections, w := c.Plan(env)
			warnings = append(warnings, w...)
			listed = append(listed, sections...)
		}
	}
	return listed, warnings
}

// printFailedChecks prints each failed check's detail to stderr.
func (s *Session) printFailedChecks() {
	for _, c := range s.checkTable() {
		if c.Result == component.Error {
			s.printFailedCheck(c)
		}
	}
}

// printFailedCheck prints a failed check's detail to stderr.
func (s *Session) printFailedCheck(c *component.Check) {
	lines := strings.Split(c.Detail, "\n")
	fmt.Fprintf(s.Err, "\nCheck '%s' failed: %s\n", c.Name, lines[0])
	if len(lines) > 1 {
		fmt.Fprintln(s.Err, component.Indent(strings.Join(lines[1:], "\n")))
	}
}

// printPlanWarnings takes the plan's warnings, which count toward nothing,
// and prints every warning so far.
func (s *Session) printPlanWarnings(warnings []string) {
	for _, w := range warnings {
		s.warn(w)
	}
	s.printWarnings()
}

// noChangesLine is the line for a plan with nothing to change.
const noChangesLine = "No changes. This machine matches the state repo."

// printPlan prints the components' own sections, then apply's lists of
// what differs, without its questions: each section's, the silent items',
// which apply installs without asking, the jobs', and the upgrades'. The failed
// checks, the warnings and the tally follow.
func (s *Session) printPlan() {
	listed, warnings := s.planSections()
	secs, jobs, silent := sections(s.triageItems())
	upgrades := s.upgradeItems()
	s.readDiffs(secs)
	for _, l := range listed {
		if len(l.Lines) > 0 {
			s.ui().Rule(l.Title)
			s.println(component.Indent(strings.Join(l.Lines, "\n")))
		}
	}
	for _, sec := range secs {
		s.printSection(sec)
	}
	if len(silent) > 0 {
		s.printSilent(silent)
	}
	if len(jobs) > 0 {
		s.printJobs(jobs)
	}
	if len(upgrades) > 0 {
		s.printUpgrades(upgrades)
	}
	s.printFailedChecks()
	s.printPlanWarnings(warnings)

	t := s.tally()
	failed := s.failedChecks()
	s.println()
	if t.change+t.upgrade+t.undecided+t.commits == 0 && failed == "" {
		s.println(noChangesLine)
		return
	}
	line := "Plan"
	if failed != "" {
		line = "Partial plan (error)"
	}
	line += fmt.Sprintf(": %d to change, %d to upgrade, %d undecided.", t.change, t.upgrade, t.undecided)
	for _, c := range s.components {
		if sum, ok := c.(component.Summarizer); ok {
			line += sum.Summary()
		}
	}
	s.println(line)
}

// notify posts a macOS notification, returning why it failed, on one line
// for the run's log line.
func notify(title, message string) (string, bool) {
	out, status := run.Capture(nil, "osascript",
		"-e", "on run argv",
		"-e", "display notification (item 2 of argv) with title (item 1 of argv)",
		"-e", "end run",
		title, message)
	if status == 0 {
		return "", true
	}
	return detailLine(run.Failure("osascript", out, status)), false
}

// notification returns the notification plan --notify posts for what it
// found, with the title "" for none.
func (s *Session) notification() (title, message string) {
	const notSetUp, checkFailed = "Macelium isn't set up", "Macelium check failed"
	switch {
	case s.newerContract:
		return "Macelium needs an upgrade", "The state repo needs a newer macelium. Run `macelium apply` to upgrade."
	case s.missingManifest:
		return notSetUp, "This Mac's chezmoi source has no macelium.conf. Run `macelium setup`, or `brew services stop macelium` to stop these checks."
	case s.manifestFailed:
		return checkFailed, "The state repo's macelium.conf has an error. Run `macelium plan` to see it."
	case s.repo == "" && s.chezmoiConfigFile() == "":
		return notSetUp, "No state repo on this Mac. Run `macelium setup`, or `brew services stop macelium` to stop these checks."
	case s.repo == "" && s.missingSource:
		return "Macelium can't find its state repo", "It may have been moved or deleted. Run `macelium setup` to see how to fix it."
	case s.repo == "":
		return checkFailed, "Couldn't look up the state repo. Run `macelium plan` to see why."
	case s.onlyFetchFailed():
		return "", ""
	}
	switch s.planStatus() {
	case 0:
		return "", ""
	case 1:
		return checkFailed, "Couldn't check " + strings.Join(s.failedSections(), ", ") + ". Run `macelium plan`, or see ~/Library/Logs/macelium-drift.log."
	default:
		secs, jobs, silent := sections(s.triageItems())
		return "Macelium drift", s.overview(secs, jobs, silent, 0) + " Run `macelium apply`."
	}
}

// onlyFetchFailed reports whether the checkout's fetch failed and no other
// check did.
func (s *Session) onlyFetchFailed() bool {
	fetchFailed := false
	for _, c := range s.checkTable() {
		if c.Result != component.Error {
			continue
		}
		if !c.FetchFailed {
			return false
		}
		fetchFailed = true
	}
	return fetchFailed
}

// failedSections returns the section title of each component with a failed
// check, in registry order.
func (s *Session) failedSections() []string {
	var titles []string
	for _, c := range s.components {
		if slices.ContainsFunc(c.Checks(), func(check *component.Check) bool { return check.Result == component.Error }) {
			titles = append(titles, sectionTitle(c.Name()))
		}
	}
	return titles
}

// printLogLine posts the run's notification, if it has one, and prints
// plan --notify's one line: the result of each check, or of the manifest
// alone when it was refused, which stops the run before any check.
func (s *Session) printLogLine() {
	notified, notifyDetail := "no", ""
	if title, message := s.notification(); title != "" {
		var ok bool
		if notifyDetail, ok = notify(title, message); ok {
			notified = "yes"
		} else {
			notified = "failed"
		}
	}
	line, errors := timestamp(), ""
	if s.manifestFailed {
		line += " manifest=error"
		errors = " manifest_error=" + shellQuote(detailLine(s.repoDetail))
	} else {
		for _, c := range s.checkTable() {
			line += " " + c.Name + "=" + string(c.Result)
			if c.Detail != "" {
				errors += " " + c.Name + "_error=" + shellQuote(detailLine(c.Detail))
			}
		}
	}
	line += " notified=" + notified + errors
	if notifyDetail != "" {
		line += " notify_error=" + shellQuote(notifyDetail)
	}
	if s.configError != "" {
		line += " config_error=" + shellQuote(s.configError)
	}
	s.println(line)
}

// shellQuote quotes s as /bin/bash's printf %q does in the C locale that
// launchd runs the service in, so the log line reads as it always has.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c >= 0x7f {
			return ansiQuote(s)
		}
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case ' ', '\t', '\'', '"', '\\', '|', '&', ';', '(', ')', '<', '>', '!', '{', '}', '*', '[', '?', ']', '^', '$', '`', ',':
			b.WriteByte('\\')
		case '#':
			if i == 0 {
				b.WriteByte('\\')
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// ansiEscapes are the escapes $'...' quoting writes for a byte, beside the
// octal it writes for any other that is not printable ASCII.
var ansiEscapes = map[byte]string{
	0x1b: `\E`, '\a': `\a`, '\b': `\b`, '\f': `\f`, '\n': `\n`, '\r': `\r`, '\t': `\t`, '\v': `\v`,
	'\'': `\'`, '\\': `\\`,
}

// ansiQuote quotes s as $'...', for a string that is not all printable
// ASCII.
func ansiQuote(s string) string {
	var b strings.Builder
	b.WriteString("$'")
	for i := 0; i < len(s); i++ {
		c := s[i]
		if e, ok := ansiEscapes[c]; ok {
			b.WriteString(e)
		} else if c < 0x20 || c >= 0x7f {
			fmt.Fprintf(&b, `\%03o`, c)
		} else {
			b.WriteByte(c)
		}
	}
	b.WriteString("'")
	return b.String()
}

// Plan compares this machine with the state repo, prints the difference, or
// with notify one log line, and returns plan's exit status. With notify, it
// does nothing but when this Mac's schedule has a check due, and records the
// check unless only the fetch failed, which leaves the next tick due.
func (s *Session) Plan(notifyMode bool) int {
	started := time.Now()
	if notifyMode && !s.checkDue(started) {
		return 0
	}
	s.findCheckout()
	if s.manifestFailed {
		if notifyMode {
			s.printLogLine()
			s.recordCheck(started)
		} else {
			s.printError(s.repoDetail)
		}
		return 1
	}
	if notifyMode {
		// No one is watching, so the fetch, which may wait out its retries,
		// runs beside the checks.
		s.unattended = true
		s.runChecks(false, component.Checkout, component.Machine)
		s.printLogLine()
		if !s.onlyFetchFailed() {
			s.recordCheck(started)
		}
		return s.planStatus()
	}
	if s.repo == "" {
		return s.refuseMissingCheckout()
	}
	s.withSpinner("Fetching the state repo", func() { s.runChecks(true, component.Checkout) })
	if status, stop := s.planSelfUpgrade(); stop {
		return status
	}
	s.withSpinner("Comparing this machine with the state repo", func() { s.runChecks(true, component.Machine) })
	s.printPlan()
	return s.planStatus()
}
