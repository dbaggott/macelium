// Package localconfig reads and writes this Mac's own settings file,
// ~/.config/macelium/config: a <key> <value> line per setting, separated by
// whitespace, with # comment lines and blank lines. There is no quoting,
// continuation or expansion, so every line stands on its own, and a line
// that is not a good setting is reported and ignored without hiding any
// other.
package localconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/paths"
)

// Setting is a key the file takes.
type Setting struct {
	Key     string
	Default string
	// Check returns the value as it is shown and written, which Check
	// takes too, or why it is not a value of this setting.
	Check func(value string) (string, error)
	// Words are what completes a value's first word.
	Words []string
}

// BadLine is a line the file's reader ignored, and why.
type BadLine struct {
	Number int
	Text   string
	// Key is the line's first word.
	Key     string
	Problem string
}

// File is the settings file's lines, and what they set.
type File struct {
	path     string
	settings []Setting
	lines    []string
	// What each key's good line sets, as Check shows it.
	values map[string]string
	Bad    []BadLine
}

// Read reads the file at path, taking settings. A missing file sets
// nothing.
func Read(path string, settings []Setting) (*File, error) {
	f := &File{path: path, settings: settings}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if text := string(data); text != "" {
		f.lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	f.parse()
	return f, nil
}

// Settings returns the settings the file takes.
func (f *File) Settings() []Setting { return f.settings }

// Setting returns the setting key names, if the file takes it.
func (f *File) Setting(key string) (Setting, bool) {
	for _, s := range f.settings {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

// Get returns key's value, and whether the file sets it rather than the
// default.
func (f *File) Get(key string) (string, bool) {
	if v, ok := f.values[key]; ok {
		return v, true
	}
	s, _ := f.Setting(key)
	return s.Default, false
}

// Set sets key to value in place of the key's first line, removing its
// others, or on a line of its own at the end when it has none, and returns
// whether that changed the lines. A value that is not one of the key's is
// refused, changing nothing.
func (f *File) Set(key, value string) (bool, error) {
	s, ok := f.Setting(key)
	if !ok {
		return false, fmt.Errorf("%s is not a setting", key)
	}
	shown, err := s.Check(value)
	if err != nil {
		return false, err
	}
	line := key + " " + shown
	var lines []string
	set := false
	for _, l := range f.lines {
		if k, _, ok := split(l); ok && k == key {
			if !set {
				lines = append(lines, line)
				set = true
			}
			continue
		}
		lines = append(lines, l)
	}
	if !set {
		lines = append(lines, line)
	}
	return f.replaceLines(lines), nil
}

// Reset removes every line of key, so it takes its default, and returns
// whether there was one.
func (f *File) Reset(key string) bool {
	var lines []string
	for _, l := range f.lines {
		if k, _, ok := split(l); ok && k == key {
			continue
		}
		lines = append(lines, l)
	}
	return f.replaceLines(lines)
}

// replaceLines makes lines the file's, and returns whether they differ from
// what it had.
func (f *File) replaceLines(lines []string) bool {
	if slices.Equal(lines, f.lines) {
		return false
	}
	f.lines = lines
	f.parse()
	return true
}

// Write writes the file whole, after rec saves what it holds, or removes it
// when it holds nothing but blank lines. A file that is a symlink, as a dotfile manager
// may make it, is written or removed where the link points, keeping its
// mode.
func (f *File) Write(rec *history.Record) error {
	path, mode := f.path, os.FileMode(0o644)
	if target, err := filepath.EvalSymlinks(f.path); err == nil {
		path = target
		if info, err := os.Stat(target); err == nil {
			mode = info.Mode().Perm()
		}
	}
	if err := rec.SaveFile(history.Change{Path: f.path, Effect: history.Edit, By: "macelium-config", Why: history.Asked}); err != nil {
		return err
	}
	for _, l := range f.lines {
		if strings.TrimSpace(l) != "" {
			return paths.WriteAtomic(path, []byte(strings.Join(f.lines, "\n")+"\n"), mode)
		}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// split returns a setting line's key and value, the value with the
// whitespace around it trimmed, or false for a comment or blank line.
func split(line string) (key, value string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	key = strings.Fields(trimmed)[0]
	return key, strings.TrimSpace(strings.TrimPrefix(trimmed, key)), true
}

// parse works out what the lines set: each key's first line whose value is
// good. Every other line of a key, and a line of an unknown key, is a bad
// line.
func (f *File) parse() {
	f.values, f.Bad = map[string]string{}, nil
	setOn := map[string]int{}
	for i, l := range f.lines {
		key, value, ok := split(l)
		if !ok {
			continue
		}
		if s, known := f.Setting(key); known && setOn[key] == 0 {
			if shown, err := s.Check(value); err == nil {
				f.values[key], setOn[key] = shown, i+1
			}
		}
	}
	for i, l := range f.lines {
		key, value, ok := split(l)
		if !ok {
			continue
		}
		s, known := f.Setting(key)
		on := setOn[key]
		var problem string
		switch {
		case !known:
			problem = "is not a setting"
		case on == i+1:
			continue
		case on != 0 && on < i+1:
			problem = fmt.Sprintf("repeats %s, set on line %d", key, on)
		default:
			// Before the key's good line, or with none, so its value is bad.
			_, err := s.Check(value)
			problem = "is not a " + key + ": " + err.Error()
		}
		f.Bad = append(f.Bad, BadLine{Number: i + 1, Text: l, Key: key, Problem: problem})
	}
}
