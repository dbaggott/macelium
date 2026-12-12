package app

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/declare"
	"github.com/dbaggott/macelium/internal/localconfig"
	"github.com/dbaggott/macelium/internal/ui"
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

// SettingKeys returns macelium's settings, in the order config lists them.
func SettingKeys() []string {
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

// settingLayers is a setting's value in each place that can set it: this
// Mac's settings file, the state repo's macelium.conf, and the default.
// "" is a place that doesn't set it.
type settingLayers struct {
	thisMac, stateRepo, builtIn string
	// The state repo's settings can't be read.
	unreadable bool
}

// unknown is a value config can't tell.
const unknown = "unknown"

// inEffect is the value macelium goes by: this Mac's, else the state
// repo's, else the default.
func (l settingLayers) inEffect() string {
	switch {
	case l.thisMac != "":
		return l.thisMac
	case l.unreadable:
		return unknown
	case l.stateRepo != "":
		return l.stateRepo
	}
	return l.builtIn
}

// layersOf returns key's value in each place, with f this Mac's
// settings file, and why the state repo's settings can't be read, if they
// can't.
func (s *Session) layersOf(f *localconfig.File, key string) (settingLayers, error) {
	var l settingLayers
	setting, _ := findSetting(key)
	l.builtIn = setting.Default
	if value, set := f.Get(key); set {
		l.thisMac = value
	}
	shared, err := s.sharedSettings()
	if err != nil {
		l.stateRepo, l.unreadable = unknown, true
		return l, err
	}
	l.stateRepo = shared[key]
	return l, nil
}

// settingInEffect returns the value macelium goes by for key, with f this
// Mac's settings file, reading the state repo's settings only when this Mac
// doesn't set it, or why they can't be read.
func (s *Session) settingInEffect(f *localconfig.File, key string) (string, error) {
	if value, set := f.Get(key); set {
		return value, nil
	}
	l, err := s.layersOf(f, key)
	return l.inEffect(), err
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
	inEffect, err := s.settingInEffect(f, historyDaysKey)
	if err != nil {
		return 0, false
	}
	days, err := strconv.Atoi(inEffect)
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

// changeInStateRepo sets the setting key to value, a value Check shows, in
// the state repo's macelium.conf, or with value "" removes it there, then
// commits and pushes that and prints the setting as it now is. It returns
// the exit status.
func (s *Session) changeInStateRepo(key, value string) int {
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
	before := s.shared.values[key]
	if before != value {
		path := filepath.Join(s.repo, "macelium.conf")
		text, err := os.ReadFile(path)
		if err != nil {
			s.printError(err.Error())
			return 1
		}
		edited, err := withShared(path, text, key, value)
		if err != nil {
			s.printError(err.Error())
			return 1
		}
		change := "set " + key + " to " + value
		if value == "" {
			change = "remove " + key
		}
		if err := s.pushStateFiles(map[string][]byte{"macelium.conf": []byte(edited)}, change); err != nil {
			return s.printFailure(err)
		}
		if !s.loadManifest(s.repo) {
			s.printError(s.repoDetail)
			return 1
		}
	}
	name := s.stateRepoName()
	s.println(changed(key, "in "+name, "from "+name, before, value))
	f, ok := s.readConfig()
	if !ok {
		return 1
	}
	s.println()
	status := s.printErr(s.printSettings(f, []string{key}, "Setting"))
	if l, err := s.layersOf(f, key); err == nil && l.thisMac != "" {
		instead := name + "'s " + l.stateRepo
		if l.stateRepo == "" {
			instead = "the default " + l.builtIn
		}
		if l.thisMac != cmp.Or(l.stateRepo, l.builtIn) {
			s.println("\n" + s.ui().Paint("This Mac's "+l.thisMac+" is in effect. To use "+instead+", run `macelium config unset "+key+"`.", ui.Dim))
		}
	}
	for _, b := range f.Bad {
		s.warn(badLine(b))
	}
	s.printWarnings()
	return status
}

// withContract returns text, the manifest at path, with its contract raised
// to contract when it declares an older one. Only the declaration's own text
// changes.
func withContract(path string, text []byte, contract int) (string, error) {
	f, _, err := declare.Parse(path, text, manifestDeclarations[KnownContract])
	if err != nil {
		return "", errors.New(path + " does not parse: " + err.Error())
	}
	for _, d := range f.Declarations {
		if n, err := strconv.Atoi(strings.Join(d.Args, " ")); d.Name == "contract" && err == nil && n < contract {
			end := d.Start + len(strings.TrimRight(string(text[d.Start:d.End]), "; \t"))
			return string(text[:d.Start]) + fmt.Sprintf("contract %d", contract) + string(text[end:]), nil
		}
	}
	return string(text), nil
}

// withShared returns text, the manifest at path, with the setting key set to
// value, or with value "" removed, raising its contract to sharedContract,
// the first that takes settings, when it sets one. Only a declaration's own
// text changes, so what shares its line stays; one it removes takes its line
// with it, which it refuses when anything but a comment shares that line.
func withShared(path string, text []byte, key, value string) (string, error) {
	f, _, err := declare.Parse(path, text, manifestDeclarations[KnownContract])
	if err != nil {
		return "", errors.New(path + " does not parse: " + err.Error())
	}
	type edit struct {
		start, end int
		to         string
	}
	var edits []edit
	set := value == ""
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
				return "", fmt.Errorf("%s:%d holds more than %s: put it on a line of its own", path, d.Line, key)
			}
			edits = append(edits, edit{start, end, ""})
		case d.Name == "contract" && value != "":
			if n, err := strconv.Atoi(strings.Join(d.Args, " ")); err == nil && n < sharedContract {
				edits = append(edits, edit{d.Start, d.End, fmt.Sprintf("contract %d", sharedContract)})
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
	return out, nil
}
