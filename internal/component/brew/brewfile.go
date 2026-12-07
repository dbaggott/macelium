package brew

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// The Brewfile writer edits a Brewfile line by line and never regenerates
// it, so its comments and grouping survive. It appends an entry after the
// last entry of the same kind, else at the end, deletes only an entry's own
// line, and refuses an entry inside a Ruby block or spanning lines.

// brewfileWords are the Brewfile words for the kinds of entry an item key
// names that the writer edits.
var brewfileWords = map[string]string{"formula": "brew", "cask": "cask", "tap": "tap", "app": "mas", "vscode-extension": "vscode"}

// leaveWords are the Brewfile words for the kinds of entry brew bundle
// check names, beyond the writer's, that a restore can leave out: a
// service's line is its formula's, and a pin's its package's.
var leaveWords = map[string]string{
	"service": "brew", "go-package": "go", "cargo-package": "cargo",
	"npm-package": "npm", "uv-tool": "uv", "krew-plugin": "krew", "winget-package": "winget",
	"flatpak": "flatpak", "formula-pin": "brew", "cask-pin": "cask",
}

// leaveEntry returns the Brewfile word and the name of the entry a missing
// item names, for a restore to leave out.
func leaveEntry(item component.Item) (word, name string, ok bool) {
	if word, name, ok := itemEntry(item); ok {
		return word, name, true
	}
	kind, name, ok := strings.Cut(strings.TrimPrefix(item.Key, "brew:"), ":")
	word, known := leaveWords[kind]
	return word, name, ok && known && name != ""
}

// itemEntry returns the Brewfile word and the name of the entry an item
// names, when the writer can edit it.
func itemEntry(item component.Item) (word, name string, ok bool) {
	rest, ok := strings.CutPrefix(item.Key, "brew:")
	if !ok {
		return "", "", false
	}
	kind, name, ok := strings.Cut(rest, ":")
	word, known := brewfileWords[kind]
	return word, name, ok && known && name != ""
}

// entryNoun is what the choices call an item whose entry the writer can
// edit, or "" for any other.
func entryNoun(item component.Item) component.Noun {
	word, _, ok := itemEntry(item)
	switch {
	case !ok:
		return ""
	case word == "tap":
		return component.Tap
	case word == "mas":
		return component.App
	case word == "vscode":
		return component.Extension
	}
	return component.Package
}

// Lines that open and close a Ruby block, judged on a line's code with its
// strings emptied and its comment cut. A modifier, as in `brew "x" if c`,
// starts no block, since the line starts with its statement.
var (
	blockOpen  = regexp.MustCompile(`^(if|unless|case|while|until|begin|def|class|module|for)\b|(\bdo|\{)\s*(\|[^|]*\|)?$`)
	blockClose = regexp.MustCompile(`^(end\b|\})`)
	// A block that also ends on its line, as in `if c then x end`.
	blockEnds = regexp.MustCompile(`\bend$`)
)

// brewfile is a Brewfile's lines, each with the depth of the Ruby blocks
// it is in.
type brewfile struct {
	lines []string
	depth []int
}

func parseBrewfile(text string) *brewfile {
	b := &brewfile{}
	if text != "" {
		b.lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	b.measure()
	return b
}

func (b *brewfile) measure() {
	b.depth = make([]int, len(b.lines))
	depth := 0
	for i, line := range b.lines {
		code := codeOf(line)
		if blockClose.MatchString(code) && depth > 0 {
			depth--
		}
		b.depth[i] = depth
		if blockOpen.MatchString(code) && !blockEnds.MatchString(code) {
			depth++
		}
	}
}

// String returns the Brewfile's text, ending in a newline.
func (b *brewfile) String() string {
	if len(b.lines) == 0 {
		return ""
	}
	return strings.Join(b.lines, "\n") + "\n"
}

// find returns the index of the simple, top-level line that is the entry,
// or -1 with why there is none.
func (b *brewfile) find(word, name string) (int, string) {
	why := "no line of it names " + word + ` "` + name + `"`
	for i, line := range b.lines {
		m := entryLine.FindStringSubmatch(line)
		if m == nil || m[1] != word || m[2]+m[3] != name {
			continue
		}
		if _, _, ok := simpleEntry(line); !ok {
			why = "its line " + strconv.Itoa(i+1) + " does not hold the whole entry"
			continue
		}
		if b.depth[i] > 0 {
			why = "its line " + strconv.Itoa(i+1) + " is inside a Ruby block"
			continue
		}
		return i, ""
	}
	return -1, why
}

// has reports whether the Brewfile has the entry as a simple, top-level
// line.
func (b *brewfile) has(word, name string) bool {
	i, _ := b.find(word, name)
	return i >= 0
}

// add appends line, an entry of kind word, after the last simple,
// top-level entry of the same kind, else at the end.
func (b *brewfile) add(word, line string) {
	at := len(b.lines)
	for i := len(b.lines) - 1; i >= 0; i-- {
		if kind, _, ok := simpleEntry(b.lines[i]); ok && kind == word && b.depth[i] == 0 {
			at = i + 1
			break
		}
	}
	b.lines = append(b.lines[:at], append([]string{line}, b.lines[at:]...)...)
	b.measure()
}

// remove deletes the entry's own line, or returns why it cannot.
func (b *brewfile) remove(word, name string) string {
	i, why := b.find(word, name)
	if i < 0 {
		return why
	}
	b.lines = append(b.lines[:i], b.lines[i+1:]...)
	b.measure()
	return ""
}

// entryLines returns the lines that list an unlisted item's entry, word and
// name, in a Brewfile whose entries, read with any before it, are have: as
// brew bundle dump writes them, when dumped has them. The tap's comes first
// when have lacks it, trusting none of keptOut. A formula from a third-party
// tap has trusted: true, which brew needs before it loads it. An App Store
// app's has storeID, its ID, after mas's own line when have lacks it.
func entryLines(dumped *onMac, keptOut []entryRef, storeID, word, name string, have *brewfile) [][2]string {
	var lines [][2]string
	lineOf := func(e entryRef) string {
		line := dumped.line(e)
		if line == "" {
			line = e.word + ` "` + e.name + `"`
		}
		if e.word == "tap" {
			return trustOnlyShared(dumpBlock{e, []string{line}}, keptOut)[0]
		}
		return line
	}
	if word == "mas" {
		if !have.listsMas() {
			lines = append(lines, [2]string{"brew", lineOf(entryRef{"brew", "mas"})})
		}
		return append(lines, [2]string{word, `mas "` + name + `", id: ` + storeID})
	}
	tap := ""
	if word != "tap" && strings.Count(name, "/") >= 2 {
		tap = name[:strings.LastIndex(name, "/")]
	}
	if tap != "" && !have.has("tap", tap) {
		lines = append(lines, [2]string{"tap", lineOf(entryRef{"tap", tap})})
	}
	if word == "tap" && have.has("tap", name) {
		// A package from it, added first, brought its line.
		return lines
	}
	line := lineOf(entryRef{word, name})
	if _, trusts := option(line, "trusted"); word == "brew" && tap != "" && !trusts {
		line += ", trusted: true"
	}
	return append(lines, [2]string{word, line})
}

// dumpBlock is an entry's line of the dump, after its description's. A line
// that is no entry has none.
type dumpBlock struct {
	entry entryRef
	lines []string
}

// The packages a dumped tap's trusted: option names, and each list of them.
var (
	tapTrust     = regexp.MustCompile(`, trusted: \{ (.*) \}$`)
	tapTrustList = regexp.MustCompile(`(\w+): \[([^\]]*)\]`)
)

// trustOnlyShared returns a tap's lines, its trusted: option naming none of
// the packages kept local.
func trustOnlyShared(tap dumpBlock, keptLocal []entryRef) []string {
	last := len(tap.lines) - 1
	line := tap.lines[last]
	m := tapTrust.FindStringSubmatchIndex(line)
	if m == nil {
		return tap.lines
	}
	words := map[string]string{"formulae": "brew", "casks": "cask"}
	var lists []string
	for _, list := range tapTrustList.FindAllStringSubmatch(line[m[2]:m[3]], -1) {
		names := slices.DeleteFunc(strings.Split(list[2], ", "), func(quoted string) bool {
			e := entryRef{words[list[1]], tap.entry.name + "/" + strings.Trim(quoted, `"`)}
			return slices.ContainsFunc(keptLocal, e.same)
		})
		if len(names) > 0 {
			lists = append(lists, list[1]+": ["+strings.Join(names, ", ")+"]")
		}
	}
	line = line[:m[0]]
	if len(lists) > 0 {
		line += ", trusted: { " + strings.Join(lists, ", ") + " }"
	}
	return append(slices.Clone(tap.lines[:last]), line)
}

// optionEdit changes an entry's options to say what this Mac has: it
// removes the options named in remove, then sets set, a key and its
// value, when it has one.
type optionEdit struct {
	remove []string
	set    [2]string
}

// optionKey is an option of a Brewfile entry, `key: value` or
// `:key => value`.
var optionKey = regexp.MustCompile(`^(?:(\w+):|:(\w+)\s*=>)\s*`)

// editOptions returns line, a simple single-line entry, with edit made to
// its options, keeping its spacing and comment, or why it cannot.
func editOptions(line string, edit optionEdit) (string, string) {
	m := anyEntryLine.FindStringSubmatch(line)
	if _, _, ok := simpleAnyEntry(line); !ok {
		return "", "it is not a single line holding the whole entry"
	}
	head := line[:len(line)-len(m[4])]
	code, comment := splitComment(m[4])
	gap := code[len(strings.TrimRight(code, " \t")):]
	code = strings.TrimSpace(code)
	var options []string
	if code != "" {
		for _, o := range splitOptions(strings.TrimPrefix(code, ",")) {
			o = strings.TrimSpace(o)
			k := optionKey.FindStringSubmatch(o)
			if k == nil {
				return "", "its option " + o + " is not a key and a value"
			}
			if !slices.Contains(edit.remove, k[1]+k[2]) && k[1]+k[2] != edit.set[0] {
				options = append(options, o)
			}
		}
	}
	if edit.set[0] != "" {
		options = append(options, edit.set[0]+": "+edit.set[1])
	}
	out := head
	for _, o := range options {
		out += ", " + o
	}
	if comment != "" {
		if gap == "" {
			gap = " "
		}
		out += gap + comment
	}
	return out, ""
}

// outsideStrings calls visit with each rune of s outside its quoted
// strings and its index, until visit returns false.
func outsideStrings(s string, visit func(i int, r rune) bool) {
	quote, escaped := rune(0), false
	for i, r := range s {
		switch {
		case quote != 0:
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		default:
			if !visit(i, r) {
				return
			}
		}
	}
}

// splitComment splits the rest of a Brewfile line at a comment outside its
// strings.
func splitComment(s string) (code, comment string) {
	code = s
	outsideStrings(s, func(i int, r rune) bool {
		if r == '#' {
			code, comment = s[:i], s[i:]
			return false
		}
		return true
	})
	return code, comment
}

// splitOptions splits an entry's options at the commas outside its strings
// and brackets.
func splitOptions(s string) []string {
	var parts []string
	depth, start := 0, 0
	outsideStrings(s, func(i int, r rune) bool {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
		return true
	})
	return append(parts, s[start:])
}

// option returns the value of an entry's option key, and whether the line,
// a simple single-line entry, has it.
func option(line, key string) (string, bool) {
	m := anyEntryLine.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	code, _ := splitComment(m[4])
	for _, o := range splitOptions(strings.TrimPrefix(strings.TrimSpace(code), ",")) {
		o = strings.TrimSpace(o)
		if k := optionKey.FindStringSubmatch(o); k != nil && k[1]+k[2] == key {
			return strings.TrimSpace(o[len(k[0]):]), true
		}
	}
	return "", false
}

// line returns the text of the simple, top-level line that is the entry,
// or "".
func (b *brewfile) line(word, name string) string {
	if i, _ := b.find(word, name); i >= 0 {
		return b.lines[i]
	}
	return ""
}

// edit rewrites the options of the entry's own line, or returns why it
// cannot. It reports whether the line changed.
func (b *brewfile) edit(word, name string, edit optionEdit) (bool, string) {
	i, why := b.find(word, name)
	if i < 0 {
		return false, why
	}
	edited, why := editOptions(b.lines[i], edit)
	if why != "" {
		return false, "its line " + strconv.Itoa(i+1) + ": " + why
	}
	changed := edited != b.lines[i]
	b.lines[i] = edited
	return changed, ""
}

// sameOptions reports whether two simple single-line entries have the same
// options, in any order, whatever their comments.
func sameOptions(a, b string) bool {
	return slices.Equal(sortedOptions(a), sortedOptions(b))
}

// hasOptionsOf reports whether line has every option other has, with the
// same value. Both are simple single-line entries.
func hasOptionsOf(line, other string) bool {
	options := sortedOptions(line)
	return !slices.ContainsFunc(sortedOptions(other), func(o string) bool { return !slices.Contains(options, o) })
}

// sortedOptions returns the options of a simple single-line entry, sorted,
// without its comment.
func sortedOptions(line string) []string {
	m := anyEntryLine.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	code, _ := splitComment(m[4])
	var out []string
	for _, o := range splitOptions(strings.TrimPrefix(strings.TrimSpace(code), ",")) {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	slices.Sort(out)
	return out
}
