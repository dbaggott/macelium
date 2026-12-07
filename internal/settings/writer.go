package settings

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/declare"
)

// The settings list writer edits a list line by line and never regenerates
// it, so its comments and grouping survive. It rewrites or deletes only a
// declaration's own line, keeping what follows the declaration on it, such
// as a comment, and refuses a declaration that is not one simple line.

// Current returns the setting that declares the domain's value for s, the
// way s is declared, or nil when the domain leaves it unset, or a disabled
// hotkey is enabled again, which no declaration says. ok is false when no
// declaration can express the value: a dict, data, a date, an array holding
// anything but strings, or a string holding a line break.
func (s Setting) Current(d Domain) (current *Setting, ok bool) {
	if s.Type == "hotkey" {
		v, set := d.lookup([]string{s.Key, s.Values[0], "enabled"})
		if !set {
			return nil, true
		}
		enabled, isBool := v.(bool)
		if !isBool {
			return nil, false
		}
		if enabled {
			return nil, true
		}
		c := s
		return &c, true
	}
	v, set := d.lookup([]string{s.Key})
	if !set {
		return nil, true
	}
	c := s
	switch x := v.(type) {
	case bool:
		c.Type, c.Values = "bool", []string{strconv.FormatBool(x)}
	case int64, uint64:
		c.Type, c.Values = "int", []string{raw(x)}
	case float32:
		f, ok := floatValue(float64(x), 32)
		if !ok {
			return nil, false
		}
		c.Type, c.Values = "float", []string{f}
	case float64:
		f, ok := floatValue(x, 64)
		if !ok {
			return nil, false
		}
		c.Type, c.Values = "float", []string{f}
	case string:
		if strings.Contains(x, "\n") {
			return nil, false
		}
		c.Type, c.Values = "string", []string{x}
	case []any:
		values := make([]string, len(x))
		for i, e := range x {
			str, isString := e.(string)
			if !isString || strings.Contains(str, "\n") {
				return nil, false
			}
			values[i] = str
		}
		// The list drops an array's trailing empty elements.
		if len(values) > 0 && values[len(values)-1] == "" {
			return nil, false
		}
		if c.Type != "unordered-array" {
			c.Type = "array"
		}
		c.Values = values
	default:
		return nil, false
	}
	return &c, true
}

// floatValue returns a float as the list declares one, which has no
// exponent, or false when it has no such form.
func floatValue(f float64, bits int) (string, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", false
	}
	return strconv.FormatFloat(f, 'f', -1, bits), true
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=-]+$`)

// word returns s as a shell word the list reads back as s.
func word(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// home returns the home folder, as the list expands a leading ~, or "" when
// it is no folder a ~ can stand for.
func home() string {
	h := os.Getenv("HOME")
	if !filepath.IsAbs(h) || filepath.Clean(h) != h || h == "/" {
		return ""
	}
	return h
}

// underHome returns what follows the home folder in v, "" or a path from
// its slash on, and whether v is the home folder or a path under it.
func underHome(v string) (string, bool) {
	rest, ok := strings.CutPrefix(v, home())
	return rest, ok && home() != "" && (rest == "" || rest[0] == '/')
}

// valueWord returns v as a shell word the list reads back as v, with the
// home folder it starts with as a ~, which is each Mac's own.
func valueWord(v string) string {
	rest, ok := underHome(v)
	switch {
	case !ok:
		return word(v)
	case len(rest) < 2:
		return "~" + rest
	}
	return "~/" + word(rest[1:])
}

// NamesHome reports whether a value of s holds the home folder's path
// anywhere but at its start, where a declaration has a ~: in a file URL,
// say, whose escapes it may have.
func (s Setting) NamesHome() bool {
	h := filepath.Clean(os.Getenv("HOME"))
	if !filepath.IsAbs(h) || h == "/" {
		return false
	}
	named := regexp.MustCompile("(?:" + regexp.QuoteMeta(h) + "|" + regexp.QuoteMeta((&url.URL{Path: h}).EscapedPath()) + `)(?:[^A-Za-z0-9._-]|$)`)
	return slices.ContainsFunc(s.Values, func(v string) bool {
		if rest, ok := underHome(v); ok {
			v = rest
		}
		return named.MatchString(v)
	})
}

// domainWord returns the domain as a shell word: as the declaration
// spells it, so a ~ stays this Mac's home on every Mac, else quoted.
func (s Setting) domainWord() string {
	if s.DomainWord != "" {
		return s.DomainWord
	}
	return word(s.Domain)
}

// Declaration returns the line that declares s.
func (s Setting) Declaration() string {
	if s.Type == "hotkey" {
		return "disabled_hotkey " + strings.Join(s.Values, " ")
	}
	parts := []string{"setting"}
	if s.CurrentHost {
		parts = append(parts, "--current-host")
	}
	parts = append(parts, s.domainWord(), word(s.Key), s.Type)
	if len(s.Values) == 0 {
		parts = append(parts, "''")
	}
	for _, v := range s.Values {
		parts = append(parts, valueWord(v))
	}
	return strings.Join(parts, " ")
}

// Unmanaged returns the line of this Mac's own list that leaves s
// unmanaged.
func (s Setting) Unmanaged() string {
	if s.Type == "hotkey" {
		return "unmanaged_hotkey " + s.Values[0]
	}
	parts := []string{"unmanaged"}
	if s.CurrentHost {
		parts = append(parts, "--current-host")
	}
	return strings.Join(append(parts, s.domainWord(), word(s.Key)), " ")
}

// declared is a declaration of a list, with the id of the setting it
// declares or leaves unmanaged, and its host and domain.
type declared struct {
	declare.Declaration
	id, hostDomain string
}

// hostDomain names a setting's host and domain, the first two parts of its
// id, or is the id of what has no domain, such as Touch ID for sudo.
func hostDomain(id string) string {
	parts := strings.SplitN(id, "\x00", 3)
	if len(parts) < 2 {
		return id
	}
	return parts[0] + "\x00" + parts[1]
}

// declarationsOf returns every declaration of the list text, the file at
// path, and those that declare a setting or Touch ID for sudo, or leave one
// unmanaged, or why the list cannot be read.
func declarationsOf(path, text string) ([]declare.Declaration, []declared, string) {
	f, errs, err := declare.Parse(path, []byte(text), declarations)
	if err != nil {
		return nil, nil, "the settings list does not parse: " + err.Error()
	}
	if len(f.Stray) > 0 || len(errs) > 0 {
		return nil, nil, "the settings list holds more than declarations and comments"
	}
	var out []declared
	for _, d := range f.Declarations {
		// Each is read on its own, as this Mac's own list, which takes
		// every declaration.
		r := &reading{List: &List{}, unmanaged: map[string]string{}, local: true}
		if r.declare(d) != "" {
			continue
		}
		for _, s := range r.Settings {
			out = append(out, declared{d, s.id(), hostDomain(s.id())})
		}
		if r.TouchID != nil {
			out = append(out, declared{d, touchIDID, touchIDID})
		}
		for id := range r.unmanaged {
			out = append(out, declared{d, id, hostDomain(id)})
		}
	}
	return f.Declarations, out, ""
}

// lineBounds returns the offsets of the start of the line holding offset,
// and of its end, its newline left out.
func lineBounds(text string, offset int) (int, int) {
	start := strings.LastIndexByte(text[:offset], '\n') + 1
	end := strings.IndexByte(text[offset:], '\n')
	if end < 0 {
		return start, len(text)
	}
	return start, offset + end
}

// Edit edits the list text, the file at path, for the setting target
// names: it replaces the last line that declares the setting, or leaves it
// unmanaged, with line, keeping what follows the declaration on its line,
// or deletes that line when line is "". When the list has no such line and
// add is set, it appends line after the last declaration of a setting of
// the same domain and host, else at the end. It returns the new text, whether it
// changed, and why it would not edit the list line by line, when it would
// not.
func Edit(path, text string, target Setting, line string, add bool) (string, bool, string) {
	return edit(path, text, target.id(), target.Name(), line, add)
}

// UnmanagedTouchID is the line of this Mac's own list that leaves Touch ID
// for sudo unmanaged.
const UnmanagedTouchID = "unmanaged touch_id_sudo"

// EditTouchID is Edit for Touch ID for sudo: the lines it finds are
// touch_id_sudo and unmanaged touch_id_sudo, and one it adds goes at the
// end.
func EditTouchID(path, text, line string, add bool) (string, bool, string) {
	return edit(path, text, touchIDID, "touch_id_sudo", line, add)
}

// edit is Edit for what id names, which a refusal calls name.
func edit(path, text, id, name, line string, add bool) (string, bool, string) {
	every, all, why := declarationsOf(path, text)
	if why != "" {
		return text, false, why
	}
	found, after := -1, -1
	for i, d := range all {
		if d.id == id {
			found = i
		}
		if d.hostDomain == hostDomain(id) {
			after = i
		}
	}
	if found < 0 {
		if !add || line == "" {
			return text, false, ""
		}
		if after < 0 {
			if text != "" && !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			return text + line + "\n", true, ""
		}
		_, end := lineBounds(text, all[after].End)
		if end < len(text) {
			return text[:end+1] + line + "\n" + text[end+1:], true, ""
		}
		return text + "\n" + line + "\n", true, ""
	}
	d := all[found]
	if d.Line != d.EndLine {
		return text, false, fmt.Sprintf("line %d declares %s over more than one line", d.Line, name)
	}
	for _, other := range every {
		if other.Start != d.Start && other.EndLine >= d.Line && other.Line <= d.Line {
			return text, false, fmt.Sprintf("line %d declares %s and more", d.Line, name)
		}
	}
	start, end := lineBounds(text, d.Start)
	if line == "" {
		// The line goes with its newline.
		if end < len(text) {
			end++
		}
		return text[:start] + text[end:], true, ""
	}
	return text[:d.Start] + line + text[d.End:], true, ""
}
