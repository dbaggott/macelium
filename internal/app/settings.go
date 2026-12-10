package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/declare"
	"github.com/dbaggott/macelium/internal/localconfig"
)

// A setting's value is this Mac's, from its settings file, else the state
// repo's, from macelium.conf, else the setting's default. These are where a
// value comes from, as config shows it.
const (
	fromThisMac   = "this Mac"
	fromStateRepo = "state repo"
	fromDefault   = "default"
)

const historyDaysKey = "history-days"

// findSetting returns the setting of configSettings with key, if there is one.
func findSetting(key string) (localconfig.Setting, bool) {
	for _, s := range configSettings {
		if s.Key == key {
			return s, true
		}
	}
	return localconfig.Setting{}, false
}

func settingKeys() []string {
	keys := make([]string, len(configSettings))
	for i, s := range configSettings {
		keys[i] = s.Key
	}
	return keys
}

// sharedLayer is the settings the state repo sets for every Mac, by key, or
// why they can't be read.
type sharedLayer struct {
	values map[string]string
	err    error
}

// sharedSettings returns the settings the state repo sets for every Mac, or
// why they can't be read. With no state repo there are none. It reads the
// checkout chezmoi names without taking it as the session's, so any command
// can resolve a setting.
func (s *Session) sharedSettings() (map[string]string, error) {
	if s.shared == nil {
		s.shared = &sharedLayer{}
		s.shared.values, s.shared.err = s.readSharedSettings()
	}
	return s.shared.values, s.shared.err
}

func (s *Session) readSharedSettings() (map[string]string, error) {
	checkout, err := chezmoiCheckout()
	switch {
	case err != nil && s.chezmoiConfigFile() == "":
		// This Mac was never set up.
		return nil, nil
	case err != nil:
		return nil, errors.New("checkout not found: " + err.Error())
	}
	m, err := readManifest(checkout)
	switch {
	case errors.As(err, new(missingManifestError)):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return m.settings, nil
}

// settingIn returns key's value and where it comes from, with f this Mac's
// settings file.
func (s *Session) settingIn(f *localconfig.File, key string) (value, from string, err error) {
	value, set := f.Get(key)
	if set {
		return value, fromThisMac, nil
	}
	shared, err := s.sharedSettings()
	if err != nil {
		return "", "", err
	}
	if v, ok := shared[key]; ok {
		return v, fromStateRepo, nil
	}
	return value, fromDefault, nil
}

// historyDays returns how many days copies are kept, or false when this
// Mac's file can't be read, sets history-days only on bad lines, or sets
// none and the state repo's settings can't be read.
func (s *Session) historyDays() (int, bool) {
	f, err := localconfig.Read(s.configFile(), configSettings)
	if err != nil {
		return 0, false
	}
	if _, set := f.Get(historyDaysKey); !set {
		for _, b := range f.Bad {
			if b.Key == historyDaysKey {
				return 0, false
			}
		}
	}
	value, _, err := s.settingIn(f, historyDaysKey)
	if err != nil {
		return 0, false
	}
	days, err := strconv.Atoi(value)
	return days, err == nil
}

// maxHistoryDays is the most days history-days takes: a century, well
// short of where a date that many days back overflows.
const maxHistoryDays = 36500

// checkHistoryDays returns value as a number of days, from 1 to
// maxHistoryDays.
func checkHistoryDays(value string) (string, error) {
	days, err := strconv.Atoi(value)
	if err != nil || days < 1 || days > maxHistoryDays {
		return value, fmt.Errorf("a whole number of days, from 1 to %d", maxHistoryDays)
	}
	return strconv.Itoa(days), nil
}

// setShared sets the setting key to value for every Mac, in the state repo's
// macelium.conf, or with resetWord removes it there, then commits and pushes
// that. It returns the exit status.
func (s *Session) setShared(key, value string) int {
	setting, _ := findSetting(key)
	if value == resetWord {
		value = ""
	} else {
		shown, err := setting.Check(value)
		if err != nil {
			s.printError("'" + value + "' is not a " + key + ": " + err.Error())
			return 1
		}
		value = shown
	}
	s.findCheckout()
	if s.manifestFailed {
		s.printError(s.repoDetail)
		return 1
	}
	if s.repo == "" {
		return s.refuseMissingCheckout()
	}
	if err := s.latestCheckout(); err != nil {
		return s.printFailure(err)
	}
	if current, set := s.shared.values[key]; current != value || set != (value != "") {
		path := filepath.Join(s.repo, "macelium.conf")
		text, err := os.ReadFile(path)
		if err != nil {
			s.printError(err.Error())
			return 1
		}
		edited, raised, err := withShared(path, text, key, value)
		if err != nil {
			s.printError(err.Error())
			return 1
		}
		change := "set " + key + " to " + value + " for every Mac"
		if value == "" {
			change = "remove " + key + " for every Mac"
		}
		if err := s.pushStateFile("macelium.conf", []byte(edited), change); err != nil {
			return s.printFailure(err)
		}
		if !s.loadManifest(s.repo) {
			s.printError(s.repoDetail)
			return 1
		}
		if raised {
			s.println(fmt.Sprintf("macelium.conf now names contract %d, which takes settings: a Mac with an older macelium asks to upgrade it.", sharedContract))
		}
	}
	f, err := localconfig.Read(s.configFile(), configSettings)
	if err != nil {
		s.printError("could not read " + configName + ": " + err.Error())
		return 1
	}
	status := s.printSettingLines(f, []localconfig.Setting{setting})
	if _, set := f.Get(key); set {
		s.println("This Mac's own value overrides it here. Run `macelium config " + key + " " + resetWord + "` to take it.")
	}
	return status
}

// withShared returns text, the manifest at path, with the setting key set to
// value, or with value "" removed, and whether that raised its contract to
// sharedContract, the first that takes settings. Only a declaration's own
// text changes, so what shares its line stays; one it removes takes its line
// with it, which it refuses when anything but a comment shares that line.
func withShared(path string, text []byte, key, value string) (string, bool, error) {
	f, _, err := declare.Parse(path, text, manifestDeclarations[KnownContract])
	if err != nil {
		return "", false, errors.New(path + " does not parse: " + err.Error())
	}
	type edit struct {
		start, end int
		to         string
	}
	var edits []edit
	set, raised := value == "", false
	for _, d := range f.Declarations {
		// A statement's end takes in the ; that ends it.
		d.End = d.Start + len(strings.TrimRight(string(text[d.Start:d.End]), "; \t"))
		switch {
		case d.Name == key && !set:
			edits = append(edits, edit{d.Start, d.End, key + " " + value})
			set = true
		case d.Name == key:
			start := strings.LastIndexByte(string(text[:d.Start]), '\n') + 1
			end := len(text)
			if n := strings.IndexByte(string(text[d.End:]), '\n'); n >= 0 {
				end = d.End + n + 1
			}
			before, after := strings.TrimSpace(string(text[start:d.Start])), strings.TrimSpace(string(text[d.End:end]))
			if before != "" || after != "" && !strings.HasPrefix(after, "#") {
				return "", false, fmt.Errorf("%s:%d holds more than %s: put it on a line of its own", path, d.Line, key)
			}
			edits = append(edits, edit{start, end, ""})
		case d.Name == "contract" && value != "":
			if n, err := strconv.Atoi(strings.Join(d.Args, " ")); err == nil && n < sharedContract {
				edits = append(edits, edit{d.Start, d.End, fmt.Sprintf("contract %d", sharedContract)})
				raised = true
			}
		}
	}
	out := string(text)
	// From the end, so each edit's offsets still hold.
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		out = out[:e.start] + e.to + out[e.end:]
	}
	if !set {
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += key + " " + value + "\n"
	}
	return out, raised, nil
}
