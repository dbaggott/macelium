package dotfiles

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dbaggott/macelium/internal/chezmoi"
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/paths"
)

// move is lines of the state repo's version of a file that go to its companion
// for one OS (companionFor).
type move struct {
	// source and to are the sources of the file and of the companion, relative
	// to the checkout, and companion is that file.
	source, to string
	companion  dotLocal
	// shown is what source held when the last full Check read it, and numbers
	// the lines to move.
	shown   []byte
	numbers []int
}

// readMove returns the move of the lines for o alone in the state repo's version
// of rel, or false when they can't all be moved: only a plain source can lose
// lines, and only lines that mean the same in another file can move.
func readMove(env *component.Env, rel string, o OS) (move, bool) {
	companion := companionFor(rel, o)
	source, status := chezmoi.SourcePath(filepath.Join(env.Home, rel))
	if companion.path == "" || status != 0 || !inCheckout(env, source) || sourceKind(source) != plainFile {
		return move{}, false
	}
	to := source + companionSuffixes[o]
	if existing, status := chezmoi.SourcePath(filepath.Join(env.Home, companion.path)); status == 0 {
		to = existing
	}
	if !inCheckout(env, to) || paths.Exists(to) && sourceKind(to) != plainFile {
		return move{}, false
	}
	m := move{companion: companion}
	var err error
	if m.shown, err = os.ReadFile(source); err != nil {
		return move{}, false
	}
	lines := strings.Split(string(m.shown), "\n")
	for i, line := range lines {
		if !namesOnly(o, line) {
			continue
		}
		// Moving a section's header would take the rest of its section along.
		if !standsAlone(companion.syntax, lines, i+1) || companion.syntax == gitconfigSyntax && sectionHeader.MatchString(line) {
			return move{}, false
		}
		m.numbers = append(m.numbers, i+1)
	}
	m.source, _ = filepath.Rel(env.Repo, source)
	m.to, _ = filepath.Rel(env.Repo, to)
	return m, len(m.numbers) > 0
}

// moveLines writes the move d chose under w's root: the lines leave the shared
// file, which gains what loads the companion, and go to the companion's end.
func (c *Component) moveLines(w component.StateWriter, env *component.Env, d component.Decision) ([]component.Refusal, error) {
	m := c.moves[d.Target]
	refuse := func(why string) []component.Refusal {
		return []component.Refusal{{Item: d.Item, Why: why, Left: component.LeftFailed}}
	}
	if now, err := os.ReadFile(filepath.Join(env.Repo, m.source)); err != nil || !bytes.Equal(now, m.shown) {
		return refuse(m.source + " was edited since it was shown"), nil
	}
	ignored, err := gitIgnores(env.Repo, m.to)
	if err != nil {
		return nil, err
	}
	if ignored {
		return refuse("git ignores " + m.to + ", so it would never be committed"), nil
	}
	content := strings.TrimRight(string(m.shown), "\n")
	moved := splitLines(false, m.numbers, m.companion.syntax, content)
	err = w.Edit(func(root string) ([]string, error) {
		file := filepath.Join(root, m.to)
		text, err := component.ReadText(file)
		if err != nil {
			return nil, err
		}
		return []string{m.to}, os.WriteFile(file, []byte(strings.TrimRight(withLines(text, moved), "\n")+"\n"), 0o644)
	})
	if err != nil {
		return nil, err
	}
	// The lines must not leave the one file while no machine gets the other.
	if _, status := chezmoi.SourcePath(filepath.Join(env.Home, m.companion.path)); status != 0 {
		_, err := w.Revert(m.to)
		return refuse("the state repo's .chezmoiignore leaves out ~/" + m.companion.path + ", so chezmoi would never write it"), err
	}
	left := m.companion.loadedBefore(localOf(homePath(d.Item)), splitLines(true, m.numbers, m.companion.syntax, content))
	return nil, w.Edit(func(root string) ([]string, error) {
		return []string{m.source}, os.WriteFile(filepath.Join(root, m.source), []byte(left+"\n"), 0o644)
	})
}

// loadedBefore returns a dotfile's content with what loads l, unless it loads it
// already: before what loads its .local file, local, which overrides it, and at
// its end when nothing does.
func (l dotLocal) loadedBefore(local dotLocal, content string) string {
	if l.loadedIn(content) >= 0 {
		return content
	}
	add := strings.Split(l.loads(), "\n")
	at := local.loadedIn(content)
	if at < 0 {
		content = strings.TrimRight(content, "\n")
		if content == "" {
			return l.loads()
		}
		if l.syntax == gitconfigSyntax {
			add = slices.Insert(add, 0, "")
		}
		return content + "\n" + strings.Join(add, "\n")
	}
	lines := strings.Split(content, "\n")
	if l.syntax == gitconfigSyntax {
		for at > 0 && !sectionHeader.MatchString(lines[at]) {
			at--
		}
	} else {
		for at > 0 && inside(lines, at) {
			at--
		}
	}
	return strings.Join(slices.Insert(lines, at, add...), "\n")
}

// loadedIn returns the index of the last line of content that loads l, or -1.
func (l dotLocal) loadedIn(content string) int {
	lines := strings.Split(content, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		loads := loadsLocal(lines[i], l.path)
		if l.syntax == gitconfigSyntax {
			key, value, _ := strings.Cut(strings.TrimSpace(lines[i]), "=")
			loads = strings.EqualFold(strings.TrimSpace(key), "path") && path.Base(strings.Trim(strings.TrimSpace(value), `"`)) == path.Base(l.path)
		}
		if loads {
			return i
		}
	}
	return -1
}

// inside reports whether the line at i of a shell's file may be part of what an
// earlier line starts: it is indented, or follows a line that goes on, or that
// opens a block.
func inside(lines []string, i int) bool {
	before := strings.TrimSpace(lines[i-1])
	if strings.HasPrefix(lines[i], " ") || strings.HasPrefix(lines[i], "\t") || continues(shellSyntax, lines[i-1]) {
		return true
	}
	return slices.ContainsFunc([]string{"then", "else", "do", "{", "("}, func(opens string) bool {
		return before == opens || strings.HasSuffix(before, " "+opens) || strings.HasSuffix(before, ";"+opens) || strings.HasSuffix(before, ")"+opens)
	})
}
