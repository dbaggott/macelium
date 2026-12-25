package dotfiles

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/run"
	"github.com/dbaggott/macelium/internal/secrets"
)

var sectionHeader = regexp.MustCompile(`^[[:space:]]*\[`)

// findSecrets returns the numbers of the lines of content, the file at rel's
// from the home folder, that look like secrets, those
// that can be moved to another file apart from those that can't, such as a key
// that spans lines.
func findSecrets(s syntax, rel, content string) (movable, fixed []int, err error) {
	found, err := secrets.InFile(rel, content)
	if err != nil {
		return nil, nil, err
	}
	// Each suspect line, and whether a finding that spans lines covers it.
	suspect := map[int]bool{}
	for _, f := range found {
		for n := f.First; n <= f.Last; n++ {
			suspect[n] = suspect[n] || f.Last > f.First
		}
	}
	lines := strings.Split(content, "\n")
	for _, n := range slices.Sorted(maps.Keys(suspect)) {
		switch {
		case n < 1 || n > len(lines):
		case !suspect[n] && standsAlone(s, lines, n):
			movable = append(movable, n)
		default:
			fixed = append(fixed, n)
		}
	}
	return movable, fixed, nil
}

// scanEdit scans what sharing it, an item edited on this Mac whose source is
// a plain file in the checkout, adds to the state repo: the lines its target
// adds over its source, as the scan before committing would find them. A
// target deleted here adds nothing, and one whose source is outside the
// checkout is never shared.
func (c *Component) scanEdit(env *component.Env, it *component.Item) {
	if !adoptable(it.Target) || !inCheckout(env, it.Source) {
		return
	}
	target := filePath(it.Target)
	it.Scan = component.ScanFailed
	rel, err := sourcePath(env, *it)
	if err != nil {
		return
	}
	found, err := secrets.Edit(env.Repo, rel, it.Source, target)
	if err != nil {
		return
	}
	live, err := os.ReadFile(target)
	if err != nil {
		return
	}
	it.Scan = component.Scanned
	if numbers := lineNumbers(found); len(numbers) > 0 {
		it.Secrets, c.edits[it.Target] = shortened(strings.TrimRight(string(live), "\n"), numbers), numbers
	}
}

// lineNumbers returns the numbers of the lines findings cover, in order.
func lineNumbers(found []secrets.Finding) []int {
	var numbers []int
	for _, f := range found {
		for n := f.First; n <= f.Last; n++ {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	return slices.Compact(numbers)
}

// A line that stands on its own in a shell's file, when it closes what it opens and
// nothing continues it: an unindented assignment, export or alias, or a
// comment. An indented one may be all a function or an if holds.
var shellStatement = regexp.MustCompile(`^(export[ \t]+|alias[ \t]+)?[[:alnum:]_.-]+=|^[ \t]*#`)

// standsAlone reports whether line n of a file in syntax s can be moved
// to another file without breaking either.
func standsAlone(s syntax, lines []string, n int) bool {
	line := lines[n-1]
	if continues(s, line) || (n > 1 && continues(s, lines[n-2])) {
		return false
	}
	if s == gitconfigSyntax {
		return true
	}
	return shellStatement.MatchString(line) && closed(line) &&
		!leavesOpen(s, lines[:n-1]) && !leavesOpen(s, lines[:n])
}

// leavesOpen reports whether the lines that begin a file in a shell's syntax
// end inside a block, a heredoc or anything else that later lines close, or
// can't be read by that shell, which runs none of them.
func leavesOpen(s syntax, lines []string) bool {
	shell := []string{"bash", "-O", "extglob", "-n"}
	if s == zshSyntax {
		shell = []string{"zsh", "-fn"}
	}
	reads := func(text string) bool {
		_, status := run.Capture(strings.NewReader(text), shell[0], shell[1:]...)
		return status == 0
	}
	var text string
	for _, line := range lines {
		text += line + "\n"
	}
	// A shell accepts a heredoc that nothing ends, and only in one is a lone )
	// no error.
	return !reads(text) || reads(text+")")
}

// continues reports whether the line after this one in a file in syntax s
// goes on with it.
func continues(s syntax, line string) bool {
	if strings.HasSuffix(line, `\`) {
		return true
	}
	line = strings.TrimRight(line, " \t")
	return s != gitconfigSyntax && (strings.HasSuffix(line, "|") || strings.HasSuffix(line, "&&"))
}

// closed reports whether a shell line closes every quote, substitution,
// array and block it opens, and starts no heredoc. It counts characters
// without parsing them, so it also refuses a line with a quoted "(".
func closed(line string) bool {
	for _, quote := range []string{`"`, "'", "`"} {
		if strings.Count(line, quote)%2 != 0 {
			return false
		}
	}
	return strings.Count(line, "(") == strings.Count(line, ")") &&
		strings.Count(line, "{") == strings.Count(line, "}") && !strings.Contains(line, "<<")
}

// splitLines returns the content without the lines numbered, or those lines
// alone. In a gitconfig, a moved line comes with its section's header, and
// a moved header takes its whole section with it.
func splitLines(kept bool, numbers []int, s syntax, content string) string {
	gitconfig := s == gitconfigSyntax
	move := map[int]bool{}
	for _, n := range numbers {
		move[n] = true
	}
	var out []string
	header, shown, whole := "", false, false
	for i, line := range strings.Split(content, "\n") {
		n := i + 1
		isHeader := gitconfig && sectionHeader.MatchString(line)
		if isHeader {
			header, shown, whole = line, false, move[n]
		}
		moving := move[n] || (gitconfig && whole)
		if kept {
			if !moving {
				out = append(out, line)
			}
			continue
		}
		if !moving {
			continue
		}
		if gitconfig && !isHeader && header != "" && !shown {
			out = append(out, header)
		}
		out = append(out, line)
		shown = true
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

// What comes before the value in a line that assigns one, or opens a
// gitconfig's section for a URL.
var beforeValue = regexp.MustCompile(`^(#[ \t]*)?((export|alias|typeset|declare|readonly)[ \t]+(-[[:alpha:]]+[ \t]+)*)?[[:alnum:]_.-]+[ \t]*=|^\[url "[a-z+]+://`)

// shorten returns a line that looks like a secret up to its value, or its
// first few characters when that can't be told.
func shorten(line string) string {
	line = strings.TrimSpace(line)
	if before := beforeValue.FindString(line); before != "" {
		return before + "…"
	}
	const most = 12
	if utf8.RuneCountInString(line) > most {
		line = string([]rune(line)[:most])
	}
	return line + "…"
}

// shortened returns the lines of content numbered, each up to its value, or
// only their numbers when content is not text.
func shortened(content string, numbers []int) []string {
	lines := strings.Split(content, "\n")
	out := make([]string, len(numbers))
	for i, n := range numbers {
		out[i] = shorten(lines[n-1])
		if !isText(content) {
			out[i] = fmt.Sprintf("line %d", n)
		}
	}
	return out
}
