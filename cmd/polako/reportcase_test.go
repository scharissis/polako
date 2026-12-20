package main

// The reports that aren't narration — stats, tidy, unpark, update — follow
// the same sentence-case rule TestNarrationIsInSentenceCase holds a shift
// to: section titles, row labels, column headers and the lines they print
// start with a capital, gh, git, polako, a flag or a path aside. This reads
// the literals those files hand to printPairs and printTable, to fmt.Fprint*,
// and the [2]string and header tables they build, so a new line follows.
// -json is out of scope: its keys and values are an interface, not prose.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestReportsAreInSentenceCase(t *testing.T) {
	t.Parallel()
	var files []string
	for _, pattern := range []string{"stats*.go", "tidy.go", "unpark*.go", "update*.go"} {
		m, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		// statsjson.go is -json; statsresolve.go builds GraphQL, not prose.
		if strings.HasSuffix(name, "_test.go") || name == "statsjson.go" || name == "statsresolve.go" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		check := func(lit *ast.BasicLit) {
			if lit == nil {
				return
			}
			checked++
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatalf("%s: %v", fset.Position(lit.Pos()), err)
			}
			if !inSentenceCase(strings.TrimLeft(text, " \n(")) {
				t.Errorf("%s: %q starts in lowercase — start it with a capital letter, as every "+
					"other report line does (gh, git, polako, a flag or a path are the exceptions)",
					fset.Position(lit.Pos()), text)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			for _, lit := range reportLiterals(n) {
				check(lit)
			}
			return true
		})
	}
	// A renamed printer would leave this passing on nothing at all.
	if checked < 100 {
		t.Errorf("checked %d report literals, want the 100 and more these files have — has a printer been renamed?", checked)
	}
}

// reportLiterals returns the string literals in n that a report prints as a
// line's start: a title, a row label, a header cell, a format.
func reportLiterals(n ast.Node) []*ast.BasicLit {
	switch n := n.(type) {
	case *ast.CallExpr:
		return callLiterals(n)
	case *ast.CompositeLit:
		return compositeLiterals(n)
	case *ast.ValueSpec:
		// issueHeader, runHeader: header rows built once, outside the call.
		var out []*ast.BasicLit
		for i, id := range n.Names {
			if strings.HasSuffix(id.Name, "Header") && i < len(n.Values) {
				if c, ok := n.Values[i].(*ast.CompositeLit); ok {
					out = append(out, eachLiteral(c.Elts)...)
				}
			}
		}
		return out
	}
	return nil
}

func callLiterals(call *ast.CallExpr) []*ast.BasicLit {
	var name string
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		name = fun.Name
	case *ast.SelectorExpr:
		name = fun.Sel.Name
	}
	arg := func(i int) ast.Expr {
		if i < len(call.Args) {
			return call.Args[i]
		}
		return nil
	}
	switch name {
	case "printPairs", "printPairsWith":
		return []*ast.BasicLit{leftLiteral(arg(2))}
	case "printTable", "printTableWith":
		out := []*ast.BasicLit{leftLiteral(arg(2))}
		if c, ok := arg(3).(*ast.CompositeLit); ok {
			out = append(out, eachLiteral(c.Elts)...)
		}
		return out
	case "htmlTableOf":
		return []*ast.BasicLit{leftLiteral(arg(0)), leftLiteral(arg(4))}
	case "Fprintf", "Fprintln", "Fprint":
		return []*ast.BasicLit{leftLiteral(arg(1))}
	case "confirmDefault":
		return []*ast.BasicLit{leftLiteral(arg(0))}
	}
	return nil
}

// compositeLiterals reads the label half of a [2]string pair and the first
// field of an htmlCard or htmlSection, wherever they're built.
func compositeLiterals(c *ast.CompositeLit) []*ast.BasicLit {
	if len(c.Elts) == 0 {
		return nil
	}
	switch typ := c.Type.(type) {
	case *ast.ArrayType:
		if l, ok := typ.Len.(*ast.BasicLit); ok && l.Value == "2" {
			return []*ast.BasicLit{leftLiteral(c.Elts[0])}
		}
		// The elements of a [][2]string written without their type.
		if inner, ok := typ.Elt.(*ast.ArrayType); ok {
			if l, ok := inner.Len.(*ast.BasicLit); ok && l.Value == "2" {
				var out []*ast.BasicLit
				for _, e := range c.Elts {
					if pair, ok := e.(*ast.CompositeLit); ok && pair.Type == nil && len(pair.Elts) > 0 {
						out = append(out, leftLiteral(pair.Elts[0]))
					}
				}
				return out
			}
		}
	case *ast.Ident:
		if typ.Name == "htmlCard" || typ.Name == "htmlSection" {
			return []*ast.BasicLit{leftLiteral(c.Elts[0])}
		}
	}
	return nil
}

func eachLiteral(exprs []ast.Expr) []*ast.BasicLit {
	out := make([]*ast.BasicLit, 0, len(exprs))
	for _, e := range exprs {
		out = append(out, leftLiteral(e))
	}
	return out
}

// leftLiteral is e when it is a string literal, or the leftmost piece of a
// "+" chain or the format of a fmt.Sprintf; nil for anything else.
func leftLiteral(e ast.Expr) *ast.BasicLit {
	for {
		switch x := e.(type) {
		case *ast.BinaryExpr:
			e = x.X
			continue
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(x.Args) > 0 {
				e = x.Args[0]
				continue
			}
		case *ast.BasicLit:
			if x.Kind == token.STRING {
				return x
			}
		}
		return nil
	}
}
