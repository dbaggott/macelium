package dotfiles

import (
	"regexp"
	"strings"

	shell "mvdan.cc/sh/v3/syntax"
)

// statement is a top-level statement of a shell's file, by the numbers of its
// first and last lines, its heredocs included.
type statement struct{ first, last int }

type statements []statement

// readStatements returns the statements of a shell's file, or false when it
// can't be read, as with some of zsh's own syntax.
func readStatements(lines []string) (statements, bool) {
	for _, lang := range []shell.LangVariant{shell.LangZsh, shell.LangBash} {
		file, err := shell.NewParser(shell.Variant(lang)).Parse(strings.NewReader(strings.Join(lines, "\n")), "")
		if err != nil {
			continue
		}
		var out statements
		for _, stmt := range file.Stmts {
			s := statement{int(stmt.Pos().Line()), int(stmt.End().Line())}
			shell.Walk(stmt, func(node shell.Node) bool {
				if node != nil {
					s.last = max(s.last, int(node.End().Line()))
				}
				return true
			})
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// at returns the statement that line n is in, or false for one in none, as a
// comment between statements is.
func (s statements) at(n int) (statement, bool) {
	for _, st := range s {
		if st.first <= n && n <= st.last {
			return st, true
		}
	}
	return statement{}, false
}

var evalStatement = regexp.MustCompile(`^eval[ \t]`)

// movable reports whether line n of the file can go to another file without
// breaking either: it is a comment, or an assignment, export, alias or eval,
// and no statement it is in has another line.
func (s statements) movable(lines []string, n int) bool {
	for _, st := range s {
		if st.first <= n && n <= st.last && st.first != st.last {
			return false
		}
	}
	return shellStatement.MatchString(lines[n-1]) || evalStatement.MatchString(lines[n-1])
}
