package main

// A word budget for each shipped SKILL.md — sizebudget_test.go's twin for the
// skill half. implement-issue grew from 125 lines to over 11,000 words in four
// months, and PRs that changed a SKILL.md needed a follow-up fix within 30
// days 42% of the time, against 26% for the rest (issue #1015). Go files had a
// budget that made growth a visible choice; skills had none. Raising one is a
// one-line change on purpose, so the reviewer sees the number move.

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// skillWordBudget holds each skill's count the day this test landed plus about
// 3%, rounded up to the next hundred. Words are strings.Fields over the whole
// file, frontmatter included — the same count `wc -w` gives. A skill cut to
// more than 5% under its number fails too (wordBudgetProblem), so the number
// follows a cut down.
//
// Issue #1111 raised four of them by 200 to 300 for the shared block of word
// limits and writing rules: about 200 words each, since a skill has to carry
// its own copy.
var skillWordBudget = map[string]int{
	"implement-issue": 12500, // +200 for the edge probe step (issue #1009), +200 for #1111, +100 for the spec check's two verdicts (issue #1098)
	"design-plan":     5400,  // +300 for #1111
	"review-health":   5700,  // +200 for the history lens, Phase 1d (issue #1012), +200 for the dead-code lens, Phase 1e (issue #1045), +300 for #1111, +200 for the docs and agent-file ceiling (issue #1116), +200 for the finding marker and its table of kinds (issue #1141), +200 for the memory file (issue #1143)
	"plan-backlog":    3600,  // +300 for #1111
	"spec-check":      800,   // +50 for reading docs/inputs-to-try.md (issue #1030), +150 for the messages check (issue #1032)
}

// skillFiles lists each shipped skill's SKILL.md, as slash paths under root.
func skillFiles(t *testing.T, root string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatalf("found no skills under %s — the walk has gone stale", root)
	}
	var files []string
	for _, p := range paths {
		files = append(files, "skills/"+filepath.Base(filepath.Dir(p))+"/SKILL.md")
	}
	return files
}

func skillWordProblems(t *testing.T, root string) []string {
	t.Helper()
	var problems []string
	seen := map[string]bool{}
	for _, file := range skillFiles(t, root) {
		name := path.Base(path.Dir(file))
		seen[name] = true
		words := len(strings.Fields(readUnder(t, root, file)))
		budget, ok := skillWordBudget[name]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s has no word ceiling. Add %q: %d to skillWordBudget in cmd/polako/skillbudget_test.go.",
				file, name, nextWordBudget(words)))
			continue
		}
		setting := fmt.Sprintf("skillWordBudget[%q] in cmd/polako/skillbudget_test.go", name)
		if p := wordBudgetProblem(file, setting, words, budget); p != "" {
			problems = append(problems, p)
		}
	}
	for name := range skillWordBudget {
		if !seen[name] {
			problems = append(problems, fmt.Sprintf("skillWordBudget in cmd/polako/skillbudget_test.go lists %q, which has no skills/%s/SKILL.md. "+
				"If the skill was renamed, rename the entry. If it's gone, remove it.", name, name))
		}
	}
	return problems
}

func TestSkillsStayWithinWordBudget(t *testing.T) {
	t.Parallel()
	for _, p := range skillWordProblems(t, repoRoot()) {
		t.Error(p)
	}
}
