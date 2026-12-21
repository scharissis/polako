package main

// The canary asks gh for exactly the --json fields polako's own source asks
// for, read off that source here rather than kept as a second list beside it.
// A list kept by hand would miss the next field someone adds.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ghJSONNouns and ghJSONVerbs are the gh commands the canary runs. Any other
// issue, pr or repo command passing --json is a problem the scan reports, so
// the canary can't quietly skip it.
var (
	ghJSONNouns = []string{"issue", "pr", "repo"}
	ghJSONVerbs = []string{"list", "view"}
)

// polakoJSONFields reads every `"--json", <fields>` in dir's non-test Go
// source and returns the fields by command ("issue list", "pr view", ...),
// sorted. A field list it can't work out is a problem, named by position:
// the fix is a literal, a const, or a local built from those.
func polakoJSONFields(dir string) (map[string][]string, []string, error) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, f)
	}
	s := fieldScan{fset: fset, consts: map[string]ast.Expr{}, found: map[string]map[string]bool{}}
	for _, f := range files {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, spec := range g.Specs {
					vs := spec.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if i < len(vs.Values) {
							s.consts[n.Name] = vs.Values[i]
						}
					}
				}
			}
		}
	}
	for _, f := range files {
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Body != nil {
				s.scanFunc(fn)
			}
		}
	}
	out := map[string][]string{}
	for cmd, set := range s.found {
		for f := range set {
			out[cmd] = append(out[cmd], f)
		}
		slices.Sort(out[cmd])
	}
	return out, s.problems, nil
}

type fieldScan struct {
	fset     *token.FileSet
	consts   map[string]ast.Expr
	found    map[string]map[string]bool
	problems []string
}

// funcScope is what one function's locals can resolve to: every value
// assigned to each, and for a closure's parameter, every argument the
// closure is called with.
type funcScope struct {
	assigns map[string][]ast.Expr
	params  map[string][]ast.Expr
}

func (s *fieldScan) scanFunc(fn *ast.FuncDecl) {
	sc := funcScope{assigns: map[string][]ast.Expr{}, params: map[string][]ast.Expr{}}
	closures := map[string]*ast.FuncLit{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != len(as.Rhs) {
			return true
		}
		for i, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); ok {
				sc.assigns[id.Name] = append(sc.assigns[id.Name], as.Rhs[i])
				if lit, ok := as.Rhs[i].(*ast.FuncLit); ok {
					closures[id.Name] = lit
				}
			}
		}
		return true
	})
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok || closures[id.Name] == nil {
			return true
		}
		i := 0
		for _, p := range closures[id.Name].Type.Params.List {
			for _, name := range p.Names {
				if i < len(call.Args) {
					sc.params[name.Name] = append(sc.params[name.Name], call.Args[i])
				}
				i++
			}
		}
		return true
	})
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			s.scanArgs(x.Args, sc)
		case *ast.CompositeLit:
			s.scanArgs(x.Elts, sc)
		}
		return true
	})
}

// scanArgs looks for "--json" in one argument list, and the command it
// belongs to in the string literals before it.
func (s *fieldScan) scanArgs(args []ast.Expr, sc funcScope) {
	var words []string
	for i, a := range args {
		lit, ok := a.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			continue
		}
		v, _ := strconv.Unquote(lit.Value)
		if v != "--json" {
			words = append(words, v)
			continue
		}
		if len(words) == 0 || !slices.Contains(ghJSONNouns, words[0]) {
			return // claude's own --json, or no gh command here
		}
		at := s.fset.Position(a.Pos())
		pos := fmt.Sprintf("%s:%d", filepath.Base(at.Filename), at.Line)
		if len(words) < 2 || !slices.Contains(ghJSONVerbs, words[1]) {
			s.problems = append(s.problems, fmt.Sprintf("%s: gh %s --json is a command the canary doesn't run", pos, strings.Join(words, " ")))
			return
		}
		if i+1 >= len(args) {
			s.problems = append(s.problems, pos+": --json with no fields after it")
			return
		}
		fields, ok := s.eval(args[i+1], sc, 0)
		if !ok {
			s.problems = append(s.problems, pos+": can't work out the --json fields")
			return
		}
		cmd := words[0] + " " + words[1]
		if s.found[cmd] == nil {
			s.found[cmd] = map[string]bool{}
		}
		for _, f := range fields {
			s.found[cmd][f] = true
		}
		return
	}
}

// eval is every field an expression can hold: a literal's, a const's, a
// concatenation's, a TrimSuffix's input, a local's across all its
// assignments (+= included), or a closure parameter's across all its calls.
func (s *fieldScan) eval(e ast.Expr, sc funcScope, depth int) ([]string, bool) {
	if depth > 10 {
		return nil, false
	}
	switch x := e.(type) {
	case *ast.BasicLit:
		v, err := strconv.Unquote(x.Value)
		if err != nil {
			return nil, false
		}
		var out []string
		for _, f := range strings.Split(v, ",") {
			if f = strings.TrimSpace(f); f != "" {
				out = append(out, f)
			}
		}
		return out, true
	case *ast.BinaryExpr:
		l, ok1 := s.eval(x.X, sc, depth+1)
		r, ok2 := s.eval(x.Y, sc, depth+1)
		return append(l, r...), ok1 && ok2 && x.Op == token.ADD
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "TrimSuffix" && len(x.Args) == 2 {
			return s.eval(x.Args[0], sc, depth+1)
		}
	case *ast.Ident:
		if c, ok := s.consts[x.Name]; ok {
			return s.eval(c, sc, depth+1)
		}
		values := append(sc.assigns[x.Name], sc.params[x.Name]...)
		if len(values) == 0 {
			return nil, false
		}
		var out []string
		for _, v := range values {
			f, ok := s.eval(v, sc, depth+1)
			if !ok {
				return nil, false
			}
			out = append(out, f...)
		}
		return out, true
	}
	return nil, false
}
