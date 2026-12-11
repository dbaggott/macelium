// Package catalog is the macOS settings macelium notices without a settings
// list declaring them, each with macOS's own default or marked as having none
// to trust.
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
	// NoDefault is a setting whose default can't be trusted, and that macOS
	// doesn't write by itself, so being set is what makes it changed. Default
	// is then "".
	NoDefault   bool
	Category    string
	Description string
	// Names are the words shown for values that are codes. A value with none
	// is shown as it is.
	Names map[string]string
	Rest  Rest
}

// Rest is the key of the same domain that holds the rest of a setting at
// Value, which means little without it, or zero for a setting with none.
// Key has no effect while the setting is at another value.
type Rest struct{ Value, Key string }

// Setting returns the entry as a setting no list declares, at its default.
func (e Entry) Setting() settings.Setting {
	return settings.Setting{CurrentHost: e.CurrentHost, Domain: e.Domain, Key: e.Key, Type: e.Type, Values: []string{e.Default}}
}

// Shareable reports whether current, this Mac's value of the setting in its
// domain d, can go to every Mac: it has the rest of the setting, and neither
// holds this Mac's home folder where a declaration can't write it as a ~.
func (e Entry) Shareable(current settings.Setting, d settings.Domain) bool {
	if current.NamesHome() {
		return false
	}
	if !e.needsRest(current) {
		return true
	}
	rest, expressible := settings.Setting{Domain: e.Domain, Key: e.Rest.Key, Type: "string"}.Current(d)
	return expressible && rest != nil && !rest.NamesHome()
}

func (e Entry) needsRest(current settings.Setting) bool {
	return e.Rest.Key != "" && current.Declared() == e.Rest.Value
}

// InEffect reports whether e has an effect on this Mac, whose domain of e is
// d: no entry of entries has it as its Rest, or one that does is at the value
// that needs it.
func (e Entry) InEffect(entries []Entry, d settings.Domain) bool {
	inEffect := true
	for _, whole := range entries {
		if whole.CurrentHost != e.CurrentHost || whole.Domain != e.Domain || whole.Rest.Key != e.Key {
			continue
		}
		if current, _ := whole.Setting().Current(d); current != nil && whole.needsRest(*current) {
			return true
		}
		inEffect = false
	}
	return inEffect
}

// Changed reports whether current, this Mac's value of the setting as
// Setting.Current gives it, differs from macOS's default, which is always
// so with no default. A value of another type that macOS reads the same,
// such as 1 or YES for true, is the same.
func (e Entry) Changed(current settings.Setting) bool {
	return e.NoDefault || e.normal(current) != e.normal(e.Setting())
}

// Summary returns the entry with this Mac's value and macOS's default, if
// it has one.
func (e Entry) Summary(current settings.Setting) string {
	if e.NoDefault {
		return e.Description + ": " + e.Shown(current)
	}
	return e.Description + ": " + e.Shown(current) + " (macOS default: " + e.Shown(e.Setting()) + ")"
}

// Shown returns a value of the entry as the operator reads it.
func (e Entry) Shown(s settings.Setting) string {
	if e.Type == "bool" {
		switch e.normal(s) {
		case "true":
			return "on"
		case "false":
			return "off"
		}
	}
	if name, ok := e.Names[e.normal(s)]; ok {
		return name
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
