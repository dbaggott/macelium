package brew

import (
	"regexp"
	"slices"
	"strings"
)

// Dump is what brew bundle dump wrote of this Mac's formulae, casks and
// taps, for setup to split between the state repo's Brewfile and
// Brewfile.local. Packages are those to choose between, by kind.
type Dump struct {
	Packages []Package
	blocks   []dumpBlock
	local    string
	listed   []entryRef
}

// Package is a formula, a cask, or a tap that no formula or cask dumped
// comes from. Kind is as in an item's key. Own says it is macelium, which
// is always shared, and Local that Brewfile.local already lists it.
type Package struct {
	Kind, Name string
	Own, Local bool
	entry      entryRef
}

// dumpBlock is an entry's line of the dump, after its description's. A line
// that is no entry has none.
type dumpBlock struct {
	entry entryRef
	lines []string
}

// ParseDump reads brew bundle dump's output, with macelium's own line in
// place of the one dumped, or last when there is none, and local,
// Brewfile.local's text.
func ParseDump(dump, local string) *Dump {
	d := &Dump{local: local, listed: listedEntries(local)}

	own := dumpBlock{entryRef{"brew", SelfFormula}, []string{`brew "` + SelfFormula + `", trusted: true, restart_service: :always`}}
	found := false
	var pending []string
	if dump != "" {
		for _, line := range strings.Split(dump, "\n") {
			if strings.HasPrefix(line, "#") {
				pending = append(pending, line)
				continue
			}
			var b dumpBlock
			if m := entryLine.FindStringSubmatch(line); m != nil {
				b.entry = entryRef{m[1], m[2] + m[3]}
			}
			if b.entry == own.entry {
				line, found = own.lines[0], true
			}
			b.lines = append(pending, line)
			pending = nil
			d.blocks = append(d.blocks, b)
		}
	}
	if !found {
		d.blocks = append(d.blocks, own)
	}

	used := map[string]bool{}
	for _, b := range d.blocks {
		used[tapOf(b.entry)] = true
	}
	for _, kind := range []string{"formula", "cask", "tap"} {
		for _, b := range d.blocks {
			if b.entry.word != brewfileWords[kind] || (kind == "tap" && used[b.entry.name]) {
				continue
			}
			p := Package{Kind: kind, Name: b.entry.name, Own: b.entry == own.entry, entry: b.entry}
			p.Local = !p.Own && slices.ContainsFunc(d.listed, b.entry.same)
			d.Packages = append(d.Packages, p)
		}
	}
	return d
}

// Split returns the state repo's Brewfile, with the packages shared, one
// for each of d.Packages, says to share, and Brewfile.local's text with the
// rest added at its end, less those it lists, and whether any were. Those
// it lists that are now shared are moved out of it (moveOut). A tap that
// packages come from is shared when one of them is.
func (d *Dump) Split(shared []bool) (brewfile, local string, added bool) {
	toShare := map[entryRef]bool{}
	var keptLocal, moved []entryRef
	for i, p := range d.Packages {
		if !shared[i] {
			keptLocal = append(keptLocal, p.entry.inTap())
			continue
		}
		toShare[p.entry] = true
		if p.Local {
			moved = append(moved, p.entry)
		}
		if tap := tapOf(p.entry); tap != "" {
			toShare[entryRef{"tap", tap}] = true
		}
	}
	for _, e := range d.listed {
		if !slices.ContainsFunc(d.Packages, func(p Package) bool { return toShare[p.entry] && p.entry.same(e) }) {
			keptLocal = append(keptLocal, e)
		}
	}

	var sharedLines, localLines []string
	for _, b := range d.blocks {
		switch {
		case b.entry.word == "tap" && toShare[b.entry]:
			sharedLines = append(sharedLines, trustOnlyShared(b, keptLocal)...)
		case b.entry.word == "" || toShare[b.entry]:
			sharedLines = append(sharedLines, b.lines...)
		case !slices.ContainsFunc(d.listed, b.entry.same):
			localLines = append(localLines, b.lines...)
		}
	}
	local = d.moveOut(moved, keptLocal)
	if added = len(localLines) > 0; added {
		if local != "" && !strings.HasSuffix(local, "\n") {
			local += "\n"
		}
		local += strings.Join(localLines, "\n") + "\n"
	}
	return strings.Join(sharedLines, "\n") + "\n", local, added
}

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

// moveOut returns Brewfile.local's text without the entries moved, then
// without the tap of each that no package still listed there, or in
// keptLocal, comes from.
func (d *Dump) moveOut(moved, keptLocal []entryRef) string {
	local := d.without(d.local, moved, keptLocal)
	needed := map[string]bool{}
	for _, e := range append(listedEntries(local), keptLocal...) {
		needed[tapOf(entryRef{e.word, e.canonical()})] = true
		// One listed without its tap.
		for _, p := range d.Packages {
			if p.entry.same(e) {
				needed[tapOf(p.entry)] = true
			}
		}
	}
	var taps []entryRef
	for _, e := range moved {
		if tap := tapOf(e); tap != "" && !needed[tap] {
			taps = append(taps, entryRef{"tap", tap})
		}
	}
	return d.without(local, taps, keptLocal)
}

// without returns a Brewfile's text without the lines listing entries, each
// with the dumped description directly above it. It leaves a line that is
// not a simple, top-level one, or that has an option, or an option's value,
// the shared line lacks, such as greedy: true, which brew bundle dump never
// writes, or a tap's trust in a package in keptLocal.
func (d *Dump) without(text string, entries, keptLocal []entryRef) string {
	b := parseBrewfile(text)
	drop := make([]bool, len(b.lines))
	for i, line := range b.lines {
		word, name, ok := simpleEntry(line)
		if !ok || b.depth[i] > 0 {
			continue
		}
		for _, dumped := range d.blocks {
			if !slices.Contains(entries, dumped.entry) || !dumped.entry.same(entryRef{word, name}) {
				continue
			}
			last := len(dumped.lines) - 1
			if !hasOptionsOf(trustOnlyShared(dumped, keptLocal)[last], line) {
				continue
			}
			drop[i] = true
			if i >= last && slices.Equal(b.lines[i-last:i], dumped.lines[:last]) {
				for j := i - last; j < i; j++ {
					drop[j] = true
				}
			}
		}
	}
	if !slices.Contains(drop, true) {
		return text
	}
	var kept []string
	for i, line := range b.lines {
		if !drop[i] {
			kept = append(kept, line)
		}
	}
	b.lines = kept
	return b.String()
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
