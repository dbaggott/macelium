package dotfiles

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

// tie is an edit of the state repo's version of a file that makes some of its
// lines take effect on one OS alone.
type tie struct {
	os OS
	// source is the file's source, relative to the checkout, and shown what it
	// held when the last full Check read it.
	source string
	shown  []byte
	// numbers are the lines, and left what source then holds.
	numbers []int
	left    string
	// moved is where the lines of a gitconfig go, and nil for a shell's file,
	// where they stay, in a check of the OS.
	moved *move
}

// move is lines that go to the companion for one OS (companionFor).
type move struct {
	companion dotLocal
	// to is the companion's source, relative to the checkout, was what it held,
	// and now what it is to hold.
	to       string
	was, now string
}

// readTie returns the edit that makes the lines for o alone in the state repo's
// version of rel take effect there alone, or false when there is none that
// changes nothing on o's machines.
func readTie(env *component.Env, rel string, o OS) (tie, bool) {
	local := localOf(rel)
	source, status := chezmoi.SourcePath(filepath.Join(env.Home, rel))
	if local.path == "" || status != 0 || !inCheckout(env, source) || sourceKind(source) != plainFile {
		return tie{}, false
	}
	shown, err := os.ReadFile(source)
	if err != nil {
		return tie{}, false
	}
	t := tie{os: o, shown: shown, numbers: linesFor(o, rel, string(shown))}
	t.source, _ = filepath.Rel(env.Repo, source)
	if len(t.numbers) == 0 {
		return tie{}, false
	}
	if local.syntax == shellSyntax {
		s, ok := readScript(string(shown))
		if ok {
			t.left, ok = s.wrap(t.numbers, o)
		}
		return t, ok
	}
	m := move{companion: companionFor(rel, o)}
	to := source + companionSuffixes[o]
	if existing, status := chezmoi.SourcePath(filepath.Join(env.Home, m.companion.path)); status == 0 {
		to = existing
	}
	if !inCheckout(env, to) || paths.Exists(to) && sourceKind(to) != plainFile {
		return tie{}, false
	}
	m.to, _ = filepath.Rel(env.Repo, to)
	if m.was, err = component.ReadText(to); err != nil {
		return tie{}, false
	}
	content := strings.TrimRight(string(shown), "\n")
	lines := strings.Split(content, "\n")
	for _, n := range t.numbers {
		// Moving a section's header would take the rest of its section along.
		if !standsAlone(gitconfigSyntax, lines, n) || sectionHeader.MatchString(lines[n-1]) {
			return tie{}, false
		}
	}
	m.now = strings.TrimRight(joinText(m.was, splitLines(false, t.numbers, gitconfigSyntax, content)), "\n") + "\n"
	t.left = m.companion.includedBefore(local, splitLines(true, t.numbers, gitconfigSyntax, content)) + "\n"
	before, ok := gitOrder(o, content, m.was)
	after, okAfter := gitOrder(o, t.left, m.now)
	t.moved = &m
	return t, ok && okAfter && reflect.DeepEqual(before, after)
}

// shownTie returns t as resolve offers it.
func (t tie) shownTie() *component.LineTie {
	tied := &component.LineTie{Count: len(t.numbers), OS: string(t.os)}
	if t.moved != nil {
		tied.MovedTo = t.moved.companion.shown()
	}
	return tied
}

// writes returns the sources t writes, relative to the checkout.
func (t tie) writes() []string {
	if t.moved == nil {
		return []string{t.source}
	}
	return []string{t.source, t.moved.to}
}

// gitOrder returns, for each setting of the gitconfig content, the order in
// which git reads its values on o's machines, where the companion for o holds
// companion, or false when git can't read them. Another file that it includes
// can set anything, so it is among every setting's values. A setting is a
// section and a key, whatever the subsection, since an empty credential.helper
// for one URL clears those for any.
func gitOrder(o OS, content, companion string) (map[string][]string, bool) {
	type entry struct{ key, value string }
	var read func(content string, included bool) ([]entry, bool)
	read = func(content string, included bool) ([]entry, bool) {
		out, _, status := run.SplitInput(strings.NewReader(content), "git", "config", "--file", "-", "--no-includes", "--list", "-z")
		if status != 0 {
			return nil, false
		}
		var entries []entry
		for _, field := range strings.Split(strings.TrimRight(out, "\x00"), "\x00") {
			if field == "" {
				continue
			}
			key, value, _ := strings.Cut(field, "\n")
			section, _, _ := strings.Cut(key, ".")
			key = section + key[strings.LastIndex(key, "."):]
			if key == "include.path" && !included {
				switch fromHome(value) {
				case companionFor(gitconfigPath, o).path:
					inner, ok := read(companion, true)
					if !ok {
						return nil, false
					}
					entries = append(entries, inner...)
					continue
				case companionFor(gitconfigPath, notOS(o)).path:
					continue
				}
			}
			entries = append(entries, entry{key, value})
		}
		return entries, true
	}
	entries, ok := read(content, false)
	order := map[string][]string{}
	for _, e := range entries {
		order[e.key] = nil
	}
	for _, e := range entries {
		includes := e.key == "include.path" || e.key == "includeif.path"
		for key := range order {
			if includes || key == e.key {
				order[key] = append(order[key], e.key+"="+e.value)
			}
		}
	}
	return order, ok
}

// fromHome returns the path of a file that ~/.gitconfig includes, from the home
// directory, which one with no folder is relative to.
func fromHome(included string) string {
	return path.Clean(strings.TrimPrefix(included, "~/"))
}

// tieLines writes the edit d chose under w's root.
func (c *Component) tieLines(w component.StateWriter, env *component.Env, d component.Decision) ([]component.Refusal, error) {
	t := c.ties[d.Target]
	refuse := func(why string) []component.Refusal {
		return []component.Refusal{{Item: d.Item, Why: why, Left: component.LeftFailed}}
	}
	if now, err := os.ReadFile(filepath.Join(env.Repo, t.source)); err != nil || !bytes.Equal(now, t.shown) {
		return refuse(t.source + " was edited since it was shown"), nil
	}
	write := func(rel, text string) error {
		return w.Edit(func(root string) ([]string, error) {
			return []string{rel}, os.WriteFile(filepath.Join(root, rel), []byte(text), 0o644)
		})
	}
	if m := t.moved; m != nil {
		if now, err := component.ReadText(filepath.Join(env.Repo, m.to)); err != nil || now != m.was {
			return refuse(m.to + " was edited since it was shown"), nil
		}
		ignored, err := gitIgnores(env.Repo, m.to)
		if err != nil {
			return nil, err
		}
		if ignored {
			return refuse("git ignores " + m.to + ", so it would never be committed"), nil
		}
		if err := write(m.to, m.now); err != nil {
			return nil, err
		}
		// The lines must not leave the one file while no machine gets the other.
		if _, status := chezmoi.SourcePath(filepath.Join(env.Home, m.companion.path)); status != 0 {
			_, err := w.Revert(m.to)
			return refuse("the state repo's .chezmoiignore leaves out ~/" + m.companion.path + ", so chezmoi would never write it"), err
		}
	}
	return nil, write(t.source, t.left)
}

// includedBefore returns a gitconfig's content with what includes l, unless it
// includes it already: before what includes local, its .local file, which
// overrides it, and at its end when nothing does.
func (l dotLocal) includedBefore(local dotLocal, content string) string {
	if l.includedIn(content) >= 0 {
		return content
	}
	at := local.includedIn(content)
	if at < 0 {
		return strings.TrimLeft(content+"\n\n"+l.loads(), "\n")
	}
	lines := strings.Split(content, "\n")
	for at > 0 && !sectionHeader.MatchString(lines[at]) {
		at--
	}
	return strings.Join(slices.Insert(lines, at, strings.Split(l.loads(), "\n")...), "\n")
}

// includedIn returns the index of the last line of a gitconfig's content that
// includes l, or -1.
func (l dotLocal) includedIn(content string) int {
	lines := strings.Split(content, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		key, value, _ := strings.Cut(strings.TrimSpace(lines[i]), "=")
		if strings.EqualFold(strings.TrimSpace(key), "path") && fromHome(strings.Trim(strings.TrimSpace(value), `"`)) == l.path {
			return i
		}
	}
	return -1
}
