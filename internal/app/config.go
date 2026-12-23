package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/localconfig"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/schedule"
	"github.com/dbaggott/macelium/internal/ui"
	"github.com/dbaggott/macelium/internal/wording"
)

// configName is how messages name this Mac's settings file.
const configName = "~/.config/macelium/config"

// configSettings are macelium's settings, which this Mac's settings file and
// the state repo's macelium.conf take.
var configSettings = []localconfig.Setting{
	{
		Key: "schedule", Default: schedule.Default, Words: []string{"every", "daily"},
		Check: func(value string) (string, error) {
			s, err := schedule.Parse(value)
			return s.String(), err
		},
	},
	{Key: historyDaysKey, Default: "180", Check: checkHistoryDays},
}

// notSet is how config shows a place that doesn't set a setting.
const notSet = "–"

func (s *Session) configFile() string {
	return filepath.Join(paths.MaceliumConfig(s.home), "config")
}

func (s *Session) lastCheckFile() string {
	return filepath.Join(s.stateDir(), "last-check")
}

func (s *Session) fetchFailingSinceFile() string {
	return filepath.Join(s.stateDir(), "fetch-failing-since")
}

// SettingCompletions returns what completes `config set`'s next argument,
// after args: a setting, then the first word of its value.
func SettingCompletions(args []string) []string {
	switch len(args) {
	case 0:
		return SettingKeys()
	case 1:
		if setting, ok := findSetting(args[0]); ok {
			return slices.Clone(setting.Words)
		}
	}
	return nil
}

// IsSetting reports whether key is one of macelium's settings.
func IsSetting(key string) bool {
	_, ok := findSetting(key)
	return ok
}

// badLine is a bad line of the settings file as a message gives it.
func badLine(b localconfig.BadLine) string {
	return fmt.Sprintf("%s line %d: %q %s", configName, b.Number, b.Text, b.Problem)
}

// ConfigList prints the settings, the catalog and what this Mac ignores,
// and where macelium keeps things. It returns config's exit status.
func (s *Session) ConfigList() int {
	r := s.newRun()
	return r.endConfig(r.configList())
}

// ConfigGet prints the setting key, as it is in each place that can set it.
func (s *Session) ConfigGet(key string) int {
	r := s.newRun()
	r.withArgs([]string{key})
	return r.endConfig(r.configGet(key))
}

// ConfigSet sets the setting key to value on this Mac, or with inStateRepo
// in the state repo's macelium.conf.
func (s *Session) ConfigSet(key, value string, inStateRepo bool) int {
	r := s.newRun()
	r.withArgs(withStateRepoFlag([]string{key, value}, inStateRepo))
	if _, ok := r.knownSetting(key); !ok {
		return r.endConfig(1)
	}
	if strings.TrimSpace(value) == "" {
		r.printError("no value given for " + key + ". Run `macelium config unset " + key + "` to remove it")
		return r.endConfig(1)
	}
	return r.endConfig(r.configChange(key, value, inStateRepo))
}

// ConfigUnset removes the setting key from this Mac's settings file, or with
// inStateRepo from the state repo's macelium.conf.
func (s *Session) ConfigUnset(key string, inStateRepo bool) int {
	r := s.newRun()
	r.withArgs(withStateRepoFlag([]string{key}, inStateRepo))
	return r.endConfig(r.configChange(key, "", inStateRepo))
}

// ConfigIgnored runs `macelium config ignored`, which can replace mise's
// config.
func (s *Session) ConfigIgnored() int {
	r := s.newRun()
	return r.endHistory(r.ended(r.configIgnored()))
}

// ConfigCatalog runs `macelium config catalog` with args, whose add stops
// ignoring the file.
func (s *Session) ConfigCatalog(args []string) int {
	r := s.newRun()
	r.withArgs(args)
	return r.endHistory(r.ended(r.configCatalog(args)))
}

func withStateRepoFlag(args []string, inStateRepo bool) []string {
	if inStateRepo {
		return append(args, "--state-repo")
	}
	return args
}

// endConfig ends the record of a config command that shows or changes a
// setting. It doesn't point at the history: config itself undoes a setting.
func (r *Run) endConfig(status int) int {
	status = r.ended(status)
	r.endRecord(status)
	return status
}

// readConfig reads this Mac's settings file, saying why when it can't.
func (s *Session) readConfig() (*localconfig.File, bool) {
	f, err := localconfig.Read(s.configFile(), configSettings)
	if err != nil {
		s.printError("could not read " + configName + ": " + err.Error())
		return nil, false
	}
	return f, true
}

// knownSetting returns the setting key names, or says why it is not one.
func (s *Session) knownSetting(key string) (localconfig.Setting, bool) {
	setting, ok := findSetting(key)
	switch {
	case ok:
	case slices.Contains(manifestDeclarations[KnownContract], key):
		s.printError(key + " is declared in the state repo's macelium.conf, not set with config")
	default:
		s.printError("'" + key + "' is not a setting. The settings are: " + strings.Join(SettingKeys(), ", "))
	}
	return setting, ok
}

func (s *Session) configGet(key string) int {
	if _, ok := s.knownSetting(key); !ok {
		return 1
	}
	s.findCheckout()
	f, ok := s.readConfig()
	if !ok {
		return 1
	}
	return max(s.printErr(s.printSettings(f, []string{key}, "Setting")), s.printBadLines(f))
}

// configChange sets key to value, or with value "" removes it, on this Mac or
// in the state repo, then prints the setting as it now is.
func (r *Run) configChange(key, value string, inStateRepo bool) int {
	setting, ok := r.knownSetting(key)
	if !ok {
		return 1
	}
	if value != "" {
		shown, err := setting.Check(value)
		if err != nil {
			r.printError("'" + value + "' is not a " + key + ": " + err.Error())
			return 1
		}
		value = shown
	}
	if inStateRepo {
		return r.changeInStateRepo(key, value)
	}
	r.findCheckout()
	f, ok := r.readConfig()
	if !ok {
		return 1
	}
	before, wasSet := f.Get(key)
	if !wasSet {
		before = ""
	}
	var rewrote bool
	if value == "" {
		rewrote = f.Reset(key)
	} else {
		var err error
		if rewrote, err = f.Set(key, value); err != nil {
			r.printError("'" + value + "' is not a " + key + ": " + err.Error())
			return 1
		}
	}
	if rewrote {
		if err := f.Write(r.history); err != nil {
			r.printError("could not write " + configName + ": " + err.Error())
			return 1
		}
	}
	message := changed(key, wording.Fill("on this {machine}"), wording.Fill("from this {machine}"), before, value)
	// Lines the value doesn't show: bad ones, repeats, or its own spelling.
	if rewrote && before == value {
		message = fmt.Sprintf(wording.Fill("%s is already %s on this {machine}. Rewrote its lines in %s."), key, value, configName)
		if value == "" {
			message = fmt.Sprintf(wording.Fill("Removed %s's bad lines from this {machine}."), key)
		}
	}
	r.println(message + "\n")
	status := r.printErr(r.printSettings(f, []string{key}, "Setting"))
	for _, b := range f.Bad {
		r.warn(badLine(b))
	}
	r.printWarnings()
	return status
}

// changed says how key changed from before to after, "" being unset, where
// it is set (on) and where it is removed from (from).
func changed(key, on, from, before, after string) string {
	switch {
	case before == after && after == "":
		return fmt.Sprintf("%s isn't set %s.", key, on)
	case before == after:
		return fmt.Sprintf("%s is already %s %s.", key, after, on)
	case after == "":
		return fmt.Sprintf("Removed %s %s (was %s).", key, from, before)
	case before == "":
		return fmt.Sprintf("Set %s %s to %s.", key, on, after)
	}
	return fmt.Sprintf("Changed %s %s from %s to %s.", key, on, before, after)
}

// configList prints every setting, then, with a state repo, how much the
// user added to the catalog there, how much this Mac ignores, then where
// macelium keeps things. It returns 1 when the settings file has a bad line,
// or a setting, what is ignored or what is added can't be read, having said
// so.
func (r *Run) configList() int {
	f, ok := r.readConfig()
	if !ok {
		return 1
	}
	// First, so that the settings are read from the checkout it takes.
	list, connected, listErr := r.userList()
	inRepo := r.stateRepoColumn()
	settingsErr := r.printSettings(f, SettingKeys(), "Settings")
	p := r.ui()
	hints := [][]string{
		{wording.Fill("Set on this {machine}"), "macelium config set <setting> <value>"},
		{"Remove a value", "macelium config unset <setting>"},
	}
	if r.repo != "" {
		hints = [][]string{hints[0],
			{"Set in " + inRepo, "macelium config set <setting> <value> --state-repo"},
			{"Remove a value", "macelium config unset <setting> [--state-repo]"},
		}
	}
	r.println("\n" + p.Paint(strings.Join(indented(ui.Columns(hints)), "\n"), ui.Dim))

	tracked, commands := [][]string{{"What macelium tracks"}}, []string{}
	if connected && listErr == nil {
		tracked = append(tracked, []string{"  " + catalogWord, fmt.Sprintf("%d added in %s", len(list.Lines.Added()), inRepo)})
		commands = append(commands, catalogWord)
	}
	entries, ignoredErr := r.ignoredEntries()
	if ignoredErr == nil {
		tracked = append(tracked, []string{"  " + ignoredWord, fmt.Sprintf(wording.Fill("%d on this {machine}"), len(entries))})
		commands = append(commands, ignoredWord)
	}
	if len(commands) > 0 {
		r.println("\n" + strings.Join(ui.Columns(tracked), "\n"))
		show := [][]string{{"Show or change", "macelium config " + strings.Join(commands, "|")}}
		r.println("\n" + p.Paint(strings.Join(indented(ui.Columns(show)), "\n"), ui.Dim))
	}

	r.println("\nWhere macelium keeps things (built in, can't be changed)")
	r.println(strings.Join(indented(ui.Columns(r.locationRows())), "\n"))
	r.printWarnings()
	status := r.printBadLines(f)
	if listErr != nil {
		// The same state repo the settings come from, so it says why too.
		settingsErr = nil
	}
	for _, err := range []error{settingsErr, ignoredErr, listErr} {
		status = max(status, r.printErr(err))
	}
	return status
}

// locationRows are where macelium keeps things, which no setting changes.
func (s *Session) locationRows() [][]string {
	rows := [][]string{
		{"State folder", s.tilde(s.stateDir())},
		{"History folder", s.tilde(history.Dir(s.stateDir()))},
		{"Settings file", configName},
	}
	if s.repo != "" {
		rows = append(rows, []string{"State repo checkout", s.tilde(s.repo)})
	}
	return rows
}

// stateRepoColumn is how config names the state repo: by its name, once the
// session has found its checkout.
func (s *Session) stateRepoColumn() string {
	if s.repo == "" {
		return "State repo"
	}
	return s.stateRepoName()
}

func indented(lines []string) []string {
	for i, l := range lines {
		lines[i] = "  " + l
	}
	return lines
}

// printSettings prints keys' settings as a table, heading the first column
// with heading: each one's current value, on this Mac, in the state repo
// and by default. It returns why the state repo's settings can't be
// read, if they can't.
func (s *Session) printSettings(f *localconfig.File, keys []string, heading string) error {
	rows := [][]string{{heading, "Current", wording.Fill("This {machine}"), s.stateRepoColumn(), "Default"}}
	indent := ""
	if len(keys) > 1 {
		indent = "  "
	}
	var failed error
	for _, key := range keys {
		l, err := s.layersOf(f, key)
		if err != nil {
			failed = err
		}
		rows = append(rows, []string{indent + key, l.inEffect(), orNotSet(l.thisMac), orNotSet(l.stateRepo), l.builtIn})
	}
	s.println(strings.Join(ui.Columns(rows), "\n"))
	if failed != nil {
		return fmt.Errorf("could not read the state repo's settings: %w", failed)
	}
	return nil
}

// printErr prints err, if there is one, and returns the exit status it
// makes.
func (s *Session) printErr(err error) int {
	if err == nil {
		return 0
	}
	s.printError(err.Error())
	return 1
}

func orNotSet(value string) string {
	if value == "" {
		return notSet
	}
	return value
}

// printBadLines prints each bad line of the settings file, and returns 1
// when there is one.
func (s *Session) printBadLines(f *localconfig.File) int {
	for _, b := range f.Bad {
		s.printError(badLine(b))
	}
	if len(f.Bad) > 0 {
		return 1
	}
	return 0
}

// checkDue reports whether the scheduled check is due at now.
func (r *Run) checkDue(now time.Time) bool {
	return r.checkSchedule().Due(r.lastCheck(), now)
}

// checkSchedule returns the scheduled check's schedule: what the schedule
// setting has, or the default when this Mac's contract was refused, which
// leaves its files unread.
func (r *Run) checkSchedule() schedule.Schedule {
	value := schedule.Default
	if r.machineRefusal == nil {
		value = r.scheduleInEffect()
	}
	sched, _ := schedule.Parse(value)
	return sched
}

// lastCheck returns when the last scheduled check started, zero with no
// record of one or one that does not parse, which is due.
func (s *Session) lastCheck() time.Time {
	if times := readTimes(s.lastCheckFile()); len(times) == 1 {
		return times[0]
	}
	return time.Time{}
}

// scheduleInEffect returns the schedule setting in effect for checkSchedule. It
// sets configError when the settings file has a bad line or could not be
// read. A schedule the state repo sets that can't be read is the default,
// since the check reports the state repo's problem.
func (r *Run) scheduleInEffect() string {
	f, err := localconfig.Read(r.configFile(), configSettings)
	if err != nil {
		r.configError = "could not read " + configName + ": " + err.Error()
		return schedule.Default
	}
	var bad []string
	for _, b := range f.Bad {
		bad = append(bad, badLine(b))
	}
	r.configError = strings.Join(bad, "; ")
	if inEffect, err := r.settingInEffect(f, "schedule"); err == nil {
		return inEffect
	}
	return schedule.Default
}

// recordCheck records started, when a scheduled check started, as the last
// check's time.
func (s *Session) recordCheck(started time.Time) {
	// A record that fails to write leaves the next tick due, which runs
	// the check again rather than skipping one.
	writeTimes(s.lastCheckFile(), started)
}

// recordFetch records whether a scheduled check that started at started
// could fetch the checkout, and returns when its fetches began failing
// without a break, zero when it could. The record holds that time and the
// last failed attempt's. Until the failure has lasted fetchFailureTolerance,
// and so been notified, the check stays due and runs hourly, so a gap of more
// than fetchFailureTolerance since the last attempt means the Mac was shut or
// asleep: a break, and the count starts again at started. Once notified, the
// schedule spaces the attempts, and no gap is a break. A record that does not
// parse, or holds a time later than started, is read as absent.
func (s *Session) recordFetch(started time.Time, fetched bool) time.Time {
	file := s.fetchFailingSinceFile()
	if fetched {
		_ = os.Remove(file)
		return time.Time{}
	}
	since := started
	if times := readTimes(file); len(times) == 2 {
		began, last := times[0], times[1]
		notified := last.Sub(began) >= fetchFailureTolerance
		if !began.After(last) && !last.After(started) && (notified || started.Sub(last) <= fetchFailureTolerance) {
			since = began
		}
	}
	// A record that fails to write starts the count again on the next
	// run, which delays the notification rather than posting it early.
	writeTimes(file, since, started)
	return since
}

// readTimes returns the RFC 3339 times file holds, a line each, or nil when
// it can't be read or a line does not parse.
func readTimes(file string) []time.Time {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var times []time.Time
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		t, err := time.Parse(time.RFC3339, line)
		if err != nil {
			return nil
		}
		times = append(times, t)
	}
	return times
}

// writeTimes writes times to file in RFC 3339, a line each. A failed write is
// left unreported: each record's reader treats a missing one as the safe case.
func writeTimes(file string, times ...time.Time) {
	var b strings.Builder
	for _, t := range times {
		b.WriteString(t.UTC().Format(time.RFC3339) + "\n")
	}
	_ = paths.WriteAtomic(file, []byte(b.String()), 0o644)
}
