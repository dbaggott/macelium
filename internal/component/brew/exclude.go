package brew

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
)

// ExcludeFile returns this Mac's list of the state repo's Brewfile entries
// to leave out: brew, cask, tap, mas and vscode lines, each only its word
// and its name, spelled as the Brewfile spells it. Brewfile.local is Ruby that brew runs, so it cannot carry them.
func ExcludeFile(home string) string {
	return filepath.Join(home, ".config/macelium/Brewfile.exclude")
}

// entryLine is a Brewfile line starting with an entry of a kind the writer
// edits: its kind, its quoted name, and the rest of the line.
var entryLine = regexp.MustCompile(`^\s*(brew|cask|tap|mas|vscode)\s+(?:"([^"]*)"|'([^']*)')(.*)$`)

// exclusion is a line of the exclusion file: the entry it names, and where.
type exclusion struct {
	kind, name string
	line       int
	text       string
	matched    bool
}

// SharedBrewfile returns the state repo's Brewfile with the entries the
// exclusion file names, and those Brewfile.local overrides, left out. It
// fails when either Brewfile cannot be read, or the exclusion file names a
// line that is not an entry, or an entry that is no simple single-line
// entry of the Brewfile.
func SharedBrewfile(env *component.Env) (string, error) {
	text, _, err := sharedBrewfile(env)
	return text, err
}

// sharedBrewfile is SharedBrewfile, also returning the lines Brewfile.local
// overrides, by entry: each simple single-line entry of the Brewfile, not
// excluded, of the kind and name of a simple, top-level entry of
// Brewfile.local, which brew then reads in its place.
func sharedBrewfile(env *component.Env) (string, map[entryRef]string, error) {
	data, err := os.ReadFile(env.Brewfile)
	if err != nil {
		return "", nil, err
	}
	exclusions, err := readExclusions(ExcludeFile(env.Home))
	if err != nil {
		return "", nil, err
	}
	local, err := component.ReadText(LocalBrewfile(env.Home))
	if err != nil {
		return "", nil, err
	}
	overriding := topLevelEntries(local)
	overridden := map[entryRef]string{}
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		kind, name, ok := simpleEntry(line)
		excluded := false
		for i := range exclusions {
			if ok && exclusions[i].kind == kind && exclusions[i].name == name {
				exclusions[i].matched, excluded = true, true
			}
		}
		if excluded {
			continue
		}
		if word, name, ok := simpleAnyEntry(line); ok && overriding[entryRef{word, name}] {
			overridden[entryRef{word, name}] = line
			continue
		}
		kept = append(kept, line)
	}
	var unmatched []string
	for _, e := range exclusions {
		if !e.matched {
			unmatched = append(unmatched, fmt.Sprintf("%s:%d: %s", ExcludeFile(env.Home), e.line, e.text))
		}
	}
	if len(unmatched) > 0 {
		return "", nil, fmt.Errorf("these exclusions match no simple single-line entry of %s:\n%s", env.Brewfile, strings.Join(unmatched, "\n"))
	}
	return strings.Join(kept, "\n"), overridden, nil
}

// topLevelEntries returns the simple entries of a Brewfile's text that are
// in no Ruby block, of any kind.
func topLevelEntries(text string) map[entryRef]bool {
	entries := map[entryRef]bool{}
	b := parseBrewfile(text)
	for i, line := range b.lines {
		if word, name, ok := simpleAnyEntry(line); ok && b.depth[i] == 0 {
			entries[entryRef{word, name}] = true
		}
	}
	return entries
}

// readExclusions reads the exclusion file, when there is one. Blank lines
// and # comments are skipped; any other line must be one entry.
func readExclusions(path string) ([]exclusion, error) {
	if !paths.Exists(path) {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var exclusions []exclusion
	var wrong []string
	for i, line := range strings.Split(string(data), "\n") {
		text := strings.TrimSpace(line)
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		m := entryLine.FindStringSubmatch(text)
		if m == nil || codeOf(m[4]) != "" {
			wrong = append(wrong, fmt.Sprintf("%s:%d: %s", path, i+1, line))
			continue
		}
		exclusions = append(exclusions, exclusion{kind: m[1], name: m[2] + m[3], line: i + 1, text: text})
	}
	if len(wrong) > 0 {
		return nil, fmt.Errorf("these lines of the exclusion file are not a brew, cask, tap, mas or vscode line naming one entry:\n%s", strings.Join(wrong, "\n"))
	}
	return exclusions, nil
}

// Excluded returns the entries the exclusion file names, each once, its Key
// for Unexclude.
func Excluded(home string) ([]component.Ignored, error) {
	exclusions, err := readExclusions(ExcludeFile(home))
	if err != nil {
		return nil, err
	}
	var out []component.Ignored
	for _, e := range exclusions {
		kind := e.kind
		switch kind {
		case "brew":
			kind = "formula"
		case "mas":
			kind = storeAppLabel
		case "vscode":
			kind = extensionLabel
		}
		entry := component.Ignored{Key: e.kind + ":" + e.name, Name: kind + " " + e.name}
		if !slices.Contains(out, entry) {
			out = append(out, entry)
		}
	}
	return out, nil
}

// Unexclude deletes from the exclusion file every line of the entries that
// keys, Excluded's, name.
func Unexclude(home string, keys []string) error {
	path := ExcludeFile(home)
	text, err := component.ReadText(path)
	if err != nil {
		return err
	}
	lines := slices.DeleteFunc(strings.SplitAfter(text, "\n"), func(line string) bool {
		m := entryLine.FindStringSubmatch(strings.TrimSpace(line))
		return m != nil && slices.Contains(keys, m[1]+":"+m[2]+m[3])
	})
	return component.WriteOverlay(path, strings.Join(lines, ""))
}

// simpleEntry returns the kind and name of a Brewfile entry whose whole
// statement is on its line: nothing after its name but a comment, or
// options that close their brackets and continue onto no other line.
// Leaving such a line out leaves the rest of the Brewfile's Ruby as it was.
func simpleEntry(line string) (kind, name string, ok bool) {
	return simpleLine(entryLine, line)
}

// anyEntryLine is a Brewfile line starting with an entry of any kind: its
// word, its quoted name, and the rest of the line.
var anyEntryLine = regexp.MustCompile(`^\s*([a-z_]+)\s+(?:"([^"]*)"|'([^']*)')(.*)$`)

// simpleAnyEntry is simpleEntry for an entry of any kind, such as vscode or
// mas.
func simpleAnyEntry(line string) (kind, name string, ok bool) {
	return simpleLine(anyEntryLine, line)
}

// simpleLine is simpleEntry for the entries re matches.
func simpleLine(re *regexp.Regexp, line string) (kind, name string, ok bool) {
	m := re.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	rest := codeOf(m[4])
	if rest != "" && !strings.HasPrefix(rest, ",") {
		return "", "", false
	}
	depth := 0
	for _, r := range rest {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
	}
	if depth != 0 || strings.HasSuffix(rest, ",") || strings.HasSuffix(rest, `\`) || doBlock.MatchString(rest) {
		return "", "", false
	}
	return m[1], m[2] + m[3], true
}

var doBlock = regexp.MustCompile(`\bdo\b`)

// codeOf returns the Ruby on a line before any comment, its quoted strings
// emptied so their text counts as no bracket or keyword, trimmed.
func codeOf(s string) string {
	var b strings.Builder
	quote := rune(0)
	escaped := false
	for _, r := range s {
		switch {
		case quote != 0:
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == quote {
				quote = 0
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			b.WriteRune(r)
		case r == '#':
			return strings.TrimSpace(b.String())
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
