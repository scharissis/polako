package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// bobHolds is issue #12 claimed by bob, handed to alice on the Nth claim read.
func bobHolds(handOverOnRead int) *fakeIssue {
	return &fakeIssue{Open: true, Labels: []string{claimsLabel}, Assignees: []string{"bob"},
		HandOverOnRead: handOverOnRead}
}

// Reassigned before its second run: that run never starts, nothing parks,
// and the record and summary say handed off.
func TestDrainStepsBackWhenReassignedBetweenRuns(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	// Claim reads: the pickup's, the first run's, the second run's — the
	// third is where alice shows up.
	cfg, path := claimsDrainConfigAt(t, bobClaimsState(map[string]*fakeIssue{"12": bobHolds(3)}))
	setFakeEnv(&cfg, fakeClaudeEnv, "crash")
	cfg.retries = 3
	records := t.TempDir()
	cfg.rec = newRecorder(records)
	args := watchClaudeArgs(t, &cfg)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	if got := args(); len(got) != 1 {
		t.Errorf("claude ran %d times, want once — the second run is alice's", len(got))
	}
	is := finalGhState(t, path).Issues["12"]
	if slices.Contains(is.Labels, needsHumanLabel) || !slices.Equal(is.Assignees, []string{"alice"}) {
		t.Errorf("#12 = labels %v, assignees %v; want no park and alice untouched", is.Labels, is.Assignees)
	}
	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueHandedOff {
		t.Fatalf("terminal records = %+v, want one %q", recs, issueHandedOff)
	}
	out := buf.String()
	for _, want := range []string{
		"Issue #12 was handed over on GitHub — stepping back",
		"#12 — handed off: reassigned on GitHub",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
}

// A run going when the issue was reassigned ends with nothing to show: that's
// a step back, not a park on the new owner's issue.
func TestDrainStepsBackRatherThanParkAnIssueReassignedMidRun(t *testing.T) {
	t.Parallel()
	// Claim reads: the pickup's, the run's, then the one before the park.
	cfg, path := claimsDrainConfigAt(t, bobClaimsState(map[string]*fakeIssue{"12": bobHolds(3)}))
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	is := finalGhState(t, path).Issues["12"]
	if slices.Contains(is.Labels, needsHumanLabel) || is.Comments != 0 {
		t.Errorf("#12 = labels %v, %d comments; want no park on alice's issue", is.Labels, is.Comments)
	}
	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueHandedOff {
		t.Fatalf("terminal records = %+v, want one %q", recs, issueHandedOff)
	}
}

// Unassigning yourself takes the issue off your shift: it steps back and
// doesn't claim it again.
func TestDrainDoesNotReclaimAnIssueYouUnassigned(t *testing.T) {
	t.Parallel()
	is := bobHolds(2)
	is.HandOverToNobody = true
	cfg, path := claimsDrainConfigAt(t, bobClaimsState(map[string]*fakeIssue{"12": is}))
	args := watchClaudeArgs(t, &cfg)

	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	if got := args(); len(got) != 0 {
		t.Errorf("claude ran on an issue you took back: %v", got)
	}
	if got := finalGhState(t, path).Issues["12"].Assignees; len(got) != 0 {
		t.Errorf("#12 assignees = %v, want it left unassigned", got)
	}
}

// Put down for an answer, then reassigned: a taken issue is never picked, so
// the step back happens at the listing, and the summary stops calling it
// this shift's to wait on.
func TestDrainStepsBackFromAQuestionReassignedWhileItWaits(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	one := bobHolds(0)
	one.HandOverOnList = 3
	st := bobClaimsState(map[string]*fakeIssue{"1": one, "2": {Open: true}})
	st.Labels = append(st.Labels, awaitingAnswerLabel)
	st.PRs = map[string]*fakePR{"issue-2": {Number: 9, State: "MERGED"}}
	cfg, _ := claimsDrainConfigAt(t, st)
	setFakeEnv(&cfg, fakeClaudeEnv, "asks")
	records := t.TempDir()
	cfg.rec = newRecorder(records)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	out := buf.String()
	for _, want := range []string{"moving on until you reply", "Issue #1 was handed over on GitHub", "#1 — handed off"} {
		if !strings.Contains(out, want) {
			t.Errorf("log is missing %q\ngot:\n%s", want, out)
		}
	}
	if strings.Contains(out, "#1 — waiting on your answer") {
		t.Errorf("summary still has #1 waiting on a reply\ngot:\n%s", out)
	}
	var handed int
	for _, r := range terminalRecords(t, records, cfg.repo) {
		if r.Issue == 1 && r.Outcome == issueHandedOff {
			handed++
		}
	}
	if handed != 1 {
		t.Errorf("handed_off records for #1 = %d, want 1", handed)
	}
}

// Reassigned while the shift waits on a red PR: no fix run starts.
func TestSupervisePRStepsBackBeforeAFixRun(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(map[string]*fakeIssue{"12": bobHolds(2)})
	st.PRs = map[string]*fakePR{"issue-12": {
		Number: 9, State: "OPEN", Mergeable: "MERGEABLE", Head: "abc123", Checks: []string{"FAILURE"},
	}}
	cfg, _ := claimsDrainConfigAt(t, st)
	setFakeEnv(&cfg, fakeClaudeEnv, "fixci")
	cfg.retries = 3
	records := t.TempDir()
	cfg.rec = newRecorder(records)
	args := watchClaudeArgs(t, &cfg)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := drain(ctx, cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	if got := args(); len(got) != 0 {
		t.Errorf("a fix run started after the hand-over: %v", got)
	}
	recs := terminalRecords(t, records, cfg.repo)
	if len(recs) != 1 || recs[0].Outcome != issueHandedOff || recs[0].PR != 9 {
		t.Fatalf("terminal records = %+v, want one %q on PR 9", recs, issueHandedOff)
	}
}

// A claim that never landed was never ours: a PR waited on under it is not
// a hand-over.
func TestSupervisePRWithoutAClaimDoesNotStepBack(t *testing.T) {
	t.Parallel()
	st := bobClaimsState(map[string]*fakeIssue{"1": {Open: true}})
	st.PRs = map[string]*fakePR{"issue-1": {Number: 9, State: "OPEN", Mergeable: "MERGEABLE", MergeOnRead: 2}}
	st.FailReads = map[string]int{"issue edit": claimHoldLimit}
	cfg, path := claimsDrainConfigAt(t, st)
	if err := drain(context.Background(), cfg); err != nil {
		t.Fatalf("drain = %v", err)
	}
	if finalGhState(t, path).Issues["1"].Open {
		t.Error("#1 still open — its PR should have been waited on to merge")
	}
}

// Stepping back pushes the branch, then removes a clean worktree and the
// local branch.
func TestStepBackPushesAndCleansUp(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	wt := filepath.Join(t.TempDir(), "checkout-issue-12")
	gitAt(t, checkout, "worktree", "add", wt, "-b", "issue-12")
	sha := commit(t, wt, "half-the-change")
	if err := os.WriteFile(filepath.Join(wt, planFile), []byte("## Approach\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{dir: checkout, branchPrefix: "issue-"}

	did := stepBack(context.Background(), cfg, 12)
	if want := "pushed issue-12; removed its worktree and local branch"; did != want {
		t.Errorf("stepBack = %q, want %q", did, want)
	}
	if remote := gitAt(t, checkout, "ls-remote", "origin", "issue-12"); !strings.Contains(remote, sha) {
		t.Errorf("origin lacks issue-12 at %s: %q", sha, remote)
	}
	if _, err := os.Stat(wt); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("worktree still on disk (%v)", err)
	}
	if out := gitAt(t, checkout, "branch", "--list", "issue-12"); strings.TrimSpace(out) != "" {
		t.Errorf("local branch kept: %q", out)
	}
}

// A branch origin has moved past is already pushed: no push, and cleaned up.
func TestStepBackTreatsABranchBehindOriginAsPushed(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	wt := filepath.Join(t.TempDir(), "checkout-issue-12")
	gitAt(t, checkout, "worktree", "add", wt, "-b", "issue-12")
	commit(t, wt, "half-one")
	commit(t, wt, "half-two")
	gitAt(t, checkout, "push", "origin", "issue-12")
	gitAt(t, wt, "reset", "--hard", "HEAD~1")
	cfg := config{dir: checkout, branchPrefix: "issue-"}

	if did := stepBack(context.Background(), cfg, 12); did != "removed its worktree and local branch" {
		t.Errorf("stepBack = %q, want it cleaned up with no push", did)
	}
}

// Uncommitted work stays where it is, pushed commits or not.
func TestStepBackLeavesADirtyWorktree(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	wt := filepath.Join(t.TempDir(), "checkout-issue-12")
	gitAt(t, checkout, "worktree", "add", wt, "-b", "issue-12")
	commit(t, wt, "half-the-change")
	if err := os.WriteFile(filepath.Join(wt, "more"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{dir: checkout, branchPrefix: "issue-"}

	did := stepBack(context.Background(), cfg, 12)
	if !strings.HasPrefix(did, "pushed issue-12; left its worktree at ") ||
		!strings.Contains(did, "uncommitted changes in 1 file") {
		t.Errorf("stepBack = %q, want it pushed and the dirty worktree left", did)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("dirty worktree removed (%v)", err)
	}
}

// A push the remote refuses leaves everything, and says how to push by hand.
func TestStepBackKeepsAnUnpushedBranch(t *testing.T) {
	t.Parallel()
	_, checkout := upstream(t)
	wt := filepath.Join(t.TempDir(), "checkout-issue-12")
	gitAt(t, checkout, "worktree", "add", wt, "-b", "issue-12")
	commit(t, wt, "half-the-change")
	unreachableOrigin(t, checkout)
	cfg := config{dir: checkout, branchPrefix: "issue-"}

	did := stepBack(context.Background(), cfg, 12)
	if !strings.Contains(did, "push them by hand (`git push origin issue-12`)") {
		t.Errorf("stepBack = %q, want the push-by-hand advice", did)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Errorf("worktree removed with its commits unpushed (%v)", err)
	}
}

func TestHandOverDelay(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		at   time.Time
		want time.Duration
	}{
		"just claimed":       {now.Add(-10 * time.Second), 50 * time.Second},
		"a minute ago":       {now.Add(-time.Minute), 0},
		"long ago":           {now.Add(-time.Hour), 0},
		"unknown":            {time.Time{}, 0},
		"local clock behind": {now.Add(2 * time.Hour), time.Minute},
	} {
		if got := handOverDelay(c.at, now, time.Minute); got != c.want {
			t.Errorf("%s: handOverDelay = %s, want %s", name, got, c.want)
		}
	}
}

// The standing assignment is the last one, and an unassign after it ends it.
func TestStandingAssignment(t *testing.T) {
	t.Parallel()
	ev := func(id int64, kind, who, at string) issueEvent {
		return issueEvent{ID: id, Event: kind, Assignee: ghLogin{Login: who}, CreatedAt: at}
	}
	events := []issueEvent{
		ev(1, "assigned", "bob", "2026-12-16T09:00:00Z"),
		ev(2, "unassigned", "bob", "2026-12-16T09:10:00Z"),
		ev(3, "assigned", "alice", "2026-12-16T09:20:00Z"),
		ev(4, "assigned", "Bob", "2026-12-16T09:30:00Z"),
	}
	if got := standingAssignment(events, "bob"); !got.Equal(time.Date(2026, 12, 16, 9, 30, 0, 0, time.UTC)) {
		t.Errorf("bob's standing assignment = %v, want 09:30", got)
	}
	if got := standingAssignment(events[:2], "bob"); !got.IsZero() {
		t.Errorf("unassigned bob = %v, want zero", got)
	}
}

// The new owner waits out the minute when the branch is on origin and the
// claim is new.
func TestHandOverWaitWaitsForANewClaimOnAPushedBranch(t *testing.T) {
	t.Parallel()
	buf := captureLog(t)
	_, checkout := upstream(t)
	gitAt(t, checkout, "branch", "issue-12")
	gitAt(t, checkout, "push", "origin", "issue-12")
	is := bobHolds(0)
	is.AssignedAt = time.Now().UTC().Format(time.RFC3339)
	cfg := claimsDrainConfig(t, bobClaimsState(map[string]*fakeIssue{"12": is}))
	cfg.dir = checkout
	cfg.handOverGrace = 1500 * time.Millisecond

	start := time.Now()
	if err := handOverWait(context.Background(), cfg, 12, "issue-12"); err != nil {
		t.Fatalf("handOverWait = %v", err)
	}
	if waited := time.Since(start); waited < 200*time.Millisecond {
		t.Errorf("waited %s, want most of the grace", waited)
	}
	if !strings.Contains(buf.String(), "issue-12 is already on origin and your claim is new") {
		t.Errorf("log is missing the wait line\ngot:\n%s", buf.String())
	}

	// No branch on origin: no wait, no events read.
	cfg.dir = t.TempDir()
	start = time.Now()
	if err := handOverWait(context.Background(), cfg, 12, "issue-12"); err != nil || time.Since(start) > time.Second {
		t.Errorf("handOverWait with no branch = %v after %s, want no wait", err, time.Since(start))
	}
}
