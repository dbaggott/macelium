package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/machine"
	"github.com/dbaggott/macelium/internal/platform"
	"github.com/dbaggott/macelium/internal/schedule"
	"github.com/dbaggott/macelium/internal/wording"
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

// noChangesLine is the line for a diff with nothing to change.
const noChangesLine wording.Phrase = "No changes. This {machine} matches the state repo."

// printDiff prints Compare's result: the components' own sections, then
// resolve's lists of what differs, without its questions: each section's,
// the silent items', which resolve installs without asking, the jobs', and
// the upgrades'. The failed checks and the recap of the warnings follow,
// then the summary, Compare's overview line again, and what to run, which
// after a failed check is left out: resolve would stop on it.
func (r *Run) printDiff() {
	d := r.differences
	secs, jobs, silent := sections(d.items)
	for _, l := range d.listed {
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
	if len(d.upgrades) > 0 {
		r.printUpgrades(d.upgrades)
	}
	r.printFailedChecks()
	r.printWarnings()

	r.noteNotificationsOff()

	r.println()
	r.println(r.overviewLine(d))
	if d.failed == nil && r.overviewOf(d) != "" {
		r.println(wording.Fill("\nRun `macelium resolve` to resolve differences between this {machine} and your ") + r.stateRepoName() + " repo.")
	}
}

// finding returns what the run found, as it is announced, at now, the run's end.
func (r *Run) finding(now time.Time) platform.Finding {
	f := platform.Finding{Unsettled: r.differences != nil && r.fetchFailureSilenced(), StateDir: r.stateDir()}
	f.Title, f.Message = r.notification()
	f.Line = r.shellLine(f.Title, f.Message)
	if f.Unsettled {
		// The check is left due.
		f.Overdue = now.Add(schedule.Soon)
	} else {
		f.Overdue = r.checkSchedule().Overdue(now)
	}
	return f
}

// shellLine returns a notification as the one line a new shell prints. Only
// drift's title says something its message doesn't.
func (r *Run) shellLine(title, message string) string {
	line := message
	switch {
	case title == "":
		return ""
	case title == cannotFindRepo:
		line = "can't find the state repo. " + message
	case r.differences != nil && r.diffStatus() == 2:
		line = title + ". " + message + "."
	case r.differences != nil && !r.onlyFetchFailed():
		// A new terminal names the files without a section to put them under.
		line = strings.Replace(message, sectionTitle("dotfiles"), "Dotfiles", 1)
	}
	first, size := utf8.DecodeRuneInString(line)
	return "macelium: " + string(unicode.ToLower(first)) + strings.ReplaceAll(line[size:], "\n", " ")
}

// cannotFindRepo is the title of the notification that the state repo's
// checkout is gone.
const cannotFindRepo = "Macelium can't find its state repo"

// notification returns the notification the scheduled check posts for what
// it found, with the title "" for none.
func (r *Run) notification() (title, message string) {
	const notSetUp, checkFailed = "Macelium isn't set up", "Macelium check failed"
	switch {
	case errors.As(r.machineRefusal, new(machine.NewerContractError)):
		return "Macelium needs an upgrade", wording.Fill("This {machine}'s macelium files need a newer macelium. Run `macelium resolve` to upgrade.")
	case r.machineRefusal != nil:
		return checkFailed, "~/.config/macelium/contract has an error. Run `macelium diff` to see it."
	case r.newerContract:
		return "Macelium needs an upgrade", "The state repo needs a newer macelium. Run `macelium resolve` to upgrade."
	case r.missingManifest:
		return notSetUp, wording.Fill("This {machine}'s chezmoi source has no macelium.conf. Run `macelium setup`") + platform.Current().StopChecks + "."
	case r.manifestFailed:
		return checkFailed, "The state repo's macelium.conf has an error. Run `macelium diff` to see it."
	case r.neverSetUp():
		return notSetUp, wording.Fill("No state repo on this {machine}. Run `macelium setup`") + platform.Current().StopChecks + "."
	case r.repo == "" && r.lookupCause == checkoutGone:
		return cannotFindRepo, "It may have been moved or deleted. Run `macelium setup` to see how to fix it."
	case r.repo == "":
		return checkFailed, "Couldn't look up the state repo. Run `macelium diff` to see why."
	case r.fetchFailureSilenced():
		return "", ""
	case r.onlyFetchFailed():
		return checkFailed, "Couldn't fetch the state repo since " + r.fetchFailingSince.Local().Format("15:04 on Jan 2") + ". Run `macelium diff` to see why."
	}
	switch r.diffStatus() {
	case 0:
		return "", ""
	case 1:
		return checkFailed, r.couldNotCheck() + " Run `macelium diff`, or see " + r.tilde(filepath.Join(r.logsDir(), "drift.log")) + "."
	default:
		secs, jobs, silent := sections(r.differences.items)
		return wording.Fill("This {machine} has drifted from ") + r.stateRepoName(), r.overview(secs, jobs, silent, 0) + "\nRun `macelium resolve`"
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

// fetchFailureTolerance is how long a scheduled check's fetches can fail
// without a break before the check says so: long enough for a laptop closed or
// offline overnight, short enough that a broken credential or remote is
// noticed within a day.
const fetchFailureTolerance = 24 * time.Hour

// fetchFailureSilenced reports whether the scheduled check posts nothing and
// leaves the next tick due: only the fetch failed, and fetches have not yet
// failed for fetchFailureTolerance.
func (r *Run) fetchFailureSilenced() bool {
	return r.onlyFetchFailed() && r.fetchFailingFor < fetchFailureTolerance
}

// fetchFailed reports whether the checkout's fetch failed.
func (s *Session) fetchFailed() bool {
	return slices.ContainsFunc(s.checkTable(), func(c *component.Check) bool { return c.FetchFailed })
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

// printLogLine announces what the run found, and prints the
// scheduled check's one line: the result of each check, or of this Mac's
// contract, the manifest or the checkout alone when PreFlight stopped on it,
// before any check, then the warnings.
func (r *Run) printLogLine() {
	notified, notifyDetail := platform.Current().Drift.Announce(r.finding(time.Now()))
	line, errors := timestamp(), ""
	switch {
	case r.machineRefusal != nil:
		line += " mac_contract=error"
		errors = " mac_contract_error=" + shellQuote(onOneLine(r.machineRefusal.Error()))
	case r.manifestFailed:
		line += " manifest=error"
		errors = " manifest_error=" + shellQuote(onOneLine(r.repoDetail))
	case r.repo == "":
		line += " checkout=error"
		errors = " checkout_error=" + shellQuote(onOneLine(r.repoDetail))
	default:
		for _, c := range r.checkTable() {
			line += " " + c.Name + "=" + string(c.Result)
			if c.Detail != "" {
				errors += " " + c.Name + "_error=" + shellQuote(onOneLine(c.Detail))
			}
		}
	}
	if r.tended != "" {
		line += " tended=" + r.tended
	}
	line += " notified=" + notified + errors
	if notifyDetail != "" {
		line += " notify_error=" + shellQuote(notifyDetail)
	}
	if r.configError != "" {
		line += " config_error=" + shellQuote(r.configError)
	}
	if len(r.warnings) > 0 {
		line += " warnings=" + shellQuote(strings.Join(r.warnings, "; "))
	}
	r.println(line)
}

// onOneLine returns all of an error on one line. Which of its lines holds the
// cause differs by tool, and for a git host's by the host.
func onOneLine(detail string) string { return strings.Join(strings.Fields(detail), " ") }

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
// its list of phases, resolve's without Reconcile and Apply. It returns
// diff's exit status.
func (s *Session) Diff() int {
	r := s.newRun()
	r.argv = []string{"diff"}
	r.atExit = exitEnding{1, wording.Fill("Stopped before comparing this {machine} with the state repo.")}
	r.watched = true
	r.diffPreFlight()
	r.connect(readOnlyConnection)
	r.tend()
	r.inspect()
	r.compare()
	return r.finishDiff()
}

// diffPreFlight is diff's PreFlight: the checkout this Mac is connected to,
// with a manifest this macelium reads, offering a newer macelium as it finds
// it (findAndOffer), and warns of a run that was cut off (warnOfCutOff). Its
// result is the checkout.
func (r *Run) diffPreFlight() {
	r.upgradedFrom()
	if !r.findAndOffer(r.diffSelfUpgrade) {
		return
	}
	r.warnOfCutOff()
	checkout := r.repo
	r.checkout = &checkout
}

// finishDiff is diff's Finish: the difference the checks found, or why the
// run stopped, and diff's exit status.
func (r *Run) finishDiff() int {
	if r.stopping() {
		r.printStop()
		if r.checkout == nil {
			return didNotStart
		}
		return r.stop.status
	}
	if r.differences == nil {
		unexplained(r.Sub)
	}
	r.printDiff()
	r.updateAnnounced(false)
	return r.diffStatus()
}

// ScheduledCheck is scheduled-check, the background service's check, which
// no one watches: its list of phases, diff's with its own PreFlight and
// Finish. With now, it checks whether or not one is due, and leaves the
// schedule as it was. It returns diff's exit status.
func (s *Session) ScheduledCheck(now bool) int {
	r := s.newRun()
	r.unattended = true
	started := time.Now()
	r.scheduledPreFlight(started, now)
	r.connect(readOnlyConnection)
	r.tend()
	r.inspect()
	r.compare()
	return r.finishScheduledCheck(started, now)
}

// scheduledPreFlight is the scheduled check's PreFlight: a check due, or
// asked for now, this Mac's contract and the manifest readable, and the
// checkout found. It settles that the run offers no newer macelium. Its
// result is the checkout. Not due, the run ends with status 0, saying so on
// a terminal, and refused, or with no checkout, with 1.
func (r *Run) scheduledPreFlight(started time.Time, now bool) {
	r.noSelfUpgrade = true
	if _, err := machine.ReadContract(r.home); err != nil {
		r.machineRefusal = err
	}
	if !r.checkDue(started) && !now {
		var lines []stopLine
		if interactive() {
			lines = append(lines, errLine(r.notDueLine()))
		}
		r.stopWith(0, lines...)
		return
	}
	if r.machineRefusal != nil {
		r.stopWith(1)
		return
	}
	r.findCheckout()
	if r.manifestFailed || r.repo == "" {
		r.stopWith(1)
		return
	}
	checkout := r.repo
	r.checkout = &checkout
}

// notDueLine says that no check is due, when the last ran, and what to run
// instead.
func (r *Run) notDueLine() string {
	return "No check is due: the last ran at " + r.lastCheck().Local().Format("15:04 on Jan 2") +
		wording.Fill(". Run `macelium scheduled-check --now` to check now, or `macelium diff` to see how this {machine} differs.")
}

// finishScheduledCheck is the scheduled check's Finish: the record of when
// its fetches began failing, its log line, and the check recorded, for a run
// that was due and not asked for now, unless only the fetch failed and has
// not failed for fetchFailureTolerance, which leaves the next tick due. A run
// with no check due ends with its stop's line, if it has one.
func (r *Run) finishScheduledCheck(started time.Time, now bool) int {
	if r.stopping() && r.stop.status == 0 {
		r.printStopLines()
		// The schedule may have changed since the last check said when the next
		// is overdue.
		_, _ = platform.Current().Drift.Announce(platform.Finding{Unsettled: true, Overdue: r.checkSchedule().Overdue(r.lastCheck()), StateDir: r.stateDir()})
		return 0
	}
	if !r.stopping() && r.differences == nil {
		unexplained(r.Sub)
	}
	if !r.stopping() {
		r.fetchFailingSince = r.recordFetch(started, !r.fetchFailed())
		if !r.fetchFailingSince.IsZero() {
			r.fetchFailingFor = started.Sub(r.fetchFailingSince)
		}
	}
	r.printLogLine()
	if !now && (r.stopping() || !r.fetchFailureSilenced()) {
		r.recordCheck(started)
	}
	if r.stopping() {
		return r.stop.status
	}
	return r.diffStatus()
}
