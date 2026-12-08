package brew

import "strings"

// listedEntries returns the entries a Brewfile's lines start, single-line
// or not, in a Ruby block or not.
func listedEntries(text string) []entryRef {
	var entries []entryRef
	for _, line := range strings.Split(text, "\n") {
		if m := anyEntryLine.FindStringSubmatch(line); m != nil {
			entries = append(entries, entryRef{m[1], m[2] + m[3]})
		}
	}
	return entries
}

// tapOf returns the tap a formula or a cask that brew bundle dump names
// comes from, or "" for any other entry.
func tapOf(e entryRef) string {
	if e.word != "brew" && e.word != "cask" {
		return ""
	}
	if i := strings.LastIndex(e.name, "/"); i >= 0 {
		return e.name[:i]
	}
	if e.word == "cask" {
		return "homebrew/cask"
	}
	return "homebrew/core"
}

// inTap returns an entry brew bundle dump names, a formula or a cask named
// with its tap.
func (e entryRef) inTap() entryRef {
	if tap := tapOf(e); tap != "" && !strings.Contains(e.name, "/") {
		e.name = tap + "/" + e.name
	}
	return e
}

// canonical returns the name of an entry a Brewfile lists as brew reads it:
// in lower case, its tap without a homebrew- prefix.
func (e entryRef) canonical() string {
	parts := strings.Split(strings.ToLower(e.name), "/")
	if len(parts) > 1 {
		parts[1] = strings.TrimPrefix(parts[1], "homebrew-")
	}
	return strings.Join(parts, "/")
}

// same reports whether an entry brew bundle dump names is the one a
// Brewfile lists, whatever their case or a tap's homebrew- prefix. A
// package listed without its tap can come from any. It does not know a
// package's aliases.
func (e entryRef) same(listed entryRef) bool {
	if e.word != listed.word {
		return false
	}
	name := strings.ToLower(e.inTap().name)
	other := listed.canonical()
	if e.word != "tap" && !strings.Contains(other, "/") {
		return name[strings.LastIndex(name, "/")+1:] == other
	}
	return name == other
}
