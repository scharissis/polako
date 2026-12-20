package main

import (
	"strings"
	"testing"
)

// Issue #1009: the suite catches flipped conditions and misses off-by-ones, so
// the gate moves each changed boundary by one and asks what survived. The
// probe runs after the spec check, skips itself by its own line on resume,
// and never blocks a repo with no Go.
func TestReviewGateProbesEdges(t *testing.T) {
	t.Parallel()
	flat := strings.Join(strings.Fields(readRepoFile(t, "skills", skillDir, "SKILL.md")), " ")
	spec := strings.Index(flat, "The spec check comes first")
	probe := strings.Index(flat, "The edge probe comes next, unless `## Review` already has an `Edge probe:` line.")
	if probe < 0 {
		t.Fatal("implement-issue's review gate no longer runs the edge probe (issue #1009)")
	}
	if spec < 0 || probe < spec {
		t.Error("the edge probe should follow the spec check in step d")
	}
	for _, want := range []string{
		"go -C <skill-dir> run ./edges -repo <worktree> -base <base>",
		"each `survived` line into `## Review` as \"pending\"",
		"which `## Verification` lists",
		"both sides give the same result",
		"with its `skipped` and `untried` lines", // or `done` hides a probe that tried nothing
		"`trying 0`",
		"`Edge probe: skipped — <why>`, never a block",
	} {
		if !strings.Contains(flat, want) {
			t.Errorf("the edge probe step no longer says %q", want)
		}
	}
	readRepoFile(t, "skills", skillDir, "edges", "main.go")
}
