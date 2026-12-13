package brew

import (
	"regexp"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
)

// A restore runs brew bundle over a Brewfile it writes for the entries
// decided, never over the whole one, so it installs and upgrades those alone.
// It lifts each out of the Brewfile that lists it: the entry's own line, as
// it is, with the lines brew bundle needs to read it as the Brewfile does.
// A Brewfile is Ruby, so an entry it lists in any other form can't be
// lifted out, and is refused.

// lift returns the text brew bundle runs to restore items alone from each of
// the two Brewfiles, "" for one that lists none of them, and a refusal for
// each item it can't lift out. An entry Brewfile.local lists is lifted from
// there, which brew reads in place of the state repo's.
func (l *listing) lift(env *component.Env, items []component.Item) (shared, local string, refused []component.Refusal) {
	files := []*liftFile{
		{brewfile: parseBrewfile(l.local), path: LocalBrewfile(env.Home)},
		{brewfile: parseBrewfile(l.shared), path: l.file},
	}
	for _, item := range items {
		word, name, ok := leaveEntry(item)
		if !ok {
			refused = append(refused, component.Refusal{Item: item, Why: "macelium cannot tell which Brewfile line it is"})
			continue
		}
		e := entryRef{word, name}
		f := files[1]
		if files[0].mentions(e) {
			f = files[0]
		}
		if why := f.take(e, files); why != "" {
			refused = append(refused, component.Refusal{Item: item, Path: f.path, Why: why})
		}
	}
	return files[1].text(), files[0].text(), refused
}

// liftFile is a Brewfile being lifted from, the path a refusal names it by,
// and the lines taken from it, by index, and from the other one, before them.
type liftFile struct {
	*brewfile
	path     string
	taken    map[int]bool
	borrowed []string
}

// mentions reports whether the Brewfile has a line starting the entry.
func (f *liftFile) mentions(e entryRef) bool {
	return slices.ContainsFunc(f.lines, func(line string) bool {
		m := anyEntryLine.FindStringSubmatch(line)
		return m != nil && lists(e, entryRef{m[1], m[2] + m[3]})
	})
}

// take takes the entry's line, and those it needs, or returns why it can't.
func (f *liftFile) take(e entryRef, files []*liftFile) string {
	i := f.own(func(listed entryRef) bool { return e.skippedAs(listed) || e.same(listed) })
	if i < 0 {
		i = f.own(func(listed entryRef) bool { return lists(e, listed) })
	}
	if i < 0 {
		return e.word + ` "` + e.name + `" is not on a line of its own in ` + f.path + ", which it needs to be installed or upgraded alone"
	}
	var needs []int
	switch e.word {
	case "cask":
		for j, line := range f.lines {
			if caskArgs.MatchString(line) {
				if !f.alone(j) {
					return "its cask_args line in " + f.path + " is not a line of its own, which it needs to be installed or upgraded alone"
				}
				needs = append(needs, j)
			}
		}
	}
	// Each Brewfile, this one first, may list what it needs: mas for an App
	// Store app, and the tap of a tap's formula or cask.
	others := append([]*liftFile{f}, slices.DeleteFunc(slices.Clone(files), func(o *liftFile) bool { return o == f })...)
	need := func(what entryRef, is func(entryRef) bool, required bool) string {
		for _, g := range others {
			if !g.mentions(what) {
				continue
			}
			j := g.own(is)
			switch {
			case j < 0 && required:
				return what.word + ` "` + what.name + `" is not on a line of its own in ` + g.path + ", which it needs to be installed or upgraded alone"
			case j < 0:
			case g == f:
				needs = append(needs, j)
			case !slices.Contains(f.borrowed, g.lines[j]):
				f.borrowed = append(f.borrowed, g.lines[j])
			}
			return ""
		}
		return ""
	}
	if e.word == "mas" {
		mas := entryRef{"brew", "mas"}
		need(mas, func(listed entryRef) bool { return listed == mas }, false)
	}
	if tap := tapNamed(e); tap != "" {
		if why := need(entryRef{"tap", tap}, func(listed entryRef) bool { return listed.word == "tap" && listed.canonical() == tap }, true); why != "" {
			return "its tap: " + why
		}
	}
	if f.taken == nil {
		f.taken = map[int]bool{}
	}
	for _, j := range append(needs, i) {
		f.taken[j] = true
	}
	return ""
}

// own returns the index of the first line that is an entry is holds for and
// that brew bundle can read alone, or -1.
func (f *liftFile) own(is func(entryRef) bool) int {
	for i, line := range f.lines {
		if word, name, ok := simpleAnyEntry(line); ok && is(entryRef{word, name}) && f.alone(i) {
			return i
		}
	}
	return -1
}

// alone reports whether line i is a whole statement, in no Ruby block, that
// uses no Ruby the rest of the Brewfile defines.
func (f *liftFile) alone(i int) bool {
	line := f.lines[i]
	if f.depth[i] > 0 {
		return false
	}
	if caskArgs.MatchString(line) {
		// cask_args takes options alone, which simpleLine reads after a name.
		if _, _, ok := simpleAnyEntry(caskArgs.ReplaceAllString(line, `cask_args "x", `)); !ok {
			return false
		}
	}
	return selfContained(line)
}

// text returns the lines taken, those from the other Brewfile first, each in
// the order of its own, or "".
func (f *liftFile) text() string {
	if len(f.taken) == 0 {
		return ""
	}
	lines := slices.Clone(f.borrowed)
	for i, line := range f.lines {
		if f.taken[i] {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// lists reports whether a line listing listed lists e, as a restore names
// it: as the item's key, or as brew bundle check does, which names a tap's
// formula's service by its short name.
func lists(e, listed entryRef) bool {
	if e.skippedAs(listed) || e.same(listed) {
		return true
	}
	name := listed.canonical()
	return e.word == listed.word && e.word == "brew" && !strings.Contains(e.name, "/") && name[strings.LastIndex(name, "/")+1:] == strings.ToLower(e.name)
}

// tapNamed returns the tap a formula or a cask is named with, canonical, or
// "".
func tapNamed(e entryRef) string {
	if e.word != "brew" && e.word != "cask" || strings.Count(e.name, "/") < 2 {
		return ""
	}
	return entryRef{"tap", e.name[:strings.LastIndex(e.name, "/")]}.canonical()
}

// caskArgs is a line setting the options of every cask after it.
var caskArgs = regexp.MustCompile(`^\s*cask_args\b`)

var (
	// What a line of a Brewfile names that is no Ruby of its own: a
	// symbol, an option's key, and the literals.
	ownCode = regexp.MustCompile(`:\w+[?!]?|\b\w+:|\b(?:true|false|nil)\b|\b\d[\d_.]*\b`)
	// A name left once those are gone: a variable, a constant or a call.
	rubyName = regexp.MustCompile(`[A-Za-z_]\w*`)
)

// selfContained reports whether a Brewfile line's code, but for its first
// word, names nothing but strings, symbols, options and literals, so it means
// the same lifted out of its Brewfile.
func selfContained(line string) bool {
	code := strings.TrimSpace(codeOf(line))
	_, rest, _ := strings.Cut(code, " ")
	return !rubyName.MatchString(ownCode.ReplaceAllString(rest, ""))
}
