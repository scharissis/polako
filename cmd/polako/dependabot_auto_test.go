package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// autoDependabotRepo is dependabotRepo with both switches marked, and the
// repo's own auto-merge setting.
func autoDependabotRepo(pr *fakePR, allowed bool) *ghState {
	st := dependabotRepo(true, pr)
	st.Labels = append(st.Labels, automergeLabel)
	st.LabelDescriptions[automergeLabel] = automergeLabelDescription
	st.AutoMergeAllowed = allowed
	return st
}

// countComments is how many of PR 20's comments contain sub.
func countComments(t *testing.T, path, sub string) int {
	t.Helper()
	n := 0
	for _, c := range finalGhState(t, path).PRs["dependabot/github_actions/x"].Comments {
		if strings.Contains(c.Body, sub) {
			n++
		}
	}
	return n
}

// Auto mode: a green minor gets one auto-merge call pinned to its head, and
// one note, across two shifts. It isn't named ready: GitHub merges it.
func TestDependabotAutoMergesAGreenMinorOncePerHead(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, path := drainConfig(t, "stream", autoDependabotRepo(greenDependabotPR(), true))
	cfg.dependabot = true
	calls := filepath.Join(t.TempDir(), "gh-calls.log")
	setFakeEnv(&cfg, fakeGhLogEnv, calls)
	for range 2 {
		if err := drain(context.Background(), cfg); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	if got := ghCalls(t, calls, "pr merge 20 --auto --squash --match-head-commit aaa"); got != 1 {
		t.Errorf("auto-merge calls = %d, want 1 across two shifts", got)
	}
	if got := countComments(t, path, autoMergeNotePrefix+"aaa"); got != 1 {
		t.Errorf("auto-merge notes = %d, want 1", got)
	}
	out := buf.String()
	if strings.Contains(out, "ready to merge") || !strings.Contains(out, "Dependabot PR #20: checks passing — turned on auto-merge") {
		t.Errorf("an auto-merged PR should say so, not be called ready\ngot:\n%s", out)
	}
}

// A repo with squash merging off still gets auto mode, by another method.
func TestDependabotAutoMergeWithoutSquash(t *testing.T) {
	t.Parallel()
	captureLog(t)
	st := autoDependabotRepo(greenDependabotPR(), true)
	st.NoSquash = true
	cfg, calls := dependabotDrain(t, st, true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge 20 --auto --merge --match-head-commit aaa"); got != 1 {
		t.Errorf("merge-commit auto-merge calls = %d, want 1", got)
	}
}

// A PR gh merges at once, with nothing left to wait on, gets no note
// claiming auto-merge is on.
func TestDependabotAutoMergedAtOnceGetsNoNote(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	pr := greenDependabotPR()
	pr.MergeNow = true
	cfg, path := drainConfig(t, "stream", autoDependabotRepo(pr, true))
	cfg.dependabot = true
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := countComments(t, path, autoMergeNotePrefix); got != 0 {
		t.Errorf("auto-merge notes = %d on a merged PR, want 0", got)
	}
	if out := buf.String(); !strings.Contains(out, "Dependabot PR #20: checks passing — merged, with nothing left to wait on") {
		t.Errorf("want the merged line\ngot:\n%s", out)
	}
}

// Manual mode never calls merge, whatever the repo allows.
func TestDependabotManualModeNeverMerges(t *testing.T) {
	t.Parallel()
	captureLog(t)
	st := dependabotRepo(true, greenDependabotPR())
	st.AutoMergeAllowed = true
	cfg, calls := dependabotDrain(t, st, true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge"); got != 0 {
		t.Errorf("manual mode called pr merge %d times", got)
	}
}

// Auto mode on a repo that doesn't allow auto-merge runs as manual, and says
// why once.
func TestDependabotAutoMergeDisallowedFallsBack(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	cfg, calls := dependabotDrain(t, autoDependabotRepo(greenDependabotPR(), false), true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge"); got != 0 {
		t.Errorf("pr merge called %d times on a repo that doesn't allow it", got)
	}
	out := buf.String()
	if got := strings.Count(out, "doesn't allow auto-merge — running as manual"); got != 1 {
		t.Errorf("fallback lines = %d, want 1\ngot:\n%s", got, out)
	}
	if !strings.Contains(out, "Dependabot PR #20: checks passing — ready to merge") {
		t.Errorf("the fallback should call the green PR ready\ngot:\n%s", out)
	}
}

// A token GitHub hides the merge settings from runs as manual too, but the
// line blames the access, not a setting nobody has seen.
func TestDependabotAutoMergeUnreadableFallsBack(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	st := autoDependabotRepo(greenDependabotPR(), true)
	st.NoMergeSettings = true
	cfg, calls := dependabotDrain(t, st, true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge"); got != 0 {
		t.Errorf("pr merge called %d times with the setting unread", got)
	}
	out := buf.String()
	if !strings.Contains(out, "only to accounts with write access") || strings.Contains(out, "this repo doesn't allow auto-merge") {
		t.Errorf("the fallback should name the missing access\ngot:\n%s", out)
	}
}

// A person who turned auto-merge off on a head polako turned it on for
// isn't overruled: the PR is called ready instead.
func TestDependabotAutoLeavesAHumansOffAlone(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	pr := greenDependabotPR()
	pr.Comments = []fakeComment{{Author: "polako-bot", Body: "note\n\n<!-- " + autoMergeNotePrefix + "aaa -->",
		CreatedAt: "2026-12-02T00:00:00Z"}}
	cfg, calls := dependabotDrain(t, autoDependabotRepo(pr, true), true)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := ghCalls(t, calls, "pr merge"); got != 0 {
		t.Errorf("pr merge called %d times on a head a person turned off", got)
	}
	if out := buf.String(); !strings.Contains(out, "Dependabot PR #20: checks passing — ready to merge") {
		t.Errorf("want the ready line\ngot:\n%s", out)
	}
}

// Auto mode on a single-dependency major asks Dependabot to ignore it, once,
// with no rebase ask. The fake never closes it, so the second shift finds it
// open behind the ask and notes it for a person. A grouped major, or one bumpKind couldn't
// read, gets manual's note and never an ignore: its command would have to
// name the dependency, or would act on a guess.
func TestDependabotAutoMajor(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, title, body string
		ignore            bool
	}{
		{"single", "Bump x from 1.0 to 2.0", "", true},
		{"grouped", "Bump the actions group with 1 update", "Updates `x` from 1.0.0 to 2.0.0\n", false},
		{"sha pin", "Bump x from 1a2b3c4 to 5d6e7f8", "", false},
		{"0.x minor", "Bump x from 0.17.0 to 0.23.0", "", false},
	} {
		buf := captureLog(t)
		pr := greenDependabotPR()
		pr.Title, pr.Body = c.title, c.body
		cfg, path := drainConfig(t, "stream", autoDependabotRepo(pr, true))
		cfg.dependabot = true
		calls := filepath.Join(t.TempDir(), "gh-calls.log")
		setFakeEnv(&cfg, fakeGhLogEnv, calls)
		for range 2 {
			if err := drain(context.Background(), cfg); err != nil {
				t.Fatalf("%s: drain: %v", c.name, err)
			}
		}
		ignores, notes := countComments(t, path, "@dependabot ignore"), countComments(t, path, majorNotePrefix)
		if c.ignore && (ignores != 1 || notes != 1) {
			t.Errorf("%s: ignores = %d, notes = %d, want 1 and 1", c.name, ignores, notes)
		}
		if c.ignore && !strings.Contains(buf.String(), "still open after asking Dependabot to ignore this major") {
			t.Errorf("%s: the second shift should warn\ngot:\n%s", c.name, buf.String())
		}
		if !c.ignore && (ignores != 0 || notes != 1) {
			t.Errorf("%s: ignores = %d, notes = %d, want 0 and 1", c.name, ignores, notes)
		}
		if c.ignore {
			if got := ghCalls(t, calls, "pr comment 20 --body "+dependabotRebase); got != 0 {
				t.Errorf("%s: asked for a rebase on a PR it's closing", c.name)
			}
		}
		if got := ghCalls(t, calls, "pr merge"); got != 0 {
			t.Errorf("%s: pr merge called %d times on a major", c.name, got)
		}
	}
}
