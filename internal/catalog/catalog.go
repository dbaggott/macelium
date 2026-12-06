// Package catalog is the macOS settings macelium notices without a settings
// list declaring them, each with macOS's own default.
package catalog

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/settings"
)

// Entry is a macOS setting. Default is macOS's value for it, as the
// settings list spells one, a leading ~ being the home folder, or "" for a
// string macOS leaves unset. Description reads before a value, on or off
// for a bool.
type Entry struct {
	CurrentHost       bool
	Domain, Key, Type string
	Default           string
	Category          string
	Description       string
}

// Setting returns the entry as a setting no list declares, at its default.
func (e Entry) Setting() settings.Setting {
	return settings.Setting{CurrentHost: e.CurrentHost, Domain: e.Domain, Key: e.Key, Type: e.Type, Values: []string{e.Default}}
}

// IgnoreKey is the key the entry is recorded under when it is ignored.
func (e Entry) IgnoreKey() string {
	host := ""
	if e.CurrentHost {
		host = "current-host:"
	}
	return "macos:" + host + e.Domain + ":" + e.Key
}

// Changed reports whether current, this Mac's value of the setting as
// Setting.Current gives it, differs from macOS's default. A value of another
// type that macOS reads the same, such as 1 or YES for true, is the same.
func (e Entry) Changed(current settings.Setting) bool {
	return e.normal(current) != e.normal(e.Setting())
}

// Summary returns the entry with this Mac's value and macOS's default.
func (e Entry) Summary(current settings.Setting) string {
	return e.Description + ": " + e.shown(current) + " (macOS default: " + e.shown(e.Setting()) + ")"
}

func (e Entry) shown(s settings.Setting) string {
	if e.Type == "bool" {
		switch e.normal(s) {
		case "true":
			return "on"
		case "false":
			return "off"
		}
	}
	if v := s.Declared(); v != "" {
		return v
	}
	return "none"
}

// normal returns the value of s in one form for every way to write it.
func (e Entry) normal(s settings.Setting) string {
	v := s.Declared()
	switch {
	case s.Type == "array":
	case e.Type == "bool":
		switch strings.ToLower(v) {
		case "1", "true", "yes":
			return "true"
		case "0", "false", "no":
			return "false"
		}
	case e.Type == "int" || e.Type == "float":
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
	case v == "~" || strings.HasPrefix(v, "~/"):
		v = filepath.Join(os.Getenv("HOME"), v[1:])
		fallthrough
	case strings.HasPrefix(v, "/"):
		return strings.TrimRight(v, "/")
	}
	return v
}
