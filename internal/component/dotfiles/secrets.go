package dotfiles

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/staterepo"
)

// What looks like a secret in a dotfile is what gitleaks finds, and what
// secretLines does, which gitleaks can miss: a password, a URL with a login,
// and the Authorization header git sends.

var (
	passwordName  = regexp.MustCompile(`(?:^|[^[:alnum:]_$])[[:alnum:]_]*PASSWORD[[:alnum:]_]*[ \t]*=[ \t]*`)
	urlLogin      = regexp.MustCompile(`://[^/@:[:space:]]*:([^/@[:space:]]+)@`)
	authorization = regexp.MustCompile(`(?i)(?:^|[^[:alnum:]_])extraheader[ \t]*=[ \t]*["']?authorization:[ \t]*(?:[[:alnum:]_-]+[ \t]+)?`)
	variable      = regexp.MustCompile("^(\\$[[:alnum:]_]+|\\$\\{[[:alnum:]_]+(:?-)?\\}|`[^`]*`)")
	sectionHeader = regexp.MustCompile(`^[[:space:]]*\[`)
)

// secretLines returns the numbers of the lines that assign a name with
// PASSWORD in it, hold a URL with a login, or set git's extraHeader to an
// Authorization. A value read from a variable or a command is no secret.
func secretLines(content string) []int {
	var numbers []int
	for i, line := range strings.Split(content, "\n") {
		if assignsPassword(line) || hasLogin(line) || authorizes(line) {
			numbers = append(numbers, i+1)
		}
	}
	return numbers
}

func assignsPassword(line string) bool {
	for _, at := range passwordName.FindAllStringIndex(line, -1) {
		value := line[at[1]:]
		// A second = makes it a comparison.
		if !strings.HasPrefix(value, "=") && !empty(value) && !isReference(value) {
			return true
		}
	}
	return false
}

func hasLogin(line string) bool {
	for _, login := range urlLogin.FindAllStringSubmatch(line, -1) {
		if !isReference(login[1]) {
			return true
		}
	}
	return false
}

func authorizes(line string) bool {
	at := authorization.FindStringIndex(line)
	return at != nil && !empty(line[at[1]:]) && !isReference(line[at[1]:])
}

// empty reports whether the value text starts with is the empty string.
func empty(text string) bool {
	for _, quotes := range []string{`""`, `''`} {
		if rest, ok := strings.CutPrefix(text, quotes); ok {
			return endsValue(rest)
		}
	}
	return endsValue(text) && !strings.HasPrefix(text, `"`) && !strings.HasPrefix(text, "'")
}

// endsValue reports whether a value ends where text starts.
func endsValue(text string) bool {
	return text == "" || strings.ContainsRune(" \t;&|)'\"", rune(text[0]))
}

// isReference reports whether the value text starts with is only a variable
// or a command substitution.
func isReference(text string) bool {
	text, quoted := strings.CutPrefix(text, `"`)
	end := len(variable.FindString(text))
	if strings.HasPrefix(text, "$(") {
		depth := 0
		for i, r := range text {
			if r == '(' {
				depth++
			} else if r == ')' {
				if depth--; depth == 0 {
					end = i + 1
					break
				}
			}
		}
	}
	if end == 0 {
		return false
	}
	text = text[end:]
	if quoted {
		rest, closed := strings.CutPrefix(text, `"`)
		return closed && endsValue(rest)
	}
	return endsValue(text)
}

// findSecrets returns the numbers of the lines that look like secrets, those
// that can be moved to another file apart from those that can't, such as a key
// that spans lines. When gitleaks fails, it returns why, with what secretLines
// found.
func findSecrets(s syntax, content string) (movable, fixed []int, err error) {
	found, err := staterepo.ScanText(content)
	// Each suspect line, and whether a finding that spans lines covers it.
	suspect := map[int]bool{}
	for _, n := range secretLines(content) {
		suspect[n] = false
	}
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
	return movable, fixed, err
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
	return s == gitconfigSyntax || (shellStatement.MatchString(line) && closed(line))
}

// continues reports whether the line after this one in a file in syntax s
// goes on with it.
func continues(s syntax, line string) bool {
	if strings.HasSuffix(line, `\`) {
		return true
	}
	line = strings.TrimRight(line, " \t")
	return s == shellSyntax && (strings.HasSuffix(line, "|") || strings.HasSuffix(line, "&&"))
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
