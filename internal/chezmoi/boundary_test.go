package chezmoi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// strays returns, as file:line, each place in the Go under root that names
// chezmoi as a command outside internal/chezmoi, or the state subcommand
// inside it. A command is named by a string literal: an argument to a call,
// an element of a list, or the value of a constant or variable. A path
// filepath.Join builds is not a command. Test files and testdata may run
// chezmoi, and are skipped.
func strays(t *testing.T, root string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		banned := "chezmoi"
		if rel == filepath.Join("internal", "chezmoi") {
			banned = "state"
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, lit := range commandLiterals(file) {
			if s, err := strconv.Unquote(lit.Value); err == nil && s == banned {
				pos := fset.Position(lit.Pos())
				found = append(found, pos.Filename+":"+strconv.Itoa(pos.Line)+": "+banned)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// commandLiterals returns the string literals in file that can name a
// command: call arguments but filepath.Join's, unkeyed list elements, and
// the values of constants and variables.
func commandLiterals(file *ast.File) []*ast.BasicLit {
	var lits []*ast.BasicLit
	add := func(exprs []ast.Expr) {
		for _, e := range exprs {
			if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				lits = append(lits, lit)
			}
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "Join" {
				add(n.Args)
			}
		case *ast.CompositeLit:
			add(n.Elts)
		case *ast.ValueSpec:
			add(n.Values)
		}
		return true
	})
	return lits
}

func TestOnlyThisPackageRunsChezmoi(t *testing.T) {
	if found := strays(t, filepath.Join("..", "..")); len(found) > 0 {
		t.Errorf("chezmoi runs outside internal/chezmoi, or chezmoi state runs:\n%s", strings.Join(found, "\n"))
	}
}

func TestStraysFindsPlantedCalls(t *testing.T) {
	found := strays(t, filepath.Join("testdata", "planted"))
	want := []string{
		"testdata/planted/internal/app/app.go:8: chezmoi",
		"testdata/planted/internal/app/app.go:11: chezmoi",
		"testdata/planted/internal/app/app.go:12: chezmoi",
		"testdata/planted/internal/chezmoi/chezmoi.go:6: state",
	}
	if !slices.Equal(found, want) {
		t.Errorf("strays found:\n%s\nwant:\n%s", strings.Join(found, "\n"), strings.Join(want, "\n"))
	}
}
