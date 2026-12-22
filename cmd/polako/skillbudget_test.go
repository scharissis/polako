package main

// A word budget for each shipped SKILL.md — sizebudget_test.go's twin for the
// skill half. implement-issue grew from 125 lines to over 11,000 words in four
// months, and PRs that changed a SKILL.md needed a follow-up fix within 30
// days 42% of the time, against 26% for the rest (issue #1015). Go files had a
// budget that made growth a visible choice; skills had none. Raising one is a
// one-line change on purpose, so the reviewer sees the number move.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skillWordBudget holds each skill's count the day this test landed plus about
// 3%, rounded up to the next hundred. Words are strings.Fields over the whole
// file, frontmatter included — the same count `wc -w` gives.
//
// Issue #1111 raised four of them by 200 to 300 for the shared block of word
// limits and writing rules: about 200 words each, since a skill has to carry
// its own copy.
var skillWordBudget = map[string]int{
	"implement-issue": 12400, // +200 for the edge probe step (issue #1009), +200 for #1111
	"design-plan":     5400,  // +300 for #1111
	"review-health":   5100,  // +200 for the history lens, Phase 1d (issue #1012), +200 for the dead-code lens, Phase 1e (issue #1045), +300 for #1111
	"plan-backlog":    3600,  // +300 for #1111
	"spec-check":      800,   // +50 for reading docs/inputs-to-try.md (issue #1030), +150 for the messages check (issue #1032)
}

func TestSkillsStayWithinWordBudget(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(repoRoot(), "skills")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("reading %s: %v", dir, err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err != nil {
			continue
		}
		name := e.Name()
		seen[name] = true
		words := len(strings.Fields(readRepoFile(t, "skills", name, "SKILL.md")))
		budget, ok := skillWordBudget[name]
		if !ok {
			t.Errorf("skills/%s/SKILL.md has no word budget. Add it to skillWordBudget at its count (%d words) plus a little headroom.",
				name, words)
			continue
		}
		if words > budget {
			t.Errorf("skills/%s/SKILL.md is %d words, over its %d-word budget. Cut first what the binary or a test already enforces: "+
				"a rule a check holds doesn't need prose to hold it too. Raise the budget only if the new words earn it, and say why in the PR.",
				name, words, budget)
		}
	}
	for name := range skillWordBudget {
		if !seen[name] {
			t.Errorf("skillWordBudget lists %q, which has no skills/%s/SKILL.md. Remove the stale entry.", name, name)
		}
	}
}
