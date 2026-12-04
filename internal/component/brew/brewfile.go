package brew

import (
	"regexp"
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
var brewfileWords = map[string]string{"formula": "brew", "cask": "cask", "tap": "tap"}

// leaveWords are the Brewfile words for the kinds of entry brew bundle
// check names, beyond the writer's, that a restore can leave out: a
// service's line is its formula's.
var leaveWords = map[string]string{
	"service": "brew", "vscode-extension": "vscode", "go-package": "go", "cargo-package": "cargo",
	"npm-package": "npm", "uv-tool": "uv", "krew-plugin": "krew", "winget-package": "winget",
	"flatpak": "flatpak", "app": "mas",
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

// entryLines returns the lines that list an unlisted entry in a Brewfile
// whose entries, read with any before it, are have: the tap's line first
// when have lacks it, and trusted: true for a formula from a third-party
// tap, which brew must trust before it loads it.
func entryLines(word, name string, have *brewfile) [][2]string {
	var lines [][2]string
	tap := ""
	if word != "tap" && strings.Count(name, "/") >= 2 {
		tap = name[:strings.LastIndex(name, "/")]
	}
	if tap != "" && !have.has("tap", tap) {
		lines = append(lines, [2]string{"tap", `tap "` + tap + `"`})
	}
	line := word + ` "` + name + `"`
	if word == "brew" && tap != "" {
		line += ", trusted: true"
	}
	return append(lines, [2]string{word, line})
}
