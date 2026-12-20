package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type changedFile struct {
	path  string // slash-separated, relative to the repo
	lines map[int]bool
}

type flip struct {
	abs, path     string
	line          int
	before, after string // the comparison as written, and moved by one
	mutated       []byte // the whole file with the boundary moved
}

// changedGoLines reads `git diff -U0` from the merge base to the worktree, so
// line numbers match the files go test will read.
func changedGoLines(repo, base string) ([]changedFile, error) {
	mb, err := gitOut(repo, "merge-base", base, "HEAD")
	if err != nil {
		return nil, fmt.Errorf("finding the merge base of %s and HEAD: %w", base, err)
	}
	// Prefixes pinned: diff.mnemonicPrefix or diff.noprefix in the operator's
	// config would otherwise hide every header parseDiff looks for.
	diff, err := gitOut(repo, "-c", "core.quotePath=false", "diff", "-U0", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/", "--diff-filter=AMR", strings.TrimSpace(string(mb)), "--", "*.go")
	if err != nil {
		return nil, fmt.Errorf("diffing against the base: %w", err)
	}
	return parseDiff(string(diff)), nil
}

func parseDiff(diff string) []changedFile {
	var out []changedFile
	var cur *changedFile
	for _, l := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "+++ "):
			cur = nil
			p, ok := strings.CutPrefix(l, "+++ b/")
			if !ok || !probed(p) {
				continue
			}
			out = append(out, changedFile{path: p, lines: map[int]bool{}})
			cur = &out[len(out)-1]
		case cur != nil && strings.HasPrefix(l, "@@ "):
			start, count, ok := newRange(l)
			for i := 0; ok && i < count; i++ {
				cur.lines[start+i] = true
			}
		}
	}
	return out
}

// probed keeps the code a test exercises, not the tests: a flip in a test
// file only weakens that test.
func probed(p string) bool {
	if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.HasPrefix(p, `"`) {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "vendor" || seg == "testdata" {
			return false
		}
	}
	return true
}

// newRange reads the `+c[,d]` half of a hunk header; d defaults to 1.
func newRange(header string) (start, count int, ok bool) {
	fields := strings.Fields(header)
	if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
		return 0, 0, false
	}
	s, c, hasCount := strings.Cut(fields[2][1:], ",")
	start, err := strconv.Atoi(s)
	if err != nil {
		return 0, 0, false
	}
	count = 1
	if hasCount {
		if count, err = strconv.Atoi(c); err != nil {
			return 0, 0, false
		}
	}
	return start, count, true
}

var moved = map[token.Token]string{
	token.LSS: "<=", token.LEQ: "<",
	token.GTR: ">=", token.GEQ: ">",
}

func findFlips(abs, rel string, lines map[int]bool) ([]flip, error) {
	// A file this platform doesn't build — foo_windows.go on a Mac — would
	// pass every flip untested.
	if ok, err := build.Default.MatchFile(filepath.Dir(abs), filepath.Base(abs)); err != nil || !ok {
		return nil, errors.New("not built on this platform")
	}
	src, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, abs, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, errors.New("doesn't parse")
	}
	var out []flip
	ast.Inspect(file, func(n ast.Node) bool {
		be, ok := n.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		to, ok := moved[be.Op]
		// Unadjusted: a //line directive in generated code would remap the
		// line away from the one the diff numbered.
		op := fset.PositionFor(be.OpPos, false)
		if !ok || !lines[op.Line] {
			return true
		}
		from, end := op.Offset, op.Offset+len(be.Op.String())
		mutated := append(append(append([]byte(nil), src[:from]...), to...), src[end:]...)
		x, y := fset.Position(be.Pos()).Offset, fset.Position(be.End()).Offset
		out = append(out, flip{
			abs: abs, path: rel, line: op.Line,
			before:  oneLine(string(src[x:y])),
			after:   oneLine(string(mutated[x : y+len(to)-len(be.Op.String())])),
			mutated: mutated,
		})
		return true
	})
	return out, nil
}

func writeOverlay(scratch string, i int, fl flip) (string, error) {
	copyPath := filepath.Join(scratch, fmt.Sprintf("flip%d.go", i))
	if err := os.WriteFile(copyPath, fl.mutated, 0o600); err != nil {
		return "", err
	}
	b, err := json.Marshal(map[string]map[string]string{"Replace": {fl.abs: copyPath}})
	if err != nil {
		return "", err
	}
	overlay := filepath.Join(scratch, fmt.Sprintf("flip%d.json", i))
	return overlay, os.WriteFile(overlay, b, 0o600)
}

func gitOut(repo string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, err
	}
	return out, nil
}
