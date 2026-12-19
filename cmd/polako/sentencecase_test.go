package main

// Every line polako narrates is in sentence case: it starts with a capital
// letter, the way gh's own output does, so a shift reads as one voice rather
// than as a capitalised warning beside a lowercase log line. The exceptions
// are words a person types exactly as written — gh, git, polako, a flag, a
// path, a backticked command — and a verb's own name as a line's label
// ("plan: …"), which is a command too.
//
// A test rather than a convention for the reason sizebudget_test.go gives:
// a failing test gets fixed inside the run that broke it. It reads the
// format literal at every narrate/logf/detailf/fatal call, so a line built
// from "%s" is the caller's to keep in sentence case (upperFirst, or a
// phrase that already starts with a capital).

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// typedAsIs is the start of a line that sentence case leaves alone: a word a
// person types exactly as written.
var typedAsIs = regexp.MustCompile(`^(gh|git|polako)\b|^(` + strings.Join(verbNames(), "|") + `):`)

func verbNames() []string {
	return []string{"plan", "design", "health", "status", "stats", "tidy", "unpark", "update", "setup", "work"}
}

func TestNarrationIsInSentenceCase(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit := narrationFormat(n)
			if lit == nil {
				return true
			}
			checked++
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatalf("%s: %v", fset.Position(lit.Pos()), err)
			}
			if !inSentenceCase(text) {
				t.Errorf("%s: %q starts in lowercase — start it with a capital letter, as every "+
					"other line does (gh, git, polako and a verb's own \"name:\" label are the exceptions)",
					fset.Position(lit.Pos()), text)
			}
			return true
		})
	}
	// A refactor that renamed the methods would leave this test passing on
	// nothing at all.
	if checked < 150 {
		t.Errorf("checked %d narration formats, want the 150 and more this package has — has a sink method been renamed?", checked)
	}
}

// narrationFormat returns the format literal of a call to one of the ui's
// narration methods, or its leftmost piece when the format is a "+" chain;
// nil for any other node, or a format that isn't a literal.
func narrationFormat(n ast.Node) *ast.BasicLit {
	call, ok := n.(*ast.CallExpr)
	if !ok {
		return nil
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	arg := -1
	switch sel.Sel.Name {
	case "narrate":
		arg = 1
	case "logf", "detailf", "fatal":
		arg = 0
	}
	if arg < 0 || len(call.Args) <= arg {
		return nil
	}
	expr := call.Args[arg]
	for {
		b, ok := expr.(*ast.BinaryExpr)
		if !ok {
			break
		}
		expr = b.X
	}
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return nil
	}
	return lit
}

// inSentenceCase reports whether a narration line starts the way the rule
// asks. The "[claude] " tag and a section's "=== " are a line's furniture,
// not its first word.
func inSentenceCase(text string) bool {
	for _, tag := range []string{"[claude] ", "=== "} {
		text = strings.TrimPrefix(text, tag)
	}
	if text == "" || text[0] < 'a' || text[0] > 'z' {
		return true
	}
	return typedAsIs.MatchString(text)
}

func TestInSentenceCase(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		"Parked #%d for a human: %s":   true,
		"parked #%d for a human: %s":   false,
		"[claude] Reading the issue…":  true,
		"[claude] reading the issue…":  false,
		"=== Issue #%d ===":            true,
		"gh too old to see sub-issues": true,
		"plan: %s":                     true,
		"planning from %s":             false,
		"-once set — ending the shift": true,
		"%s":                           true,
		"#%d's effort label":           true,
	} {
		if got := inSentenceCase(text); got != want {
			t.Errorf("inSentenceCase(%q) = %v, want %v", text, got, want)
		}
	}
}

// The startup block's row labels are narration built from data, which the
// literal check above can't see.
func TestSettingsRowsAreInSentenceCase(t *testing.T) {
	t.Parallel()
	cfg := config{dryRun: true, claimsViewer: "alice", notifyCmd: "notify-send", postSummary: true,
		remote: true, shiftID: "abc", logPath: "/tmp/x.log", strictOrder: true}
	for _, pairs := range [][][2]string{preflightPairs(cfg), designPairs(cfg)} {
		for _, p := range pairs {
			if !inSentenceCase(p[0]) {
				t.Errorf("settings row %q starts in lowercase", p[0])
			}
		}
	}
}
