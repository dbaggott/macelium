package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/localconfig"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/schedule"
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

// resetWord is the value that removes a setting from the file.
const resetWord = "default"

func (s *Session) configFile() string {
	return filepath.Join(paths.MaceliumConfig(s.home), "config")
}

func (s *Session) lastCheckFile() string {
	return filepath.Join(s.stateDir(), "last-check")
}

// ConfigCompletions returns what completes a config command's next
// argument, after args, with shared when it has --shared, which takes
// settings alone.
func ConfigCompletions(args []string, shared bool) []string {
	var words []string
	switch len(args) {
	case 0:
		words = settingKeys()
		if !shared {
			words = append(words, ignoredWord, catalogWord)
		}
	case 1:
		if args[0] == catalogWord && !shared {
			return []string{addWord, removeWord}
		}
		for _, s := range configSettings {
			if s.Key == args[0] {
				words = append(slices.Clone(s.Words), resetWord)
			}
		}
	}
	return words
}

// badLine is a bad line of the settings file as a message gives it.
func badLine(b localconfig.BadLine) string {
	return fmt.Sprintf("%s line %d: %q %s", configName, b.Number, b.Text, b.Problem)
}

// Config prints the settings, how much this Mac ignores, how much the user
// added to the catalog and where macelium keeps things, or with a key that
// setting, or with a key and a value sets it on this Mac, or with shared for
// every Mac in the state repo. It returns config's exit status.
func (s *Session) Config(args []string, shared bool) int {
	if shared {
		s.withArgs(append([]string{"--shared"}, args...))
	} else {
		s.withArgs(args)
	}
	return s.endHistory(s.config(args, shared))
}

func (s *Session) config(args []string, shared bool) int {
	if shared {
		if _, ok := findSetting(firstOf(args)); !ok || len(args) < 2 {
			s.printError("--shared takes a setting and a value: " + strings.Join(settingKeys(), ", "))
			return 1
		}
		return s.setShared(args[0], strings.Join(args[1:], " "))
	}
	if len(args) > 0 && args[0] == ignoredWord {
		if len(args) > 1 {
			s.printError(ignoredWord + " takes no value: run `macelium config " + ignoredWord + "` to change what is ignored")
			return 1
		}
		return s.configIgnored()
	}
	if len(args) > 0 && args[0] == catalogWord {
		return s.configCatalog(args[1:])
	}
	f, err := localconfig.Read(s.configFile(), configSettings)
	if err != nil {
		s.printError("could not read " + configName + ": " + err.Error())
		return 1
	}
	if len(args) == 0 {
		return s.printConfig(f)
	}
	key := args[0]
	setting, ok := f.Setting(key)
	if !ok {
		if slices.Contains(manifestDeclarations[KnownContract], key) {
			s.printError(key + " is set for every Mac in macelium.conf in the state repo, not here")
		} else {
			s.printError("'" + key + "' is not a setting. The settings are: " + strings.Join(ConfigCompletions(nil, false), ", "))
		}
		return 1
	}
	if len(args) == 1 {
		return max(s.printSettingLines(f, []localconfig.Setting{setting}), s.printBadLines(f))
	}
	value := strings.Join(args[1:], " ")
	if value == resetWord {
		f.Reset(key)
	} else if err := f.Set(key, value); err != nil {
		s.printError("'" + value + "' is not a " + key + ": " + err.Error())
		return 1
	}
	if err := f.Write(s.history); err != nil {
		s.printError("could not write " + configName + ": " + err.Error())
		return 1
	}
	status := s.printSettingLines(f, []localconfig.Setting{setting})
	for _, b := range f.Bad {
		s.warn(badLine(b))
	}
	s.printWarnings()
	return status
}

// printConfig prints every setting, how much this Mac ignores, then, with a
// state repo, how much the user added to the catalog there, then where
// macelium keeps things. It returns 1 when the settings file has a bad line,
// or a setting, what is ignored or what is added can't be read, having said
// so.
func (s *Session) printConfig(f *localconfig.File) int {
	// First, so that the settings are read from the checkout it takes.
	list, connected, listErr := s.userList()
	rows, settingsErr := s.settingRows(f, f.Settings())
	sections := []configSection{{"Settings", rows}}
	entries, err := s.ignoredEntries()
	if err == nil {
		count := fmt.Sprintf("%d items", len(entries))
		if len(entries) == 1 {
			count = "1 item"
		}
		sections = append(sections, configSection{"This Mac", []configRow{{ignoredWord, count, "macelium config " + ignoredWord}}})
	}
	if connected && listErr == nil {
		sections = append(sections, configSection{s.stateRepoName(), []configRow{{catalogWord, fmt.Sprintf("%d added", len(list.Added())), "macelium config " + catalogWord}}})
	}
	s.println(strings.Join(sectionLines(sections), "\n"))
	s.println("Fixed:\n" + component.Indent(strings.Join(rowLines(s.fixedRows()), "\n")))
	s.printWarnings()
	status := s.printBadLines(f)
	if listErr != nil {
		// The same state repo the settings come from, so it says why too.
		settingsErr = nil
	}
	for _, err := range []error{settingsErr, err, listErr} {
		if err != nil {
			s.printError(err.Error())
			status = 1
		}
	}
	return status
}

// fixedRows are where macelium keeps things, which no setting changes.
func (s *Session) fixedRows() []configRow {
	rows := []configRow{
		{"state folder", s.tilde(s.stateDir()), ""},
		{"history folder", s.tilde(history.Dir(s.stateDir())), ""},
		{"settings file", configName, ""},
	}
	if s.repo != "" {
		rows = append(rows, configRow{"state repo checkout", s.tilde(s.repo), ""})
	}
	return rows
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

// configRow is a line config prints: a key, its value, and where the value
// comes from or is changed, if anywhere.
type configRow struct{ key, value, from string }

// configSection is a heading config prints and its rows.
type configSection struct {
	heading string
	rows    []configRow
}

// settingRows returns a row per setting, with f this Mac's settings file, or,
// when the state repo's settings can't be read, why, with a row of unknown
// value for each setting this Mac doesn't set.
func (s *Session) settingRows(f *localconfig.File, settings []localconfig.Setting) ([]configRow, error) {
	rows := make([]configRow, len(settings))
	var failed error
	for i, setting := range settings {
		value, from, err := s.settingIn(f, setting.Key)
		if err != nil {
			value, from = "unknown", "the state repo's settings can't be read"
			failed = fmt.Errorf("could not read the state repo's settings: %w", err)
		}
		rows[i] = configRow{setting.Key, value, from}
	}
	return rows, failed
}

// printSettingLines prints a line per setting, and, when the state repo's
// settings can't be read, why, returning 1.
func (s *Session) printSettingLines(f *localconfig.File, settings []localconfig.Setting) int {
	rows, err := s.settingRows(f, settings)
	s.println(strings.Join(rowLines(rows), "\n"))
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	return 0
}

// sectionLines returns each section's heading and its rows, indented, the
// rows of every section in the same columns.
func sectionLines(sections []configSection) []string {
	var rows []configRow
	for _, sec := range sections {
		rows = append(rows, sec.rows...)
	}
	lines := rowLines(rows)
	var out []string
	for _, sec := range sections {
		out = append(out, sec.heading+":", component.Indent(strings.Join(lines[:len(sec.rows)], "\n")))
		lines = lines[len(sec.rows):]
	}
	return out
}

// rowLines returns a line per row, in columns.
func rowLines(rows []configRow) []string {
	keyWidth, valueWidth := 0, 0
	for _, r := range rows {
		keyWidth, valueWidth = max(keyWidth, len(r.key)), max(valueWidth, len(r.value))
	}
	lines := make([]string, len(rows))
	for i, r := range rows {
		if r.from == "" {
			lines[i] = fmt.Sprintf("%-*s  %s", keyWidth, r.key, r.value)
			continue
		}
		lines[i] = fmt.Sprintf("%-*s  %-*s  (%s)", keyWidth, r.key, valueWidth, r.value, r.from)
	}
	return lines
}

// firstOf returns args' first, or "".
func firstOf(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// checkDue reports whether diff --notify's check is due at now, as the
// schedule setting has it. It sets configError when the settings file has a
// bad line or could not be read. A schedule the state repo sets that can't be
// read is the default, since the check reports the state repo's problem.
func (s *Session) checkDue(now time.Time) bool {
	value := schedule.Default
	if f, err := localconfig.Read(s.configFile(), configSettings); err != nil {
		s.configError = "could not read " + configName + ": " + err.Error()
	} else {
		if v, _, err := s.settingIn(f, "schedule"); err == nil {
			value = v
		}
		var bad []string
		for _, b := range f.Bad {
			bad = append(bad, badLine(b))
		}
		s.configError = strings.Join(bad, "; ")
	}
	sched, _ := schedule.Parse(value)
	var last time.Time
	if data, err := os.ReadFile(s.lastCheckFile()); err == nil {
		// One that does not parse stays zero, which is due.
		last, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	}
	return sched.Due(last, now)
}

// recordCheck records started, when a check of diff --notify's started, as
// the last check's time.
func (s *Session) recordCheck(started time.Time) {
	// A record that fails to write leaves the next tick due, which runs
	// the check again rather than skipping one.
	_ = paths.WriteAtomic(s.lastCheckFile(), []byte(started.UTC().Format(time.RFC3339)+"\n"), 0o644)
}
