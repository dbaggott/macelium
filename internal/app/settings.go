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
	if s.chezmoiConfigFile() == "" {
		return nil, nil
	}
	checkout, err := chezmoiCheckout()
	if err != nil {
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

// historyDays returns how many days copies are kept, or false when this Mac
// sets none and the state repo's settings, or this Mac's file, can't be read.
func (s *Session) historyDays() (int, bool) {
	f, err := localconfig.Read(s.configFile(), configSettings)
	if err != nil {
		return 0, false
	}
	value, _, err := s.settingIn(f, historyDaysKey)
	if err != nil {
		return 0, false
	}
	days, err := strconv.Atoi(value)
	return days, err == nil
}

// checkHistoryDays returns value as a number of days, at least 1.
func checkHistoryDays(value string) (string, error) {
	days, err := strconv.Atoi(value)
	if err != nil || days < 1 {
		return value, errors.New("a whole number of days, at least 1")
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
		if raised {
			s.println(fmt.Sprintf("macelium.conf now names contract %d, which takes settings: a Mac with an older macelium asks to upgrade it.", sharedContract))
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
	}
	f, err := localconfig.Read(s.configFile(), configSettings)
	if err != nil {
		s.printError("could not read " + configName + ": " + err.Error())
		return 1
	}
	s.printSettingLines(f, []localconfig.Setting{setting})
	if _, set := f.Get(key); set {
		s.println("This Mac's own value overrides it here. Run `macelium config " + key + " " + resetWord + "` to take it.")
	}
	return 0
}

// withShared returns text, the manifest at path, with the setting key set to
// value, or with value "" removed, and whether that raised its contract to
// sharedContract, the first that takes settings.
func withShared(path string, text []byte, key, value string) (string, bool, error) {
	f, _, err := declare.Parse(path, text, manifestDeclarations[KnownContract])
	if err != nil {
		return "", false, errors.New(path + " does not parse: " + err.Error())
	}
	lines := strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	// The new text of the first line of each declaration it changes, ""
	// for one it removes, and the further lines those take up.
	replaced := map[int]string{}
	dropped := map[int]bool{}
	change := func(d declare.Declaration, line string) {
		replaced[d.Line] = line
		for n := d.Line + 1; n <= d.EndLine; n++ {
			dropped[n] = true
		}
	}
	set, raised := value == "", false
	for _, d := range f.Declarations {
		switch {
		case d.Name == key && !set:
			change(d, key+" "+value)
			set = true
		case d.Name == key:
			change(d, "")
		case d.Name == "contract" && value != "":
			if n, err := strconv.Atoi(strings.Join(d.Args, " ")); err == nil && n < sharedContract {
				change(d, fmt.Sprintf("contract %d", sharedContract))
				raised = true
			}
		}
	}
	var out []string
	for i, line := range lines {
		n := i + 1
		switch new, ok := replaced[n]; {
		case dropped[n], ok && new == "":
		case ok:
			out = append(out, new)
		default:
			out = append(out, line)
		}
	}
	if !set {
		out = append(out, key+" "+value)
	}
	return strings.Join(out, "\n") + "\n", raised, nil
}
