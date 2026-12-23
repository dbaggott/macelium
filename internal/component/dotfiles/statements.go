package dotfiles

import (
	"slices"
	"strings"

	shell "mvdan.cc/sh/v3/syntax"
)

// script is a shell's file as its parser reads it.
type script struct {
	text string
	file *shell.File
}

// readScript returns the shell's file text, or false when it can't be read, as
// with some of zsh's own syntax.
func readScript(text string) (script, bool) {
	for _, lang := range []shell.LangVariant{shell.LangZsh, shell.LangBash} {
		file, err := shell.NewParser(shell.Variant(lang), shell.KeepComments(true)).Parse(strings.NewReader(text), "")
		if err == nil {
			return script{text, file}, true
		}
	}
	return script{}, false
}

// source returns node's own text.
func (s script) source(node shell.Node) string {
	return s.text[node.Pos().Offset():node.End().Offset()]
}

// end returns where a statement ends, its heredocs included.
func end(stmt *shell.Stmt) shell.Pos {
	last := stmt.End()
	shell.Walk(stmt, func(node shell.Node) bool {
		if node != nil && node.End().After(last) {
			last = node.End()
		}
		return true
	})
	return last
}

// runsOn returns the text with spaces in place of what does nothing on o's
// machines or is known to run on no others: its comments, and what is under a
// check that the OS is o.
func (s script) runsOn(o OS) string {
	text := []byte(s.text)
	blank := func(from, to uint) {
		for i := from; i < to; i++ {
			if text[i] != '\n' {
				text[i] = ' '
			}
		}
	}
	under := func(stmts []*shell.Stmt) {
		for _, stmt := range stmts {
			blank(stmt.Pos().Offset(), end(stmt).Offset())
		}
	}
	shell.Walk(s.file, func(node shell.Node) bool {
		switch node := node.(type) {
		case *shell.Comment:
			blank(node.Pos().Offset(), node.End().Offset())
		case *shell.IfClause:
			if len(node.Cond) == 1 && s.checks(node.Cond[0], o) {
				under(node.Then)
			}
		case *shell.BinaryCmd:
			if node.Op == shell.AndStmt && s.startsWithCheck(node.X, o) {
				under([]*shell.Stmt{node.Y})
			}
		case *shell.CaseClause:
			for i, item := range node.Items {
				reached := i > 0 && node.Items[i-1].Op != shell.Break
				named := func(pattern *shell.Word) bool { return namesOS(s.source(node.Word), s.source(pattern), o) }
				if !reached && !slices.ContainsFunc(item.Patterns, func(p *shell.Word) bool { return !named(p) }) {
					under(item.Stmts)
				}
			}
		}
		return true
	})
	return string(text)
}

// startsWithCheck reports whether stmt is a check that the OS is o, or
// statements joined by && of which the first is.
func (s script) startsWithCheck(stmt *shell.Stmt, o OS) bool {
	if and, ok := stmt.Cmd.(*shell.BinaryCmd); ok && and.Op == shell.AndStmt && !stmt.Negated {
		return s.startsWithCheck(and.X, o)
	}
	return s.checks(stmt, o)
}

// checks reports whether stmt is one test that the OS is o.
func (s script) checks(stmt *shell.Stmt, o OS) bool {
	if stmt.Negated || stmt.Background || len(stmt.Redirs) > 0 {
		return false
	}
	switch cmd := stmt.Cmd.(type) {
	case *shell.TestClause:
		test, ok := cmd.X.(*shell.BinaryTest)
		return ok && (test.Op == shell.TsMatch || test.Op == shell.TsMatchShort) && namesOS(s.source(test.X), s.source(test.Y), o)
	case *shell.CallExpr:
		var words []string
		for _, word := range cmd.Args {
			words = append(words, s.source(word))
		}
		if len(words) == 5 && words[0] == "[" && words[4] == "]" {
			words = append([]string{"test"}, words[1:4]...)
		}
		return len(cmd.Assigns) == 0 && len(words) == 4 && words[0] == "test" && (words[2] == "=" || words[2] == "==") && namesOS(words[1], words[3], o)
	}
	return false
}

// osNames begin what uname prints, and what a shell has in $OSTYPE, on each OS.
var osNames = map[OS]struct{ uname, ostype string }{
	MacOS: {"Darwin", "darwin"},
	Linux: {"Linux", "linux"},
}

// namesOS reports whether word, as written, is the name of the OS, and pattern
// can only match o's.
func namesOS(word, pattern string, o OS) bool {
	pattern = strings.NewReplacer(`"`, "", "'", "").Replace(pattern)
	if strings.ContainsAny(pattern, "|(") {
		return false
	}
	switch strings.Trim(word, `"`) {
	case "$(uname)", "$(uname -s)", "`uname`", "`uname -s`":
		return strings.HasPrefix(pattern, osNames[o].uname)
	case "$OSTYPE", "${OSTYPE}":
		return strings.HasPrefix(pattern, osNames[o].ostype)
	}
	return false
}

// ownCommands are the shell's own commands that no alias made just before
// changes the meaning of.
var ownCommands = []string{"eval", "source", ".", "[", "alias"}

// wrap returns the text with the lines numbered in a check that the OS is o,
// each run of adjacent ones in a block of its own, or false when one of them is
// not made of whole statements alone, or does something for the other OS too.
func (s script) wrap(numbers []int, o OS) (string, bool) {
	lines := strings.Split(s.text, "\n")
	whole, starts := map[int]bool{}, map[int]bool{}
	for _, stmt := range s.file.Stmts {
		first, last := int(stmt.Pos().Line()), int(end(stmt).Line())
		if hasHeredoc(stmt) {
			// The parser gives an empty one no place, and it has a line at least.
			last = max(last, first+1)
		}
		for n := first; n <= last; n++ {
			was, seen := whole[n]
			whole[n] = first == last && !hasAlternatives(stmt) && (was || !seen)
		}
		starts[first] = starts[first] || runsCommand(stmt)
		starts[first+1] = starts[first+1] || aliasesAnywhere(stmt)
	}
	named := linesNaming(notOS(o), s.runsOn(o))
	var out []string
	for i, line := range lines {
		n := i + 1
		if !slices.Contains(numbers, n) {
			out = append(out, line)
			continue
		}
		if !whole[n] || slices.Contains(named, n) {
			return "", false
		}
		// A shell reads a whole block before running any of it, so an alias made
		// in one can't be used in it.
		if !slices.Contains(numbers, n-1) || starts[n] {
			out = append(out, `if [ "$(uname)" = `+osNames[o].uname+" ]; then")
		}
		out = append(out, "  "+line)
		if !slices.Contains(numbers, n+1) || starts[n+1] {
			out = append(out, "fi")
		}
	}
	return strings.Join(out, "\n"), true
}

// runsCommand reports whether stmt runs or defines a command, in a
// substitution too, that is not one of ownCommands, an export or a [[ test.
func runsCommand(stmt *shell.Stmt) bool {
	found := false
	shell.Walk(stmt, func(node shell.Node) bool {
		switch node := node.(type) {
		case *shell.CallExpr:
			found = found || len(node.Args) > 0 && !slices.Contains(ownCommands, node.Args[0].Lit())
		case *shell.DeclClause:
			found = found || node.Variant.Value != "export"
		case *shell.FuncDecl, *shell.LetClause:
			found = true
		}
		return true
	})
	return found
}

// hasAlternatives reports whether stmt picks between things to do, or does one
// for each of several values, any of which can be for another OS.
func hasAlternatives(stmt *shell.Stmt) bool {
	found := false
	shell.Walk(stmt, func(node shell.Node) bool {
		switch node := node.(type) {
		case *shell.IfClause:
			found = found || node.Else != nil
		case *shell.BinaryCmd:
			found = found || node.Op == shell.OrStmt
		case *shell.BinaryTest:
			found = found || node.Op == shell.OrTest
		case *shell.CaseClause, *shell.ForClause, *shell.WhileClause:
			found = true
		}
		return true
	})
	return found
}

// hasHeredoc reports whether stmt has a heredoc.
func hasHeredoc(stmt *shell.Stmt) bool {
	found := false
	shell.Walk(stmt, func(node shell.Node) bool {
		if r, ok := node.(*shell.Redirect); ok {
			found = found || r.Op == shell.Hdoc || r.Op == shell.DashHdoc
		}
		return true
	})
	return found
}

// aliasesAnywhere reports whether stmt runs alias with an option, as zsh's -g,
// which makes one that is used wherever it is written, not only as a command.
func aliasesAnywhere(stmt *shell.Stmt) bool {
	found := false
	shell.Walk(stmt, func(node shell.Node) bool {
		if call, ok := node.(*shell.CallExpr); ok && len(call.Args) > 1 && call.Args[0].Lit() == "alias" {
			found = found || strings.HasPrefix(call.Args[1].Lit(), "-")
		}
		return true
	})
	return found
}

// runsOn returns what of the file rel's text does something and is not known to
// be for o alone, line for line: all of it for a file that is neither a shell's
// startup file nor a gitconfig, whose syntax isn't known.
func runsOn(o OS, rel, text string) string {
	local := localOf(rel)
	if local.path == "" {
		return text
	}
	if local.syntax == shellSyntax {
		if s, ok := readScript(text); ok {
			return s.runsOn(o)
		}
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if local.syntax == gitconfigSyntax {
			lines[i] = withoutGitComment(line)
		} else if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// withoutGitComment returns a gitconfig's line without the comment that ends it.
func withoutGitComment(line string) string {
	quoted := false
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '"':
			quoted = !quoted
		case '#', ';':
			if !quoted {
				return line[:i]
			}
		}
	}
	return line
}
