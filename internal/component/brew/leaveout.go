package brew

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/ignored"
)

// entryLine is a Brewfile line starting with an entry of a kind the writer
// edits: its kind, its quoted name, and the rest of the line.
var entryLine = regexp.MustCompile(`^\s*(brew|cask|tap|mas|vscode)\s+(?:"([^"]*)"|'([^']*)')(.*)$`)

// entryWords are the Brewfile words that list something.
var entryWords = []string{"brew", "cask", "tap", "mas", "vscode", "npm", "go", "cargo", "uv", "krew", "winget", "flatpak", "whalebrew"}

// bundleName returns the name brew bundle knows an entry by, which is the
// same for each spelling of it.
func (e entryRef) bundleName() string {
	switch e.word {
	case "cask":
		return skipName(e.name)
	case "brew", "tap":
		return e.canonical()
	case "vscode":
		return strings.ToLower(e.name)
	}
	return e.name
}

// skippedAs reports whether brew bundle takes the two for one entry.
func (e entryRef) skippedAs(o entryRef) bool {
	return e.word == o.word && e.bundleName() == o.bundleName()
}

// entriesOf returns the Brewfile entries among what this Mac ignores.
func entriesOf(recorded []component.Ignored) []entryRef {
	var entries []entryRef
	for _, r := range recorded {
		if word, name, ok := ignored.EntryOf(r); ok {
			entries = append(entries, entryRef{word, name})
		}
	}
	return entries
}

// listing is the text of the two Brewfiles without the entries this Mac
// ignores, the state repo's also without those Brewfile.local overrides.
type listing struct {
	shared, local string
	// overridden are the lines Brewfile.local overrides, by entry: each
	// simple single-line entry of the Brewfile of the kind and name of a
	// simple, top-level entry of Brewfile.local, which brew then reads in its
	// place.
	overridden map[entryRef]string
	// file is what an error calls the state repo's Brewfile.
	file string
}

const localName = "Brewfile.local"

// readListing reads the two Brewfiles. It fails when either, or what this Mac
// ignores, cannot be read, or an entry this Mac ignores can't be left out.
// It leaves in the entries only a recorded app covers (leaveApps).
func readListing(env *component.Env) (*listing, error) {
	data, err := os.ReadFile(env.Brewfile)
	if err != nil {
		return nil, err
	}
	local, err := component.ReadText(LocalBrewfile(env.Home))
	if err != nil {
		return nil, err
	}
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		return nil, err
	}
	entries := entriesOf(recorded)
	l := &listing{overridden: map[entryRef]string{}, file: "Brewfile"}
	if rel, err := brewfilePath(env); err == nil {
		l.file = rel
	}
	if l.local, err = leaveIgnored(local, localName, entries, false); err != nil {
		return nil, err
	}
	shared, err := leaveIgnored(string(data), l.file, entries, true)
	if err != nil {
		return nil, err
	}
	overriding := topLevelEntries(l.local)
	var kept []string
	for _, line := range strings.Split(shared, "\n") {
		if word, name, ok := simpleAnyEntry(line); ok && overriding[entryRef{word, name}] {
			l.overridden[entryRef{word, name}] = line
			continue
		}
		kept = append(kept, line)
	}
	l.shared = strings.Join(kept, "\n")
	return l, nil
}

// leaveApps leaves out entries, those the recorded apps cover, or returns
// which it can't.
func (l *listing) leaveApps(entries []entryRef) (err error) {
	if l.shared, err = leaveIgnored(l.shared, l.file, entries, false); err != nil {
		return err
	}
	l.local, err = leaveIgnored(l.local, localName, entries, false)
	return err
}

// String returns the state repo's Brewfile, then this Mac's own.
func (l *listing) String() string {
	// A Brewfile without a final newline would otherwise join the next one.
	return l.shared + "\n" + l.local
}

// SharedBrewfile returns the state repo's Brewfile as readListing reads it.
func SharedBrewfile(env *component.Env) (string, error) {
	l, err := readListing(env)
	if err != nil {
		return "", err
	}
	return l.shared, nil
}

// leaveIgnored returns text, the Brewfile called file, without the lines of
// entries, which this Mac ignores, or an error naming one that text still
// brings in. With included, Ruby that reads in another file counts as
// bringing in an entry that is on no line of text.
func leaveIgnored(text, file string, entries []entryRef, included bool) (string, error) {
	if len(entries) == 0 {
		return text, nil
	}
	left := make([]bool, len(entries))
	var kept, ruby []string
	for _, line := range strings.Split(text, "\n") {
		word, name, ok := simpleAnyEntry(line)
		leave := false
		for i, e := range entries {
			if ok && e.skippedAs(entryRef{word, name}) {
				left[i], leave = true, true
			}
		}
		if leave {
			continue
		}
		kept = append(kept, line)
		if !ok || !slices.Contains(entryWords, word) {
			ruby = append(ruby, line)
		}
	}
	rest := withoutComments(strings.Join(ruby, "\n"))
	for i, e := range entries {
		if bringsIn(rest, e, left[i], included) {
			return "", cannotLeaveOut(e, file)
		}
	}
	return strings.Join(kept, "\n"), nil
}

// leavable returns whether an entry the Brewfiles list could be left out of
// both, which ignoring it needs.
func leavable(d declarations) func(entryRef) bool {
	return func(e entryRef) bool {
		_, shared := leaveIgnored(d.shared.String(), "", []entryRef{e}, true)
		_, local := leaveIgnored(d.local.String(), "", []entryRef{e}, false)
		return shared == nil && local == nil
	}
}

// How a condition ends that does not go on to the next line, and the words
// that end one that does.
var (
	conditionEnd = regexp.MustCompile(`[\w?!)\]}"']$`)
	conditionOp  = regexp.MustCompile(`\b(?:and|or|not|then)$`)
)

// conditionalEntry returns the kind and name of an entry whose whole
// statement is on its line with a condition after its name, such as
// vscode "x" if OS.mac?.
func conditionalEntry(line string) (e entryRef, ok bool) {
	m := anyEntryLine.FindStringSubmatch(line)
	if m == nil {
		return e, false
	}
	rest := codeOf(m[4])
	if !strings.HasPrefix(rest, "if ") && !strings.HasPrefix(rest, "unless ") || !conditionEnd.MatchString(rest) || conditionOp.MatchString(rest) {
		return e, false
	}
	// The condition has to close on its line as an entry's options do.
	_, _, ok = simpleAnyEntry(m[1] + ` "x", ` + rest)
	return entryRef{m[1], m[2] + m[3]}, ok
}

// leaveWithheld returns text, Brewfile.local's, without entries, or the first
// of them that it may still bring in.
func leaveWithheld(text string, entries []entryRef) (kept string, stuck *entryRef) {
	for _, e := range entries {
		lines := slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool {
			listed, ok := conditionalEntry(line)
			return ok && e.skippedAs(listed)
		})
		var err error
		if text, err = leaveIgnored(strings.Join(lines, "\n"), localName, []entryRef{e}, true); err != nil {
			return "", &e
		}
	}
	return text, nil
}

// cannotLeaveOut is the error for an entry this Mac ignores that the
// Brewfile called file lists in a form that can't be left out.
func cannotLeaveOut(e entryRef, file string) error {
	return fmt.Errorf(`macelium can't leave out %s "%s", which this Mac ignores: it isn't on a line of its own in %s`, e.word, e.name, file)
}

// bringsIn reports whether ruby, a Brewfile without its comments and simple
// single-line entries, may still list e. For one also left out as such an
// entry, only a line starting it counts.
func bringsIn(ruby string, e entryRef, left, included bool) bool {
	if left {
		return mentions(ruby, e)
	}
	others := slices.DeleteFunc(slices.Clone(entryWords), func(w string) bool { return w == e.word })
	another := regexp.MustCompile(`\b(?:` + strings.Join(others, "|") + `)[\s(]+["']` + regexp.QuoteMeta(e.name) + `["']`)
	ruby = another.ReplaceAllString(ruby, "")
	if included {
		return !gone(ruby, e.name)
	}
	return wholeName(e.name).MatchString(ruby)
}

// listedText returns the text of the two Brewfiles as they are, then a line
// for each formula, cask and tap this Mac ignores that neither surely lists,
// so that what reads it takes an ignored entry for a listed one.
func listedText(env *component.Env) (string, error) {
	shared, err := component.ReadText(env.Brewfile)
	if err != nil {
		return "", err
	}
	local, err := component.ReadText(LocalBrewfile(env.Home))
	if err != nil {
		return "", err
	}
	recorded, err := ignored.Read(env.Home)
	if err != nil {
		return "", err
	}
	text := shared + "\n" + local
	// An entry in a Ruby block may not count as listed on this Mac.
	listed := topLevelEntries(text)
	for _, e := range entriesOf(recorded) {
		// brew runs the text as Ruby, so only a name that is plain text goes in.
		if (e.word == "brew" || e.word == "cask" || e.word == "tap") && infoName.MatchString(e.name) && !listed[e] {
			text += "\n" + e.word + ` "` + e.name + `"`
		}
	}
	return text, nil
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

// simpleAnyEntry is simpleEntry for an entry of any kind, such as npm or
// go.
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
