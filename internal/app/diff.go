package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/machine"
)

// checkTable returns each check that ran, in the order diff prints them:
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

// diffStatus is 0 when nothing differs, 2 when anything does, 1 when a check
// failed, whatever the others found. An advisory check's drift does not
// count.
func (s *Session) diffStatus() int {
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

// diffSections returns the components' own sections, in stage then
// registry order, and the warnings about them.
func (s *Session) diffSections() (listed []component.Section, warnings []string) {
	env := s.env()
	for _, stage := range []component.Stage{component.Checkout, component.Machine} {
		for _, c := range s.components {
			if c.Stage() != stage {
				continue
			}
			sections, w := c.Diff(env)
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

// printDiffWarnings takes the diff's warnings, which count toward nothing,
// and prints every warning so far.
func (r *Run) printDiffWarnings(warnings []string) {
	for _, w := range warnings {
		r.warn(w)
	}
	r.printWarnings()
}

// noChangesLine is the line for a diff with nothing to change.
const noChangesLine = "No changes. This machine matches the state repo."

// printDiff prints the components' own sections, then resolve's lists of
// what differs, without its questions: each section's, the silent items',
// which resolve installs without asking, the jobs', and the upgrades'. The
// failed checks, the warnings and resolve's overview line follow, then what
// to run, which after a failed check is left out: resolve would stop on it.
func (r *Run) printDiff() {
	listed, warnings := r.diffSections()
	secs, jobs, silent := sections(r.triageItems())
	upgrades := r.upgradeItems()
	r.readDiffs(secs)
	for _, l := range listed {
		if len(l.Lines) > 0 {
			r.ui().Rule(l.Title)
			r.println(component.Indent(strings.Join(l.Lines, "\n")))
		}
	}
	for _, sec := range secs {
		r.printSection(sec)
	}
	if len(silent) > 0 {
		r.printSilent(silent)
	}
	if len(jobs) > 0 {
		r.printJobs(jobs)
	}
	if len(upgrades) > 0 {
		r.printUpgrades(upgrades)
	}
	r.printFailedChecks()
	r.printDiffWarnings(warnings)

	r.noteNotificationsOff()

	line := r.overview(secs, jobs, silent, len(upgrades))
	r.println()
	switch failed := r.couldNotCheck(); {
	case failed != "":
		r.println(strings.TrimSpace(failed + " " + line))
	case line == "":
		r.println(noChangesLine)
	default:
		r.println(line)
		r.println("\nRun `macelium resolve` to resolve differences between this Mac and your " + r.stateRepoName() + " repo.")
	}
}

// notification returns the notification diff --notify posts for what it
// found, with the title "" for none.
func (r *Run) notification() (title, message string) {
	const notSetUp, checkFailed = "Macelium isn't set up", "Macelium check failed"
	switch {
	case errors.As(r.machineRefusal, new(machine.NewerContractError)):
		return "Macelium needs an upgrade", "This Mac's macelium files need a newer macelium. Run `macelium resolve` to upgrade."
	case r.machineRefusal != nil:
		return checkFailed, "~/.config/macelium/contract has an error. Run `macelium diff` to see it."
	case r.newerContract:
		return "Macelium needs an upgrade", "The state repo needs a newer macelium. Run `macelium resolve` to upgrade."
	case r.missingManifest:
		return notSetUp, "This Mac's chezmoi source has no macelium.conf. Run `macelium setup`, or `brew services stop macelium` to stop these checks."
	case r.manifestFailed:
		return checkFailed, "The state repo's macelium.conf has an error. Run `macelium diff` to see it."
	case r.repo == "" && r.chezmoiConfigFile() == "":
		return notSetUp, "No state repo on this Mac. Run `macelium setup`, or `brew services stop macelium` to stop these checks."
	case r.repo == "" && r.missingSource:
		return "Macelium can't find its state repo", "It may have been moved or deleted. Run `macelium setup` to see how to fix it."
	case r.repo == "":
		return checkFailed, "Couldn't look up the state repo. Run `macelium diff` to see why."
	case r.onlyFetchFailed():
		return "", ""
	}
	switch r.diffStatus() {
	case 0:
		return "", ""
	case 1:
		return checkFailed, r.couldNotCheck() + " Run `macelium diff`, or see ~/Library/Logs/macelium/drift.log."
	default:
		secs, jobs, silent := sections(r.triageItems())
		return "This Mac has drifted from " + r.stateRepoName(), r.overview(secs, jobs, silent, 0) + "\nRun `macelium resolve`"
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

// couldNotCheck names the section of each component with a failed check, in
// registry order, or is "" with none.
func (s *Session) couldNotCheck() string {
	var titles []string
	for _, c := range s.components {
		if slices.ContainsFunc(c.Checks(), func(check *component.Check) bool { return check.Result == component.Error }) {
			titles = append(titles, sectionTitle(c.Name()))
		}
	}
	if len(titles) == 0 {
		return ""
	}
	return "Couldn't check " + strings.Join(titles, ", ") + "."
}

// printLogLine posts the run's notification, if it has one, or clears the
// notifications already posted when the run found nothing, and prints diff
// --notify's one line: the result of each check, or of this Mac's contract or
// the manifest alone when it was refused, which stops the run before any
// check.
func (r *Run) printLogLine() {
	notified, notifyDetail := "no", ""
	switch title, message := r.notification(); {
	case title != "":
		notified, notifyDetail = notify(title, message)
	case r.diffStatus() == 0:
		notifyDetail = clearNotifications()
	}
	line, errors := timestamp(), ""
	switch {
	case r.machineRefusal != nil:
		line += " mac_contract=error"
		errors = " mac_contract_error=" + shellQuote(detailLine(r.machineRefusal.Error()))
	case r.manifestFailed:
		line += " manifest=error"
		errors = " manifest_error=" + shellQuote(detailLine(r.repoDetail))
	default:
		for _, c := range r.checkTable() {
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
	if r.configError != "" {
		line += " config_error=" + shellQuote(r.configError)
	}
	r.println(line)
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

// Diff compares this machine with the state repo and prints the difference:
// its list of phases. It returns diff's exit status.
func (s *Session) Diff() int {
	r := s.newRun()
	r.diffPreFlight()
	r.fetch()
	r.inspect()
	return r.finishDiff()
}

// diffPreFlight is diff's PreFlight: the checkout this Mac is connected to,
// with a manifest this macelium reads. Its result is the checkout.
func (r *Run) diffPreFlight() {
	r.findCheckout()
	if r.manifestFailed {
		r.refuse(r.repoDetail)
		return
	}
	if r.repo == "" {
		r.refuseMissingCheckout()
		return
	}
	checkout := r.repo
	r.checkout = &checkout
}

// fetch is diff's in place of Connect, since diff writes nothing: it fetches
// the state repo, then offers a newer macelium. Its result is that what the
// state repo holds now is known.
func (r *Run) fetch() {
	if r.checkout == nil {
		return
	}
	r.withSpinner("Fetching the state repo", func() { r.runChecks(true, component.Checkout) })
	if r.diffSelfUpgrade() {
		return
	}
	r.current = true
}

// finishDiff is diff's Finish: the difference the checks found, or why the
// run stopped, and diff's exit status.
func (r *Run) finishDiff() int {
	if r.stopping() {
		r.printStopLines()
		return r.stop.status
	}
	if !r.checked {
		unexplained(r.Sub)
	}
	r.printDiff()
	return r.diffStatus()
}

// DiffNotify is diff --notify, the background check no one watches: its
// list of steps. It checks only when this Mac's schedule has a check due,
// prints one log line, posting a notification for what it found, and records
// the check unless only the fetch failed, which leaves the next tick due. It
// returns diff's exit status.
func (s *Session) DiffNotify() int {
	r := s.newRun()
	started := time.Now()
	r.notifyPreFlight(started)
	r.checkUnattended()
	return r.finishNotify(started)
}

// notifyPreFlight is diff --notify's PreFlight: a check due, this Mac's
// contract and the manifest readable. Its result is the checkout, "" when
// none was found, whose checks fail saying why. Not due, the run ends with
// status 0, and refused with 1.
func (r *Run) notifyPreFlight(started time.Time) {
	if _, err := machine.ReadContract(r.home); err != nil {
		r.machineRefusal = err
	}
	if !r.checkDue(started) {
		r.stopWith(0)
		return
	}
	if r.machineRefusal != nil {
		r.stopWith(1)
		return
	}
	r.findCheckout()
	if r.manifestFailed {
		r.stopWith(1)
		return
	}
	checkout := r.repo
	r.checkout = &checkout
}

// checkUnattended is diff --notify's Inspect, with its fetch: no one is
// watching, so the fetch, which may wait out its retries, runs beside the
// checks.
func (r *Run) checkUnattended() {
	if r.checkout == nil {
		return
	}
	r.unattended = true
	r.runChecks(false, component.Checkout, component.Machine)
	r.checked = true
}

// finishNotify is diff --notify's Finish: its log line, and the check
// recorded, for a run that was due.
func (r *Run) finishNotify(started time.Time) int {
	if r.stopping() && r.stop.status == 0 {
		return 0
	}
	if !r.stopping() && !r.checked {
		unexplained(r.Sub)
	}
	r.printLogLine()
	if r.stopping() {
		r.recordCheck(started)
		return r.stop.status
	}
	if !r.onlyFetchFailed() {
		r.recordCheck(started)
	}
	return r.diffStatus()
}
