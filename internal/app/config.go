package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/dbaggott/macelium/internal/localconfig"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/schedule"
)

// configName is how messages name this Mac's settings file.
const configName = "~/.config/macelium/config"

// configSettings are the settings this Mac's settings file takes.
var configSettings = []localconfig.Setting{
	{
		Key: "schedule", Default: schedule.Default, Words: []string{"every", "daily"},
		Check: func(value string) (string, error) {
			s, err := schedule.Parse(value)
			return s.String(), err
		},
	},
}

// resetWord is the value that removes a setting from the file.
const resetWord = "default"

func (s *Session) configFile() string {
	return filepath.Join(s.home, ".config/macelium/config")
}

func (s *Session) lastCheckFile() string {
	return filepath.Join(s.stateDir(), "last-check")
}

// ConfigCompletions returns what completes a config command's next
// argument, after args.
func ConfigCompletions(args []string) []string {
	var words []string
	switch len(args) {
	case 0:
		for _, s := range configSettings {
			words = append(words, s.Key)
		}
		words = append(words, ignoredWord)
	case 1:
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

// Config prints this Mac's settings and how much it ignores, or with a key
// that one, or with a key and a value sets it, and returns config's exit
// status.
func (s *Session) Config(args []string) int {
	if len(args) > 0 && args[0] == ignoredWord {
		if len(args) > 1 {
			s.printError(ignoredWord + " takes no value: run `macelium config " + ignoredWord + "` to change what is ignored")
			return 1
		}
		return s.configIgnored()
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
			s.printError("'" + key + "' is not a setting. The settings are: " + strings.Join(ConfigCompletions(nil), ", "))
		}
		return 1
	}
	if len(args) == 1 {
		return s.printSettings(f, []localconfig.Setting{setting})
	}
	value := strings.Join(args[1:], " ")
	if value == resetWord {
		f.Reset(key)
	} else if err := f.Set(key, value); err != nil {
		s.printError("'" + value + "' is not a " + key + ": " + err.Error())
		return 1
	}
	if err := f.Write(); err != nil {
		s.printError("could not write " + configName + ": " + err.Error())
		return 1
	}
	s.printSettingLines(f, []localconfig.Setting{setting})
	for _, b := range f.Bad {
		s.warn(badLine(b))
	}
	s.printWarnings()
	return 0
}

// printConfig prints every setting, then how much this Mac ignores, and
// returns 1 when the settings file has a bad line or what is ignored can't
// be read, having said so.
func (s *Session) printConfig(f *localconfig.File) int {
	rows := settingRows(f, f.Settings())
	entries, err := s.ignoredEntries()
	if err == nil {
		count := fmt.Sprintf("%d items", len(entries))
		if len(entries) == 1 {
			count = "1 item"
		}
		rows = append(rows, configRow{ignoredWord, count, "macelium config " + ignoredWord})
	}
	s.printRows(rows)
	s.printWarnings()
	status := s.printBadLines(f)
	if err != nil {
		s.printError(err.Error())
		return 1
	}
	return status
}

// printSettings prints settings as they stand, then each bad line, and
// returns 1 when there is one.
func (s *Session) printSettings(f *localconfig.File, settings []localconfig.Setting) int {
	s.printSettingLines(f, settings)
	return s.printBadLines(f)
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
// comes from or is changed.
type configRow struct{ key, value, from string }

func settingRows(f *localconfig.File, settings []localconfig.Setting) []configRow {
	rows := make([]configRow, len(settings))
	for i, setting := range settings {
		value, fromFile := f.Get(setting.Key)
		rows[i] = configRow{setting.Key, value, resetWord}
		if fromFile {
			rows[i].from = configName
		}
	}
	return rows
}

// printSettingLines prints a line per setting.
func (s *Session) printSettingLines(f *localconfig.File, settings []localconfig.Setting) {
	s.printRows(settingRows(f, settings))
}

// printRows prints a line per row, in columns.
func (s *Session) printRows(rows []configRow) {
	keyWidth, valueWidth := 0, 0
	for _, r := range rows {
		keyWidth, valueWidth = max(keyWidth, len(r.key)), max(valueWidth, len(r.value))
	}
	for _, r := range rows {
		s.printf("%-*s  %-*s  (%s)\n", keyWidth, r.key, valueWidth, r.value, r.from)
	}
}

// checkDue reports whether diff --notify's check is due at now, as this
// Mac's schedule has it. It sets configError when the settings file has a
// bad line or could not be read.
func (s *Session) checkDue(now time.Time) bool {
	value := schedule.Default
	if f, err := localconfig.Read(s.configFile(), configSettings); err != nil {
		s.configError = "could not read " + configName + ": " + err.Error()
	} else {
		value, _ = f.Get("schedule")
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
