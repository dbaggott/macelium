package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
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
			switch {
			case item.Kind == component.Behind:
				t.commits++
			case item.Kind == component.Outdated:
				t.upgrade++
			case item.Decided():
				t.change++
			default:
				t.undecided++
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

// planSections returns plan's sections, in stage then registry order, the
// advisory ones apart, and the warnings about them.
func (s *Session) planSections() (main, advisory, warnings []string) {
	env := s.env()
	for _, stage := range []component.Stage{component.Checkout, component.Machine} {
		for _, c := range s.components {
			if c.Stage() != stage {
				continue
			}
			sections, w := c.Plan(env)
			warnings = append(warnings, w...)
			for _, section := range sections {
				if section.Advisory {
					advisory = append(advisory, section.Text)
				} else {
					main = append(main, section.Text)
				}
			}
		}
	}
	return main, advisory, warnings
}

// printFailedChecks prints each failed check's detail to stderr.
func (s *Session) printFailedChecks() {
	for _, c := range s.checkTable() {
		if c.Result != component.Error {
			continue
		}
		lines := strings.Split(c.Detail, "\n")
		fmt.Fprintf(s.Err, "\nCheck '%s' failed: %s\n", c.Name, lines[0])
		if len(lines) > 1 {
			fmt.Fprintln(s.Err, component.Indent(strings.Join(lines[1:], "\n")))
		}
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

// matchesLine is the line for a plan with nothing to change: held is how
// many items await their adoptions' pull requests.
func matchesLine(held int) string {
	if held > 0 {
		return "No changes. This machine matches the state repo, but for the adoptions awaiting their pull requests."
	}
	return "No changes. This machine matches the state repo."
}

// printPlan prints the components' own sections, then apply's lists of
// what differs, without its questions: each section's, the silent entries',
// which apply installs without asking, and the upgrades'. The items
// awaiting their pull requests, the advisory sections, the failed checks,
// the warnings and the tally follow.
func (s *Session) printPlan() {
	main, advisory, warnings := s.planSections()
	secs, silent := sections(s.triageEntries())
	upgrades := s.upgradeItems()
	s.readDiffs(secs)
	awaiting, held := s.awaitingSections()
	for _, text := range main {
		s.printf("%s", text)
	}
	for _, sec := range secs {
		s.printSection(sec)
	}
	if len(silent) > 0 {
		s.printSilent(silent)
	}
	if len(upgrades) > 0 {
		s.printUpgrades(upgrades)
	}
	for _, text := range append([]string{awaiting}, advisory...) {
		s.printf("%s", text)
	}
	s.printFailedChecks()
	s.printPlanWarnings(warnings)

	t := s.tally()
	failed := s.failedChecks()
	s.println()
	if t.change+t.upgrade+t.undecided+t.commits == 0 && failed == "" {
		s.println(matchesLine(held))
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

// printLogLine prints plan --notify's one line for a run whose exit status
// is status, after posting the notification when it is not 0.
func (s *Session) printLogLine(status int) {
	notified, notifyDetail := "no", ""
	if status != 0 {
		message := "Run `macelium plan`."
		if failed := s.failedChecks(); failed != "" {
			message += " Failed checks: " + failed + "."
		}
		var ok bool
		if notifyDetail, ok = notify("Macelium drift", message); ok {
			notified = "yes"
		} else {
			notified = "failed"
		}
	}
	line := timestamp()
	errors := ""
	for _, c := range s.checkTable() {
		line += " " + c.Name + "=" + string(c.Result)
		if c.Detail != "" {
			errors += " " + c.Name + "_error=" + shellQuote(detailLine(c.Detail))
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

// printRefusalLogLine posts the notification that the manifest was refused,
// and prints plan --notify's line for a run that checked nothing.
func (s *Session) printRefusalLogLine(why string) {
	notified := "yes"
	notifyDetail, ok := notify("Macelium drift", "The state repo's macelium.conf was refused. Run `macelium plan`.")
	if !ok {
		notified = "failed"
	}
	line := timestamp() + " manifest=error notified=" + notified + " manifest_error=" + shellQuote(detailLine(why))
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
// does nothing but when this Mac's schedule has a check due.
func (s *Session) Plan(notifyMode bool) int {
	if notifyMode && !s.checkDue(time.Now()) {
		return 0
	}
	s.findCheckout()
	if s.manifestFailed {
		if notifyMode {
			s.printRefusalLogLine(s.repoDetail)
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
		s.settlePending(false, false)
		status := s.planStatus()
		s.printLogLine(status)
		return status
	}
	s.withSpinner("Fetching the state repo", func() { s.runChecks(true, component.Checkout) })
	s.noteSelfUpgrade()
	s.withSpinner("Comparing this machine with the state repo", func() { s.runChecks(true, component.Machine) })
	s.settlePending(true, true)
	s.printPlan()
	return s.planStatus()
}
