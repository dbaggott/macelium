package mise

import (
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// The local config writer edits ~/.config/mise/config.local.toml line by
// line and never regenerates it, so its comments and layout survive. It
// edits only a tool's request in [tools] and the disable_tools setting in
// [settings], each on one line of its own, and refuses rather than guess at
// any other shape: an inline table, a dotted key at the top level, a table
// of the tool's own, or a value spanning lines.

// entry is a key's line, or a table header's, in a TOML file.
type entry struct {
	// line is its index; end is the last line of its value, which is line
	// for a value on one line.
	line, end int
	// table is the dotted name of the table it is in, "" at the top level,
	// or, for a header, the table it opens.
	table  string
	header bool
	// tablePath is table's parts, with an array of tables marked by a
	// part no key has.
	tablePath []string
	// key is its dotted key, a part each.
	key []string
	// value is the value as written, comment, trailing space and all.
	value string
}

// scanString returns the index in s just past the string starting at i,
// whose quote is s[i], or -1 when the line does not end it.
func scanString(s string, i int) int {
	quote := s[i]
	for j := i + 1; j < len(s); j++ {
		switch {
		case quote == '"' && s[j] == '\\':
			j++
		case s[j] == quote:
			return j + 1
		}
	}
	return -1
}

// scanValue returns the depth of the brackets and braces left open by the
// end of a value's text, after open already open, and whether a string or
// a multi-line string is left open, which no value on one line leaves.
func scanValue(s string, open int) (depth int, inString bool) {
	depth = open
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"', '\'':
			if strings.HasPrefix(s[i:], `"""`) || strings.HasPrefix(s[i:], "'''") {
				return depth, true
			}
			end := scanString(s, i)
			if end < 0 {
				return depth, true
			}
			i = end - 1
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case '#':
			return depth, false
		}
	}
	return depth, false
}

// splitKey splits a dotted key into its parts, unquoting the quoted ones.
func splitKey(s string) ([]string, bool) {
	var parts []string
	s = strings.TrimSpace(s)
	for {
		var part string
		switch {
		case s == "":
			return nil, false
		case s[0] == '"' || s[0] == '\'':
			end := scanString(s, 0)
			if end < 0 {
				return nil, false
			}
			part = s[1 : end-1]
			if s[0] == '"' {
				unquoted, err := strconv.Unquote(s[:end])
				if err != nil {
					return nil, false
				}
				part = unquoted
			}
			s = strings.TrimSpace(s[end:])
		default:
			end := strings.IndexAny(s, ". \t")
			if end < 0 {
				end = len(s)
			}
			part, s = s[:end], strings.TrimSpace(s[end:])
		}
		parts = append(parts, part)
		if s == "" {
			return parts, true
		}
		if s[0] != '.' {
			return nil, false
		}
		s = s[1:]
	}
}

// keyEnd returns the index of the = that ends a key line's key, or -1.
func keyEnd(line string) int {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '"', '\'':
			end := scanString(line, i)
			if end < 0 {
				return -1
			}
			i = end - 1
		case '=':
			return i
		}
	}
	return -1
}

// entries returns the key lines and table headers of a TOML file's lines.
// A line it cannot read as either is left out, as are the lines a value
// spans after its first.
func entries(lines []string) []entry {
	var out []entry
	table := ""
	var tablePath []string
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			name := strings.TrimPrefix(line, "[")
			array := strings.HasPrefix(name, "[")
			name = strings.TrimPrefix(name, "[")
			end := strings.Index(name, "]")
			var parts []string
			ok := end >= 0
			if ok {
				parts, ok = splitKey(name[:end])
			}
			if !ok {
				// A header it cannot read opens a table no key path
				// reaches, so nothing under it is edited.
				table, tablePath = line, []string{"\x00"}
				continue
			}
			table, tablePath = strings.Join(parts, "."), parts
			if array {
				table, tablePath = "[["+table+"]]", append([]string{"\x00"}, parts...)
			}
			out = append(out, entry{line: i, end: i, table: table, header: true, key: tablePath, tablePath: tablePath})
			continue
		}
		raw := lines[i]
		eq := keyEnd(raw)
		if eq < 0 {
			continue
		}
		key, ok := splitKey(raw[:eq])
		if !ok {
			continue
		}
		// value runs to the end of the raw line, so an offset in it is one
		// from the line's end.
		e := entry{line: i, end: i, table: table, tablePath: tablePath, key: key, value: strings.TrimLeft(raw[eq+1:], " \t")}
		depth, inString := scanValue(e.value, 0)
		for (depth > 0 || inString) && e.end+1 < len(lines) {
			e.end++
			if inString {
				// A multi-line string: what it spans is not read, so the
				// entry is refused wherever it matters.
				if strings.Contains(lines[e.end], `"""`) || strings.Contains(lines[e.end], "'''") {
					inString = false
					depth, _ = scanValue(lines[e.end][strings.LastIndexAny(lines[e.end], `"'`)+1:], depth)
				}
				continue
			}
			depth, inString = scanValue(lines[e.end], depth)
		}
		out = append(out, e)
		i = e.end
	}
	return out
}

// within reports whether e sets the key path at the top level, as a
// header, a key in its table, or a dotted key of a table above it, and
// whether it does so exactly or only sets something path is a part of or
// that is a part of path.
func within(e entry, path []string) (exact, overlaps bool) {
	full := e.key
	if !e.header {
		full = append(append([]string{}, e.tablePath...), e.key...)
	}
	n := min(len(full), len(path))
	for i := 0; i < n; i++ {
		if full[i] != path[i] {
			return false, false
		}
	}
	return len(full) == len(path), true
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// request returns the index of the line in a config's text that requests
// tool, -1 when none does, or why it will not say, when what requests it
// is not one simple line in [tools].
func request(text, tool string) (int, string) {
	found := -1
	for _, e := range entries(splitLines(text)) {
		exact, overlaps := within(e, []string{"tools", tool})
		switch {
		case !overlaps:
			continue
		case e.header && len(e.key) == 1:
			// [tools] itself.
			continue
		case !exact || e.header:
			return -1, "the request for " + tool + " is a table of its own"
		case e.table != "tools":
			return -1, "line " + strconv.Itoa(e.line+1) + " requests " + tool + " with a dotted key outside [tools]"
		case e.end != e.line:
			return -1, "line " + strconv.Itoa(e.line+1) + " requests " + tool + " over more than one line"
		}
		if found >= 0 {
			return -1, tool + " is requested more than once"
		}
		found = e.line
	}
	return found, ""
}

// dropRequest deletes the line of a config's text that requests tool, and
// reports whether there was one, or why it would not.
func dropRequest(text, tool string) (string, bool, string) {
	i, why := request(text, tool)
	if why != "" || i < 0 {
		return text, false, why
	}
	lines := splitLines(text)
	return joinLines(append(lines[:i], lines[i+1:]...)), true, ""
}

// disable adds tool to disable_tools in [settings] of a config's text: to
// the list on its line, else on a line of its own after the [settings]
// header, else in a [settings] table added at the end. It reports whether
// the text changed, or why it would not.
func disable(text, tool string) (string, bool, string) {
	lines := splitLines(text)
	settings := -1
	for _, e := range entries(lines) {
		at := "line " + strconv.Itoa(e.line+1)
		// A top-level key setting settings, which an added [settings]
		// table would define again.
		topLevel := !e.header && len(e.tablePath) == 0 && e.key[0] == "settings"
		exact, _ := within(e, []string{"settings", "disable_tools"})
		switch {
		case e.header && len(e.key) == 1 && e.key[0] == "settings":
			settings = e.line
			continue
		case topLevel && exact:
			return text, false, at + " sets disable_tools with a dotted key outside [settings]"
		case topLevel:
			return text, false, at + " sets settings outside a [settings] table"
		case !exact || e.header:
			continue
		case e.end != e.line:
			return text, false, at + " sets disable_tools over more than one line"
		}
		edited, changed, ok := addToList(lines[e.line], e.value, tool)
		if !ok {
			return text, false, at + " sets disable_tools to something other than a list of names"
		}
		lines[e.line] = edited
		return joinLines(lines), changed, ""
	}
	added := "disable_tools = [" + strconv.Quote(tool) + "]"
	if settings >= 0 {
		lines = append(lines[:settings+1], append([]string{added}, lines[settings+1:]...)...)
		return joinLines(lines), true, ""
	}
	if len(lines) > 0 {
		lines = append(lines, "")
	}
	return joinLines(append(lines, "[settings]", added)), true, ""
}

// listed is a name in a list of names, and the offsets of its string.
type listed struct {
	name       string
	start, end int
}

// listNames returns the names in the list that value, a key's, starts with,
// the offset of its closing bracket, and whether it is such a list.
func listNames(value string) (names []listed, closing int, ok bool) {
	if value == "" || value[0] != '[' {
		return nil, 0, false
	}
	for i := 1; i < len(value); {
		switch value[i] {
		case ' ', '\t', '\r', '\n', ',':
			i++
		case '#':
			end := strings.IndexByte(value[i:], '\n')
			if end < 0 {
				return nil, 0, false
			}
			i += end
		case ']':
			return names, i, true
		case '"', '\'':
			end := scanString(value, i)
			if end < 0 {
				return nil, 0, false
			}
			name := value[i+1 : end-1]
			if value[i] == '"' {
				unquoted, err := strconv.Unquote(value[i:end])
				if err != nil {
					return nil, 0, false
				}
				name = unquoted
			}
			names = append(names, listed{name, i, end})
			i = end
		default:
			return nil, 0, false
		}
	}
	return nil, 0, false
}

// addToList adds tool to the list of names that is value, the line's
// value, and returns the line, whether it changed, and whether the value is
// such a list.
func addToList(line, value, tool string) (string, bool, bool) {
	names, i, ok := listNames(value)
	if !ok {
		return line, false, false
	}
	for _, n := range names {
		if n.name == tool {
			return line, false, true
		}
	}
	// value ends the line.
	closing := len(line) - len(value) + i
	before := strings.TrimRight(line[:closing], " \t,")
	insert := strconv.Quote(tool)
	if len(names) > 0 {
		insert = ", " + insert
	}
	return before + insert + line[closing:], true, true
}

// nextToken returns the offset in a list's text of what follows its leading
// space, newlines and comments.
func nextToken(s string) int {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
		case '#':
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				return len(s)
			}
			i += end
		default:
			return i
		}
	}
	return len(s)
}

// disabled returns the names in disable_tools in a config's text, the text
// without those that drop holds, or why it can't tell.
func disabled(text string, drop []string) (names []string, edited, why string) {
	lines := splitLines(text)
	for _, e := range entries(lines) {
		exact, overlaps := within(e, []string{"settings", "disable_tools"})
		if e.header || !overlaps {
			continue
		}
		at := "line " + strconv.Itoa(e.line+1)
		if !exact {
			// Such as settings = { disable_tools = ["node"] }.
			if strings.Contains(strings.Join(lines[e.line:e.end+1], "\n"), "disable_tools") {
				return nil, text, at + " sets disable_tools in an inline table"
			}
			continue
		}
		value := strings.Join(append([]string{e.value}, lines[e.line+1:e.end+1]...), "\n")
		found, _, ok := listNames(value)
		if !ok {
			return nil, text, at + " sets disable_tools to something other than a list of names"
		}
		for _, n := range found {
			names = append(names, n.name)
		}
		// From the last, so that the offsets before it stay right.
		for i := len(found) - 1; i >= 0; i-- {
			if !slices.Contains(drop, found[i].name) {
				continue
			}
			before, after := value[:found[i].start], value[found[i].end:]
			if k := nextToken(after); strings.HasPrefix(after[k:], ",") {
				after = strings.TrimLeft(after[:k]+after[k+1:], " \t")
			} else if trimmed := strings.TrimRight(before, " \t"); strings.HasSuffix(trimmed, ",") {
				before = strings.TrimSuffix(trimmed, ",")
			}
			value = before + after
		}
		head := lines[e.line][:len(lines[e.line])-len(e.value)]
		lines = slices.Concat(lines[:e.line], strings.Split(head+value, "\n"), lines[e.end+1:])
		return names, joinLines(lines), ""
	}
	return nil, text, ""
}

// Disabled returns the tools that disable_tools in this Mac's own config
// turns off.
func Disabled(home string) ([]string, error) {
	text, err := component.ReadText(localConfig(home))
	if err != nil {
		return nil, err
	}
	names, _, why := disabled(text, nil)
	if why != "" {
		return nil, errors.New(localConfig(home) + ": " + why)
	}
	return names, nil
}

// Enable removes tools from disable_tools in this Mac's own config.
func Enable(home string, tools []string) error {
	text, err := component.ReadText(localConfig(home))
	if err != nil {
		return err
	}
	_, edited, why := disabled(text, tools)
	if why != "" {
		return errors.New(localConfig(home) + ": " + why)
	}
	return component.WriteLocalFile(localConfig(home), edited)
}
