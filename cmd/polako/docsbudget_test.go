package main

// Budgets for the docs, enforced as tests so they fail CI: lines for each
// page, words for the pages together and for CLAUDE.md. Same shape and same
// reasoning as sizebudget_test.go's fileBudget/fileDebt: a rewrite that leaves
// docs terser reverses in three PRs without a gate that does not depend on a
// model remembering. This does not judge prose — it only stops re-bloat.
//
// Scope: every .md file directly under docs/ (os.ReadDir, not recursive —
// same walk TestDocsDocumentEveryFlag uses) plus README.md at the repo root.
// That non-recursive walk already excludes docs/designs/, done/ included:
// those are plan documents, not doc pages, and this test does not descend
// into them.
// CLAUDE.md has the word ceiling only. CONTRIBUTING.md, SECURITY.md,
// CODE_OF_CONDUCT.md and CHANGELOG.md are out of scope — nothing here ever
// looks at them. The skills' ceilings are in skillbudget_test.go.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// docsBudget is chosen from today's line counts so that almost the whole set
// already clears it and docsDebt stays short — the entries are then the real
// outliers, not a census.
const docsBudget = 500

// docsDebt holds pages over docsBudget, each with a ceiling. Same rule as
// fileDebt: entries come off as the debt is paid, nothing new goes on, and
// the recorded number is a ceiling — raising it is off the table. A page
// that needs room splits a section out to its own page instead (issue #847
// moved reference.md's plan/health/design and behaviour.md's parks out).
var docsDebt = map[string]int{}

// The word ceilings (issue #1114): the count the day they landed plus about
// 3%, rounded up to the next hundred. Words are strings.Fields over the whole
// file, the same count `wc -w` gives. Raising one is a one-line change on
// purpose, so the reviewer sees the number move.
const (
	claudeWordBudget = 7400
	docsWordBudget   = 52700 // README.md plus docs/*.md, all together
)

// nextWordBudget is the ceiling to set for a text of this many words. It
// rounds down, not up to a hundred: on a small file a hundred is more than
// 5%, and the ceiling a message prints has to pass wordBudgetProblem itself.
func nextWordBudget(words int) int { return words + words*3/100 }

// wordBudgetProblem holds a count to its ceiling from both sides, and is empty
// when it fits. A ceiling left well above the text lets a cut grow back
// unseen, so more than 5% under fails too. setting names the line to change.
func wordBudgetProblem(what, setting string, words, budget int) string {
	switch {
	case words > budget:
		return fmt.Sprintf("%s: %d words, over the ceiling of %d. Cut first what the binary or a test already enforces: "+
			"a rule a check holds doesn't need prose to hold it too. If the new words earn their place, set %s to %d and say why in the PR.",
			what, words, budget, setting, nextWordBudget(words))
	case words*100 < budget*95:
		return fmt.Sprintf("%s: %d words, more than 5%% under the ceiling of %d. Lower the ceiling so the text can't grow back unseen: set %s to %d.",
			what, words, budget, setting, nextWordBudget(words))
	}
	return ""
}

// docsPages lists the pages in scope, as slash paths under root.
func docsPages(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "docs"))
	if err != nil {
		t.Fatal(err)
	}
	pages := []string{"README.md"}
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".md" {
			pages = append(pages, "docs/"+e.Name())
		}
	}
	if len(pages) < 10 {
		t.Fatalf("found only %d pages — the walk has gone stale", len(pages))
	}
	return pages
}

func readUnder(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// standingWordProblems checks CLAUDE.md, and the docs as a whole, under root.
func standingWordProblems(t *testing.T, root string) []string {
	t.Helper()
	docs := 0
	for _, page := range docsPages(t, root) {
		docs += len(strings.Fields(readUnder(t, root, page)))
	}
	var problems []string
	for _, p := range []string{
		wordBudgetProblem("CLAUDE.md", "claudeWordBudget in cmd/polako/docsbudget_test.go",
			len(strings.Fields(readUnder(t, root, "CLAUDE.md"))), claudeWordBudget),
		wordBudgetProblem("README.md and docs/*.md together", "docsWordBudget in cmd/polako/docsbudget_test.go",
			docs, docsWordBudget),
	} {
		if p != "" {
			problems = append(problems, p)
		}
	}
	return problems
}

func TestStandingTextStaysWithinWordBudget(t *testing.T) {
	t.Parallel()
	for _, p := range standingWordProblems(t, repoRoot()) {
		t.Error(p)
	}
}

func TestDocsStayWithinLineBudget(t *testing.T) {
	t.Parallel()
	files := map[string]int{}
	for _, page := range docsPages(t, repoRoot()) {
		files[filepath.Base(page)] = countRepoFileLines(t, filepath.FromSlash(page))
	}

	seen := map[string]bool{}
	for name, lines := range files {
		if debt, listed := docsDebt[name]; listed {
			seen[name] = true
			switch {
			case lines > debt:
				t.Errorf("%s is %d lines, past its allowed %d — trim it back down. The allowlist only shrinks: do not raise the number.",
					name, lines, debt)
			case lines <= docsBudget:
				t.Errorf("%s is down to %d lines, within the %d-line budget. Remove its docsDebt entry.",
					name, lines, docsBudget)
			}
			continue
		}
		if lines > docsBudget {
			t.Errorf("%s is %d lines, over the %d-line docs budget — trim it, or add a docsDebt entry with today's count and a reason in the PR.",
				name, lines, docsBudget)
		}
	}
	for name := range docsDebt {
		if !seen[name] {
			t.Errorf("docsDebt lists %q, which is not a docs file this test walks — remove the stale entry.", name)
		}
	}
}

func countRepoFileLines(t *testing.T, parts ...string) int {
	t.Helper()
	src := []byte(readRepoFile(t, parts...))
	if len(src) == 0 {
		return 0
	}
	n := 0
	for _, b := range src {
		if b == '\n' {
			n++
		}
	}
	if src[len(src)-1] != '\n' {
		n++
	}
	return n
}
