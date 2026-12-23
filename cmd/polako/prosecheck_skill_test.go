package main

import (
	"strings"
	"testing"
)

// Issue #1112: a run is told the PR body's limit and the writing rules, and
// has no `wc`. The helper is how it checks either, so the step has to sit
// between writing the body and opening the PR, and never block the PR.
func TestPRBodyIsCheckedBeforeThePROpens(t *testing.T) {
	t.Parallel()
	flat := strings.Join(strings.Fields(readRepoFile(t, "skills", skillDir, "SKILL.md")), " ")
	const step = "Then check the body, once, before `gh pr create`: " +
		"go -C <skill-dir> run ./accretion -prose <worktree>/.polako-scratch/PR_BODY.md -max 200"
	body := strings.Index(flat, "- Body: write it to `<worktree>/.polako-scratch/PR_BODY.md`")
	check := strings.Index(flat, step)
	after := strings.Index(flat, "- Once `gh pr create` returns")
	if check < 0 {
		t.Fatal("SKILL.md no longer runs the helper on the PR body before `gh pr create` (issue #1112)")
	}
	if body < 0 || after < 0 || check < body || check > after {
		t.Error("the PR body check should sit after the body is written and before `gh pr create` returns")
	}
	// The step's -max and the house style's limit are one number.
	if !strings.Contains(flat, "- PR body: 200 words.") {
		t.Error("the house style's PR body limit is no longer 200 words; change the step's -max to match")
	}
	for _, want := range []string{
		"Cut to the limit and rewrite each hit, in one pass, but never reword a quote.",
		"keeps the argument and may stay over",
		"(no `go`, or it errors), skip it and say so in PLAN.md",
	} {
		if !strings.Contains(flat[check:], want) {
			t.Errorf("the PR body check no longer says %q", want)
		}
	}
}
